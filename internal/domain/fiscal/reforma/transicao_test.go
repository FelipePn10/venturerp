package reforma

import (
	"testing"
	"time"
)

func TestMarcosDaTransicaoPelaData(t *testing.T) {
	ultimoDia2026 := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	primeiroDia2027 := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC) // início da cobrança (STF, ADIs 8.053/8.071)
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
	v := ValorSemTributoEmbutido(d("1000"), d("0"), d("92.40"))
	// vProd ≈ 915,42; IBS/CBS sobre ele = 915,42 × 0,88 × 10,5% = 84,58 → 1000,00.
	tributo := v.Mul(d("0.88")).Mul(d("0.105")).Round(2)
	if total := v.Round(2).Add(tributo); !total.Sub(d("1000")).Abs().LessThanOrEqual(d("0.01")) {
		t.Fatalf("vProd %s + IBS/CBS %s = %s, esperado 1000", v.Round(2), tributo, total)
	}
	if !ValorSemTributoEmbutido(d("1000"), d("0"), d("0")).Equal(d("1000")) {
		t.Fatal("sem tributo o preço fica")
	}
}

// QA-081: com desconto ou frete o total cobrado fecha com o combinado.
func TestValorSemTributoEmbutidoComFreteEDesconto(t *testing.T) {
	const aliq = "0.0924" // 10,5% sobre a base sem ICMS de 12%
	for _, c := range []struct{ preco, outros string }{{"1000", "-200"}, {"1000", "500"}} {
		p, o := d(c.preco), d(c.outros)
		combinado := p.Add(o)
		v := ValorSemTributoEmbutido(p, o, combinado.Mul(d(aliq)).Round(2)).Round(2)
		cobrado := v.Add(o).Add(v.Add(o).Mul(d(aliq)).Round(2))
		if !cobrado.Sub(combinado).Abs().LessThanOrEqual(d("0.01")) {
			t.Fatalf("preço %s outros %s: vProd %s cobra %s, combinado %s", c.preco, c.outros, v, cobrado, combinado)
		}
	}
}

func TestModoSomenteAtualSoValeAte2026(t *testing.T) {
	ultimoDia2026 := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	primeiroDia2027 := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC) // início da cobrança (STF, ADIs 8.053/8.071)
	if !ModoSomenteAtual.DesligaGrupoEm(ultimoDia2026) {
		t.Fatal("em 2026 o modo só atual ainda desliga o grupo IBS/CBS")
	}
	if ModoSomenteAtual.DesligaGrupoEm(primeiroDia2027) {
		t.Fatal("em 2027 a CBS é devida: o grupo IBS/CBS vai sempre")
	}
	if ModoAutomatico.DesligaGrupoEm(ultimoDia2026) {
		t.Fatal("o modo automático nunca desliga o grupo")
	}
}
