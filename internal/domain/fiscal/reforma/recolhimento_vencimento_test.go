package reforma

import (
	"testing"
)

// Decreto 12.955/2026 (CBS) e Ato Conjunto RFB/CGIBS nº 15/2026: o saldo (e,
// em 2027, o valor estimado) vence no último dia útil do mês seguinte.
func TestVencimentoIBSCBSUltimoDiaUtilDoMesSeguinte(t *testing.T) {
	casos := map[string]string{
		"01/2027": "2027-02-26", // 27 e 28/02 são sábado e domingo (exemplo publicado do Ato 15)
		"02/2027": "2027-03-31",
		"04/2027": "2027-05-31",
		"07/2027": "2027-08-31",
		"12/2027": "2028-01-31",
		"09/2027": "2027-10-29", // 30 e 31/10 são sábado e domingo
	}
	for comp, quer := range casos {
		got, ok := VencimentoIBSCBS(comp)
		if !ok || got.Format("2006-01-02") != quer {
			t.Errorf("%s: %s (ok %v), quer %s", comp, got.Format("2006-01-02"), ok, quer)
		}
	}
	if _, ok := VencimentoIBSCBS("13/2027"); ok {
		t.Error("competência inválida")
	}
}
