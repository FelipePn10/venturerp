package reforma

import (
	"testing"
	"time"
)

func TestMarcosDaTransicaoPelaData(t *testing.T) {
	ultimoDia2026 := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	primeiroDia2027 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if PISCOFINSExtintos(ultimoDia2026) || IPIReduzidoAZero(ultimoDia2026) || SomaNoTotalDoItem(ultimoDia2026) {
		t.Fatal("em 2026 PIS, COFINS e IPI continuam valendo e o IBS/CBS não soma no vItem")
	}
	if !PISCOFINSExtintos(primeiroDia2027) || !IPIReduzidoAZero(primeiroDia2027) || !SomaNoTotalDoItem(primeiroDia2027) {
		t.Fatal("em 2027 PIS/COFINS extintos, IPI zero e IBS/CBS no vItem")
	}
	if PISCOFINSExtintos(time.Time{}) || IPIReduzidoAZero(time.Time{}) {
		t.Fatal("data não informada mantém as regras atuais")
	}
}

func TestValorSemTributoEmbutido(t *testing.T) {
	// Preço 1000 com ICMS 12%: IBS/CBS sobre o preço = 880 × 10,5% = 92,40.
	v := ValorSemTributoEmbutido(d("1000"), d("92.40"))
	// vProd ≈ 915,42; IBS/CBS sobre ele = 915,42 × 0,88 × 10,5% = 84,58 → 1000,00.
	tributo := v.Mul(d("0.88")).Mul(d("0.105")).Round(2)
	if total := v.Round(2).Add(tributo); !total.Sub(d("1000")).Abs().LessThanOrEqual(d("0.01")) {
		t.Fatalf("vProd %s + IBS/CBS %s = %s, esperado 1000", v.Round(2), tributo, total)
	}
	if !ValorSemTributoEmbutido(d("1000"), d("0")).Equal(d("1000")) {
		t.Fatal("sem tributo o preço fica")
	}
}
