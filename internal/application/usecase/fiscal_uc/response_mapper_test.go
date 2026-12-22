package fiscal_uc

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
)

func TestFiscalConfigResponseNeverSerializesFocusToken(t *testing.T) {
	token := "focus-secret-token"
	response := toFiscalConfigResponse(&entity.FiscalConfig{FocusNfeToken: &token})
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded)
	if strings.Contains(body, token) || strings.Contains(body, "focus_nfe_token") {
		t.Fatalf("FocusNFe token leaked in response: %s", body)
	}
	if !strings.Contains(body, `"focus_nfe_configured":true`) {
		t.Fatalf("configured indicator missing: %s", body)
	}
}

// De 01/03/2027 em diante o total da NF-e (vNFTot) soma o IBS/CBS por fora: é
// o que o cliente paga e o que a lista de notas mostra. Antes da virada não há.
func TestFiscalExitResponseTotalComIBSCBS(t *testing.T) {
	nota := func(emissao time.Time) *entity.FiscalExit {
		return &entity.FiscalExit{DataEmissao: emissao, ValorTotal: decimal.NewFromInt(750),
			ValorIBS: decimal.RequireFromString("0.60"), ValorCBS: decimal.RequireFromString("62.79")}
	}
	marco := toFiscalExitResponse(nota(time.Date(2027, 3, 5, 0, 0, 0, 0, time.UTC)))
	if marco.ValorTotalComTributos == nil || *marco.ValorTotalComTributos != 813.39 {
		t.Fatalf("março: total com IBS/CBS %v, esperado 813.39", marco.ValorTotalComTributos)
	}
	if fev := toFiscalExitResponse(nota(time.Date(2027, 2, 26, 0, 0, 0, 0, time.UTC))); fev.ValorTotalComTributos != nil {
		t.Fatalf("fevereiro não soma IBS/CBS: %v", *fev.ValorTotalComTributos)
	}
}

// A resposta da NF-e de entrada (lista inclusive) leva o IBS/CBS/IS gravado.
func TestFiscalEntryResponseLevaIBSCBS(t *testing.T) {
	r := toFiscalEntryResponse(&entity.FiscalEntry{ValorIBS: decimal.RequireFromString("0.88"),
		ValorCBS: decimal.RequireFromString("91.52"), ValorIS: decimal.RequireFromString("1.5")})
	if r.ValorIBS != 0.88 || r.ValorCBS != 91.52 || r.ValorIS != 1.5 {
		t.Fatalf("IBS %v CBS %v IS %v", r.ValorIBS, r.ValorCBS, r.ValorIS)
	}
}
