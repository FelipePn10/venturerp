package contabilizacao

import (
	"testing"

	"github.com/shopspring/decimal"
)

// Nota de crédito (desconto depois da venda): estorna a parte da venda — a
// receita e o IBS/CBS a recolher saem de Clientes. Nota de débito (juros): os
// juros já entraram na baixa; só o IBS/CBS sobre eles vira passivo.
func TestNotaDeAjuste(t *testing.T) {
	id := func(n int64) *int64 { return &n }
	c := ContasSaida{Clientes: id(1), Receita: id(2), IBSVendas: id(3), IBSRecolher: id(4), CBSVendas: id(5), CBSRecolher: id(6)}
	d := decimal.RequireFromString
	ls, falta := NotaAjuste(Ajuste{Credito: true, Valor: d("100"), IBS: d("0.10"), CBS: d("10.40"), Historico: "NC 7"}, c)
	if len(falta) > 0 || len(ls) != 3 {
		t.Fatalf("crédito: %+v %v", ls, falta)
	}
	if ls[0].DebitoID != 2 || ls[0].CreditoID != 1 || !ls[0].Valor.Equal(d("100")) ||
		ls[1].DebitoID != 4 || ls[1].CreditoID != 1 || !ls[1].Valor.Equal(d("0.1")) ||
		ls[2].DebitoID != 6 || ls[2].CreditoID != 1 || !ls[2].Valor.Equal(d("10.4")) {
		t.Fatalf("crédito: %+v", ls)
	}
	ls, falta = NotaAjuste(Ajuste{Valor: d("35"), IBS: d("0.04"), CBS: d("3.64"), Historico: "ND 8"}, c)
	if len(falta) > 0 || len(ls) != 2 || ls[0].DebitoID != 3 || ls[0].CreditoID != 4 || ls[1].DebitoID != 5 || ls[1].CreditoID != 6 || !ls[1].Valor.Equal(d("3.64")) {
		t.Fatalf("débito: %+v %v", ls, falta)
	}
	if _, falta = NotaAjuste(Ajuste{Credito: true, Valor: d("1"), CBS: d("1")}, ContasSaida{}); len(falta) == 0 {
		t.Fatal("sem contas lista o que falta")
	}
}

func TestNotaAjusteFaltandoSemRepeticao(t *testing.T) {
	_, f := NotaAjuste(Ajuste{Credito: true, Valor: decimal.NewFromInt(100), IBS: decimal.NewFromInt(1), CBS: decimal.NewFromInt(10)}, ContasSaida{})
	vistos := map[string]bool{}
	for _, x := range f {
		if vistos[x] {
			t.Fatalf("conta faltante repetida: %v", f)
		}
		vistos[x] = true
	}
}
