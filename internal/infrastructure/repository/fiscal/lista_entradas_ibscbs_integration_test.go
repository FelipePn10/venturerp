//go:build integration

package fiscal_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	repository "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A lista de NF-e de entrada traz o IBS/CBS/IS gravado: a tela soma por fora
// (vNFTot) nas notas de 01/03/2027 em diante. Antes vinha zero. A empresa B
// não vê a nota da A.
func TestListaDeEntradasTrazIBSCBS(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `DELETE FROM fiscal_entries WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
	})
	dia := time.Date(2027, 3, 5, 0, 0, 0, 0, time.UTC)
	testutil.Exec(t, pool, `INSERT INTO fiscal_entries(numero_nf,serie,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,valor_produtos,valor_total,valor_ibs,valor_cbs,valor_is,status,created_by,enterprise_id)
		VALUES($1,'1',$2::date,$2::date,'20000000002738','Fornecedor',1000,1000,0.88,91.52,1.5,'PENDING',$3,$4)`, testutil.UniqueCode()%1_000_000, dia, ator, a.ID)
	repo := repository.NewFiscalRepositoryPG(pool)

	for nome, listar := range map[string]func() (int, decimal.Decimal, decimal.Decimal, decimal.Decimal, error){
		"todas": func() (int, decimal.Decimal, decimal.Decimal, decimal.Decimal, error) {
			l, err := repo.ListEntries(a.Ctx)
			if err != nil || len(l) == 0 {
				return len(l), decimal.Zero, decimal.Zero, decimal.Zero, err
			}
			return len(l), l[0].ValorIBS, l[0].ValorCBS, l[0].ValorIS, nil
		},
		"por situação": func() (int, decimal.Decimal, decimal.Decimal, decimal.Decimal, error) {
			l, err := repo.ListEntriesByStatus(a.Ctx, "PENDING")
			if err != nil || len(l) == 0 {
				return len(l), decimal.Zero, decimal.Zero, decimal.Zero, err
			}
			return len(l), l[0].ValorIBS, l[0].ValorCBS, l[0].ValorIS, nil
		},
	} {
		n, ibs, cbs, is, err := listar()
		if err != nil || n != 1 || !ibs.Equal(decimal.RequireFromString("0.88")) || !cbs.Equal(decimal.RequireFromString("91.52")) || !is.Equal(decimal.RequireFromString("1.5")) {
			t.Fatalf("%s: %d notas, IBS %s CBS %s IS %s, erro %v", nome, n, ibs, cbs, is, err)
		}
	}
	if l, err := repo.ListEntries(b.Ctx); err != nil || len(l) != 0 {
		t.Fatalf("empresa B listou %d notas da A (%v)", len(l), err)
	}
}
