//go:build integration

package fiscal_test

import (
	"testing"

	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A nota de entrada sugere a conta financeira do vínculo do fornecedor com a
// empresa; sem ela, a conta padrão dos parâmetros de fornecedor DA EMPRESA da
// sessão — a padrão da empresa B não vale para a A.
func TestIntegration_NotaUsaAContaFinanceiraPadraoDoFornecedor(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(t.Context(), `DELETE FROM supplier_parameters WHERE enterprise_code = ANY($1)`, []int64{a.Code, b.Code})
		_, _ = pool.Exec(t.Context(), `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	code := testutil.UniqueCode()
	var id int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id)
		VALUES($1,'FORNECEDOR CONTA','CNPJ','11.222.333/0001-81',$2,$3) RETURNING id`, code, ator, a.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	docs := fiscalpg.NewFiscalEntryDocumentRepositoryPG(fiscalpg.NewFiscalRepositoryPG(pool))
	conta := func() string {
		t.Helper()
		f, err := docs.FindSupplierByDocument(a.Ctx, "11222333000181")
		if err != nil || f == nil {
			t.Fatalf("fornecedor: %v %+v", err, f)
		}
		if f.FinancialAccount == nil {
			return ""
		}
		return *f.FinancialAccount
	}

	if c := conta(); c != "" {
		t.Fatalf("sem conta em lugar nenhum: %q", c)
	}
	testutil.Exec(t, pool, `INSERT INTO supplier_parameters(enterprise_code,default_financial_account) VALUES($1,'9.9.99')`, b.Code)
	if c := conta(); c != "" {
		t.Fatalf("a conta padrão da empresa B valeu para a A: %q", c)
	}
	testutil.Exec(t, pool, `INSERT INTO supplier_parameters(enterprise_code,default_financial_account) VALUES($1,'2.1.01')`, a.Code)
	if c := conta(); c != "2.1.01" {
		t.Fatalf("sem conta no fornecedor, vale a padrão: %q", c)
	}
	testutil.Exec(t, pool, `INSERT INTO supplier_enterprises(supplier_id,enterprise_code,financial_account) VALUES($1,$2,'')`, id, a.Code)
	if c := conta(); c != "2.1.01" {
		t.Fatalf("vínculo com conta em branco, vale a padrão: %q", c)
	}
	testutil.Exec(t, pool, `UPDATE supplier_enterprises SET financial_account='3.1.05' WHERE supplier_id=$1`, id)
	if c := conta(); c != "3.1.05" {
		t.Fatalf("a conta do vínculo prevalece: %q", c)
	}
}
