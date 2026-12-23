//go:build integration

package fiscal_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	fiscalrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A alíquota interna de ICMS vale pela data da nota: MS passa de 17% a 19% em
// 11/03/2027 (Lei 6.666/2026). A tabela é global (por UF), como a de origem.
func TestICMSInternoPelaDataDaNota(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	repo := fiscalrepo.NewFiscalRepositoryPG(pool)
	d := decimal.RequireFromString
	dia := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }

	for _, c := range []struct {
		em   string
		want string
	}{{"2027-03-10", "0.17"}, {"2027-03-11", "0.19"}, {"2028-01-01", "0.19"}} {
		tab, err := repo.ListICMSInternal(ctx, dia(c.em))
		if err != nil {
			t.Fatal(err)
		}
		if !tab["MS"].ICMS.Equal(d(c.want)) {
			t.Fatalf("MS em %s: %s, esperado %s", c.em, tab["MS"].ICMS, c.want)
		}
		aliq, _, err := repo.GetICMSInternal(ctx, "MS", dia(c.em))
		if err != nil || !aliq.Equal(d(c.want)) {
			t.Fatalf("GetICMSInternal MS em %s: %v %v", c.em, aliq, err)
		}
	}

	// UF fictícia: a correção manual pela tela vale de hoje em diante sem
	// reescrever o passado (documento de antes continua com a alíquota da
	// época), a mudança futura continua agendada e, sem FCP próprio, herda o
	// FCP corrigido.
	t.Cleanup(func() {
		pool.Exec(ctx, `DELETE FROM icms_internal_agenda WHERE uf = 'Z9'`)
		pool.Exec(ctx, `DELETE FROM icms_internal WHERE uf = 'Z9'`)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO icms_internal (uf, aliq_icms, aliq_fcp) VALUES ('Z9', 0.10, 0.02);
		INSERT INTO icms_internal_agenda (uf, vigente_desde, aliq_icms) VALUES ('Z9', DATE '2026-01-01', 0.12), ('Z9', DATE '2030-01-01', 0.15)`); err != nil {
		t.Fatal(err)
	}
	if tab, _ := repo.ListICMSInternal(ctx, time.Now()); !tab["Z9"].ICMS.Equal(d("0.12")) || !tab["Z9"].FCP.Equal(d("0.02")) {
		t.Fatalf("agenda vigente com o FCP herdado: %+v", tab["Z9"])
	}
	if err := repo.UpsertICMSInternal(ctx, "Z9", d("0.11"), d("0.03")); err != nil {
		t.Fatal(err)
	}
	if tab, _ := repo.ListICMSInternal(ctx, time.Now().AddDate(0, 0, 2)); !tab["Z9"].ICMS.Equal(d("0.11")) || !tab["Z9"].FCP.Equal(d("0.03")) {
		t.Fatalf("a correção manual deveria valer de hoje em diante: %+v", tab["Z9"])
	}
	if tab, _ := repo.ListICMSInternal(ctx, dia("2026-06-01")); !tab["Z9"].ICMS.Equal(d("0.12")) || !tab["Z9"].FCP.Equal(d("0.02")) {
		t.Fatalf("documento de 2026 não muda com a correção de hoje: %+v", tab["Z9"])
	}
	if tab, _ := repo.ListICMSInternal(ctx, dia("2030-02-01")); !tab["Z9"].ICMS.Equal(d("0.15")) || !tab["Z9"].FCP.Equal(d("0.03")) {
		t.Fatalf("a mudança futura continua agendada e herda o FCP corrigido: %+v", tab["Z9"])
	}
}
