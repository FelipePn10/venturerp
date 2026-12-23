//go:build integration

package employee_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

type fakeAuth struct {
	ports.AuthService
	user  uuid.UUID
	admin bool
}

func (a fakeAuth) IsAdmin(context.Context) bool { return a.admin }

func (fakeAuth) CanCreateEmployee(context.Context) bool      { return true }
func (a fakeAuth) UserID(context.Context) (uuid.UUID, error) { return a.user, nil }

type fakeRH struct{ pode bool }

func (f fakeRH) PodeExplicitamente(context.Context, acesso.Modulo, acesso.Acao) (bool, error) {
	return f.pode, nil
}

func s(v string) *string { return &v }
func roles(r ...string) *[]request.EmployeeRoleDTO {
	out := []request.EmployeeRoleDTO{}
	for _, x := range r {
		out = append(out, request.EmployeeRoleDTO{Role: x})
	}
	return &out
}

func mustErr(t *testing.T, err error, contains string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), contains) {
		t.Fatalf("esperava erro com %q, veio %v", contains, err)
	}
}

func TestEmployeeRegisterIsolatedBetweenEnterprises(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	ctx := context.Background()
	// Outra pessoa do RH: desliga a Ana, que está ligada ao login do actor.
	outroRH := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,name,email,password,role,auth_version,is_active) VALUES($1,'RH teste',$2,'x','USER',1,true)`, outroRH, outroRH.String()+"@teste.local"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, outroRH) })
	a, bb := testutil.DuasEmpresas(t, pool, nil)
	for _, e := range []int64{a.ID, bb.ID} {
		if _, err := pool.Exec(ctx, `INSERT INTO user_enterprises (user_id, enterprise_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, actor, e); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM user_enterprises WHERE user_id = $1 AND enterprise_id IN ($2, $3)`, actor, a.ID, bb.ID)
	})

	r := repo.NewRepository(pool)
	auth := fakeAuth{user: actor}
	create := &employee.CreateEmployeeUseCase{Repo: r, Auth: auth}
	update := &employee.UpdateEmployeeUseCase{Repo: r, Auth: auth}
	get := &employee.GetEmployeeUseCase{Repo: r, Auth: auth}
	list := &employee.ListEmployeesUseCase{Repo: r, Auth: auth}
	byRole := &employee.ListEmployeesByRoleUseCase{Repo: r, Auth: auth}
	me := &employee.MyEmployeeUseCase{Repo: r, Auth: auth}
	hist := &employee.EmployeeHistoryUseCase{Repo: r, Auth: auth}
	jobs := &employee.JobPositionUseCase{Repo: r, Auth: auth}
	rh := &employee.PersonalDataUseCase{Repo: r, Auth: auth, Acesso: fakeRH{pode: true}}

	// Cargo e gestor na empresa A; código numerado pelo sistema.
	job, err := jobs.Save(a.Ctx, request.EmployeeJobPositionDTO{Code: "sold", Name: "Soldador", CBO: "724315"})
	if err != nil {
		t.Fatal(err)
	}
	gestor, err := create.Execute(a.Ctx, request.CreateEmployeeDTO{EmployeeFieldsDTO: request.EmployeeFieldsDTO{Name: s("Gestora A")}})
	if err != nil {
		t.Fatal(err)
	}
	ana, err := create.Execute(a.Ctx, request.CreateEmployeeDTO{EmployeeFieldsDTO: request.EmployeeFieldsDTO{
		Name: s("Ana"), JobPositionID: &job.ID, ManagerCode: &gestor.Code, HourlyCost: ptrDec("42.50"),
		AdmissionDate: s("2025-03-01"), UserID: s(actor.String()), Roles: roles("OPERADOR", "comprador")}})
	if err != nil {
		t.Fatal(err)
	}
	if gestor.Code == 0 || ana.Code <= gestor.Code {
		t.Fatalf("numeração automática: gestor %d, ana %d", gestor.Code, ana.Code)
	}
	if ana.ManagerCode == nil || *ana.ManagerCode != gestor.Code || ana.JobPositionName != "Soldador" || len(ana.Roles) != 2 {
		t.Fatalf("cadastro gravado errado: %+v", ana)
	}
	if got, err := me.Execute(a.Ctx); err != nil || got.Code != ana.Code {
		t.Fatalf("meu funcionário em A: %v %+v", err, got)
	}
	if ops, _ := byRole.Execute(a.Ctx, "OPERATOR"); len(ops) != 1 || ops[0].Code != ana.Code {
		t.Fatalf("busca por papel (nome antigo) em A: %+v", ops)
	}

	// Alteração do desktop antigo (só nome e situação) não apaga o resto.
	if _, err := update.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: ana.Code, Situation: s("ACTIVE"),
		EmployeeFieldsDTO: request.EmployeeFieldsDTO{Name: s("Ana Souza")}}); err != nil {
		t.Fatal(err)
	}
	got, _ := get.Execute(a.Ctx, ana.Code)
	if got.Name != "Ana Souza" || got.ManagerCode == nil || len(got.Roles) != 2 || got.HourlyCost != "" || got.UserID == nil { // custo-hora: calculado e só nos dados pessoais (RH)
		t.Fatalf("alteração parcial apagou dados: %+v", got)
	}

	// Setor pelo código, na empresa da sessão.
	if _, err := pool.Exec(ctx, `INSERT INTO enterprise_departments (enterprise_id, code, name) VALUES ($1, 'PROD', 'Produção')`, a.ID); err != nil {
		t.Fatal(err)
	}
	if g, err := update.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: ana.Code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{DepartmentCode: s("PROD")}}); err != nil || g.DepartmentName != "Produção" {
		t.Fatalf("setor: %v %+v", err, g)
	}
	_, err = create.Execute(bb.Ctx, request.CreateEmployeeDTO{EmployeeFieldsDTO: request.EmployeeFieldsDTO{Name: s("Beto"), DepartmentCode: s("PROD")}})
	mustErr(t, err, "setor PROD não existe")
	if us, err := me.CompanyUsers(a.Ctx); err != nil || len(us) == 0 || us[0].EmployeeCode == nil || *us[0].EmployeeCode != ana.Code {
		t.Fatalf("usuários da empresa A com o vínculo: %v %+v", err, us)
	}

	// Hierarquia circular é recusada.
	_, err = update.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: gestor.Code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{ManagerCode: &ana.Code}})
	mustErr(t, err, "circular")

	// Histórico da lotação: criação + mudança de setor; custo-hora digitado é
	// ignorado (é calculado) e não aparece no histórico.
	antes, _ := hist.Execute(a.Ctx, ana.Code)
	if _, err := update.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: ana.Code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{HourlyCost: ptrDec("50")}}); err != nil {
		t.Fatal(err)
	}
	if h, err := hist.Execute(a.Ctx, ana.Code); err != nil || len(h) != len(antes) || len(h) < 2 || h[0].HourlyCost != nil {
		t.Fatalf("histórico: %v %+v", err, h)
	}

	// Dados pessoais: CPF único por empresa; sem o módulo RH, nada.
	if _, err := rh.Save(a.Ctx, ana.Code, request.EmployeePersonalDataDTO{CPF: "529.982.247-25", BirthDate: "1990-05-04", Salary: ptrDec("3500")}); err != nil {
		t.Fatal(err)
	}
	_, err = rh.Save(a.Ctx, gestor.Code, request.EmployeePersonalDataDTO{CPF: "52998224725"})
	mustErr(t, err, "CPF")
	if p, err := rh.Get(a.Ctx, ana.Code); err != nil || p.CPF != "52998224725" || p.BirthDate != "1990-05-04" || p.Salary == nil {
		t.Fatalf("dados pessoais: %v %+v", err, p)
	}
	semRH := &employee.PersonalDataUseCase{Repo: r, Auth: auth, Acesso: fakeRH{pode: false}}
	if _, err := semRH.Get(a.Ctx, ana.Code); !errors.Is(err, errorsuc.ErrUnauthorized) {
		t.Fatalf("sem o módulo RH deveria negar: %v", err)
	}
	dep, err := rh.SaveDependent(a.Ctx, ana.Code, request.EmployeeDependentDTO{Name: "Bia", Relationship: "FILHO", IncomeTax: true})
	if err != nil {
		t.Fatal(err)
	}

	// ── Empresa B não vê, não altera e não usa nada da A ──
	if _, err := get.Execute(bb.Ctx, ana.Code); !errorsuc.EhNaoEncontrado(err) {
		t.Fatalf("B leu funcionário de A: %v", err)
	}
	if l, _ := list.Execute(bb.Ctx); len(l) != 0 {
		t.Fatalf("B listou %d funcionários de A", len(l))
	}
	if l, _ := byRole.Execute(bb.Ctx, "OPERADOR"); len(l) != 0 {
		t.Fatal("B achou operador de A")
	}
	if _, err := update.Execute(bb.Ctx, request.UpdateEmployeeDTO{Code: ana.Code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{Name: s("x")}}); !errorsuc.EhNaoEncontrado(err) {
		t.Fatalf("B alterou funcionário de A: %v", err)
	}
	if err := (&employee.DeactivateEmployeeUseCase{Repo: r, Auth: auth}).Execute(bb.Ctx, ana.Code); !errorsuc.EhNaoEncontrado(err) {
		t.Fatalf("B inativou funcionário de A: %v", err)
	}
	if _, err := rh.Get(bb.Ctx, ana.Code); !errorsuc.EhNaoEncontrado(err) {
		t.Fatalf("B leu dados pessoais de A: %v", err)
	}
	if _, err := rh.Save(bb.Ctx, ana.Code, request.EmployeePersonalDataDTO{RG: "x"}); !errorsuc.EhNaoEncontrado(err) {
		t.Fatalf("B gravou dados pessoais de A: %v", err)
	}
	if _, err := rh.SaveDependent(bb.Ctx, ana.Code, request.EmployeeDependentDTO{ID: dep.ID, Name: "x", Relationship: "OUTRO"}); err == nil {
		t.Fatal("B alterou dependente de A")
	}
	if err := rh.DeleteDependent(bb.Ctx, ana.Code, dep.ID); err == nil {
		t.Fatal("B apagou dependente de A")
	}
	if err := jobs.Delete(bb.Ctx, job.ID); !errorsuc.EhNaoEncontrado(err) {
		t.Fatalf("B apagou cargo de A: %v", err)
	}
	if l, _ := jobs.List(bb.Ctx); len(l) != 0 {
		t.Fatal("B listou cargo de A")
	}
	_, err = create.Execute(bb.Ctx, request.CreateEmployeeDTO{EmployeeFieldsDTO: request.EmployeeFieldsDTO{Name: s("Beto"), ManagerCode: &ana.Code}})
	mustErr(t, err, "gestor")
	_, err = create.Execute(bb.Ctx, request.CreateEmployeeDTO{EmployeeFieldsDTO: request.EmployeeFieldsDTO{Name: s("Beto"), JobPositionID: &job.ID}})
	mustErr(t, err, "cargo")
	// O mesmo login é uma pessoa por empresa: em B pode ser outro funcionário.
	beto, err := create.Execute(bb.Ctx, request.CreateEmployeeDTO{EmployeeFieldsDTO: request.EmployeeFieldsDTO{Name: s("Beto"), UserID: s(actor.String())}})
	if err != nil {
		t.Fatal(err)
	}
	if m, err := me.Execute(bb.Ctx); err != nil || m.Code != beto.Code {
		t.Fatalf("meu funcionário em B: %v %+v", err, m)
	}
	// Mesmo CPF em outra empresa é outra pessoa jurídica: aceito.
	if _, err := rh.Save(bb.Ctx, beto.Code, request.EmployeePersonalDataDTO{CPF: "52998224725"}); err != nil {
		t.Fatal(err)
	}
	// Em A, o login já é da Ana.
	_, err = update.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: gestor.Code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{UserID: s(actor.String())}})
	mustErr(t, err, "usuário já está vinculado")

	// Desligamento e vigência do papel tiram a pessoa das buscas. A Ana está
	// ligada ao login do actor: quem desliga é outra pessoa (ninguém desliga a si).
	rh2 := &employee.UpdateEmployeeUseCase{Repo: r, Auth: fakeAuth{user: outroRH}}
	if _, err := rh2.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: ana.Code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{
		TerminationDate: s(time.Now().AddDate(0, 0, -3).Format("2006-01-02")), TerminationReason: s("ACORDO")}}); err != nil {
		t.Fatal(err)
	}
	if g, _ := get.Execute(a.Ctx, ana.Code); g.Situation != "INACTIVE" {
		t.Fatalf("desligada deveria ficar inativa: %s", g.Situation)
	}
	if l, _ := byRole.Execute(a.Ctx, "OPERADOR"); len(l) != 0 {
		t.Fatal("desligada continua na busca de operador")
	}
	venceu := []request.EmployeeRoleDTO{{Role: "TECNICO", ValidFrom: s("2020-01-01"), ValidUntil: s(time.Now().AddDate(0, 0, -10).Format("2006-01-02"))}}
	if _, err := update.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: gestor.Code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{Roles: &venceu}}); err != nil {
		t.Fatal(err)
	}
	if l, _ := byRole.Execute(a.Ctx, "TECNICO"); len(l) != 0 {
		t.Fatal("papel vencido continua na busca")
	}
	// Cargo em uso não sai.
	mustErr(t, jobs.Delete(a.Ctx, job.ID), "em uso")
}

func ptrDec(v string) *decimal.Decimal {
	d := decimal.RequireFromString(v)
	return &d
}

// As referências que eram código solto agora são conferidas pela empresa.
func TestEmployeeReferencesAreCheckedByEnterprise(t *testing.T) {
	pool := testutil.Pool(t)
	for _, tabela := range []string{"purchase_orders", "purchase_requisitions", "material_requisitions",
		"items", "ordens_servico", "os_horas", "technical_assistance_warranty_responsibles", "consumer_service_calls",
		"shipments", "shipment_loads"} {
		var corpo string
		if err := pool.QueryRow(context.Background(), `SELECT prosrc FROM pg_proc WHERE proname = $1`, "conferir_empresa_"+tabela).Scan(&corpo); err != nil {
			t.Fatalf("%s sem conferência de empresa: %v", tabela, err)
		}
		if !strings.Contains(corpo, "employees") {
			t.Errorf("%s: a conferência de empresa não olha o funcionário", tabela)
		}
	}
	// Sem coluna de empresa, o gatilho próprio confere pela empresa do pai.
	for _, gatilho := range []string{"erp_confere_funcionario_item_pedido_compra"} {
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_trigger g JOIN pg_proc p ON p.oid = g.tgfoid WHERE p.proname = $1`, gatilho).Scan(&n); err != nil || n != 1 {
			t.Errorf("gatilho %s ausente (%v)", gatilho, err)
		}
	}
}
