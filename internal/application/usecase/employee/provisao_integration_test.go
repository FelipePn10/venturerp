//go:build integration

// Fase 2 (migração 541): provisão mensal de férias e 13º por centro de custo,
// a baixa pela folha lançada e os estornos — sempre com duas empresas.
package employee_test

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestProvisaoDeFeriasE13(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	var plano int64
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{`DELETE FROM accounting_journal_entries WHERE empresa_id=$1`, `DELETE FROM accounting_posting_params WHERE enterprise_id=$1`} {
			_, _ = pool.Exec(t.Context(), q, a.ID)
		}
		_, _ = pool.Exec(t.Context(), `DELETE FROM accounting_accounts WHERE plan_id=$1`, plano)
		_, _ = pool.Exec(t.Context(), `DELETE FROM accounting_plans WHERE id=$1`, plano)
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
	conta := func(n string) int64 {
		return id(`INSERT INTO accounting_accounts(plan_id,account_number,description,nature_code,valid_from,is_analytic) VALUES($1,$2,$2,'D','2020-01-01',TRUE) RETURNING id`, plano, n)
	}
	plano = id(`INSERT INTO accounting_plans(plan_number,description,valid_from,status,enterprise_id) VALUES($1,'Provisão','2020-01-01','A',$2) RETURNING id`,
		testutil.UniqueCode()%1_000_000+700_000, a.ID)
	forn, despF, provF, desp13, prov13 := conta("2.1.1"), conta("4.1.1"), conta("2.1.5"), conta("4.1.2"), conta("2.1.6")
	exec(`INSERT INTO accounting_posting_params(enterprise_id,plan_id,fornecedores_account_id,despesa_ferias_account_id,provisao_ferias_account_id,despesa_13_account_id,provisao_13_account_id)
		VALUES($1,$2,$3,$4,$5,$6,$7)`, a.ID, plano, forn, despF, provF, desp13, prov13)
	centro := func(nome string) int64 {
		return id(`INSERT INTO cost_centers (code, description, type, start_date, created_by, enterprise_id)
			VALUES ((SELECT COALESCE(MAX(code),0)+1 FROM cost_centers), $1, 'PRODUCTIVE', '2020-01-01', $2, $3) RETURNING id`, nome, actor, a.ID)
	}
	fabrica, adm := centro("FABRICA"), centro("ADM")
	pessoa := func(empresa int64, nome, vinculo, admissao string, cc *int64, salario, tipo string, jornada int) int64 {
		e := id(`INSERT INTO employees(code,name,created_by,enterprise_id,contract_type,admission_date,cost_center_id,weekly_hours) VALUES($1,$2,$3,$4,$5,$6::date,$7,$8) RETURNING id`,
			testutil.UniqueCode(), nome, actor, empresa, vinculo, admissao, cc, jornada)
		exec(`INSERT INTO employee_personal_data(employee_id,enterprise_id,salary,salary_type) VALUES($1,$2,$3::numeric,NULLIF($4,''))`, e, empresa, salario, tipo)
		return e
	}
	ana := pessoa(a.ID, "ANA", "CLT", "2020-01-01", &fabrica, "3000", "", 44)         // tipo de salário vazio = mensal
	pessoa(a.ID, "BETO PJ", "PJ", "2020-01-01", &fabrica, "9000", "MENSAL", 44)       // sem férias/13º
	pessoa(a.ID, "CARLA", "CLT", "2026-10-20", &adm, "4000", "MENSAL", 44)            // 12 dias em 10/2026: sem avo
	davi := pessoa(a.ID, "DAVI", "APRENDIZ", "2020-01-01", &adm, "20", "HORISTA", 44) // 20 × 44 × 5 = 4.400
	pessoa(b.ID, "ELIS", "CLT", "2020-01-01", nil, "5000", "MENSAL", 44)

	store := repo.NewProvisions(pool)
	hoje := func() time.Time { return time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC) }
	uc := &employee.ProvisionUseCase{Store: store, Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: true}, Now: hoje}
	semRH := &employee.ProvisionUseCase{Store: store, Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: false}, Now: hoje}
	d := decimal.RequireFromString

	// ── Prévia: avos de quem trabalhou 15 dias, só vínculos com direito ────
	if _, err := uc.Preview(a.Ctx, "2027-01"); err == nil {
		t.Fatal("provisionou mês que não começou")
	}
	if _, err := semRH.Preview(a.Ctx, "2026-10"); err == nil {
		t.Fatal("sem o módulo RH vê a provisão")
	}
	p, err := uc.Preview(a.Ctx, "2026-10")
	if err != nil {
		t.Fatal(err)
	}
	// Ana 3.000: 456,00 + 342,00; Davi (aprendiz, FGTS 2%: 30,8%) 4.400: 639,47 + 479,60.
	if p.People != 2 || !p.Vacation.Equal(d("1095.47")) || !p.Thirteenth.Equal(d("821.6")) || len(p.Warnings) != 0 {
		t.Fatalf("prévia: %d pessoas, férias %s, 13º %s, avisos %v", p.People, p.Vacation, p.Thirteenth, p.Warnings)
	}
	if pb, err := uc.Preview(b.Ctx, "2026-10"); err != nil || pb.People != 1 || len(pb.Warnings) == 0 || !strings.Contains(pb.Warnings[0], "plano contábil") {
		t.Fatalf("empresa B: só a Elis, e o aviso de que falta a contabilidade: %v %+v", err, pb)
	}
	if _, err := uc.Post(b.Ctx, "2026-10"); err == nil || !strings.Contains(err.Error(), "Parâmetros") {
		t.Fatalf("B sem contas provisionou: %v", err)
	}
	t.Log("✓ prévia: CLT e aprendiz com 15 dias no mês; PJ e admitida dia 20 fora; B sem contas recusada")

	// ── Provisionar: lançamentos por centro de custo ───────────────────────
	prov, err := uc.Post(a.Ctx, "2026-10")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Post(a.Ctx, "2026-10"); err == nil || !strings.Contains(err.Error(), "já foi feita") {
		t.Fatalf("provisão repetida no mês: %v", err)
	}
	saldo := func(conta int64) decimal.Decimal {
		t.Helper()
		var v decimal.Decimal
		if err := pool.QueryRow(t.Context(), `SELECT COALESCE(SUM(CASE WHEN debit_account_id=$2 THEN value ELSE 0 END) - SUM(CASE WHEN credit_account_id=$2 THEN value ELSE 0 END),0)
			FROM accounting_journal_entries WHERE empresa_id=$1`, a.ID, conta).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if !saldo(provF).Equal(d("-1095.47")) || !saldo(prov13).Equal(d("-821.6")) || !saldo(despF).Equal(d("1095.47")) {
		t.Fatalf("saldos: provisão férias %s, 13º %s, despesa %s", saldo(provF), saldo(prov13), saldo(despF))
	}
	var naFabrica decimal.Decimal
	_ = pool.QueryRow(t.Context(), `SELECT SUM(value) FROM accounting_journal_entries WHERE empresa_id=$1 AND debit_account_id=$2 AND debit_cc_id=$3 AND entry_date='2026-10-31'`,
		a.ID, despF, fabrica).Scan(&naFabrica)
	if !naFabrica.Equal(d("456")) {
		t.Fatalf("despesa de férias da fábrica em 31/10: %s", naFabrica)
	}
	if _, err := uc.Get(b.Ctx, prov.ID); err == nil {
		t.Fatal("a empresa B leu a provisão da A")
	}
	if err := uc.Cancel(b.Ctx, prov.ID); err == nil {
		t.Fatal("a empresa B estornou a provisão da A")
	}
	if g, err := uc.Get(a.Ctx, prov.ID); err != nil || len(g.Lines) != 2 || g.Lines[0].EmployeeID != ana || g.Lines[1].EmployeeID != davi {
		t.Fatalf("detalhe por pessoa: %v %+v", err, g)
	}
	t.Log("✓ provisão lançada por centro de custo no último dia do mês; B não lê nem estorna")

	// ── Baixa pela folha e estornos ────────────────────────────────────────
	folha := &employee.PayrollUseCase{Store: repo.NewSafety(pool), Auth: fakeFinanceiro{fakeAuth{user: actor}}, Acesso: fakeRH{pode: true}}
	run, err := folha.Post(a.Ctx, employee.PayrollDTO{Competence: "2026-11", VacationPaid: d("300"), ThirteenthPaid: d("100"),
		Lines: []employee.PayrollLineDTO{{Kind: "LIQUIDO", EmployeeID: &ana, Amount: d("2000"), DueDate: "2026-12-05"},
			{Kind: "LIQUIDO", EmployeeID: &davi, Amount: d("1000"), DueDate: "2026-12-05"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !run.VacationPaid.Equal(d("300")) || !saldo(provF).Equal(d("-795.47")) || !saldo(prov13).Equal(d("-721.6")) {
		t.Fatalf("baixa: %+v provisão férias %s, 13º %s", run.VacationPaid, saldo(provF), saldo(prov13))
	}
	var creditoFabrica decimal.Decimal
	_ = pool.QueryRow(t.Context(), `SELECT SUM(value) FROM accounting_journal_entries WHERE empresa_id=$1 AND credit_account_id=$2 AND credit_cc_id=$3`,
		a.ID, despF, fabrica).Scan(&creditoFabrica)
	if !creditoFabrica.Equal(d("200")) { // 2/3 dos líquidos são da fábrica
		t.Fatalf("baixa rateada pelos líquidos: fábrica %s", creditoFabrica)
	}
	ov, err := uc.List(a.Ctx, 2026)
	if err != nil || len(ov.Provisions) != 1 || !ov.Balance.VacationPaid.Equal(d("300")) || !ov.Balance.Vacation.Equal(d("1095.47")) {
		t.Fatalf("saldo acumulado: %v %+v", err, ov)
	}
	if err := folha.Cancel(a.Ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if !saldo(provF).Equal(d("-1095.47")) || !saldo(prov13).Equal(d("-821.6")) {
		t.Fatalf("folha cancelada estorna a baixa: %s %s", saldo(provF), saldo(prov13))
	}
	if err := uc.Cancel(a.Ctx, prov.ID); err != nil {
		t.Fatal(err)
	}
	if !saldo(provF).IsZero() || !saldo(despF).IsZero() {
		t.Fatalf("provisão estornada: %s %s", saldo(provF), saldo(despF))
	}
	if _, err := uc.Post(a.Ctx, "2026-10"); err != nil {
		t.Fatalf("depois do estorno, refazer o mês: %v", err)
	}
	t.Log("✓ folha baixa a provisão rateada pelos líquidos; cancelar a folha e estornar a provisão desfazem; o mês volta a ser provisionável")
}
