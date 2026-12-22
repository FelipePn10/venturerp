//go:build integration

// Fase 1 do "nível SAP/TOTVS" (migração 539): ausências e ASO por empresa, a
// capacidade do posto caindo quando o operador sai de férias e os encargos da
// folha (padrão do regime, apurado da folha, ajuste do RH).
package employee_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	apsdom "github.com/FelipePn10/panossoerp/internal/domain/aps/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	apsrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/aps"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/machine_capacity"
	mrpcalc "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/mrp_calculation"
	notificationrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/notification"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestAusenciasASOEquipeEEncargos(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{`DELETE FROM notification_alerts WHERE enterprise_id=$1`, `DELETE FROM notification_outbox WHERE enterprise_id=$1`,
				`DELETE FROM enterprise_notification_subscriptions WHERE enterprise_id=$1`} {
				_, _ = pool.Exec(t.Context(), q, e.ID)
			}
		}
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
	pessoa := func(empresa int64, nome string) (int64, int64) {
		code := testutil.UniqueCode()
		return id(`INSERT INTO employees(code,name,created_by,enterprise_id) VALUES($1,$2,$3,$4) RETURNING id`, code, nome, actor, empresa), code
	}
	store := repo.NewHealth(pool)
	hoje := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	uc := &employee.HealthUseCase{Store: store, Employees: repo.NewRepository(pool), Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: true},
		Now: func() time.Time { return hoje }}
	semRH := *uc
	semRH.Acesso = fakeRH{pode: false}

	anaID, ana := pessoa(a.ID, "ANA")
	brunoID, bruno := pessoa(a.ID, "BRUNO")
	_, outra := pessoa(b.ID, "CARLA")

	// ── 1. Ausências: validação, sobreposição, RH e isolamento ─────────────
	// Férias saem do período aquisitivo: precisam da admissão (migração 551).
	exec(`UPDATE employees SET admission_date = DATE '2026-01-01' WHERE id = $1`, anaID)
	if _, err := semRH.AddAbsence(a.Ctx, ana, employee.AbsenceDTO{Kind: "FERIAS", StartsOn: "2027-03-01", EndsOn: "2027-03-30"}); err == nil {
		t.Fatal("quem não é do RH lançou ausência")
	}
	fer, err := uc.AddAbsence(a.Ctx, ana, employee.AbsenceDTO{Kind: "ferias", StartsOn: "2027-03-01", EndsOn: "2027-03-30"})
	if err != nil || fer.Days != 30 {
		t.Fatalf("férias: %v %+v", err, fer)
	}
	if _, err := uc.AddAbsence(a.Ctx, ana, employee.AbsenceDTO{Kind: "ATESTADO", StartsOn: "2027-03-30", EndsOn: "2027-04-02"}); err == nil ||
		!strings.Contains(err.Error(), "cruza") {
		t.Fatalf("atestado por cima das férias: %v", err)
	}
	if _, err := uc.AddAbsence(b.Ctx, ana, employee.AbsenceDTO{Kind: "FALTA", StartsOn: "2027-03-01"}); err == nil {
		t.Fatal("a empresa B lançou ausência na pessoa da A")
	}
	if l, err := uc.Absences(b.Ctx, ana); err == nil && len(l) > 0 {
		t.Fatal("a empresa B leu a ausência da A")
	}
	if err := uc.DeleteAbsence(b.Ctx, outra, fer.ID); err == nil {
		t.Fatal("a empresa B apagou a ausência da A pelo id")
	}
	if fora, err := uc.AbsencesBetween(b.Ctx, "2027-03-01", "2027-03-31"); err != nil || len(fora) != 0 {
		t.Fatalf("a empresa B vê quem está fora na A: %v %d", err, len(fora))
	}
	if fora, err := uc.AbsencesBetween(a.Ctx, "2027-03-10", "2027-03-10"); err != nil || len(fora) != 1 || fora[0].EmployeeCode != ana {
		t.Fatalf("quem está fora em 10/03: %v %+v", err, fora)
	}
	// Só dentro do vínculo: nada antes da admissão nem além do desligamento.
	exec(`UPDATE employees SET admission_date = DATE '2026-06-01' WHERE id = $1`, brunoID)
	if _, err := uc.AddAbsence(a.Ctx, bruno, employee.AbsenceDTO{Kind: "FALTA", StartsOn: "2026-05-29"}); err == nil || !strings.Contains(err.Error(), "antes da admissão") {
		t.Fatalf("ausência antes da admissão: %v", err)
	}
	exec(`UPDATE employees SET termination_date = DATE '2027-06-10', termination_reason = 'ACORDO' WHERE id = $1`, brunoID)
	if _, err := uc.AddAbsence(a.Ctx, bruno, employee.AbsenceDTO{Kind: "FERIAS", StartsOn: "2027-06-01", EndsOn: "2027-06-20"}); err == nil || !strings.Contains(err.Error(), "além da saída") {
		t.Fatalf("férias além do desligamento: %v", err)
	}
	exec(`UPDATE employees SET termination_date = NULL, termination_reason = NULL WHERE id = $1`, brunoID)
	if _, err := uc.AddAbsence(a.Ctx, bruno, employee.AbsenceDTO{Kind: "FERIAS", StartsOn: "2027-06-01", EndsOn: "2027-07-05"}); err == nil || !strings.Contains(err.Error(), "5 a 30 dias") {
		t.Fatalf("férias de 35 dias: %v", err)
	}
	t.Log("✓ ausência validada, sem sobreposição, só do RH e só da empresa")

	// ── 2. ASO: status, isolamento e alerta ────────────────────────────────
	if _, err := uc.AddExam(a.Ctx, ana, employee.ExamDTO{Kind: "PERIODICO", ExamDate: "2026-01-05", Result: "APTO_RESTRICAO"}); err == nil {
		t.Fatal("apto com restrição sem descrever")
	}
	venc := "2026-12-20"
	x, err := uc.AddExam(a.Ctx, ana, employee.ExamDTO{Kind: "PERIODICO", ExamDate: "2025-12-20", ValidUntil: &venc, Result: "APTO", Physician: "Dra. Lima", CRM: "12345/SP"})
	if err != nil || x.Status != "VENCE_EM_30" {
		t.Fatalf("ASO vencendo: %v %+v", err, x)
	}
	if l, err := uc.Exams(b.Ctx, ana); err == nil && len(l) > 0 {
		t.Fatal("a empresa B leu o ASO da A")
	}
	if err := uc.DeleteExam(b.Ctx, outra, x.ID); err == nil {
		t.Fatal("a empresa B apagou o ASO da A pelo id")
	}
	due, err := uc.ExamsDue(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	status := map[int64]string{}
	for _, d := range due {
		status[d.EmployeeCode] = d.Status
	}
	if status[ana] != "VENCE_EM_30" || status[bruno] != "SEM_ASO" || status[outra] != "" {
		t.Fatalf("ASO a vencer: %v", status)
	}
	exec(`INSERT INTO enterprise_notification_subscriptions(enterprise_id,event_key,cadence,created_by) VALUES($1,'RH_ASO_VENCENDO','RESUMO_DIARIO',$2)`, a.ID, actor)
	exec(`INSERT INTO enterprise_notification_subscriptions(enterprise_id,event_key,cadence,created_by) VALUES($1,'RH_ASO_VENCENDO','RESUMO_DIARIO',$2)`, b.ID, actor)
	notif := notificationrepo.New(pool)
	if err := notif.ScheduleOperationalAlerts(t.Context()); err != nil {
		t.Fatal(err)
	}
	var naA, naB int
	_ = pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_outbox WHERE enterprise_id=$1 AND event_key='RH_ASO_VENCENDO' AND aggregate_internal_id=$2`, a.ID, strconv.FormatInt(anaID, 10)).Scan(&naA)
	_ = pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_outbox WHERE enterprise_id=$1 AND event_key='RH_ASO_VENCENDO'`, b.ID).Scan(&naB)
	if naA != 1 || naB != 0 {
		t.Fatalf("alerta do ASO: A=%d B=%d", naA, naB)
	}
	// Alerta aberto da A; o ASO renovado o resolve.
	exec(`INSERT INTO notification_alerts(enterprise_id,event_key,aggregate_type,aggregate_internal_id,deduplication_key,severity,summary)
		VALUES($1,'RH_ASO_VENCENDO','FUNCIONARIO_ASO',$2,'aso:teste','ATENCAO','ASO')`, a.ID, strconv.FormatInt(anaID, 10))
	novo := "2027-12-15"
	if _, err := uc.AddExam(a.Ctx, ana, employee.ExamDTO{Kind: "PERIODICO", ExamDate: "2026-12-15", ValidUntil: &novo, Result: "APTO"}); err != nil {
		t.Fatal(err)
	}
	if err := notif.ScheduleOperationalAlerts(t.Context()); err != nil {
		t.Fatal(err)
	}
	var estado string
	_ = pool.QueryRow(t.Context(), `SELECT state FROM notification_alerts WHERE enterprise_id=$1 AND deduplication_key='aso:teste'`, a.ID).Scan(&estado)
	if estado != "RESOLVIDO" {
		t.Fatalf("ASO renovado não resolveu o alerta: %s", estado)
	}
	t.Log("✓ ASO com situação, alerta por empresa e resolvido ao renovar")

	// ── 3. Equipe do posto: férias tiram a máquina da capacidade ───────────
	centroCode := testutil.UniqueCode()
	centro := id(`INSERT INTO machine_types(code,name,type,created_by,enterprise_id,capacity_hours) VALUES($1,'Dobra','BEND',$2,$3,8) RETURNING id`, centroCode, actor, a.ID)
	var maquinas []int64
	for i := 0; i < 2; i++ {
		maquinas = append(maquinas, id(`INSERT INTO machines(code,name,created_by,machine_type_code,enterprise_id,efficiency_rate) VALUES($1,'Dobradeira',$2,$3,$4,1) RETURNING id`,
			testutil.UniqueCode(), actor, centroCode, a.ID))
	}
	segunda := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)  // Ana de férias
	outraSeg := time.Date(2027, 4, 5, 0, 0, 0, 0, time.UTC) // todos presentes
	horas := func(d time.Time) float64 {
		t.Helper()
		h, err := machine_capacity.HoursForPlan(a.Ctx, pool, centro, &d, 0)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	if h := horas(segunda); h != 16 {
		t.Fatalf("sem equipe: 2 máquinas × 8 h, veio %v", h)
	}
	um := "1"
	c, err := uc.SaveCrew(a.Ctx, centroCode, employee.CrewDTO{OperatorsPerMachine: &um, EmployeeIDs: []int64{anaID, brunoID}})
	if err != nil || len(c.Operators) != 2 || c.Machines != 2 {
		t.Fatalf("equipe: %v %+v", err, c)
	}
	if h := horas(segunda); h != 8 {
		t.Fatalf("Ana de férias: só uma máquina trabalha, veio %v", h)
	}
	if h := horas(outraSeg); h != 16 {
		t.Fatalf("todos presentes: 16 h, veio %v", h)
	}
	// O mesmo vale no agendamento finito do MRP e no sequenciamento do APS: a
	// segunda máquina (a de id maior) fica sem operador no dia das férias.
	// Meio-dia UTC: o banco converte a data pelo fuso da sessão.
	meioDia := segunda.Add(12 * time.Hour)
	mrp := mrpcalc.NewMRPCalculationRepositorySQLC(sqlc.New(pool), pool)
	aps := apsrepo.New(sqlc.New(pool), pool).(apsdom.SelectionRepository)
	for i, esperado := range []int{1, 0} {
		w, _, err := mrp.MachinePlanningWindows(a.Ctx, maquinas[i], 0, meioDia, meioDia)
		if err != nil || len(w) != esperado {
			t.Fatalf("MRP finito, máquina %d no dia das férias: %d janela(s), esperado %d (%v)", i+1, len(w), esperado, err)
		}
		v, err := aps.ListAvailabilityWindows(a.Ctx, centro, []int64{maquinas[i]}, meioDia, meioDia)
		if err != nil || len(v) != esperado {
			t.Fatalf("APS, máquina %d no dia das férias: %d janela(s), esperado %d (%v)", i+1, len(v), esperado, err)
		}
	}
	if w, _, err := mrp.MachinePlanningWindows(a.Ctx, maquinas[1], 0, outraSeg.Add(12*time.Hour), outraSeg.Add(12*time.Hour)); err != nil || len(w) != 1 {
		t.Fatalf("MRP finito com todos presentes: %d janela(s) (%v)", len(w), err)
	}
	// Saída marcada: conta até o dia da saída, mesmo com a situação ainda ativa.
	exec(`UPDATE employees SET termination_date='2027-04-05' WHERE id=$1`, brunoID)
	if h := horas(outraSeg); h != 16 {
		t.Fatalf("Bruno trabalha no dia da saída: 16 h, veio %v", h)
	}
	if h := horas(outraSeg.AddDate(0, 0, 1)); h != 8 {
		t.Fatalf("depois da saída de Bruno: 8 h, veio %v", h)
	}
	exec(`UPDATE employees SET termination_date=NULL WHERE id=$1`, brunoID)
	if v, err := semRH.Crew(a.Ctx, centroCode, "2027-03-01"); err != nil || v.Operators[0].AbsentKind != "AUSENTE" {
		t.Fatalf("quem não é do RH vê o motivo da ausência: %v %+v", err, v)
	}
	if v, err := uc.Crew(a.Ctx, centroCode, "2027-03-01"); err != nil || v.Operators[0].AbsentKind != "FERIAS" {
		t.Fatalf("o RH vê o motivo: %v %+v", err, v)
	}
	// Efeito das férias da Ana: a 2ª Dobradeira para nos dias úteis de março
	// e a operação programada nela no dia 01/03 aparece para reprogramar.
	item := testutil.UniqueCode()
	exec(`INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id) VALUES($1,$2,$1,$3,$4)`, item, fmt.Sprintf("IMP%d", item), actor, a.ID)
	ofNum := testutil.UniqueCode()
	of := id(`INSERT INTO production_orders(order_number,item_code,planned_qty,status,created_by,enterprise_id) VALUES($1,$2,1,'RELEASED',$3,$4) RETURNING id`, ofNum, item, actor, a.ID)
	exec(`INSERT INTO production_sequences(production_order_id,work_center_id,machine_id,sequence_position,scheduled_start,scheduled_end,status,enterprise_id)
		VALUES($1,$2,$3,10,'2027-03-01 10:00-03','2027-03-01 12:00-03','SCHEDULED',$4)`, of, centro, maquinas[1], a.ID)
	exec(`INSERT INTO production_sequences(production_order_id,work_center_id,machine_id,sequence_position,scheduled_start,scheduled_end,status,enterprise_id)
		VALUES($1,$2,$3,20,'2027-03-01 10:00-03','2027-03-01 12:00-03','SCHEDULED',$4)`, of, centro, maquinas[0], a.ID)
	imp, err := uc.AbsenceImpact(a.Ctx, ana, "2027-03-01", "2027-03-07")
	if err != nil || len(imp.Centers) != 1 || imp.Centers[0].Name != "Dobra" || len(imp.Centers[0].Days) != 5 ||
		len(imp.Centers[0].Days[0].Machines) != 1 {
		t.Fatalf("efeito nos postos: %v %+v", err, imp)
	}
	if len(imp.Operations) != 1 || imp.Operations[0].OrderNumber != fmt.Sprint(ofNum) || imp.Operations[0].Machine != "Dobradeira" {
		t.Fatalf("operação programada na máquina parada: %+v", imp.Operations)
	}
	if imp, err := uc.AbsenceImpact(a.Ctx, ana, "2027-04-05", "2027-04-09"); err != nil || len(imp.Centers) != 0 || len(imp.Operations) != 0 {
		t.Fatalf("fora das férias não há efeito: %v %+v", err, imp)
	}
	if _, err := semRH.AbsenceImpact(a.Ctx, ana, "2027-03-01", "2027-03-07"); err == nil {
		t.Fatal("quem não é do RH viu o efeito da ausência")
	}
	if _, err := uc.AbsenceImpact(b.Ctx, ana, "2027-03-01", "2027-03-07"); err == nil {
		t.Fatal("a empresa B viu o efeito da ausência da funcionária da A")
	}
	exec(`DELETE FROM production_orders WHERE id=$1`, of)
	if _, err := uc.SaveCrew(b.Ctx, centroCode, employee.CrewDTO{OperatorsPerMachine: &um}); err == nil {
		t.Fatal("a empresa B mexeu na equipe do posto da A")
	}
	outroCentro := testutil.UniqueCode()
	exec(`INSERT INTO machine_types(code,name,type,created_by,enterprise_id) VALUES($1,'Solda','WELD',$2,$3)`, outroCentro, actor, b.ID)
	if _, err := uc.SaveCrew(b.Ctx, outroCentro, employee.CrewDTO{OperatorsPerMachine: &um, EmployeeIDs: []int64{anaID}}); err == nil {
		t.Fatal("a empresa B pôs a funcionária da A no posto dela")
	}
	dois := "2"
	if _, err := uc.SaveCrew(a.Ctx, centroCode, employee.CrewDTO{OperatorsPerMachine: &dois, EmployeeIDs: []int64{anaID, brunoID}}); err != nil {
		t.Fatal(err)
	}
	if h := horas(outraSeg); h != 8 {
		t.Fatalf("2 operadores por máquina e 2 presentes: 1 máquina, veio %v", h)
	}
	if _, err := uc.SaveCrew(a.Ctx, centroCode, employee.CrewDTO{}); err != nil {
		t.Fatal(err)
	}
	if h := horas(segunda); h != 16 {
		t.Fatalf("equipe apagada: volta a 16 h, veio %v", h)
	}
	t.Log("✓ capacidade do posto conta só máquina com operador presente")

	// ── 4. Encargos: padrão do regime, apurado da folha e ajuste do RH ─────
	l, err := uc.LaborCharges(a.Ctx)
	if err != nil || l.Origin != "PADRAO_REAL" || !l.Pct.Equal(decimal.RequireFromString("63.39")) {
		t.Fatalf("padrão: %v %+v", err, l)
	}
	// O regime vem do cadastro da empresa (o mesmo da nota fiscal): "1" = Simples.
	exec(`INSERT INTO fiscal_configs(enterprise_id,cnpj_empresa,razao_social,regime_tributario,updated_by) VALUES($1,'11222333000181','Isolamento A','1',$2)`, a.ID, actor)
	if l, err = uc.LaborCharges(a.Ctx); err != nil || l.Origin != "PADRAO_SIMPLES" || l.Regime != "SIMPLES" ||
		!l.Pct.Equal(decimal.RequireFromString("29")) {
		t.Fatalf("Simples do cadastro: %v %+v", err, l)
	}
	if lb, err := uc.LaborCharges(b.Ctx); err != nil || lb.Regime != "REAL" {
		t.Fatalf("o regime da A vazou para a B: %v %+v", err, lb)
	}
	// Uma folha no mês passado: salário 2.000, líquido 1.800 + guias 900 = 2.700 → 35% + provisão.
	exec(`INSERT INTO employee_personal_data(employee_id,enterprise_id,salary,salary_type) VALUES($1,$2,2000,'MENSAL')
		ON CONFLICT (employee_id) DO UPDATE SET salary=2000, salary_type='MENSAL'`, anaID, a.ID)
	run := id(`INSERT INTO payroll_runs(enterprise_id,competence,created_by) VALUES($1,date_trunc('month',CURRENT_DATE)-INTERVAL '1 month',$2) RETURNING id`, a.ID, actor)
	exec(`INSERT INTO payroll_lines(enterprise_id,run_id,kind,employee_id,amount,due_date) VALUES($1,$2,'LIQUIDO',$3,1800,CURRENT_DATE)`, a.ID, run, anaID)
	exec(`INSERT INTO payroll_lines(enterprise_id,run_id,kind,amount,due_date) VALUES($1,$2,'INSS',900,CURRENT_DATE)`, a.ID, run)
	l, err = uc.LaborCharges(a.Ctx)
	// (0,35 + 0,1944 × 1,35) × 100 = 61,24
	if err != nil || l.Origin != "FOLHA" || l.Months != 1 || !l.Pct.Equal(decimal.RequireFromString("61.24")) {
		t.Fatalf("apurado da folha: %v %+v", err, l)
	}
	// Folha do mês corrente também conta; o líquido de quem não tem salário
	// cadastrado (Bruno) fica fora e leva junto a parte dele nas guias:
	// 1.800 + 900 × 1.800/2.800 = 2.378,57 → (2.700 + 2.378,57) ÷ 4.000.
	run2 := id(`INSERT INTO payroll_runs(enterprise_id,competence,created_by) VALUES($1,date_trunc('month',CURRENT_DATE),$2) RETURNING id`, a.ID, actor)
	exec(`INSERT INTO payroll_lines(enterprise_id,run_id,kind,employee_id,amount,due_date) VALUES($1,$2,'LIQUIDO',$3,1800,CURRENT_DATE)`, a.ID, run2, anaID)
	exec(`INSERT INTO payroll_lines(enterprise_id,run_id,kind,employee_id,amount,due_date) VALUES($1,$2,'LIQUIDO',$3,1000,CURRENT_DATE)`, a.ID, run2, brunoID)
	exec(`INSERT INTO payroll_lines(enterprise_id,run_id,kind,amount,due_date) VALUES($1,$2,'INSS',900,CURRENT_DATE)`, a.ID, run2)
	if l, err = uc.LaborCharges(a.Ctx); err != nil || l.Months != 2 || !l.Cost.Equal(decimal.RequireFromString("5078.57")) ||
		!l.Pct.Equal(decimal.RequireFromString("51.65")) {
		t.Fatalf("folha do mês e guias rateadas: %v %+v", err, l)
	}
	if lb, err := uc.LaborCharges(b.Ctx); err != nil || lb.Origin != "PADRAO_REAL" {
		t.Fatalf("a folha da A entrou nos encargos da B: %v %+v", err, lb)
	}
	// QA-115: horista sem carga semanal não tem salário mensal calculável —
	// fica fora dos dois lados, como quem não tem salário (Bruno).
	caioID, _ := pessoa(a.ID, "CAIO HORISTA")
	exec(`UPDATE employees SET weekly_hours = NULL WHERE id = $1`, caioID)
	exec(`INSERT INTO employee_personal_data(employee_id,enterprise_id,salary,salary_type) VALUES($1,$2,20,'HORISTA')
		ON CONFLICT (employee_id) DO UPDATE SET salary=20, salary_type='HORISTA'`, caioID, a.ID)
	exec(`INSERT INTO payroll_lines(enterprise_id,run_id,kind,employee_id,amount,due_date) VALUES($1,$2,'LIQUIDO',$3,1500,CURRENT_DATE)`, a.ID, run2, caioID)
	// 2.700 + 1.800 + 900 × 1.800/4.300 = 4.876,74 sobre 4.000.
	if l, err = uc.LaborCharges(a.Ctx); err != nil || !l.Cost.Equal(decimal.RequireFromString("4876.74")) ||
		!l.Salaries.Equal(decimal.RequireFromString("4000")) || !l.Pct.Equal(decimal.RequireFromString("45.62")) {
		t.Fatalf("horista sem carga semanal: %v %+v", err, l)
	}
	vinte := "20"
	if _, err := semRH.SaveLaborCharges(a.Ctx, employee.LaborChargesDTO{ManualPct: &vinte}); err == nil {
		t.Fatal("quem não é do RH ajustou os encargos")
	}
	if l, err = uc.SaveLaborCharges(a.Ctx, employee.LaborChargesDTO{ManualPct: &vinte}); err != nil || l.Origin != "AJUSTE_RH" ||
		!l.Pct.Equal(decimal.NewFromInt(20)) {
		t.Fatalf("ajuste do RH: %v %+v", err, l)
	}
	t.Log("✓ encargos: padrão do regime, apurado da folha e ajuste do RH, por empresa")
}
