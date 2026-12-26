package iqf

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }
func dia(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}
func diaP(s string) *time.Time { t := dia(s); return &t }

func igual(t *testing.T, nome string, got *decimal.Decimal, want string) {
	t.Helper()
	if want == "" {
		if got != nil {
			t.Fatalf("%s: esperava não avaliado, veio %s", nome, got)
		}
		return
	}
	if got == nil || !got.Equal(dec(want)) {
		t.Fatalf("%s: esperava %s, veio %v", nome, want, got)
	}
}

func TestPrazo(t *testing.T) {
	c := Padrao()
	base := Fatos{TemPedido: true, Itens: 1, DataEntrada: dia("2026-12-10")}
	for _, caso := range []struct {
		prometida string
		tol       int
		want      string
		atraso    int
	}{
		{"2026-12-10", 0, "100", 0},
		{"2026-12-15", 0, "100", 0}, // adiantado não perde ponto
		{"2026-12-08", 0, "80", 2},  // 2 dias × 10
		{"2026-12-08", 2, "100", 2}, // dentro da tolerância
		{"2026-11-20", 0, "0", 20},  // nunca negativo
	} {
		c.ToleranciaDias = caso.tol
		f := base
		f.Prometida = diaP(caso.prometida)
		a := Avaliar(f, c)
		igual(t, "prazo "+caso.prometida, a.Prazo.Valor, caso.want)
		if a.DiasAtraso != caso.atraso {
			t.Fatalf("%s: atraso %d, esperava %d", caso.prometida, a.DiasAtraso, caso.atraso)
		}
	}
	// Nota sem pedido (ou pedido sem data) não tem prazo nem quantidade a cobrar.
	a := Avaliar(Fatos{Itens: 2, DataEntrada: dia("2026-12-10")}, Padrao())
	igual(t, "prazo sem pedido", a.Prazo.Valor, "")
	igual(t, "quantidade sem pedido", a.Quantidade.Valor, "")
}

func TestQuantidadeQualidadeDocumentacao(t *testing.T) {
	c := Padrao()
	f := Fatos{TemPedido: true, Prometida: diaP("2026-12-10"), DataEntrada: dia("2026-12-10"),
		Itens: 4, DivergenciasQuantidade: 1,
		QtdInspecionada: dec("200"), QtdNaoConforme: dec("10"), LotesDecididos: 2,
		NFeSemXML: true}
	a := Avaliar(f, c)
	igual(t, "quantidade", a.Quantidade.Valor, "75")
	igual(t, "qualidade", a.Qualidade.Valor, "95")
	igual(t, "documentação", a.Documentacao.Valor, "50")
	// preço sem base no pedido não é avaliado; atendimento sem checklist.
	// final = (30×100 + 10×75 + 35×95 + 5×50) / 80 = 7325/80
	igual(t, "final", a.Final, "91.56")

	// Lote recusado pela amostragem derruba a qualidade mesmo sem quantidade.
	f2 := Fatos{Itens: 1, DataEntrada: dia("2026-12-10"), LotesDecididos: 2, LotesReprovados: 1}
	igual(t, "qualidade com lote reprovado", Avaliar(f2, c).Qualidade.Valor, "50")
	// Inspeção ainda aberta: qualidade não avaliada, com o motivo.
	f3 := Fatos{Itens: 1, DataEntrada: dia("2026-12-10"), LotesAbertos: 1}
	a3 := Avaliar(f3, c)
	igual(t, "qualidade pendente", a3.Qualidade.Valor, "")
	if a3.Qualidade.Motivo == "" {
		t.Fatal("qualidade pendente sem motivo")
	}
	// Documentação: certificado ausente e NF-e sem XML somam e não passam de zero.
	f4 := Fatos{Itens: 1, DataEntrada: dia("2026-12-10"), NFeSemXML: true, SemCertificado: 3}
	igual(t, "documentação zerada", Avaliar(f4, c).Documentacao.Valor, "0")
}

func TestCorrecaoDoAvaliador(t *testing.T) {
	f := Fatos{Itens: 1, DataEntrada: dia("2026-12-10"),
		Correcoes: map[Criterio]Correcao{Documentacao: {Nota: dec("40"), Motivo: "sem certificado do material"}}}
	a := Avaliar(f, Padrao())
	igual(t, "documentação corrigida", a.Documentacao.Valor, "40")
	if !a.Documentacao.Corrigida || a.Documentacao.Motivo != "sem certificado do material" {
		t.Fatalf("correção: %+v", a.Documentacao)
	}
	// A correção também avalia um critério que os dados não avaliariam.
	f.Correcoes[Prazo] = Correcao{Nota: dec("60"), Motivo: "combinado por telefone"}
	igual(t, "prazo corrigido", Avaliar(f, Padrao()).Prazo.Valor, "60")
}

