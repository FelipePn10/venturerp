package fiscal_uc

import (
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
)

// O aviso de nota sem condição manda para onde a condição se informa de fato.
func TestComoInformarACondicao(t *testing.T) {
	benef, pedido := OrigemBeneficiamento, int64(7)
	casos := []struct {
		nota   entity.FiscalExit
		trecho string
	}{
		{entity.FiscalExit{SalesOrderCode: &pedido}, "pedido em VVND0200"},
		{entity.FiscalExit{SourceType: &benef}, "Vincular pedido"},
		{entity.FiscalExit{SourceType: &benef, SalesOrderCode: &pedido}, "pedido de beneficiamento da remessa, em VVND0200"},
	}
	for _, c := range casos {
		if got := comoInformarACondicao(&c.nota); !strings.Contains(got, c.trecho) || strings.Contains(got, "VCLI0500") {
			t.Errorf("queria %q: %q", c.trecho, got)
		}
	}
}
