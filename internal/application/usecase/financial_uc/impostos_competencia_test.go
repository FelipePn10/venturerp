package financial_uc

import (
	"slices"

	fiscalEntity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"testing"
)

func TestImpostosDaCompetencia(t *testing.T) {
	if got := impostosDaCompetencia("12/2026"); slices.Contains(got, "IBS") || slices.Contains(got, "CBS") {
		t.Fatalf("2026 é ano de teste, IBS/CBS não se apuram: %v", got)
	}
	// STF (ADIs 8.053/8.071): jan/fev de 2027 seguem o regime de 2026.
	if got := impostosDaCompetencia("02/2027"); slices.Contains(got, "IBS") || !slices.Contains(got, "PIS") {
		t.Fatalf("fevereiro de 2027 ainda não apura IBS/CBS: %v", got)
	}
	got := impostosDaCompetencia("03/2027")
	if !slices.Contains(got, "IBS") || !slices.Contains(got, "CBS") || !slices.Contains(got, "ICMS") {
		t.Fatalf("de 03/2027 apura IBS e CBS além dos atuais: %v", got)
	}
}

func TestVencimentoDoIBSCBSPeloRegulamento(t *testing.T) {
	cfg := &fiscalEntity.FiscalConfig{VencimentoPisCofinsDia: 25}
	for _, imp := range []string{"IBS", "CBS"} {
		if got := calculateVencimento("01/2027", imp, cfg); got.Format("2006-01-02") != "2027-02-26" {
			t.Errorf("%s de 01/2027 vence no último dia útil de fevereiro (26/02/2027): %s", imp, got.Format("2006-01-02"))
		}
	}
	if got := calculateVencimento("01/2027", "PIS", cfg); got.Day() != 25 {
		t.Errorf("os demais seguem o dia da configuração: %s", got)
	}
}