func TestConsolidarEClassificar(t *testing.T) {
	c := Padrao()
	c.MinimoRecebimentos = 0
	r1 := Avaliar(Fatos{TemPedido: true, Prometida: diaP("2026-12-10"), DataEntrada: dia("2026-12-10"), Itens: 1}, c) // tudo 100 (qualidade não avaliada)
	r2 := Avaliar(Fatos{TemPedido: true, Prometida: diaP("2026-12-05"), DataEntrada: dia("2026-12-10"), Itens: 1,
		QtdInspecionada: dec("10"), QtdNaoConforme: dec("5"), LotesDecididos: 1}, c) // prazo 50, qualidade 50
	res := Consolidar([]Avaliacao{r1, r2}, 0, nil, nil, c)
	igual(t, "prazo médio", res.Prazo, "75")
	igual(t, "qualidade média (só onde avaliada)", res.Qualidade, "50")
	igual(t, "quantidade", res.Quantidade, "100")
	// (30×75 + 10×100 + 35×50 + 5×100) / 80 = 5500/80 = 68.75
	igual(t, "IQF", res.IQF, "68.75")
	if res.Classe != "C" || res.Situacao != "Restrito" || res.Recebimentos != 2 {
		t.Fatalf("classe: %+v", res)
	}
	// Com comercial e atendimento informados, entram com o peso deles.
	com, at := dec("100"), dec("100")
	// (30×75 + 10×100 + 35×50 + 5×100 + 5×100 + 5×100) / 90
	igual(t, "IQF com comercial", Consolidar([]Avaliacao{r1, r2}, 0, &com, &at, c).IQF, "72.22")
	// RNC de fornecedor desconta pontos.
	res = Consolidar([]Avaliacao{r1}, 2, nil, nil, c)
	igual(t, "IQF com 2 RNC", res.IQF, "90")
	if res.Classe != "A" || res.Situacao != "Aprovado" {
		t.Fatalf("classe A: %+v", res)
	}
	// Sem recebimento: sem IQF e sem classe.
	vazio := Consolidar(nil, 0, nil, nil, c)
	if vazio.IQF != nil || vazio.Classe != "" {
		t.Fatalf("sem recebimento: %+v", vazio)
	}
	ruim := Consolidar([]Avaliacao{Avaliar(Fatos{Itens: 1, DataEntrada: dia("2026-12-10"), NFeSemXML: true, SemCertificado: 1}, c)}, 0, nil, nil, c)
	if ruim.Classe != "D" || ruim.Situacao != "Reprovado" {
		t.Fatalf("classe D: %+v", ruim)
	}
}

func TestCriteriosValidos(t *testing.T) {
	if err := Padrao().Validar(); err != nil {
		t.Fatal(err)
	}
	c := Padrao()
	c.PesoPrazo = dec("50")
	if err := c.Validar(); err == nil {
		t.Fatal("pesos somando mais de 100 deveriam ser recusados")
	}
	c = Padrao()
	c.FaixaB = dec("90")
	if err := c.Validar(); err == nil {
		t.Fatal("faixa B acima da A deveria ser recusada")
	}
}

func TestSerieMensal(t *testing.T) {
	c := Padrao()
	jan := Avaliar(Fatos{TemPedido: true, Prometida: diaP("2026-01-10"), DataEntrada: dia("2026-01-12"), Itens: 1}, c) // prazo 80
	fev := Avaliar(Fatos{TemPedido: true, Prometida: diaP("2026-02-10"), DataEntrada: dia("2026-02-10"), Itens: 1}, c)
	s := SerieMensal([]Avaliacao{jan, fev}, map[string]int{"2026-02": 1}, c, dia("2026-03-15"), 3)
	if len(s) != 3 || s[0].Mes != "2026-01" || s[2].Mes != "2026-03" {
		t.Fatalf("meses: %+v", s)
	}
	if s[0].IQF == nil || s[1].IQF == nil || s[2].IQF != nil {
		t.Fatalf("IQF por mês: %+v", s)
	}
	if s[1].RNC != 1 {
		t.Fatalf("RNC de fevereiro: %+v", s[1])
	}
}

