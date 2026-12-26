//go:build integration

package financial_test

import (
	"context"
	"testing"

	financialrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A forma de pagamento padrão do fornecedor sai só do cadastro da empresa da
// sessão: a empresa B não herda a forma do fornecedor da A.
func TestIntegration_FormaPadraoDoFornecedorPorEmpresa(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	comForma, semForma := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id,default_payment_method) VALUES($1,'F PIX','12345678000195',$2,$3,'PIX')`, comForma, ator, a.ID)
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F SEM','11222333000181',$2,$3)`, semForma, ator, a.ID)
	repo := financialrepo.NewFinancialRepositoryPG(pool).(interface {
		FormaPadraoDoFornecedor(context.Context, int64) (string, error)
	})
	for _, c := range []struct {
		ctx    context.Context
		codigo int64
		quer   string
	}{{a.Ctx, comForma, "PIX"}, {a.Ctx, semForma, ""}, {b.Ctx, comForma, ""}} {
		if f, err := repo.FormaPadraoDoFornecedor(c.ctx, c.codigo); err != nil || f != c.quer {
			t.Errorf("fornecedor %d: %q %v, quer %q", c.codigo, f, err, c.quer)
		}
	}
}
