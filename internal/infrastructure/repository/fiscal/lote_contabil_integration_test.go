//go:build integration

package fiscal_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/accounting/contabilizacao"
	repository "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-061 (09/12/2026): duas contabilizações simultâneas da mesma nota
// passavam juntas pelo "já existe?" e lançavam em dobro.
func TestLoteContabilDaNotaNaoDuplicaComCliquesSimultaneos(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		pool.Exec(bg, `DELETE FROM accounting_journal_entries WHERE empresa_id = ANY($1)`, ids)
		pool.Exec(bg, `DELETE FROM accounting_accounts WHERE plan_id IN (SELECT id FROM accounting_plans WHERE enterprise_id = ANY($1))`, ids)
		pool.Exec(bg, `DELETE FROM accounting_plans WHERE enterprise_id = ANY($1)`, ids)
	})
	var plano, deb, cred int64
	if err := pool.QueryRow(bg, `INSERT INTO accounting_plans(plan_number, description, valid_from, status, enterprise_id) VALUES(1,'P','2026-01-01','A',$1) RETURNING id`, a.ID).Scan(&plano); err != nil {
		t.Fatal(err)
	}
	for i, dst := range []*int64{&deb, &cred} {
		if err := pool.QueryRow(bg, `INSERT INTO accounting_accounts(plan_id, account_number, description, nature_code, valid_from, is_analytic) VALUES($1,$2,'C','01','2026-01-01',TRUE) RETURNING id`,
			plano, []string{"1.1", "2.1"}[i]).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	repo := repository.NewFiscalRepositoryPG(pool).(*repository.FiscalRepositoryPG)
	nota := testutil.UniqueCode()
	lote := contabilizacao.Lote{PlanID: plano, Data: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Prefixo: "NFS", SourceType: "QA061", SourceID: nota,
		Lancamentos: []contabilizacao.Lancamento{{DebitoID: deb, CreditoID: cred, Valor: decimal.NewFromInt(100), Historico: "venda"}}}
	// Conexões abertas antes e largada única: sem isso a primeira gravação
	// termina antes de as outras conseguirem conexão e a corrida some.
	const n = 12
	var conns []interface{ Release() }
	// Até o limite do pool: pedir mais trava (no CI o limite é 4).
	for i := 0; i < min(n, int(pool.Config().MaxConns)); i++ {
		c, err := pool.Acquire(bg)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Release()
	}
	largada := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-largada
			if err := repo.GravarLoteContabil(a.Ctx, lote); err != nil {
				t.Error(err)
			}
		}()
	}
	close(largada)
	wg.Wait()
	conta := func(origem string) (n int) {
		_ = pool.QueryRow(bg, `SELECT count(*) FROM accounting_journal_entries WHERE empresa_id=$1 AND source_type=$2 AND source_id=$3`, a.ID, origem, nota).Scan(&n)
		return
	}
	if n := conta("QA061"); n != 1 {
		t.Fatalf("a nota ficou com %d lançamentos (esperado 1)", n)
	}
	for i := 0; i < 2; i++ {
		if _, err := repo.EstornarLoteContabil(a.Ctx, "QA061", nota, "QA061_EST", "EST", lote.Data); err != nil {
			t.Fatal(err)
		}
	}
	if n := conta("QA061_EST"); n != 1 {
		t.Fatalf("o estorno ficou com %d lançamentos (esperado 1)", n)
	}
}
