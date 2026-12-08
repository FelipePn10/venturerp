package entity

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func dia(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func somaPrincipal(ps []FinanciamentoParcela) decimal.Decimal {
	s := decimal.Zero
	for _, p := range ps {
		s = s.Add(p.Principal)
	}
	return s
}

func TestVencimentoMensalMantemODiaENaoPulaMes(t *testing.T) {
	casos := []struct {
		primeiro string
		n        int
		quer     string
	}{
		{"2026-01-31", 1, "2026-01-31"},
		{"2026-01-31", 2, "2026-02-28"},
		{"2026-01-31", 3, "2026-03-31"},
		{"2026-01-31", 4, "2026-04-30"},
		{"2027-12-31", 3, "2028-02-29"},
		{"2026-12-10", 140, "2038-07-10"},
	}
	for _, c := range casos {
		if got := VencimentoMensal(dia(c.primeiro), c.n).Format("2006-01-02"); got != c.quer {
			t.Errorf("VencimentoMensal(%s, %d) = %s, quer %s", c.primeiro, c.n, got, c.quer)
		}
	}
}

func TestPriceParcelasIguaisEPrincipalFecha(t *testing.T) {
	cr, err := CalcularCronograma(CondicoesFinanciamento{
		Sistema: SistemaPrice, ValorFinanciado: d("100000"), TaxaMensal: d("1"), QuantidadeParcelas: 140, PrimeiroVencimento: dia("2026-12-10"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cr.Parcelas) != 140 {
		t.Fatalf("parcelas = %d", len(cr.Parcelas))
	}
	// PMT de 100.000 a 1% a.m. em 140 meses = 1.330,35.
	if !cr.ValorParcela.Equal(d("1330.35")) {
		t.Errorf("parcela = %s, quer 1330.35", cr.ValorParcela)
	}
	if !somaPrincipal(cr.Parcelas).Equal(d("100000")) {
		t.Errorf("principal soma %s", somaPrincipal(cr.Parcelas))
	}
	if !cr.Parcelas[0].Juros.Equal(d("1000")) {
		t.Errorf("juros da 1ª = %s, quer 1000", cr.Parcelas[0].Juros)
	}
	ultima := cr.Parcelas[139]
	if !ultima.SaldoDevedor.IsZero() {
		t.Errorf("saldo final = %s", ultima.SaldoDevedor)
	}
	if ultima.Valor.Sub(d("1330.35")).Abs().GreaterThan(d("0.50")) {
		t.Errorf("última parcela %s destoa da PMT", ultima.Valor)
	}
	if !cr.TotalPagar.Equal(cr.ValorFinanciado.Add(cr.TotalJuros)) {
		t.Errorf("total %s ≠ principal + juros %s", cr.TotalPagar, cr.ValorFinanciado.Add(cr.TotalJuros))
	}
}

func TestSACAmortizacaoConstante(t *testing.T) {
	cr, err := CalcularCronograma(CondicoesFinanciamento{
		Sistema: SistemaSAC, ValorFinanciado: d("1000"), TaxaMensal: d("2"), QuantidadeParcelas: 3, PrimeiroVencimento: dia("2026-12-01"),
	})
	if err != nil {
		t.Fatal(err)
	}
	quer := []struct{ valor, principal, juros string }{
		{"353.33", "333.33", "20.00"},
		{"346.66", "333.33", "13.33"},
		{"340.01", "333.34", "6.67"},
	}
	for i, q := range quer {
		p := cr.Parcelas[i]
		if !p.Valor.Equal(d(q.valor)) || !p.Principal.Equal(d(q.principal)) || !p.Juros.Equal(d(q.juros)) {
			t.Errorf("parcela %d = %s/%s/%s, quer %s/%s/%s", i+1, p.Valor, p.Principal, p.Juros, q.valor, q.principal, q.juros)
		}
	}
}

func TestSemJurosUltimaFechaCentavos(t *testing.T) {
	cr, err := CalcularCronograma(CondicoesFinanciamento{
		Sistema: SistemaSemJuros, ValorFinanciado: d("100"), QuantidadeParcelas: 3, PrimeiroVencimento: dia("2026-12-01"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !cr.Parcelas[0].Valor.Equal(d("33.33")) || !cr.Parcelas[2].Valor.Equal(d("33.34")) || !cr.TotalJuros.IsZero() {
		t.Errorf("parcelas %s %s juros %s", cr.Parcelas[0].Valor, cr.Parcelas[2].Valor, cr.TotalJuros)
	}
}

func TestParcelaFixaComValorFinanciadoSeparaJuros(t *testing.T) {
	cr, err := CalcularCronograma(CondicoesFinanciamento{
		Sistema: SistemaParcelaFixa, ValorFinanciado: d("100000"), ValorParcela: d("1330.39"), QuantidadeParcelas: 140, PrimeiroVencimento: dia("2026-12-10"),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range cr.Parcelas {
		if !p.Valor.Equal(d("1330.39")) {
			t.Fatalf("parcela %d = %s, toda parcela tem de valer o contrato", p.Numero, p.Valor)
		}
	}
	if !somaPrincipal(cr.Parcelas).Equal(d("100000")) {
		t.Errorf("principal soma %s", somaPrincipal(cr.Parcelas))
	}
	if cr.TaxaMensal.Sub(d("1")).Abs().GreaterThan(d("0.001")) {
		t.Errorf("taxa implícita = %s, quer ≈ 1", cr.TaxaMensal)
	}
	if !cr.TotalPagar.Equal(d("186254.60")) {
		t.Errorf("total = %s", cr.TotalPagar)
	}
}

func TestParcelaFixaSemValorFinanciadoETudoPrincipal(t *testing.T) {
	cr, err := CalcularCronograma(CondicoesFinanciamento{
		Sistema: SistemaParcelaFixa, ValorParcela: d("850"), QuantidadeParcelas: 140, PrimeiroVencimento: dia("2026-12-10"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !cr.TotalPagar.Equal(d("119000")) || !cr.TotalJuros.IsZero() || !cr.ValorFinanciado.Equal(d("119000")) {
		t.Errorf("total %s juros %s financiado %s", cr.TotalPagar, cr.TotalJuros, cr.ValorFinanciado)
	}
}

func TestCondicoesInvalidas(t *testing.T) {
	casos := []CondicoesFinanciamento{
		{Sistema: SistemaPrice, ValorFinanciado: d("1000"), TaxaMensal: d("0"), QuantidadeParcelas: 10, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaPrice, ValorFinanciado: d("1000"), TaxaMensal: d("1"), QuantidadeParcelas: 0, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaPrice, ValorFinanciado: d("1000"), TaxaMensal: d("1"), QuantidadeParcelas: 601, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaSAC, ValorFinanciado: d("0"), TaxaMensal: d("1"), QuantidadeParcelas: 10, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaParcelaFixa, ValorFinanciado: d("2000"), ValorParcela: d("100"), QuantidadeParcelas: 10, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaParcelaFixa, ValorParcela: d("0"), QuantidadeParcelas: 10, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaSemJuros, ValorFinanciado: d("1000"), QuantidadeParcelas: 10},
		{Sistema: "XYZ", ValorFinanciado: d("1000"), QuantidadeParcelas: 10, PrimeiroVencimento: dia("2026-12-01")},
	}
	for i, c := range casos {
		if _, err := CalcularCronograma(c); !errors.Is(err, ErrCondicoes) {
			t.Errorf("caso %d: quer ErrCondicoes, veio %v", i, err)
		}
	}
}

// Invariantes que o banco exige de toda parcela (CHECK valor > 0, valor =
// principal + juros, juros e saldo ≥ 0) e que o contrato exige do conjunto
// (principal soma o financiado, saldo final zero), em muitas combinações —
// inclusive as que zeravam o saldo antes do fim (1.000 em 600 parcelas).
func TestCronogramaInvariantes(t *testing.T) {
	valores := []string{"0.60", "1000", "1000.01", "12345.67", "100000", "2500000"}
	taxas := []string{"0.0001", "0.5", "1", "2.99", "15"}
	prazos := []int{1, 2, 7, 140, 359, 600}
	confere := func(nome string, c CondicoesFinanciamento) {
		t.Helper()
		cr, err := CalcularCronograma(c)
		if err != nil {
			if errors.Is(err, ErrCondicoes) {
				return // recusado com mensagem: aceitável
			}
			t.Fatalf("%s: %v", nome, err)
		}
		if len(cr.Parcelas) != c.QuantidadeParcelas {
			t.Fatalf("%s: %d parcelas", nome, len(cr.Parcelas))
		}
		somaP, somaV, somaJ := decimal.Zero, decimal.Zero, decimal.Zero
		for _, p := range cr.Parcelas {
			if !p.Valor.IsPositive() || p.Juros.IsNegative() || p.Principal.IsNegative() || p.SaldoDevedor.IsNegative() ||
				!p.Valor.Equal(p.Principal.Add(p.Juros)) || !p.Valor.Equal(p.Valor.Round(2)) || !p.Juros.Equal(p.Juros.Round(2)) {
				t.Fatalf("%s: parcela %d inválida: %+v", nome, p.Numero, p)
			}
			somaP, somaV, somaJ = somaP.Add(p.Principal), somaV.Add(p.Valor), somaJ.Add(p.Juros)
		}
		if !somaP.Equal(cr.ValorFinanciado) || !cr.Parcelas[len(cr.Parcelas)-1].SaldoDevedor.IsZero() ||
			!somaV.Equal(cr.TotalPagar) || !somaJ.Equal(cr.TotalJuros) {
			t.Fatalf("%s: principal %s de %s, total %s/%s, juros %s/%s", nome, somaP, cr.ValorFinanciado, somaV, cr.TotalPagar, somaJ, cr.TotalJuros)
		}
	}
	for _, v := range valores {
		for _, n := range prazos {
			confere("sem juros "+v, CondicoesFinanciamento{Sistema: SistemaSemJuros, ValorFinanciado: d(v), QuantidadeParcelas: n, PrimeiroVencimento: dia("2026-12-31")})
			for _, tx := range taxas {
				for _, s := range []SistemaAmortizacao{SistemaPrice, SistemaSAC} {
					c := CondicoesFinanciamento{Sistema: s, ValorFinanciado: d(v), TaxaMensal: d(tx), QuantidadeParcelas: n, PrimeiroVencimento: dia("2026-12-31")}
					confere(string(s)+" "+v+" "+tx, c)
					// Price: toda parcela igual à primeira, menos a última (centavos).
					if cr, err := CalcularCronograma(c); err == nil && s == SistemaPrice {
						for _, p := range cr.Parcelas[:n-1] {
							if !p.Valor.Equal(cr.ValorParcela) {
								t.Fatalf("price %s %s %d: parcela %d = %s, primeira %s", v, tx, n, p.Numero, p.Valor, cr.ValorParcela)
							}
						}
						// Contrato realista: a última difere só em centavos. (R$ 0,09 a
						// 15% por 30 anos só paga juros e o resíduo cai na última.)
						realista := cr.ValorParcela.GreaterThanOrEqual(d("1")) && d(tx).LessThanOrEqual(d("3"))
						// O meio centavo arredondado da parcela, corrigido pelos juros,
						// cai na última: no máximo 0,005 × ((1+i)^n − 1)/i.
						i := d(tx).Div(d("100"))
						fv := decimal.NewFromInt(1).Add(i).Pow(decimal.NewFromInt(int64(n))).Sub(decimal.NewFromInt(1)).Div(i)
						tol := fv.Mul(d("0.005")).Add(d("0.02"))
						if dif := cr.Parcelas[n-1].Valor.Sub(cr.ValorParcela).Abs(); realista && dif.GreaterThan(tol) {
							t.Fatalf("price %s %s %d: última difere %s", v, tx, n, dif)
						}
					}
				}
				// Parcela fixa: a parcela da Price com o financiado; a taxa implícita volta.
				if cr, err := CalcularCronograma(CondicoesFinanciamento{Sistema: SistemaPrice, ValorFinanciado: d(v), TaxaMensal: d(tx), QuantidadeParcelas: n, PrimeiroVencimento: dia("2026-12-31")}); err == nil {
					confere("fixa "+v+" "+tx, CondicoesFinanciamento{Sistema: SistemaParcelaFixa, ValorFinanciado: d(v), ValorParcela: cr.ValorParcela, QuantidadeParcelas: n, PrimeiroVencimento: dia("2026-12-31")})
				}
			}
		}
	}
}

func TestLimitesDeTaxaEValor(t *testing.T) {
	casos := []CondicoesFinanciamento{
		{Sistema: SistemaPrice, ValorFinanciado: d("1000"), TaxaMensal: d("150"), QuantidadeParcelas: 10, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaParcelaFixa, ValorFinanciado: d("10"), ValorParcela: d("1000"), QuantidadeParcelas: 12, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaSemJuros, ValorFinanciado: d("99999999999999"), QuantidadeParcelas: 10, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaPrice, ValorFinanciado: d("9000000000000"), TaxaMensal: d("50"), QuantidadeParcelas: 600, PrimeiroVencimento: dia("2026-12-01")},
		{Sistema: SistemaSemJuros, ValorFinanciado: d("1"), QuantidadeParcelas: 600, PrimeiroVencimento: dia("2026-12-01")},
	}
	for i, c := range casos {
		if _, err := CalcularCronograma(c); !errors.Is(err, ErrCondicoes) {
			t.Errorf("caso %d: quer ErrCondicoes, veio %v", i, err)
		}
	}
}

func TestMensagemComValorEmReais(t *testing.T) {
	for v, quer := range map[string]string{"25000": "R$ 25.000,00", "1200.5": "R$ 1.200,50", "999.99": "R$ 999,99", "1234567.891": "R$ 1.234.567,89", "-50": "R$ -50,00"} {
		if got := reais(decimal.RequireFromString(v)); got != quer {
			t.Fatalf("%s → %q, quer %q", v, got, quer)
		}
	}
}

// Taxa positiva abaixo das 8 casas da coluna dividia por zero no Price (panic).
func TestTaxaMicroscopicaEhRecusadaSemPanic(t *testing.T) {
	for _, s := range []SistemaAmortizacao{SistemaPrice, SistemaSAC} {
		_, err := CalcularCronograma(CondicoesFinanciamento{
			Sistema: s, ValorFinanciado: d("1000"), TaxaMensal: d("0.000000000000001"), QuantidadeParcelas: 12, PrimeiroVencimento: dia("2026-12-10"),
		})
		if !errors.Is(err, ErrCondicoes) {
			t.Fatalf("%s: queria ErrCondicoes, veio %v", s, err)
		}
	}
	if _, err := CalcularCronograma(CondicoesFinanciamento{
		Sistema: SistemaPrice, ValorFinanciado: d("1000"), TaxaMensal: d("0.00000001"), QuantidadeParcelas: 600, PrimeiroVencimento: dia("2026-12-10"),
	}); err != nil {
		t.Fatalf("taxa mínima: %v", err)
	}
}
