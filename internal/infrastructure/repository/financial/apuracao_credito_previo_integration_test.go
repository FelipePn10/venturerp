//go:build integration

package financial_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
	financialrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A entrada aprovada no mês grava o crédito antes da apuração (linha "a
// apurar"). A apuração tem de assumir essa linha com débito, saldo e título —
// antes ela devolvia a linha só com o crédito e o débito do mês sumia. O
// segundo clique não cria outro título.
func TestIntegration_ApuracaoAssumeLinhaComCreditoDaEntrada(t *testing.T) {
	pool := testutil.Pool(t)
	criadoPor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `UPDATE tax_assessments SET cp_id = NULL WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM contas_pagar WHERE enterprise_id IN ($1,$2) AND numero_documento LIKE 'APUR-%'`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM tax_assessments WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
	})
	repo := financialrepo.NewFinancialRepositoryPG(pool)
	d := decimal.RequireFromString

	if err := repo.UpsertTaxAssessmentCredito(a.Ctx, &entity.TaxAssessment{Imposto: "CBS", Competencia: "03/2027", Creditos: d("104")}); err != nil {
		t.Fatal(err)
	}
	apurar := func(debito string) *entity.TaxAssessment {
		t.Helper()
		saldo := d(debito).Sub(d("104"))
		venc := time.Date(2027, 4, 30, 0, 0, 0, 0, time.UTC)
		cp := &entity.ContaPagar{NumeroDocumento: "APUR-CBS-032027", TipoDocumento: "IMPOSTO", DataLancamento: venc,
			DataEmissao: venc, DataVencimento: venc, ValorBruto: saldo, ParcelaNumero: 1, ParcelaTotal: 1,
			StatusAprovacao: entity.AprovacaoPendente, Status: entity.ContaPagarStatusPendente, IsActive: true, CriadoPor: criadoPor}
		ta, err := repo.CreateTaxAssessment(a.Ctx, &entity.TaxAssessment{Imposto: "CBS", Competencia: "03/2027",
			Debitos: d(debito), Creditos: d("104"), SaldoDevedor: saldo, Status: entity.TaxStatusApurado, DataVencimento: &venc}, cp)
		if err != nil {
			t.Fatal(err)
		}
		return ta
	}

	ta := apurar("162.79")
	if !ta.Debitos.Equal(d("162.79")) || !ta.SaldoDevedor.Equal(d("58.79")) || ta.Status != entity.TaxStatusApurado || ta.CpID == nil {
		t.Fatalf("apuração não assumiu a linha da entrada: débito %s saldo %s status %s título %v", ta.Debitos, ta.SaldoDevedor, ta.Status, ta.CpID)
	}
	gravada, err := repo.GetTaxAssessment(a.Ctx, "CBS", "03/2027")
	if err != nil {
		t.Fatal(err)
	}
	if !gravada.Debitos.Equal(d("162.79")) || gravada.CpID == nil || *gravada.CpID != *ta.CpID {
		t.Fatalf("gravado: débito %s título %v", gravada.Debitos, gravada.CpID)
	}

	if de := apurar("162.79"); !de.Debitos.Equal(d("162.79")) || de.CpID == nil || *de.CpID != *ta.CpID {
		t.Fatalf("segundo clique trocou o título: débito %s título %v", de.Debitos, de.CpID)
	}
	var titulos int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM contas_pagar WHERE enterprise_id = $1 AND numero_documento = 'APUR-CBS-032027'`, a.ID).Scan(&titulos); err != nil {
		t.Fatal(err)
	}
	if titulos != 1 {
		t.Fatalf("títulos da apuração: %d, esperado 1", titulos)
	}
	if _, err := repo.GetTaxAssessment(b.Ctx, "CBS", "03/2027"); err == nil {
		t.Fatal("empresa B enxergou a apuração da A")
	}
}

// Reapurar refaz a competência enquanto o título do imposto não foi aprovado
// nem pago: atualiza débito, crédito, saldo e o valor do MESMO título; se o
// saldo vira credor, o título é cancelado. Título aprovado trava a apuração.
func TestIntegration_ReapuracaoComTituloPendente(t *testing.T) {
	pool := testutil.Pool(t)
	criadoPor := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `UPDATE tax_assessments SET cp_id = NULL WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM contas_pagar WHERE enterprise_id IN ($1,$2) AND numero_documento LIKE 'APUR-%'`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM tax_assessments WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
	})
	repo := financialrepo.NewFinancialRepositoryPG(pool)
	d := decimal.RequireFromString
	apurar := func(debito, credito string) *entity.TaxAssessment {
		t.Helper()
		saldo := d(debito).Sub(d(credito))
		venc := time.Date(2027, 4, 30, 0, 0, 0, 0, time.UTC)
		ta := &entity.TaxAssessment{Imposto: "CBS", Competencia: "03/2027", Debitos: d(debito), Creditos: d(credito), Status: entity.TaxStatusApurado}
		var cp *entity.ContaPagar
		if saldo.IsPositive() {
			ta.SaldoDevedor, ta.DataVencimento = saldo, &venc
			cp = &entity.ContaPagar{NumeroDocumento: "APUR-CBS-032027", TipoDocumento: "IMPOSTO", DataLancamento: venc,
				DataEmissao: venc, DataVencimento: venc, ValorBruto: saldo, ParcelaNumero: 1, ParcelaTotal: 1,
				StatusAprovacao: entity.AprovacaoPendente, Status: entity.ContaPagarStatusPendente, IsActive: true, CriadoPor: criadoPor}
		} else {
			ta.SaldoCredor = saldo.Neg()
		}
		got, err := repo.CreateTaxAssessment(a.Ctx, ta, cp)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	titulo := func(id int64) (valor decimal.Decimal, status string, ativo bool) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), `SELECT valor_bruto, status, is_active FROM contas_pagar WHERE id = $1`, id).Scan(&valor, &status, &ativo); err != nil {
			t.Fatal(err)
		}
		return
	}

	primeira := apurar("162.79", "104")
	if primeira.CpID == nil {
		t.Fatal("primeira apuração sem título")
	}
	cp := *primeira.CpID

	re := apurar("154.99", "195.52") // nota de crédito e nova entrada: saldo vira credor
	if !re.Debitos.Equal(d("154.99")) || !re.SaldoCredor.Equal(d("40.53")) || !re.SaldoDevedor.IsZero() {
		t.Fatalf("reapuração: débito %s credor %s devedor %s", re.Debitos, re.SaldoCredor, re.SaldoDevedor)
	}
	if _, st, ativo := titulo(cp); st != "CANCELADO" || ativo {
		t.Fatalf("saldo credor: título %d deveria estar cancelado (%s, ativo %v)", cp, st, ativo)
	}

	de := apurar("300", "195.52") // volta a dever: título novo
	if de.CpID == nil || *de.CpID == cp {
		t.Fatalf("devedor de novo precisa de título ativo: %v", de.CpID)
	}
	if v, st, ativo := titulo(*de.CpID); !v.Equal(d("104.48")) || st != "PENDENTE" || !ativo {
		t.Fatalf("título: %s %s %v", v, st, ativo)
	}
	cp = *de.CpID

	mais := apurar("310", "195.52") // título ainda pendente: atualiza o mesmo
	if mais.CpID == nil || *mais.CpID != cp {
		t.Fatalf("reapuração trocou o título: %v", mais.CpID)
	}
	if v, _, _ := titulo(cp); !v.Equal(d("114.48")) {
		t.Fatalf("valor do título não acompanhou: %s", v)
	}

	testutil.Exec(t, pool, `UPDATE contas_pagar SET status_aprovacao = 'APROVADO' WHERE id = $1`, cp)
	if travada := apurar("999", "1"); !travada.Debitos.Equal(d("310")) {
		t.Fatalf("título aprovado deveria travar a reapuração: débito %s", travada.Debitos)
	}
	if v, _, _ := titulo(cp); !v.Equal(d("114.48")) {
		t.Fatalf("título aprovado mudou: %s", v)
	}
}
