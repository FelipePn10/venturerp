package contabilizacao

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestProvisaoPessoa(t *testing.T) {
	// 3.000 no Presumido: férias 3.000/12×4/3 = 333,33 × 1,368 = 456,00; 13º 250 × 1,368 = 342,00.
	f, dc := ProvisaoPessoa(d("3000"), EncargosPatronais("PRESUMIDO"))
	if !f.Equal(d("456")) || !dc.Equal(d("342")) {
		t.Fatalf("Presumido: férias %s, 13º %s", f, dc)
	}
	f, dc = ProvisaoPessoa(d("3000"), EncargosPatronais("SIMPLES"))
	if !f.Equal(d("360")) || !dc.Equal(d("270")) {
		t.Fatalf("Simples: férias %s, 13º %s", f, dc)
	}
	if f, dc = ProvisaoPessoa(decimal.Zero, d("36.8")); !f.IsZero() || !dc.IsZero() {
		t.Fatal("sem salário, sem provisão")
	}
}

func TestProvisaoEBaixaFecham(t *testing.T) {
	ids := []int64{1, 2, 3, 4}
	c := ContasProvisao{DespesaFerias: &ids[0], ProvisaoFerias: &ids[1], Despesa13: &ids[2], Provisao13: &ids[3]}
	if _, f := ProvisaoFolha(nil, ContasProvisao{}, "12/2026"); len(f) != 4 {
		t.Fatalf("contas faltando: %v", f)
	}
	cc1, cc2 := int64(10), int64(20)
	ls, f := ProvisaoFolha([]ProvisaoCC{{CC: &cc1, Ferias: d("456"), Decimo: d("342")}, {CC: &cc2, Ferias: d("100"), Decimo: d("0")}}, c, "12/2026")
	if len(f) > 0 || len(ls) != 3 || *ls[0].DebitoCC != 10 {
		t.Fatalf("provisão: %v %+v", f, ls)
	}
	s := Saldo(ls)
	if !s[2].Equal(d("-556")) || !s[4].Equal(d("-342")) {
		t.Fatalf("saldo das provisões: %v", s)
	}
	b, f := BaixaProvisao(d("300"), d("0"), []Parte{{CC: &cc1, Peso: d("2")}, {CC: &cc2, Peso: d("1")}}, c, "12/2026")
	if len(f) > 0 || len(b) != 2 || !b[0].Valor.Equal(d("200")) || !b[1].Valor.Equal(d("100")) || *b[1].CreditoCC != 20 {
		t.Fatalf("baixa rateada: %v %+v", f, b)
	}
	if s := Saldo(append(ls, b...)); !s[2].Equal(d("-256")) || !s[1].Equal(d("256")) {
		t.Fatalf("depois da baixa: %v", s)
	}
	if b, f := BaixaProvisao(decimal.Zero, decimal.Zero, nil, ContasProvisao{}, ""); b != nil || f != nil {
		t.Fatal("sem valor pago, sem baixa e sem exigir conta")
	}
}

func TestEncargosDoAprendiz(t *testing.T) {
	if !EncargosDoVinculo(EncargosPatronais("SIMPLES"), "APRENDIZ").Equal(decimal.NewFromInt(2)) ||
		!EncargosDoVinculo(EncargosPatronais("PRESUMIDO"), "APRENDIZ").Equal(decimal.RequireFromString("30.8")) ||
		!EncargosDoVinculo(EncargosPatronais("REAL"), "CLT").Equal(decimal.RequireFromString("36.8")) {
		t.Fatal("FGTS do aprendiz é 2%")
	}
}
