//go:build integration

package employee_test

import (
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-112: o banco recusa referência de outra empresa em quality_records.inspector_id,
// nas contas dos parâmetros contábeis e no centro de custo da provisão; e o
// regime não muda no PRIMEIRO registro de fiscal_configs com movimento já feito.
func TestIsolamentoNoBancoDoRHEContabil(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{`DELETE FROM quality_records WHERE created_by = $2 AND item_code IN (SELECT code FROM items WHERE enterprise_id = ANY($1))`,
			`DELETE FROM inspection_plans WHERE item_code IN (SELECT code FROM items WHERE enterprise_id = ANY($1))`,
			`DELETE FROM payroll_provisions WHERE enterprise_id = ANY($1)`, `DELETE FROM accounting_posting_params WHERE enterprise_id = ANY($1)`,
			`DELETE FROM accounting_accounts WHERE plan_id IN (SELECT id FROM accounting_plans WHERE enterprise_id = ANY($1))`,
			`DELETE FROM accounting_plans WHERE enterprise_id = ANY($1)`, `DELETE FROM cost_centers WHERE enterprise_id = ANY($1)`,
			`DELETE FROM fiscal_regime_changes WHERE enterprise_id = ANY($1)`, `DELETE FROM fiscal_configs WHERE enterprise_id = ANY($1)`} {
			_, _ = pool.Exec(t.Context(), q, []int64{a.ID, b.ID}, ator)
		}
	})
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	recusa := func(oque, sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(t.Context(), sql, args...)
		if err == nil || !strings.Contains(err.Error(), "outra empresa") && !strings.Contains(err.Error(), "23503") && !strings.Contains(err.Error(), "não pode ser alterado") {
			t.Fatalf("%s: aceitou (%v)", oque, err)
		}
	}
	funcB := id(`INSERT INTO employees(code,name,created_by,enterprise_id) VALUES($1,'INSPETOR B',$2,$3) RETURNING id`, testutil.UniqueCode(), ator, b.ID)
	funcA := id(`INSERT INTO employees(code,name,created_by,enterprise_id) VALUES($1,'ANA',$2,$3) RETURNING id`, testutil.UniqueCode(), ator, a.ID)

	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, ator)
	plano := id(`INSERT INTO inspection_plans(item_code,point_type,description,created_by) VALUES($1,'RECEBIMENTO','plano',$2) RETURNING id`, item, ator)
	recusa("inspetor de outra empresa", `INSERT INTO quality_records(plan_id,item_code,inspected_qty,created_by,inspector_id) VALUES($1,$2,1,$3,$4)`, plano, item, ator, funcB)

	planoA := id(`INSERT INTO accounting_plans(plan_number,description,valid_from,enterprise_id) VALUES(1,'A','2026-01-01',$1) RETURNING id`, a.ID)
	planoB := id(`INSERT INTO accounting_plans(plan_number,description,valid_from,enterprise_id) VALUES(1,'B','2026-01-01',$1) RETURNING id`, b.ID)
	contaA := id(`INSERT INTO accounting_accounts(plan_id,account_number,description,nature_code,valid_from) VALUES($1,'2.1','Fornecedores','C','2026-01-01') RETURNING id`, planoA)
	contaB := id(`INSERT INTO accounting_accounts(plan_id,account_number,description,nature_code,valid_from) VALUES($1,'3.1','Despesa B','D','2026-01-01') RETURNING id`, planoB)
	testutil.Exec(t, pool, `INSERT INTO accounting_posting_params(enterprise_id,plan_id,fornecedores_account_id) VALUES($1,$2,$3)`, a.ID, planoA, contaA)
	recusa("conta de provisão de outra empresa", `UPDATE accounting_posting_params SET despesa_ferias_account_id = $2 WHERE enterprise_id = $1`, a.ID, contaB)

	ccB := id(`INSERT INTO cost_centers(code,description,type,start_date,created_by,enterprise_id) VALUES($1,'CC B','PRODUCTIVE','2026-01-01',$2,$3) RETURNING id`, testutil.UniqueCode()%1_000_000_000, ator, b.ID)
	prov := id(`INSERT INTO payroll_provisions(enterprise_id,competence,regime,charges_pct,created_by) VALUES($1,DATE '2026-11-01','REAL',0,$2) RETURNING id`, a.ID, ator)
	recusa("centro de custo de outra empresa na provisão", `INSERT INTO payroll_provision_lines(enterprise_id,provision_id,employee_id,cost_center_id,salary,vacation,thirteenth) VALUES($1,$2,$3,$4,1000,100,100)`, a.ID, prov, funcA, ccB)

	// A provisão é movimento: a A, sem fiscal_configs, não nasce no Simples.
	testutil.Exec(t, pool, `DELETE FROM fiscal_configs WHERE enterprise_id = $1`, a.ID)
	recusa("regime trocado no primeiro registro", `INSERT INTO fiscal_configs(cnpj_empresa,razao_social,updated_by,enterprise_id,regime_tributario) VALUES('11222333000181','A',$1,$2,'1')`, ator, a.ID)
	testutil.Exec(t, pool, `INSERT INTO fiscal_configs(cnpj_empresa,razao_social,updated_by,enterprise_id,regime_tributario) VALUES('11222333000181','A',$1,$2,'3')`, ator, a.ID)
}
