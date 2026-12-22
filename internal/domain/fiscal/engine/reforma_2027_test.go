package engine

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func venda2027(data time.Time) TaxCalculationParams {
	return TaxCalculationParams{
		Itens:      []TaxItem{{Ncm: "84714900", ValorUnitario: decimal.NewFromInt(1000), Quantidade: decimal.NewFromInt(1), OrigemMercadoria: "0"}},
		EmitenteUF: "PR", DestinoUF: "PR", DestinoTipo: "contribuinte", Cfop: "5101",
		DataFatoGerador: data,
	}
}

// Em 31/12/2026 nada muda: PIS/COFINS e IPI do NCM continuam.
func TestUltimoDiaDe2026MantemPISCOFINSEIPI(t *testing.T) {
	res, err := CalcularImpostos(venda2027(time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)), defaultNcmTable(),
		defaultInterstateTable(), defaultInternalTable(), TaxScenarioConfig{}, defaultFiscalConfig())
	if err != nil {
		t.Fatal(err)
	}
	r := res.Itens[0]
	near(t, "IPI 5%", 50, r.ValorIPI)
	if r.CSTIPI != "50" || r.CSTPIS != "01" || !r.ValorPIS.IsPositive() || !r.ValorCOFINS.IsPositive() {
		t.Fatalf("2026: CST IPI %s, PIS %s (%s), COFINS %s", r.CSTIPI, r.CSTPIS, r.ValorPIS, r.ValorCOFINS)
	}
}

// No início da cobrança (01/03/2027) PIS/COFINS somem (CST vazio = sem grupo) e o IPI vai a zero.
func TestPrimeiroDiaDe2027SemPISCOFINSEIPIZero(t *testing.T) {
	res, err := CalcularImpostos(venda2027(time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC)), defaultNcmTable(),
		defaultInterstateTable(), defaultInternalTable(), TaxScenarioConfig{}, defaultFiscalConfig())
	if err != nil {
		t.Fatal(err)
	}
	r := res.Itens[0]
	if !r.ValorIPI.IsZero() || r.CSTIPI != "51" || !r.AliquotaIPI.IsZero() {
		t.Fatalf("IPI 2027: %s CST %s", r.ValorIPI, r.CSTIPI)
	}
	if r.CSTPIS != "" || r.CSTCOFINS != "" || !r.ValorPIS.IsZero() || !r.ValorCOFINS.IsZero() || !r.BasePIS.IsZero() {
		t.Fatalf("PIS/COFINS 2027: %q %q %s %s", r.CSTPIS, r.CSTCOFINS, r.ValorPIS, r.ValorCOFINS)
	}
	if !res.Totais.ValorPIS.IsZero() || !res.Totais.ValorIPI.IsZero() {
		t.Fatalf("totais: %+v", res.Totais)
	}
	near(t, "ICMS segue igual", 120, r.ValorICMS)
}

// Produto da lista da Zona Franca mantém o IPI em 2027.
func TestIPIMantidoParaProdutoDaZonaFranca(t *testing.T) {
	tab := defaultNcmTable()
	tab["84714900"].IPIMantidoZFM = true
	res, err := CalcularImpostos(venda2027(time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC)), tab,
		defaultInterstateTable(), defaultInternalTable(), TaxScenarioConfig{}, defaultFiscalConfig())
	if err != nil {
		t.Fatal(err)
	}
	if r := res.Itens[0]; r.CSTIPI != "50" {
		t.Fatalf("CST IPI %s", r.CSTIPI)
	}
	near(t, "IPI mantido", 50, res.Itens[0].ValorIPI)
}

// STF (ADIs 8.053/8.071): em janeiro e fevereiro de 2027 vale integralmente o
// regime de 31/12/2026 — PIS, COFINS e IPI calculados como sempre.
func TestJaneiroEFevereiroDe2027ComoEm2026(t *testing.T) {
	for _, d := range []time.Time{time.Date(2027, 1, 4, 8, 0, 0, 0, time.UTC), time.Date(2027, 2, 28, 8, 0, 0, 0, time.UTC)} {
		res, err := CalcularImpostos(venda2027(d), defaultNcmTable(), defaultInterstateTable(), defaultInternalTable(), TaxScenarioConfig{}, defaultFiscalConfig())
		if err != nil {
			t.Fatal(err)
		}
		r := res.Itens[0]
		if r.CSTIPI != "50" || !r.ValorIPI.IsPositive() || r.CSTPIS != "01" || !r.ValorPIS.IsPositive() || !r.ValorCOFINS.IsPositive() {
			t.Fatalf("%s: IPI %s CST %s, PIS %s (%s), COFINS %s", d.Format("02/01"), r.ValorIPI, r.CSTIPI, r.CSTPIS, r.ValorPIS, r.ValorCOFINS)
		}
	}
}
