package iqf

import (
	"strings"
	"testing"
)

// Preço é critério próprio: 100 no preço do pedido (ou abaixo, ou dentro da
// tolerância) e perde PontosPorPctPreco por ponto percentual cobrado acima.
func TestPrecoPerdePorPercentualAcimaDoPedido(t *testing.T) {
	c := Padrao()
	base := Fatos{Tipo: TipoNota, TemPedido: true, Itens: 2, DataEntrada: dia("2026-12-10"), PrecoBase: dec("1000")}
	igual(t, "preço no pedido", Avaliar(base, c).Preco.Valor, "100")

	acima := base
	acima.PrecoAcima, acima.DivergenciasFiscais = dec("40"), 1 // 4% acima × 5 pontos
	a := Avaliar(acima, c)
	igual(t, "preço 4% acima", a.Preco.Valor, "80")
	if !strings.Contains(a.Preco.Motivo, "4") {
		t.Fatalf("motivo do preço: %q", a.Preco.Motivo)
	}
	igual(t, "documentação não perde mais pelo preço", a.Documentacao.Valor, "100")

	// O recebimento físico não tem preço (vem na nota); nota sem pedido não
	// tem com o que comparar.
	igual(t, "preço do físico", Avaliar(Fatos{Tipo: TipoRecebimento, TemPedido: true, Itens: 1, DataEntrada: dia("2026-12-10")}, c).Preco.Valor, "")
	igual(t, "preço sem pedido", Avaliar(Fatos{Tipo: TipoNota, Itens: 1, DataEntrada: dia("2026-12-10")}, c).Preco.Valor, "")
	// A nota que só cobre o material recebido pelo pedido ainda avalia o preço.
	cobre := acima
	cobre.RecebidoPeloPedido = true
	igual(t, "preço da nota que cobre", Avaliar(cobre, c).Preco.Valor, "80")

	// Divergência de preço na doca zera o preço, não a documentação.
	dv := Avaliar(Fatos{Tipo: TipoDivergencia, Divergencia: "PRICE", DataEntrada: dia("2026-12-10")}, c)
	igual(t, "preço da divergência", dv.Preco.Valor, "0")
	igual(t, "documentação da divergência de preço", dv.Documentacao.Valor, "")
}

// O item que exige certificado e chegou pela nota sem ele no lote perde 50 na
// documentação.
func TestCertificadoAusenteNaDocumentacao(t *testing.T) {
	a := Avaliar(Fatos{Tipo: TipoNota, Itens: 1, DataEntrada: dia("2026-12-10"), SemCertificado: 1}, Padrao())
	igual(t, "documentação sem certificado", a.Documentacao.Valor, "50")
	if !strings.Contains(a.Documentacao.Motivo, "certificado") {
		t.Fatalf("motivo: %q", a.Documentacao.Motivo)
	}
}

// O checklist de atendimento do recebimento (embalagem, identificação,
// agendamento) só entra quando respondido.
func TestChecklistDeAtendimento(t *testing.T) {
	c := Padrao()
	sem := Avaliar(Fatos{Tipo: TipoRecebimento, Itens: 1, DataEntrada: dia("2026-12-10")}, c)
	igual(t, "sem checklist", sem.Atendimento.Valor, "")
	com := Avaliar(Fatos{Tipo: TipoRecebimento, Itens: 1, DataEntrada: dia("2026-12-10"),
		Checklist: &Checklist{Embalagem: true, Identificacao: false, Agendamento: true}}, c)
	igual(t, "checklist 2 de 3", com.Atendimento.Valor, "66.67")
	if !strings.Contains(com.Atendimento.Motivo, "identificação") {
		t.Fatalf("motivo: %q", com.Atendimento.Motivo)
	}
	// Sem atendimento manual no período, o do período é a média dos checklists.
	r := Consolidar([]Avaliacao{com}, 0, nil, nil, c)
	igual(t, "atendimento do período", r.Atendimento, "66.67")
	// O informado pelo avaliador vale sobre os checklists.
	manual := dec("90")
	igual(t, "atendimento manual", Consolidar([]Avaliacao{com}, 0, nil, &manual, c).Atendimento, "90")
}

// O IQF pesa cada recebimento pelo valor e dá mais peso aos meses recentes.
func TestPonderacaoPorValorERecencia(t *testing.T) {
	c := Padrao()
	c.MinimoRecebimentos = 0
	no := func(data, prometida string, valor string) Avaliacao {
		return Avaliar(Fatos{Tipo: TipoRecebimento, TemPedido: true, Itens: 1, Prometida: diaP(prometida),
			DataEntrada: dia(data), Valor: dec(valor)}, c)
	}
	grande := no("2026-12-10", "2026-12-10", "900")  // prazo 100
	pequeno := no("2026-12-20", "2026-12-10", "100") // 10 dias: prazo 0
	igual(t, "prazo pelo valor", Consolidar([]Avaliacao{grande, pequeno}, 0, nil, nil, c).Prazo, "90")

	c.PonderarPorValor = false
	igual(t, "prazo sem ponderar valor", Consolidar([]Avaliacao{grande, pequeno}, 0, nil, nil, c).Prazo, "50")

	// Decaimento de 50% ao mês: o mês anterior vale metade.
	c.PonderarPorValor, c.DecaimentoMensal = true, dec("50")
	velho := no("2026-11-10", "2026-11-10", "100") // prazo 100, peso 0,5
	novo := no("2026-12-20", "2026-12-10", "100")  // prazo 0, peso 1
	igual(t, "prazo com recência", Consolidar([]Avaliacao{velho, novo}, 0, nil, nil, c).Prazo, "33.33")

	// Divergência da doca (sem valor) pesa como um recebimento médio do período.
	c.DecaimentoMensal = dec("0")
	falta := Avaliar(Fatos{Tipo: TipoDivergencia, Divergencia: "SHORTAGE", DataEntrada: dia("2026-12-11")}, c)
	q := Consolidar([]Avaliacao{grande, pequeno, falta}, 0, nil, nil, c).Quantidade
	// pesos 900, 100 e 500 (média): (900×100 + 100×100 + 500×0) / 1500
	igual(t, "quantidade com divergência", q, "66.67")
}

