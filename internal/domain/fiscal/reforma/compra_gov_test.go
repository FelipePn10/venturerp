package reforma

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// NT 2025.002 (UB18-20, UB37-20, UB56-20 exceção 6, UB28-10, UB82a-20): na
// compra governamental de 2027–2028 o IBS/CBS vai todo para o ente comprador e
// a alíquota efetiva leva o redutor (art. 473 e 370 da LC 214/2025).
func TestCompraGovRedistribuiAliquotas(t *testing.T) {
	d := decimal.RequireFromString
	a := Aliquotas{IBSUF: d("0.05"), IBSMun: d("0.05"), CBS: d("10.4"), Fonte: FonteLei}
	comp := ComposicaoBase{Produto: d("1000")}
	em := time.Date(2027, 5, 10, 0, 0, 0, 0, time.UTC)
	cg := func(ente int) CompraGov { return CompraGov{Ente: ente, Redutor: d("10")} }

	u, err := CalcularCompraGov(a, ClassificacaoPadrao(), comp, cg(EnteUniao), em)
	if err != nil {
		t.Fatal(err)
	}
	if !u.ComReducao || !u.IBSUF.Aliquota.IsZero() || !u.IBSMun.Aliquota.IsZero() || !u.IBSUF.Valor.IsZero() ||
		!u.CBS.Aliquota.Equal(d("10.5")) || !u.CBS.AliquotaEfetiva.Equal(d("9.45")) || !u.CBS.Valor.Equal(d("94.5")) {
		t.Fatalf("União: %+v", u)
	}
	g := u.Gov
	if g == nil || !g.IBSUF.AliquotaEfetiva.Equal(d("0.045")) || !g.IBSUF.Valor.Equal(d("0.45")) ||
		!g.IBSMun.Valor.Equal(d("0.45")) || !g.CBS.AliquotaEfetiva.Equal(d("9.36")) || !g.CBS.Valor.Equal(d("93.6")) {
		t.Fatalf("gTribCompraGov da União: %+v", g)
	}
	if soma := g.IBSUF.Valor.Add(g.IBSMun.Valor).Add(g.CBS.Valor); soma.Sub(u.IBS.Add(u.CBS.Valor)).Abs().GreaterThan(d("0.04")) {
		t.Fatalf("UB82a-20: gov %s × grupo %s", soma, u.IBS.Add(u.CBS.Valor))
	}

	e, err := CalcularCompraGov(a, ClassificacaoPadrao(), comp, cg(EnteEstado), em)
	if err != nil {
		t.Fatal(err)
	}
	if !e.IBSUF.Aliquota.Equal(d("0.1")) || !e.IBSUF.AliquotaEfetiva.Equal(d("0.09")) || !e.IBSUF.Valor.Equal(d("0.9")) ||
		!e.IBSMun.Aliquota.IsZero() || !e.CBS.Aliquota.Equal(d("10.4")) || !e.CBS.Valor.Equal(d("93.6")) || !e.IBS.Equal(d("0.9")) {
		t.Fatalf("Estado: %+v", e)
	}
	if df, _ := CalcularCompraGov(a, ClassificacaoPadrao(), comp, cg(EnteDF), em); !df.IBSUF.Aliquota.Equal(d("0.1")) || !df.IBSMun.Aliquota.IsZero() {
		t.Fatalf("DF: %+v", df)
	}
	m, err := CalcularCompraGov(a, ClassificacaoPadrao(), comp, cg(EnteMunicipio), em)
	if err != nil {
		t.Fatal(err)
	}
	if !m.IBSMun.Aliquota.Equal(d("0.1")) || !m.IBSMun.Valor.Equal(d("0.9")) || !m.IBSUF.Aliquota.IsZero() || !m.CBS.Aliquota.Equal(d("10.4")) {
		t.Fatalf("Município: %+v", m)
	}

	// Com redução do cClassTrib (60%): pAliqEfet = p × (1 − red) × (1 − redutor).
	r, _ := CalcularCompraGov(a, Classificacao{ClassTrib: "200030", CST: "200", ExigeTributacao: true, PercReducaoIBS: d("60"), PercReducaoCBS: d("60")}, comp, cg(EnteEstado), em)
	if !r.CBS.AliquotaEfetiva.Equal(d("3.744")) || !r.IBSUF.AliquotaEfetiva.Equal(d("0.036")) {
		t.Fatalf("com redução: %+v", r)
	}

	if _, err := CalcularCompraGov(a, ClassificacaoPadrao(), comp, cg(EnteUniao), time.Date(2029, 1, 2, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("2029 em diante devia ser recusado (regra de distribuição diferente)")
	}
	if _, err := CalcularCompraGov(a, ClassificacaoPadrao(), comp, CompraGov{Ente: EnteUniao}, em); err == nil {
		t.Fatal("sem redutor do ano devia ser recusado")
	}
	if _, err := CalcularCompraGov(a, ClassificacaoPadrao(), comp, CompraGov{Ente: 7, Redutor: d("10")}, em); err == nil {
		t.Fatal("ente inválido")
	}
	// CST sem tributo: só os códigos, sem gov.
	if n, err := CalcularCompraGov(a, Classificacao{ClassTrib: "410001", CST: "410"}, comp, cg(EnteUniao), em); err != nil || n.ComValores || n.Gov != nil {
		t.Fatalf("sem tributo: %+v %v", n, err)
	}
}

// UB82a-20: a soma do gTribCompraGov bate com o grupo (tolerância 0,04) mesmo
// com redutor de 4 casas, redução de alíquota e base grande.
func TestCompraGovSomaBateComOGrupo(t *testing.T) {
	em := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	a := Aliquotas{IBSUF: d("0.05"), IBSMun: d("0.05"), CBS: d("8.8"), Fonte: FonteLei}
	c := Classificacao{ClassTrib: "200030", CST: "200", ExigeTributacao: true, PercReducaoIBS: d("60"), PercReducaoCBS: d("60")}
	for _, red := range []string{"12.3456", "4.2538", "39.7"} {
		for ente := EnteUniao; ente <= EnteMunicipio; ente++ {
			g, err := CalcularCompraGov(a, c, ComposicaoBase{Produto: d("500000")}, CompraGov{Ente: ente, Redutor: d(red)}, em)
			if err != nil {
				t.Fatal(err)
			}
			grupo := g.IBSUF.Valor.Add(g.IBSMun.Valor).Add(g.CBS.Valor)
			gov := g.Gov.IBSUF.Valor.Add(g.Gov.IBSMun.Valor).Add(g.Gov.CBS.Valor)
			if grupo.Sub(gov).Abs().GreaterThan(d("0.04")) {
				t.Fatalf("redutor %s ente %d: grupo %s, gTribCompraGov %s", red, ente, grupo, gov)
			}
		}
	}
}
