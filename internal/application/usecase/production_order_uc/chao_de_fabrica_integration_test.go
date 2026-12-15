//go:build integration

// Chão de fábrica (fase B do cadastro de funcionário): crachá/PIN, habilitação
// exigida pela operação, equipe no apontamento e na etapa, e o custo real de
// mão de obra pelas horas × custo-hora de cada pessoa. Duas empresas.
package production_order_uc_test

import (
	"context"
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	appsecurity "github.com/FelipePn10/panossoerp/internal/application/security"
	employeeuc "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/production_order_uc"
	employeeentity "github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	employeepg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	productionpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/production_order"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

func a1(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

func TestChaoDeFabricaCrachaHabilitacaoEquipeECusto(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	// Encargos zerados de propósito: aqui se confere a conta por pessoa; o
	// carregamento pelos encargos é conferido em TestChaoDeFabricaPostoComCracha.
	if _, err := pool.Exec(context.Background(), `INSERT INTO enterprise_labor_charges(enterprise_id,manual_pct,updated_by) VALUES($1,0,$2)`, a.ID, actor); err != nil {
		t.Fatal(err)
	}
	// Usuário comum (não ADMIN): o PIN é exigido de quem não é ele mesmo.
	usuario := func(e testutil.Empresa) context.Context {
		return context.WithValue(bg, contextkey.UserKey, &appsecurity.AuthUser{ID: actor.String(), Role: "USER", EnterpriseID: e.ID, EnterpriseCode: e.Code})
	}
	ctxA, ctxB := usuario(a), usuario(b)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(bg, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}

	// Pessoas: ANA (R$ 50/h, crachá e PIN), BETO (sem custo-hora).
	pessoa := func(empresa int64, nome string, custo string) (int64, int64) {
		code := testutil.UniqueCode()
		return id(`INSERT INTO employees(code,name,created_by,enterprise_id,hourly_cost) VALUES($1,$2,$3,$4,$5) RETURNING id`, code, nome, actor, empresa, custo), code
	}
	ana, anaCode := pessoa(a.ID, "ANA", "50")
	beto, betoCode := pessoa(a.ID, "BETO", "0")
	_, deBCode := pessoa(b.ID, "DE B", "10")
	_ = beto

	repo := employeepg.NewRepository(pool)
	shop := employeepg.NewShopFloor(pool)
	authSvc := &auth.AuthService{}
	shopUC := &employeeuc.ShopFloorUseCase{Repo: shop, Employees: repo, Auth: authSvc}
	admin := context.WithValue(bg, contextkey.UserKey, &appsecurity.AuthUser{ID: actor.String(), Role: "ADMIN", EnterpriseID: a.ID, EnterpriseCode: a.Code})
	if err := shopUC.SetBadge(admin, anaCode, "ANA-01"); err != nil {
		t.Fatal(err)
	}
	if err := shopUC.SetPIN(admin, anaCode, "1234"); err == nil {
		t.Fatal("PIN em sequência aceito")
	}
	if err := shopUC.SetPIN(admin, anaCode, "2580"); err != nil {
		t.Fatal(err)
	}
	if _, err := shopUC.SaveSettings(ctxA, employeeentity.ShopFloorSettings{RequirePIN: true, QualificationPolicy: "BLOCK"}); err == nil {
		t.Fatal("usuário comum mudou as regras do chão de fábrica")
	}
	if _, err := shopUC.SaveSettings(admin, employeeentity.ShopFloorSettings{RequirePIN: true, QualificationPolicy: "BLOCK"}); err != nil {
		t.Fatal(err)
	}

	// OF em andamento com uma etapa vinda de roteiro: operação SOLDA no centro
	// com mão de obra a R$ 30/h. A SOLDA exige a habilitação NR-12.
	item := testutil.UniqueCode()
	exec(`INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id) VALUES($1,$2,$1,$3,$4)`, item, strings.ToUpper(uuid.NewString()), actor, a.ID)
	centroCode := testutil.UniqueCode()
	centro := id(`INSERT INTO machine_types(code,name,type,created_by,enterprise_id) VALUES($1,'Solda','WELD',$2,$3) RETURNING id`, centroCode, actor, a.ID)
	exec(`INSERT INTO work_center_costs(work_center_id,cost_per_hour,labor_cost_per_hour,updated_by,enterprise_id) VALUES($1,0,30,$2,$3)`, centro, actor, a.ID)
	operacao := id(`INSERT INTO operations(code,name,created_by,enterprise_id) VALUES($1,'SOLDA',$2,$3) RETURNING id`, testutil.UniqueCode(), actor, a.ID)
	roteiro := id(`INSERT INTO manufacturing_routes(code,created_by,enterprise_id,is_template,description) VALUES($1,$2,$3,true,'Roteiro de teste') RETURNING id`, testutil.UniqueCode(), actor, a.ID)
	passo := id(`INSERT INTO route_operations(route_id,sequence,operation_id,work_center_id) VALUES($1,10,$2,$3) RETURNING id`, roteiro, operacao, centro)
	ordem := id(`INSERT INTO production_orders(order_number,item_code,planned_qty,status,created_by,enterprise_id) VALUES($1,$2,10,'IN_PROGRESS',$3,$4) RETURNING id`, testutil.UniqueCode(), item, actor, a.ID)
	etapa := id(`INSERT INTO production_order_operations(production_order_id,route_operation_id,sequence,operation_name,work_center_id,enterprise_id) VALUES($1,$2,10,'SOLDA',$3,$4) RETURNING id`, ordem, passo, centro, a.ID)

	nr12, err := shopUC.SaveQualification(ctxA, employeeentity.Qualification{Code: "NR-12", Name: "NR-12 máquinas", Active: true,
		Operations: []employeeentity.QualificationTarget{{ID: operacao}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(nr12.Operations) != 1 {
		t.Fatalf("exigência não gravada: %+v", nr12)
	}
	if _, err := shopUC.SaveQualification(ctxB, employeeentity.Qualification{Code: "X", Name: "X", Active: true,
		Operations: []employeeentity.QualificationTarget{{ID: operacao}}}); err == nil {
		t.Fatal("empresa B exigiu habilitação numa operação da A")
	}

	apontar := production_order_uc.AddAppointmentUseCase{Repo: productionpg.NewProductionOrderRepositoryPGX(pool), Auth: authSvc,
		Employees: repo, Equipe: shopUC, Pessoas: shop}
	inicio, fim := "08:00", "10:00"
	dto := func(pin string, crew ...request.CrewMemberDTO) request.AddAppointmentDTO {
		return request.AddAppointmentDTO{ProductionOrderID: ordem, OperationID: &etapa, Badge: "ANA-01", PIN: pin,
			StartTime: &inicio, EndTime: &fim, ProducedQty: decimal.NewFromInt(2), Crew: crew}
	}
	falha := func(d request.AddAppointmentDTO, trecho string) {
		t.Helper()
		_, err := apontar.Execute(ctxA, d)
		if err == nil || !strings.Contains(err.Error(), trecho) {
			t.Fatalf("esperava %q, veio %v", trecho, err)
		}
	}
	falha(dto(""), "PIN")
	falha(dto("9999"), "não confere")
	falha(dto("2580"), "habilitação") // política BLOCK, ANA sem NR-12

	if _, err := shopUC.GrantQualification(ctxB, anaCode, employeeentity.EmployeeQualification{QualificationID: nr12.ID, ObtainedOn: a1(2026, 1, 1)}); err == nil {
		t.Fatal("empresa B concedeu habilitação a funcionário da A")
	}
	vencida := a1(2026, 2, 1)
	if _, err := shopUC.GrantQualification(ctxA, anaCode, employeeentity.EmployeeQualification{QualificationID: nr12.ID, ObtainedOn: a1(2025, 1, 1), ValidUntil: &vencida}); err != nil {
		t.Fatal(err)
	}
	falha(dto("2580"), "habilitação") // venceu
	if _, err := shopUC.GrantQualification(ctxA, anaCode, employeeentity.EmployeeQualification{QualificationID: nr12.ID, ObtainedOn: a1(2026, 1, 1)}); err != nil {
		t.Fatal(err)
	}
	uma := decimal.NewFromInt(1)
	falha(dto("2580", request.CrewMemberDTO{EmployeeID: &betoCode, Hours: &uma}), "PIN") // BETO sem PIN
	exec(`UPDATE shop_floor_settings SET require_pin = FALSE, qualification_policy = 'WARN' WHERE enterprise_id = $1`, a.ID)

	ap, err := apontar.Execute(ctxA, dto("2580", request.CrewMemberDTO{EmployeeID: &betoCode, Hours: &uma}))
	if err != nil {
		t.Fatal(err)
	}
	if ap.EmployeeID == nil || *ap.EmployeeID != ana || len(ap.Crew) != 2 || len(ap.Warnings) != 1 || !strings.Contains(ap.Warnings[0], "BETO") {
		t.Fatalf("apontamento da equipe: operador %v equipe %+v avisos %v", ap.EmployeeID, ap.Crew, ap.Warnings)
	}
	var horasAna, horasBeto string
	var faltaBeto *string
	if err := pool.QueryRow(bg, `SELECT (SELECT hours::text FROM production_labor_entries WHERE appointment_id = $1 AND employee_id = $2),
		(SELECT hours::text FROM production_labor_entries WHERE appointment_id = $1 AND employee_id = $3),
		(SELECT qualification_missing FROM production_labor_entries WHERE appointment_id = $1 AND employee_id = $3)`, ap.ID, ana, beto).
		Scan(&horasAna, &horasBeto, &faltaBeto); err != nil {
		t.Fatal(err)
	}
	if horasAna != "2.0000" || horasBeto != "1.0000" || faltaBeto == nil {
		t.Fatalf("horas por pessoa: ANA %s BETO %s falta %v", horasAna, horasBeto, faltaBeto)
	}
	lista, err := apontar.Repo.GetAppointments(ctxA, ordem)
	if err != nil || len(lista) != 1 || len(lista[0].Crew) != 2 {
		t.Fatalf("a lista não traz a equipe: %v %+v", err, lista)
	}

	// Custo: sem horas na etapa vale o apontamento — ANA 2 h × 50 + BETO 1 h
	// sem custo-hora e sem centro no apontamento = 100.
	custo := func() decimal.Decimal {
		t.Helper()
		real, err := productionpg.NewProductionOrderRepositoryPGX(pool).CustoRealDaOrdem(ctxA, ordem)
		if err != nil {
			t.Fatal(err)
		}
		return real.LaborCostReal
	}
	if c := custo(); !c.Equal(decimal.NewFromInt(100)) {
		t.Fatalf("mão de obra pelo apontamento = %s, esperado 100", c)
	}

	// Etapa: ANA executa 3 h (horas digitadas). Com horas na etapa, o custo sai
	// dela: 3 h × 50 = 150 (e não 3 h × 30 do centro).
	etapas := &production_order_uc.OrderOperationsUseCase{Q: sqlc.New(pool), Auth: authSvc, Equipe: shopUC,
		Pessoas: func(q *sqlc.Queries) production_order_uc.LaborRecorder { return employeepg.NewShopFloor(q.Executor()) },
		WithinTransaction: func(ctx context.Context, fn func(*sqlc.Queries) error) error {
			tx, err := pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx)
			if err := fn(sqlc.New(tx)); err != nil {
				return err
			}
			return tx.Commit(ctx)
		}}
	if _, err := etapas.AdvanceOperation(ctxA, request.AdvanceOperationDTO{OperationID: etapa, Status: "IN_PROGRESS", EmployeeID: &anaCode}); err != nil {
		t.Fatal(err)
	}
	if _, err := etapas.AdvanceOperation(ctxA, request.AdvanceOperationDTO{OperationID: etapa, Status: "DONE", ActualHours: 3, ProducedQty: 2, EmployeeID: &anaCode}); err != nil {
		t.Fatal(err)
	}
	if c := custo(); !c.Equal(decimal.NewFromInt(150)) {
		t.Fatalf("mão de obra pela etapa = %s, esperado 150", c)
	}

	// PIN errado 5 vezes trava o crachá; trocar o PIN destrava.
	exec(`UPDATE shop_floor_settings SET require_pin = TRUE WHERE enterprise_id = $1`, a.ID)
	for i := 0; i < employeeentity.MaxPINAttempts-1; i++ {
		falha(dto("1111"), "não confere")
	}
	falha(dto("1111"), "travado")
	falha(dto("2580"), "travado")
	if err := shopUC.SetPIN(admin, anaCode, "7319"); err != nil {
		t.Fatal(err)
	}
	if _, err := apontar.Execute(ctxA, dto("7319")); err != nil {
		t.Fatalf("PIN novo não destravou: %v", err)
	}

	// Empresa B não aponta com gente da A, nem lê as regras/habilitações da A.
	if _, err := apontar.Execute(ctxB, request.AddAppointmentDTO{ProductionOrderID: ordem, EmployeeID: &anaCode, ProducedQty: decimal.NewFromInt(1)}); err == nil || !strings.Contains(err.Error(), "não existe") {
		t.Fatalf("empresa B apontou com funcionário da A: %v", err)
	}
	if s, err := shopUC.Settings(ctxB); err != nil || s.RequirePIN || s.QualificationPolicy != "WARN" {
		t.Fatalf("regras da A vazaram para a B: %+v %v", s, err)
	}
	if l, err := shopUC.Qualifications(ctxB); err != nil || len(l) != 0 {
		t.Fatalf("habilitações da A vazaram para a B: %v %v", l, err)
	}
	if _, err := shopUC.EmployeeQualifications(ctxB, anaCode); err == nil {
		t.Fatal("B leu as habilitações de funcionário da A")
	}
	if err := shopUC.SetBadge(context.WithValue(bg, contextkey.UserKey, &appsecurity.AuthUser{ID: actor.String(), Role: "ADMIN", EnterpriseID: b.ID, EnterpriseCode: b.Code}), deBCode, "ANA-01"); err != nil {
		t.Fatalf("o mesmo crachá deveria valer noutra empresa: %v", err)
	}
	if err := shopUC.SetBadge(admin, betoCode, "ANA-01"); err == nil {
		t.Fatal("crachá repetido na mesma empresa")
	}
}

// Posto: o operador lê o crachá (com PIN) e a leitura grava as horas dele na
// etapa — as informadas ou, sem horas, as que a etapa registrou.
func TestChaoDeFabricaPostoComCracha(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, nil)
	// Encargos de 25% sobre o salário: o custo-hora 40 entra carregado (50) na mão de obra.
	if _, err := pool.Exec(context.Background(), `INSERT INTO enterprise_labor_charges(enterprise_id,manual_pct,updated_by) VALUES($1,25,$2)`, a.ID, actor); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(bg, contextkey.UserKey, &appsecurity.AuthUser{ID: actor.String(), Role: "OPERATOR", EnterpriseID: a.ID, EnterpriseCode: a.Code})
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(bg, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	repo := employeepg.NewRepository(pool)
	shop := employeepg.NewShopFloor(pool)
	authSvc := &auth.AuthService{}
	shopUC := &employeeuc.ShopFloorUseCase{Repo: shop, Employees: repo, Auth: authSvc}
	admin := context.WithValue(bg, contextkey.UserKey, &appsecurity.AuthUser{ID: actor.String(), Role: "ADMIN", EnterpriseID: a.ID, EnterpriseCode: a.Code})

	code := testutil.UniqueCode()
	ana := id(`INSERT INTO employees(code,name,created_by,enterprise_id,hourly_cost) VALUES($1,'ANA',$2,$3,40) RETURNING id`, code, actor, a.ID)
	if err := shopUC.SetBadge(admin, code, "P-77"); err != nil {
		t.Fatal(err)
	}
	if err := shopUC.SetPIN(admin, code, "2580"); err != nil {
		t.Fatal(err)
	}
	if _, err := shopUC.SaveSettings(admin, employeeentity.ShopFloorSettings{RequirePIN: true, QualificationPolicy: "WARN"}); err != nil {
		t.Fatal(err)
	}
	item := testutil.UniqueCode()
	if _, err := pool.Exec(bg, `INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id) VALUES($1,$2,$1,$3,$4)`, item, strings.ToUpper(uuid.NewString()), actor, a.ID); err != nil {
		t.Fatal(err)
	}
	ordem := id(`INSERT INTO production_orders(order_number,item_code,planned_qty,status,created_by,enterprise_id) VALUES($1,$2,10,'IN_PROGRESS',$3,$4) RETURNING id`, testutil.UniqueCode(), item, actor, a.ID)
	etapa := id(`INSERT INTO production_order_operations(production_order_id,sequence,operation_name,enterprise_id) VALUES($1,10,'MONTAGEM',$2) RETURNING id`, ordem, a.ID)
	token := "OF1_teste_" + uuid.NewString()
	hash := sha256.Sum256([]byte(token))
	if _, err := pool.Exec(bg, `INSERT INTO production_scan_tokens(enterprise_id,production_order_id,operation_id,token_hash,created_by) VALUES($1,$2,$3,$4,$5)`, a.ID, ordem, etapa, hash[:], actor); err != nil {
		t.Fatal(err)
	}
	posto := &production_order_uc.ProductionScannerUseCase{Repo: productionpg.NewProductionOrderRepositoryPGX(pool), Auth: authSvc, Equipe: shopUC}
	ler := func(pin, horas string) error {
		_, err := posto.Scan(ctx, request.ProductionScanDTO{Token: token, Action: "APONTAR", IdempotencyKey: uuid.NewString(), DeviceID: "posto-1",
			Badge: "P-77", PIN: pin, GoodQuantity: "1", Hours: horas})
		return err
	}
	if err := ler("", "1.5"); err == nil || !strings.Contains(err.Error(), "PIN") {
		t.Fatalf("posto apontou sem PIN: %v", err)
	}
	if err := ler("2580", "1.5"); err != nil {
		t.Fatal(err)
	}
	var horas, origem string
	var custo decimal.Decimal
	if err := pool.QueryRow(bg, `SELECT hours::text, source, hourly_cost FROM production_labor_entries WHERE production_order_id = $1 AND employee_id = $2`, ordem, ana).
		Scan(&horas, &origem, &custo); err != nil {
		t.Fatal(err)
	}
	if horas != "1.5000" || origem != employeeentity.LaborFromScan || !custo.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("horas do posto: %s %s %s", horas, origem, custo)
	}
	var operador int64
	if err := pool.QueryRow(bg, `SELECT employee_id FROM production_appointments WHERE production_order_id = $1`, ordem).Scan(&operador); err != nil || operador != ana {
		t.Fatalf("o apontamento do posto não ficou com quem leu o crachá: %d %v", operador, err)
	}
}
