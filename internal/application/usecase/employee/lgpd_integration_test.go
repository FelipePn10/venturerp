//go:build integration

// Fase 4 (migração 544): direitos do titular — acessos aos dados, relatório,
// anonimização depois da guarda legal — e a trava das ausências em mês de
// ponto fechado. Sempre com duas empresas.
package employee_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestLGPDDoFuncionario(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(t.Context(), `DELETE FROM audit_log WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	pessoa := func(empresa int64, nome, cpf, admissao, deslig string) (int64, int64) {
		code := testutil.UniqueCode()
		e := id(`INSERT INTO employees(code,name,created_by,enterprise_id,contract_type,admission_date,termination_date,work_email,pin_hash)
			VALUES($1,$2,$3,$4,'CLT',$5::date,NULLIF($6,'')::date,'x@empresa.com','$2a$segredo') RETURNING id`, code, nome, actor, empresa, admissao, deslig)
		exec(`INSERT INTO employee_personal_data(employee_id,enterprise_id,cpf,salary,bank_account,personal_phone) VALUES($1,$2,$3,3000,'12345-6','11999990000')`, e, empresa, cpf)
		return e, code
	}
	anaID, ana := pessoa(a.ID, "ANA LGPD", "11144477735", "2015-01-05", "2020-01-10") // 5 anos passaram
	_, bia := pessoa(a.ID, "BIA LGPD", "52998224725", "2018-01-01", "2024-01-01")     // guarda até 2029
	caioID, caio := pessoa(a.ID, "CAIO LGPD", "39053344705", "2010-01-01", "2019-06-01")
	daviID, davi := pessoa(a.ID, "DAVI LGPD", "86288366757", "2020-01-01", "") // ativo
	exec(`INSERT INTO occupational_exams(enterprise_id,employee_id,kind,exam_date,result,created_by) VALUES($1,$2,'DEMISSIONAL','2019-05-20','APTO',$3)`, a.ID, caioID, actor)
	exec(`INSERT INTO employee_dependents(enterprise_id,employee_id,name,relationship) VALUES($1,$2,'FILHO DA ANA','FILHO')`, a.ID, anaID)
	exec(`INSERT INTO employee_photos(enterprise_id,employee_id,content,content_type,updated_by) VALUES($1,$2,'\x89'::bytea,'image/png',$3)`, a.ID, anaID, actor)
	exec(`INSERT INTO employee_absences(enterprise_id,employee_id,kind,starts_on,ends_on,created_by) VALUES($1,$2,'ATESTADO','2019-03-01','2019-03-02',$3)`, a.ID, anaID, actor)

	// trilha: leituras da Ana, listagens com todos (antes e depois da admissão) e da empresa B
	trilha := func(empresa int64, em, metodo, rota string, titular any) {
		exec(`INSERT INTO audit_log(occurred_at,user_id,method,route,path,status,enterprise_id,subject_employee_code) VALUES($1::timestamptz,$2,$3,$4,$4,200,$5,$6)`,
			em, actor.String(), metodo, rota, empresa, titular)
	}
	trilha(a.ID, "2019-02-01T10:00:00Z", "GET", "/api/employee-rh/{code}/personal", ana)
	trilha(a.ID, "2019-02-02T10:00:00Z", "PUT", "/api/employee-rh/{code}/personal", ana)
	trilha(a.ID, "2019-03-01T10:00:00Z", "GET", "/api/employee-rh/payroll/{id}", nil)
	trilha(a.ID, "2014-03-01T10:00:00Z", "GET", "/api/employee-rh/payroll/{id}", nil) // antes da admissão
	trilha(a.ID, "2019-04-01T10:00:00Z", "GET", "/api/employee-rh/{code}/personal", bia)
	trilha(b.ID, "2019-05-01T10:00:00Z", "GET", "/api/employee-rh/{code}/personal", ana) // outra empresa

	store := repo.NewLGPD(pool)
	hoje := func() time.Time { return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC) }
	uc := &employee.LGPDUseCase{Store: store, Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: true}, Now: hoje}
	semRH := &employee.LGPDUseCase{Store: store, Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: false}, Now: hoje}

	// ── Acessos e guarda ────────────────────────────────────────────────────
	if _, err := semRH.Situacao(a.Ctx, ana); err == nil {
		t.Fatal("sem o módulo RH vê os acessos")
	}
	if _, err := uc.Situacao(b.Ctx, ana); err == nil {
		t.Fatal("B vê a situação da Ana")
	}
	s, err := uc.Situacao(a.Ctx, ana)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Acessos) != 3 || s.Acessos[0].OQue != "Consultou a folha do mês (todos)" || !s.Acessos[0].Coletivo ||
		s.Acessos[1].OQue != "Alterou dados pessoais (documentos, endereço, salário, banco)" || s.Acessos[2].Coletivo {
		t.Fatalf("acessos da Ana: %+v", s.Acessos)
	}
	if !s.Guarda.PodeAnonimizar || s.Guarda.Ate.Format("2006-01-02") != "2025-01-10" {
		t.Fatalf("guarda da Ana: %+v", s.Guarda)
	}
	for code, quer := range map[int64]string{bia: "2029", caio: "2039", davi: "ativo"} {
		g, _ := uc.Situacao(a.Ctx, code)
		if g.Guarda.PodeAnonimizar || !strings.Contains(g.Guarda.Motivo+dataOu(g.Guarda.Ate), quer) {
			t.Fatalf("%d: %+v", code, g.Guarda)
		}
	}
	t.Log("✓ acessos: leituras e alterações da pessoa + listagens com todos desde a admissão; nada da empresa B")

	// ── Relatório do titular ────────────────────────────────────────────────
	r, err := uc.Relatorio(a.Ctx, ana)
	if err != nil {
		t.Fatal(err)
	}
	j, _ := json.Marshal(r)
	txt := string(j)
	for _, quer := range []string{`"table":"employees"`, `"table":"employee_personal_data"`, `11144477735`, `FILHO DA ANA`, `"table":"employee_absences"`} {
		if !strings.Contains(txt, quer) {
			t.Fatalf("relatório sem %s: %s", quer, txt)
		}
	}
	for _, nao := range []string{"pin_hash", "segredo", "employee_photos", "52998224725"} {
		if strings.Contains(txt, nao) {
			t.Fatalf("relatório com %s", nao)
		}
	}
	if _, err := uc.Relatorio(b.Ctx, ana); err == nil {
		t.Fatal("B tirou o relatório da Ana")
	}
	t.Log("✓ relatório do titular: cadastro, dados pessoais, dependentes e ausências; sem segredo, foto ou dado de outra pessoa")

	// ── Anonimização ────────────────────────────────────────────────────────
	if err := uc.Anonimizar(a.Ctx, ana, "pedido"); err == nil {
		t.Fatal("anonimizou sem motivo")
	}
	if err := uc.Anonimizar(b.Ctx, ana, "pedido da titular em 10/12/2026"); err == nil {
		t.Fatal("B anonimizou a Ana")
	}
	if err := semRH.Anonimizar(a.Ctx, ana, "pedido da titular em 10/12/2026"); err == nil {
		t.Fatal("sem RH anonimizou")
	}
	for _, code := range []int64{bia, caio, davi} {
		if err := uc.Anonimizar(a.Ctx, code, "pedido do titular em 10/12/2026"); err == nil {
			t.Fatalf("%d anonimizado dentro da guarda", code)
		}
	}
	if err := uc.Anonimizar(a.Ctx, ana, "pedido da titular em 10/12/2026"); err != nil {
		t.Fatal(err)
	}
	var nome string
	var pessoais, dependentes, fotos, ausencias int
	var pin *string
	_ = pool.QueryRow(t.Context(), `SELECT name, pin_hash, (SELECT COUNT(*) FROM employee_personal_data WHERE employee_id=e.id), (SELECT COUNT(*) FROM employee_dependents WHERE employee_id=e.id),
		(SELECT COUNT(*) FROM employee_photos WHERE employee_id=e.id), (SELECT COUNT(*) FROM employee_absences WHERE employee_id=e.id) FROM employees e WHERE id=$1`, anaID).
		Scan(&nome, &pin, &pessoais, &dependentes, &fotos, &ausencias)
	if !strings.HasPrefix(nome, "EX-FUNCIONÁRIO ") || pin != nil || pessoais+dependentes+fotos+ausencias != 0 {
		t.Fatalf("anonimização: %s pin %v %d %d %d %d", nome, pin, pessoais, dependentes, fotos, ausencias)
	}
	if err := uc.Anonimizar(a.Ctx, ana, "pedido da titular em 10/12/2026"); err == nil || !strings.Contains(err.Error(), "já anonimizados") {
		t.Fatalf("anonimizou duas vezes: %v", err)
	}
	if r, _ := uc.Relatorio(a.Ctx, ana); r == nil || strings.Contains(mustJSON(r), "11144477735") {
		t.Fatal("o CPF ficou depois da anonimização")
	}
	t.Log("✓ anonimização: só depois da guarda (5 anos; 20 com ASO), só com motivo, apaga documentos, dependentes, foto e saúde")

	// ── Ausência em mês de ponto fechado ────────────────────────────────────
	fech := id(`INSERT INTO time_bank_closings(enterprise_id,month,created_by) VALUES($1,'2026-10-01',$2) RETURNING id`, a.ID, actor)
	exec(`INSERT INTO time_bank_closing_lines(enterprise_id,closing_id,employee_id,prior_balance,credits,debits,to_pay,to_discount,final_balance,absences) VALUES($1,$2,$3,0,0,0,0,0,0,0)`, a.ID, fech, daviID)
	saude := repo.NewHealth(pool)
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	if err := saude.AddAbsence(a.Ctx, daviID, &entity.Absence{Kind: "ATESTADO", StartsOn: d("2026-10-30"), EndsOn: d("2026-11-02")}, actor, nil); err == nil || !strings.Contains(err.Error(), "10/2026") {
		t.Fatalf("ausência em mês fechado: %v", err)
	}
	if err := saude.AddAbsence(a.Ctx, daviID, &entity.Absence{Kind: "ATESTADO", StartsOn: d("2026-11-03"), EndsOn: d("2026-11-03")}, actor, nil); err != nil {
		t.Fatal(err)
	}
	antiga := id(`INSERT INTO employee_absences(enterprise_id,employee_id,kind,starts_on,ends_on,created_by) VALUES($1,$2,'FOLGA','2026-10-05','2026-10-05',$3) RETURNING id`, a.ID, daviID, actor)
	if err := saude.DeleteAbsence(a.Ctx, daviID, antiga, actor); err == nil {
		t.Fatal("excluiu ausência de mês fechado")
	}
	exec(`UPDATE time_bank_closings SET status='REABERTO', reopened_by=$2, reopened_at=NOW() WHERE id=$1`, fech, actor)
	if err := saude.DeleteAbsence(a.Ctx, daviID, antiga, actor); err != nil {
		t.Fatalf("mês reaberto: %v", err)
	}
	t.Log("✓ ausência: o mês de ponto fechado com a pessoa não aceita incluir nem excluir; reaberto, aceita")
}

func dataOu(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006")
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
