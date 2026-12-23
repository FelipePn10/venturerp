package reforma

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestCalcularSimplesPelaAliquotaEfetivaDoDAS(t *testing.T) {
	d := decimal.RequireFromString
	ibs, cbs := d("0.42"), d("1.93")
	p := ParametrosSimples{AliqIBS: &ibs, AliqCBS: &cbs, Atividade: "01"}
	comp := ComposicaoBase{Produto: d("1000"), Frete: d("50"), Desconto: d("50")}
	g := CalcularSimples(p, ClassificacaoPadrao(), comp)
	if g.Atividade != "01" || !g.ComValores || !g.Base.Equal(d("1000")) {
		t.Fatalf("grupo: %+v", g)
	}
	if !g.IBS.Equal(d("4.20")) || !g.CBS.Equal(d("19.30")) || !g.AliqIBS.Equal(ibs) || !g.AliqCBS.Equal(cbs) {
		t.Fatalf("valores: IBS %s CBS %s", g.IBS, g.CBS)
	}
	// Linha sem tributo (CST que não exige gIBSCBS): atividade 90, sem gTribSN.
	n := CalcularSimples(p, Classificacao{ClassTrib: "410001", CST: "410"}, comp)
	if n.Atividade != AtividadeNaoTributavel || n.ComValores {
		t.Fatalf("não tributável: %+v", n)
	}
	// Atividade não cadastrada: 01 (revenda ou industrializado, Anexo I).
	if g := CalcularSimples(ParametrosSimples{AliqIBS: &ibs, AliqCBS: &cbs}, ClassificacaoPadrao(), comp); g.Atividade != "01" {
		t.Fatalf("atividade padrão: %q", g.Atividade)
	}
}

func TestSimplesSemAliquotaSoBloqueiaAPartirDeMarco2027(t *testing.T) {
	d := decimal.RequireFromString
	dia := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	vazio := ParametrosSimples{}
	if vazio.Pronto() {
		t.Fatal("sem alíquota não está pronto")
	}
	if err := vazio.ConferirParaEmissao(dia("2027-02-28")); err != nil {
		t.Fatalf("antes de 01/03/2027 é opcional: %v", err)
	}
	if err := vazio.ConferirParaEmissao(dia("2027-03-01")); err == nil {
		t.Fatal("a partir de 01/03/2027 o Simples sem alíquota efetiva não emite")
	}
	ibs, cbs := d("0.4"), d("1.9")
	if err := (ParametrosSimples{AliqIBS: &ibs, AliqCBS: &cbs}).ConferirParaEmissao(dia("2027-03-01")); err != nil {
		t.Fatal(err)
	}
	// Optante do regime regular usa as alíquotas cheias: não precisa da efetiva.
	if err := (ParametrosSimples{RegimeRegular: true}).ConferirParaEmissao(dia("2027-03-01")); err != nil {
		t.Fatal(err)
	}
}
