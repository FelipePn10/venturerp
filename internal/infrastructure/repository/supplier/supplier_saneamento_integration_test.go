//go:build integration

package supplier_test

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O saneamento só lista os fornecedores da empresa do contexto.
func TestIntegration_SupplierSaneamento_TwoEnterprises(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	uc := supplier_uc.NewSupplierUseCase(supplierrepo.New(sqlc.New(pool), pool))
	f, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste))
	if err != nil {
		t.Fatal(err)
	}
	lista, err := uc.Saneamento(a.Ctx, false)
	if err != nil || len(lista) != 1 || lista[0].Code != f.Code {
		t.Fatalf("saneamento da A: %+v (%v)", lista, err)
	}
	codigos := map[string]bool{}
	for _, p := range lista[0].Pendencias {
		codigos[p.Codigo] = true
	}
	for _, c := range []string{"SEM_ENDERECO", "SEM_EMAIL", "RECEITA_NAO_CONSULTADA"} {
		if !codigos[c] {
			t.Errorf("fornecedor novo sem a pendência %s: %v", c, codigos)
		}
	}
	if p, err := uc.Pendencias(a.Ctx, f.Code); err != nil || len(p) != len(lista[0].Pendencias) {
		t.Fatalf("pendências do fornecedor: %v (%v)", p, err)
	}
	if l, err := uc.Saneamento(b.Ctx, true); err != nil || len(l) != 0 {
		t.Fatalf("B viu %d fornecedores da A (%v)", len(l), err)
	}
	if p, err := uc.Pendencias(b.Ctx, f.Code); err != nil || len(p) != 0 {
		t.Fatalf("B leu as pendências do fornecedor da A: %v (%v)", p, err)
	}
}