// Abaixo do mínimo de recebimentos o IQF aparece, mas o fornecedor fica "Em
// avaliação": sem classe e sem efeito.
func TestMinimoDeRecebimentos(t *testing.T) {
	c := Padrao() // mínimo 3
	r1 := Avaliar(Fatos{Tipo: TipoRecebimento, TemPedido: true, Itens: 1, Prometida: diaP("2026-12-10"), DataEntrada: dia("2026-12-10")}, c)
	r := Consolidar([]Avaliacao{r1, r1}, 0, nil, nil, c)
	if r.IQF == nil || r.Classe != "" || !r.EmAvaliacao || !strings.Contains(r.Situacao, "Em avaliação") {
		t.Fatalf("abaixo do mínimo: %+v", r)
	}
	r = Consolidar([]Avaliacao{r1, r1, r1}, 0, nil, nil, c)
	if r.Classe != "A" || r.EmAvaliacao {
		t.Fatalf("no mínimo: %+v", r)
	}
	// A série mensal mostra a classe de cada mês sem exigir o mínimo.
	s := SerieMensal([]Avaliacao{r1}, nil, c, dia("2026-12-31"), 1)
	if s[0].Classe != "A" {
		t.Fatalf("série mensal: %+v", s[0])
	}
}

// Classes A ≥ 85, B ≥ 70, C ≥ 50, D abaixo; os efeitos são ligáveis.
func TestClassesEEfeitos(t *testing.T) {
	c := Padrao()
	for _, caso := range []struct{ iqf, classe string }{{"85", "A"}, {"84.99", "B"}, {"70", "B"}, {"55", "C"}, {"49.99", "D"}} {
		if cl, _ := Classificar(dec(caso.iqf), c); cl != caso.classe {
			t.Fatalf("IQF %s: classe %s, esperava %s", caso.iqf, cl, caso.classe)
		}
	}
	if e := c.Efeito("A"); e.Aviso != "" || e.ExigeAutorizacao || e.BloqueiaPedido {
		t.Fatalf("A não tem efeito: %+v", e)
	}
	if e := c.Efeito("B"); e.Aviso == "" || e.ExigeAutorizacao || e.BloqueiaPedido {
		t.Fatalf("B avisa: %+v", e)
	}
	if e := c.Efeito("C"); !e.ExigeAutorizacao || e.BloqueiaPedido {
		t.Fatalf("C exige autorização: %+v", e)
	}
	// O bloqueio da classe D nasce desligado (dado antigo não bloqueia ninguém).
	if e := c.Efeito("D"); e.BloqueiaPedido || !e.ExigeAutorizacao {
		t.Fatalf("D com bloqueio desligado exige autorização: %+v", e)
	}
	c.EfeitoBloqueioD = true
	if e := c.Efeito("D"); !e.BloqueiaPedido {
		t.Fatalf("D com bloqueio ligado: %+v", e)
	}
	c.EfeitoAvisoB, c.EfeitoAutorizacaoC = false, false
	if e := c.Efeito("B"); e.Aviso != "" {
		t.Fatalf("aviso desligado: %+v", e)
	}
	if e := c.Efeito("C"); e.ExigeAutorizacao {
		t.Fatalf("autorização desligada: %+v", e)
	}
	if e := c.Efeito(""); e.Aviso != "" || e.ExigeAutorizacao || e.BloqueiaPedido {
		t.Fatalf("em avaliação não tem efeito: %+v", e)
	}
	_, sit := Classificar(dec("40"), c)
	if sit != "Bloqueado para novos pedidos" {
		t.Fatalf("situação D com bloqueio: %q", sit)
	}
}

func TestCriteriosNovosValidos(t *testing.T) {
	c := Padrao()
	c.FaixaB = dec("90")
	if c.Validar() == nil {
		t.Fatal("faixa B acima da A deveria ser recusada")
	}
	c = Padrao()
	c.FaixaC = dec("75")
	if c.Validar() == nil {
		t.Fatal("faixa C acima da B deveria ser recusada")
	}
	c = Padrao()
	c.DecaimentoMensal = dec("100")
	if c.Validar() == nil {
		t.Fatal("decaimento de 100% apaga o passado inteiro")
	}
	c = Padrao()
	c.MinimoRecebimentos = -1
	if c.Validar() == nil {
		t.Fatal("mínimo negativo")
	}
	c = Padrao()
	c.PontosPorPctPreco = dec("101")
	if c.Validar() == nil {
		t.Fatal("pontos por % de preço acima de 100")
	}
}
