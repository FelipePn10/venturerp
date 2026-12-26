//go:build integration

package fiscal_test

import (
	"context"
	"testing"

	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A nota de entrada e o pré-lançamento acham o fornecedor de CNPJ alfanumérico
// (IN RFB 2.229/2024) sem confundir com outro que só difere nas letras — antes,
// apagar o que não era número fazia "12ABC…" e "12XYZ…" virarem o mesmo.
func TestIntegration_FornecedorDaNotaComCNPJAlfanumerico(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(t.Context(), `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	code := testutil.UniqueCode()
	if _, err := pool.Exec(t.Context(), `INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id)
		VALUES($1,'FORNECEDOR NOVO','CNPJ','12.ABC.345/01DE-35',$2,$3)`, code, ator, a.ID); err != nil {
		t.Fatal(err)
	}
	fiscal := fiscalpg.NewFiscalRepositoryPG(pool)
	docs := fiscalpg.NewFiscalEntryDocumentRepositoryPG(fiscal)
	pre := fiscal.(interface {
		FornecedorAtivoPorCNPJ(context.Context, string) (bool, error)
	})

	if f, err := docs.FindSupplierByDocument(a.Ctx, "12abc34501de35"); err != nil || f == nil || f.Code != code {
		t.Fatalf("fornecedor não achado pelo CNPJ alfanumérico: %v %+v", err, f)
	}
	if f, err := docs.FindSupplierByDocument(a.Ctx, "12XYZ34501DE35"); err != nil || f != nil {
		t.Fatalf("CNPJ que só difere nas letras achou o fornecedor: %v %+v", err, f)
	}
	if f, err := docs.FindSupplierByDocument(b.Ctx, "12ABC34501DE35"); err != nil || f != nil {
		t.Fatalf("empresa B achou o fornecedor da A: %v %+v", err, f)
	}
	if ok, err := pre.FornecedorAtivoPorCNPJ(a.Ctx, "12.ABC.345/01DE-35"); err != nil || !ok {
		t.Fatalf("pré-lançamento não reconheceu o fornecedor: %v %v", ok, err)
	}
	if ok, _ := pre.FornecedorAtivoPorCNPJ(a.Ctx, "12XYZ34501DE35"); ok {
		t.Fatal("pré-lançamento aceitou CNPJ que só difere nas letras")
	}
	// Bloqueio só de pagamento não impede o pré-lançamento da nota recebida.
	if _, err := pool.Exec(t.Context(), `UPDATE suppliers SET blocked=TRUE, block_scope='PAGAMENTO', block_reason='teste' WHERE code=$1`, code); err != nil {
		t.Fatal(err)
	}
	if ok, _ := pre.FornecedorAtivoPorCNPJ(a.Ctx, "12ABC34501DE35"); !ok {
		t.Fatal("bloqueio só de pagamento impediu o pré-lançamento")
	}
	if _, err := pool.Exec(t.Context(), `UPDATE suppliers SET block_scope='RECEBIMENTO' WHERE code=$1`, code); err != nil {
		t.Fatal(err)
	}
	if ok, _ := pre.FornecedorAtivoPorCNPJ(a.Ctx, "12ABC34501DE35"); ok {
		t.Fatal("bloqueio de recebimento não impediu o pré-lançamento")
	}
}
