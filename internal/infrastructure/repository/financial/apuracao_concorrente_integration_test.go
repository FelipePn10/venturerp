//go:build integration

package financial_test

import (
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
	financialrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Revisão do PR #339: duas apurações da mesma competência ao mesmo tempo, sem
// linha anterior para travar, criavam dois títulos do imposto. Fica um só,
// e a empresa B apura a mesma competência sem esperar nem mexer na da A.
func TestIntegration_ApuracaoSimultaneaCriaUmTitulo(t *testing.T) {
	pool := testutil.Pool(t)
	criadoPor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `UPDATE tax_assessments SET cp_id = NULL WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM contas_pagar WHERE enterprise_id IN ($1,$2) AND numero_documento LIKE 'APUR-%'`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM tax_assessments WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
	})
	repo := financialrepo.NewFinancialRepositoryPG(pool)
	d := decimal.RequireFromString
	venc := time.Date(2027, 4, 30, 0, 0, 0, 0, time.UTC)
	apurar := func(e testutil.Empresa) error {
		cp := &entity.ContaPagar{NumeroDocumento: "APUR-CBS-032027", TipoDocumento: "IMPOSTO", DataLancamento: venc,
			DataEmissao: venc, DataVencimento: venc, ValorBruto: d("58.79"), ParcelaNumero: 1, ParcelaTotal: 1,
			StatusAprovacao: entity.AprovacaoPendente, Status: entity.ContaPagarStatusPendente, IsActive: true, CriadoPor: criadoPor}
		_, err := repo.CreateTaxAssessment(e.Ctx, &entity.TaxAssessment{Imposto: "CBS", Competencia: "03/2027",
			Debitos: d("58.79"), SaldoDevedor: d("58.79"), Status: entity.TaxStatusApurado, DataVencimento: &venc}, cp)
		return err
	}
	for rodada := 0; rodada < 5; rodada++ {
		testutil.Exec(t, pool, `UPDATE tax_assessments SET cp_id = NULL WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM contas_pagar WHERE enterprise_id IN ($1,$2) AND numero_documento LIKE 'APUR-%'`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM tax_assessments WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
		var wg sync.WaitGroup
		erros := make(chan error, 6)
		for _, e := range []testutil.Empresa{a, a, a, a, b} {
			wg.Add(1)
			go func(e testutil.Empresa) { defer wg.Done(); erros <- apurar(e) }(e)
		}
		wg.Wait()
		close(erros)
		for err := range erros {
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, e := range []testutil.Empresa{a, b} {
			var ativos int
			if err := pool.QueryRow(e.Ctx, `SELECT count(*) FROM contas_pagar WHERE enterprise_id = $1 AND numero_documento = 'APUR-CBS-032027'
				AND is_active AND status <> 'CANCELADO'`, e.ID).Scan(&ativos); err != nil {
				t.Fatal(err)
			}
			if ativos != 1 {
				t.Fatalf("rodada %d, empresa %d: %d títulos ativos do imposto (esperado 1)", rodada, e.ID, ativos)
			}
		}
	}
}