// O material que chegou pelo pedido antes da nota é avaliado no recebimento
// físico: a nota que só o cobre avalia a documentação, sem contar duas vezes.
func TestRecebimentoFisicoENotaQueOCobre(t *testing.T) {
	c := Padrao()
	fisico := Avaliar(Fatos{Tipo: TipoRecebimento, TemPedido: true, Itens: 2, DivergenciasQuantidade: 1,
		Prometida: diaP("2026-12-10"), DataEntrada: dia("2026-12-11"),
		LotesDecididos: 1, QtdInspecionada: dec("10"), QtdNaoConforme: dec("1")}, c)
	igual(t, "prazo do físico", fisico.Prazo.Valor, "90")
	igual(t, "quantidade do físico", fisico.Quantidade.Valor, "50")
	igual(t, "qualidade do físico", fisico.Qualidade.Valor, "90")
	igual(t, "documentação do físico", fisico.Documentacao.Valor, "")

	nota := Avaliar(Fatos{Tipo: TipoNota, TemPedido: true, RecebidoPeloPedido: true, Itens: 0,
		Prometida: diaP("2026-12-10"), DataEntrada: dia("2026-12-20"), NFeSemXML: true}, c)
	igual(t, "prazo da nota que cobre", nota.Prazo.Valor, "")
	igual(t, "quantidade da nota que cobre", nota.Quantidade.Valor, "")
	igual(t, "qualidade da nota que cobre", nota.Qualidade.Valor, "")
	igual(t, "documentação da nota que cobre", nota.Documentacao.Valor, "50")

	r := Consolidar([]Avaliacao{fisico, nota}, 0, nil, nil, c)
	if r.Recebimentos != 2 || r.Divergencias != 0 {
		t.Fatalf("contagem: %+v", r)
	}
	igual(t, "prazo do período", r.Prazo, "90")
	igual(t, "documentação do período", r.Documentacao, "50")
}

// A divergência da doca marcada "afeta IQF" zera o critério do tipo dela;
// "outra" não atinge critério nenhum.
func TestDivergenciaDaDoca(t *testing.T) {
	c := Padrao()
	casos := map[string]func(Avaliacao) *decimal.Decimal{
		"SHORTAGE":   func(a Avaliacao) *decimal.Decimal { return a.Quantidade.Valor },
		"EXCESS":     func(a Avaliacao) *decimal.Decimal { return a.Quantidade.Valor },
		"WRONG_ITEM": func(a Avaliacao) *decimal.Decimal { return a.Quantidade.Valor },
		"DAMAGE":     func(a Avaliacao) *decimal.Decimal { return a.Qualidade.Valor },
		"LATE":       func(a Avaliacao) *decimal.Decimal { return a.Prazo.Valor },
		"PRICE":      func(a Avaliacao) *decimal.Decimal { return a.Preco.Valor },
		"DOCUMENT":   func(a Avaliacao) *decimal.Decimal { return a.Documentacao.Valor },
	}
	for tipo, nota := range casos {
		a := Avaliar(Fatos{Tipo: TipoDivergencia, Divergencia: tipo, DataEntrada: dia("2026-12-10")}, c)
		igual(t, tipo, nota(a), "0")
		igual(t, tipo+" final", a.Final, "0")
	}
	outra := Avaliar(Fatos{Tipo: TipoDivergencia, Divergencia: "OTHER", DataEntrada: dia("2026-12-10")}, c)
	if outra.Final != nil {
		t.Fatalf("OTHER não deveria pontuar: %+v", outra)
	}

	boa := Avaliar(Fatos{Tipo: TipoRecebimento, TemPedido: true, Itens: 1, Prometida: diaP("2026-12-10"), DataEntrada: dia("2026-12-10")}, c)
	falta := Avaliar(Fatos{Tipo: TipoDivergencia, Divergencia: "SHORTAGE", DataEntrada: dia("2026-12-10")}, c)
	r := Consolidar([]Avaliacao{boa, falta}, 0, nil, nil, c)
	if r.Recebimentos != 1 || r.Divergencias != 1 {
		t.Fatalf("contagem: %+v", r)
	}
	igual(t, "quantidade do período", r.Quantidade, "50")
	igual(t, "prazo do período", r.Prazo, "100")
}
