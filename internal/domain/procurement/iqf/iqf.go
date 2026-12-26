// Package iqf calcula o Índice de Qualificação de Fornecedores a partir da
// avaliação de cada recebimento (ISO 9001, 8.4.1: avaliar, selecionar e
// monitorar o desempenho do fornecedor externo, com registro).
//
// O que se avalia é cada entrada de material do fornecedor, sem contar duas
// vezes (ver Tipo): a nota de entrada aprovada, o recebimento físico pelo
// pedido de compra (o material que chega antes da nota) e a divergência
// registrada na doca (VAVR0200) marcada "afeta IQF". Critérios:
//
//   - Prazo: a entrada contra a data prometida no pedido; perde
//     PontosPorDia por dia de atraso além da tolerância (nunca abaixo de 0).
//   - Quantidade: itens ligados ao pedido que não faturaram mais que o saldo
//     da linha mais a tolerância (entrega parcial não é divergência).
//   - Qualidade: peças aprovadas na inspeção (rejeitada, sucata e retrabalho
//     são não conformes); lote recusado pela amostragem conta como reprovado.
//   - Preço: perde PontosPorPctPreco por ponto percentual cobrado acima do
//     preço do pedido (o item dentro da tolerância da linha não conta).
//   - Documentação: perde 50 por NF-e sem XML e 50 por item que exige
//     certificado e chegou sem ele.
//   - Atendimento: o checklist do recebimento (embalagem, identificação,
//     agendamento), quando respondido.
//
// Critério sem dado (nota sem pedido, inspeção em aberto) fica "não avaliado"
// e o peso dele é redistribuído. O avaliador pode corrigir a nota de um
// critério, com motivo. O IQF do período é a média ponderada dos critérios —
// cada recebimento pesando pelo valor e pela recência —, com comercial e
// atendimento quando informados, menos a penalidade por RNC de fornecedor. Com
// o mínimo de recebimentos, é classificado: A aprovado, B aprovado com
// ressalva, C restrito, D bloqueado para novos pedidos (ver Efeito).
package iqf

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Criterio identifica um critério avaliado no recebimento.
type Criterio string

const (
	Prazo        Criterio = "PRAZO"
	Quantidade   Criterio = "QUANTIDADE"
	Qualidade    Criterio = "QUALIDADE"
	Preco        Criterio = "PRECO"
	Documentacao Criterio = "DOCUMENTACAO"
)

// CriterioValido diz se o critério pode ser corrigido pelo avaliador. O
// atendimento não se corrige: é a resposta do checklist.
func CriterioValido(c Criterio) bool {
	switch c {
	case Prazo, Quantidade, Qualidade, Preco, Documentacao:
		return true
	}
	return false
}

var cem = decimal.NewFromInt(100)

// Criterios são os parâmetros da empresa (supplier_evaluation_settings).
type Criterios struct {
	PesoPrazo, PesoQuantidade, PesoQualidade, PesoPreco, PesoDocumentacao decimal.Decimal
	PesoComercial, PesoAtendimento                                        decimal.Decimal
	ToleranciaDias                                                        int
	PontosPorDia                                                          decimal.Decimal
	// PontosPorPctPreco: pontos perdidos por ponto percentual acima do pedido.
	PontosPorPctPreco decimal.Decimal
	PenalidadeRNC     decimal.Decimal
	// Faixas das classes: A ≥ FaixaA, B ≥ FaixaB, C ≥ FaixaC, D abaixo.
	FaixaA, FaixaB, FaixaC decimal.Decimal
	JanelaMeses            int
	// MinimoRecebimentos para o IQF classificar; abaixo, "Em avaliação".
	MinimoRecebimentos int
	// PonderarPorValor: cada recebimento pesa pelo valor dele.
	PonderarPorValor bool
	// DecaimentoMensal (%): quanto o recebimento perde de peso por mês de idade.
	DecaimentoMensal decimal.Decimal
	// Efeitos da classe, ligáveis por empresa.
	EfeitoAvisoB, EfeitoAutorizacaoC, EfeitoBloqueioD bool
}

// Padrao são os critérios de quem não configurou os seus. O bloqueio da
// classe D nasce desligado: a empresa liga depois de ter avaliações reais.
func Padrao() Criterios {
	n := decimal.NewFromInt
	return Criterios{
		PesoPrazo: n(30), PesoQuantidade: n(10), PesoQualidade: n(35), PesoPreco: n(10), PesoDocumentacao: n(5),
		PesoComercial: n(5), PesoAtendimento: n(5),
		PontosPorDia: n(10), PontosPorPctPreco: n(5), PenalidadeRNC: n(5),
		FaixaA: n(85), FaixaB: n(70), FaixaC: n(50), JanelaMeses: 12,
		MinimoRecebimentos: 3, PonderarPorValor: true, DecaimentoMensal: n(5),
		EfeitoAvisoB: true, EfeitoAutorizacaoC: true,
	}
}

// Validar confere os critérios antes de gravar.
func (c Criterios) Validar() error {
	pesos := []decimal.Decimal{c.PesoPrazo, c.PesoQuantidade, c.PesoQualidade, c.PesoPreco, c.PesoDocumentacao, c.PesoComercial, c.PesoAtendimento}
	soma := decimal.Zero
	for _, p := range pesos {
		if p.IsNegative() {
			return errors.New("os pesos não podem ser negativos")
		}
		soma = soma.Add(p)
	}
	if !soma.Equal(cem) {
		return fmt.Errorf("os pesos somam %s: precisam somar 100", soma.String())
	}
	if c.FaixaC.IsNegative() || !c.FaixaB.GreaterThan(c.FaixaC) || !c.FaixaA.GreaterThan(c.FaixaB) || c.FaixaA.GreaterThan(cem) {
		return errors.New("as faixas precisam ficar em ordem: A maior que B, B maior que C, entre 0 e 100")
	}
	if c.ToleranciaDias < 0 || c.PontosPorDia.IsNegative() || c.PontosPorDia.GreaterThan(cem) {
		return errors.New("tolerância e pontos por dia de atraso: de 0 a 100")
	}
	if c.PontosPorPctPreco.IsNegative() || c.PontosPorPctPreco.GreaterThan(cem) {
		return errors.New("os pontos por % de preço acima do pedido vão de 0 a 100")
	}
	if c.PenalidadeRNC.IsNegative() || c.PenalidadeRNC.GreaterThan(cem) {
		return errors.New("a penalidade por RNC vai de 0 a 100")
	}
	if c.JanelaMeses < 1 || c.JanelaMeses > 36 {
		return errors.New("o período do IQF vai de 1 a 36 meses")
	}
	if c.MinimoRecebimentos < 0 || c.MinimoRecebimentos > 100 {
		return errors.New("o mínimo de recebimentos vai de 0 a 100")
	}
	if c.DecaimentoMensal.IsNegative() || !c.DecaimentoMensal.LessThan(cem) {
		return errors.New("o decaimento mensal vai de 0 a menos de 100%")
	}
	return nil
}

// Efeito é o que a classe do IQF provoca nas compras.
type Efeito struct {
	// Aviso ao comprador no pedido (classe B), vazio sem aviso.
	Aviso string
	// ExigeAutorizacao: a aprovação do pedido vai para a alçada (classe C, e a
	// D quando o bloqueio está desligado).
	ExigeAutorizacao bool
	// BloqueiaPedido: novos pedidos recusados (classe D com o bloqueio ligado).
	BloqueiaPedido bool
}

// Efeito da classe, segundo o que a empresa ligou. Classe vazia (em
// avaliação, sem recebimento) não tem efeito.
func (c Criterios) Efeito(classe string) Efeito {
	switch classe {
	case "B":
		if c.EfeitoAvisoB {
			return Efeito{Aviso: "fornecedor classe B no IQF (aprovado com ressalva): acompanhe a entrega"}
		}
	case "C":
		return Efeito{ExigeAutorizacao: c.EfeitoAutorizacaoC}
	case "D":
		if c.EfeitoBloqueioD {
			return Efeito{BloqueiaPedido: true}
		}
		return Efeito{ExigeAutorizacao: c.EfeitoAutorizacaoC}
	}
	return Efeito{}
}

// Correcao é a nota dada pelo avaliador a um critério, com o motivo.
type Correcao struct {
	Nota   decimal.Decimal
	Motivo string
}

// Checklist do atendimento no recebimento: true = conforme.
type Checklist struct {
	Embalagem, Identificacao, Agendamento bool
	Observacao                            string
}

// Tipo do evento avaliado.
type Tipo string

const (
	// TipoNota: nota de entrada aprovada. Avalia preço e documentação sempre;
	// prazo, quantidade e qualidade só do material que a própria nota entregou
	// (o que chegou antes pelo pedido é avaliado no recebimento físico).
	TipoNota Tipo = "NOTA"
	// TipoRecebimento: entrada física pelo pedido de compra (um recebimento =
	// os movimentos de estoque de uma mesma gravação). Prazo, quantidade e
	// qualidade; preço e documentação são da nota.
	TipoRecebimento Tipo = "RECEBIMENTO"
	// TipoDivergencia: divergência da doca (aviso de recebimento) marcada para
	// afetar o IQF e não dispensada. Zera o critério do tipo dela.
	TipoDivergencia Tipo = "DIVERGENCIA"
)

// CriterioDaDivergencia: o critério que a divergência da doca atinge, e o
// rótulo dela. "OTHER" não atinge critério nenhum (vazio).
func CriterioDaDivergencia(tipo string) (Criterio, string) {
	switch tipo {
	case "LATE":
		return Prazo, "atraso"
	case "SHORTAGE":
		return Quantidade, "falta"
	case "EXCESS":
		return Quantidade, "excesso"
	case "WRONG_ITEM":
		return Quantidade, "item errado"
	case "DAMAGE":
		return Qualidade, "avaria"
	case "PRICE":
		return Preco, "preço"
	case "DOCUMENT":
		return Documentacao, "documento"
	}
	return "", "outra"
}

// Fatos são os dados de um recebimento, lidos do banco.
type Fatos struct {
	// Tipo do evento ("" vale NOTA) e Chave única dele na empresa
	// ("NF:<id>", "PC:<pedido>:<microssegundos>", "DV:<id>"), usada nas correções.
	Tipo  Tipo
	Chave string
	// Documento: o rótulo para a tela (NF 123/1, pedido 45, aviso 7 — falta).
	Documento     string
	PedidoCode    int64
	FiscalEntryID int64
	SupplierCode  int64
	NumeroNF      int64
	Serie         string
	DataEntrada   time.Time
	// Valor do recebimento (peso no IQF quando a empresa pondera por valor).
	Valor decimal.Decimal
	// TemPedido: a nota tem item ligado a pedido de compra.
	TemPedido bool
	// Prometida: a data mais cedo prometida nas linhas do pedido atendidas.
	Prometida *time.Time
	// Itens: itens da nota ligados a linha de pedido (os avulsos não são julgados).
	Itens int
	// Itens acima do saldo da linha (quantidade) e acima do preço do pedido
	// (fiscal), as duas com a tolerância da linha — a regra da conferência.
	DivergenciasQuantidade, DivergenciasFiscais int
	// PrecoBase: preço do pedido × quantidade dos itens ligados; PrecoAcima: o
	// que os itens acima da tolerância cobraram além do preço do pedido.
	PrecoBase, PrecoAcima decimal.Decimal
	NFeSemXML             bool
	// SemCertificado: itens que exigem certificado e chegaram pela nota sem ele no lote.
	SemCertificado int
	// RecebidoPeloPedido (nota): todo o material ligado ao pedido já tinha
	// chegado pelo recebimento físico — prazo, quantidade e qualidade são
	// avaliados lá.
	RecebidoPeloPedido bool
	// Divergencia (TipoDivergencia): o tipo gravado na doca.
	Divergencia                                   string
	QtdInspecionada, QtdNaoConforme               decimal.Decimal
	LotesDecididos, LotesReprovados, LotesAbertos int
	Checklist                                     *Checklist
	Correcoes                                     map[Criterio]Correcao
}

// Nota de um critério: Valor nil é "não avaliado" (Motivo diz por quê).
type Nota struct {
	Valor     *decimal.Decimal
	Motivo    string
	Corrigida bool
}

// Avaliacao é o recebimento avaliado.
type Avaliacao struct {
	Fatos
	Prazo, Quantidade, Qualidade, Preco, Documentacao, Atendimento Nota
	DiasAtraso                                                     int
	Final                                                          *decimal.Decimal
}

func valor(d decimal.Decimal) *decimal.Decimal {
	d = limitar(d).Round(2)
	return &d
}

func limitar(d decimal.Decimal) decimal.Decimal {
	if d.IsNegative() {
		return decimal.Zero
	}
	if d.GreaterThan(cem) {
		return cem
	}
	return d
}

// Avaliar dá as notas de um recebimento.
func Avaliar(f Fatos, c Criterios) Avaliacao {
	a := Avaliacao{Fatos: f}
	avaliarAtendimento(&a, f)
	switch f.Tipo {
	case TipoDivergencia:
		avaliarDivergencia(&a)
		return fechar(a, c)
	case TipoNota, "":
		if f.RecebidoPeloPedido {
			const m = "avaliado no recebimento pelo pedido"
			a.Prazo.Motivo, a.Quantidade.Motivo = m, m
			if f.LotesDecididos == 0 && f.LotesAbertos == 0 {
				a.Qualidade.Motivo = m
			} else {
				avaliarQualidade(&a, f)
			}
			avaliarPreco(&a, f, c)
			avaliarDocumentacao(&a, f)
			return fechar(a, c)
		}
	}

	switch {
	case f.Prometida == nil:
		a.Prazo.Motivo = "sem data prometida no pedido"
	default:
		a.DiasAtraso = int(dataSo(f.DataEntrada).Sub(dataSo(*f.Prometida)).Hours() / 24)
		if a.DiasAtraso < 0 {
			a.DiasAtraso = 0
		}
		perde := a.DiasAtraso - c.ToleranciaDias
		if perde < 0 {
			perde = 0
		}
		a.Prazo.Valor = valor(cem.Sub(c.PontosPorDia.Mul(decimal.NewFromInt(int64(perde)))))
		if a.DiasAtraso > 0 {
			a.Prazo.Motivo = fmt.Sprintf("%d dia(s) de atraso", a.DiasAtraso)
		}
	}

	switch {
	case !f.TemPedido:
		a.Quantidade.Motivo = "nota sem pedido de compra"
	case f.Itens <= 0:
		a.Quantidade.Motivo = "nenhum item ligado ao pedido"
	default:
		ok := f.Itens - f.DivergenciasQuantidade
		if ok < 0 {
			ok = 0
		}
		a.Quantidade.Valor = valor(decimal.NewFromInt(int64(ok)).Mul(cem).Div(decimal.NewFromInt(int64(f.Itens))))
		if f.DivergenciasQuantidade > 0 {
			a.Quantidade.Motivo = fmt.Sprintf("%d item(ns) acima do saldo do pedido", f.DivergenciasQuantidade)
		}
	}

	avaliarQualidade(&a, f)
	if f.Tipo == TipoRecebimento {
		const m = "avaliado na nota de entrada"
		a.Preco.Motivo, a.Documentacao.Motivo = m, m
	} else {
		avaliarPreco(&a, f, c)
		avaliarDocumentacao(&a, f)
	}
	return fechar(a, c)
}

func avaliarQualidade(a *Avaliacao, f Fatos) {
	switch {
	case f.LotesDecididos == 0 && f.LotesAbertos > 0:
		a.Qualidade.Motivo = "inspeção em aberto"
	case f.LotesDecididos == 0:
		a.Qualidade.Motivo = "sem inspeção"
	default:
		nota := cem
		if f.QtdInspecionada.IsPositive() {
			nota = f.QtdInspecionada.Sub(f.QtdNaoConforme).Mul(cem).Div(f.QtdInspecionada)
		}
		if f.LotesReprovados > 0 {
			porLote := decimal.NewFromInt(int64(f.LotesDecididos - f.LotesReprovados)).Mul(cem).Div(decimal.NewFromInt(int64(f.LotesDecididos)))
			nota = decimal.Min(nota, porLote)
		}
		a.Qualidade.Valor = valor(nota)
		var motivos []string
		if f.QtdNaoConforme.IsPositive() {
			motivos = append(motivos, fmt.Sprintf("%s não conforme de %s inspecionado", f.QtdNaoConforme.String(), f.QtdInspecionada.String()))
		}
		if f.LotesReprovados > 0 {
			motivos = append(motivos, fmt.Sprintf("%d lote(s) recusado(s) na amostragem", f.LotesReprovados))
		}
		a.Qualidade.Motivo = strings.Join(motivos, "; ")
	}
}

func avaliarPreco(a *Avaliacao, f Fatos, c Criterios) {
	switch {
	case !f.TemPedido:
		a.Preco.Motivo = "nota sem pedido de compra"
	case !f.PrecoBase.IsPositive():
		a.Preco.Motivo = "nenhum item com preço no pedido"
	default:
		pct := decimal.Max(f.PrecoAcima, decimal.Zero).Mul(cem).Div(f.PrecoBase)
		a.Preco.Valor = valor(cem.Sub(c.PontosPorPctPreco.Mul(pct)))
		if pct.IsPositive() {
			a.Preco.Motivo = fmt.Sprintf("%s%% acima do pedido em %d item(ns)", pct.Round(2).String(), f.DivergenciasFiscais)
		}
	}
}

func avaliarDocumentacao(a *Avaliacao, f Fatos) {
	doc := cem
	var motivos []string
	if f.NFeSemXML {
		doc = doc.Sub(decimal.NewFromInt(50))
		motivos = append(motivos, "NF-e sem XML")
	}
	if f.SemCertificado > 0 {
		doc = doc.Sub(decimal.NewFromInt(50))
		motivos = append(motivos, fmt.Sprintf("%d item(ns) sem o certificado exigido", f.SemCertificado))
	}
	a.Documentacao.Valor = valor(doc)
	a.Documentacao.Motivo = strings.Join(motivos, "; ")
}

func avaliarAtendimento(a *Avaliacao, f Fatos) {
	if f.Checklist == nil {
		a.Atendimento.Motivo = "checklist não respondido"
		return
	}
	ok, falhas := 0, []string{}
	for _, it := range []struct {
		conforme bool
		rotulo   string
	}{{f.Checklist.Embalagem, "embalagem"}, {f.Checklist.Identificacao, "identificação"}, {f.Checklist.Agendamento, "agendamento"}} {
		if it.conforme {
			ok++
		} else {
			falhas = append(falhas, it.rotulo)
		}
	}
	a.Atendimento.Valor = valor(decimal.NewFromInt(int64(ok)).Mul(cem).Div(decimal.NewFromInt(3)))
	if len(falhas) > 0 {
		a.Atendimento.Motivo = "não conforme: " + strings.Join(falhas, ", ")
	}
}

func avaliarDivergencia(a *Avaliacao) {
	crit, rotulo := CriterioDaDivergencia(a.Divergencia)
	const fora = "não se aplica à divergência"
	a.Prazo.Motivo, a.Quantidade.Motivo, a.Qualidade.Motivo, a.Preco.Motivo, a.Documentacao.Motivo = fora, fora, fora, fora, fora
	zero := Nota{Valor: valor(decimal.Zero), Motivo: "divergência no recebimento: " + rotulo}
	switch crit {
	case Prazo:
		a.Prazo = zero
	case Quantidade:
		a.Quantidade = zero
	case Qualidade:
		a.Qualidade = zero
	case Preco:
		a.Preco = zero
	case Documentacao:
		a.Documentacao = zero
	}
}

// fechar aplica as correções do avaliador e calcula a nota final.
func fechar(a Avaliacao, c Criterios) Avaliacao {
	for crit, corr := range a.Fatos.Correcoes {
		n := Nota{Valor: valor(corr.Nota), Motivo: corr.Motivo, Corrigida: true}
		switch crit {
		case Prazo:
			a.Prazo = n
		case Quantidade:
			a.Quantidade = n
		case Qualidade:
			a.Qualidade = n
		case Preco:
			a.Preco = n
		case Documentacao:
			a.Documentacao = n
		}
	}

	a.Final = ponderar([]parcela{
		{a.Prazo.Valor, c.PesoPrazo}, {a.Quantidade.Valor, c.PesoQuantidade},
		{a.Qualidade.Valor, c.PesoQualidade}, {a.Preco.Valor, c.PesoPreco},
		{a.Documentacao.Valor, c.PesoDocumentacao}, {a.Atendimento.Valor, c.PesoAtendimento},
	})
	return a
}

func dataSo(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

type parcela struct {
	nota *decimal.Decimal
	peso decimal.Decimal
}

// ponderar é a média ponderada só dos critérios avaliados (o peso de quem não
// foi avaliado é redistribuído); nil quando nenhum tem nota ou peso.
func ponderar(ps []parcela) *decimal.Decimal {
	soma, pesos := decimal.Zero, decimal.Zero
	for _, p := range ps {
		if p.nota == nil || !p.peso.IsPositive() {
			continue
		}
		soma = soma.Add(p.nota.Mul(p.peso))
		pesos = pesos.Add(p.peso)
	}
	if !pesos.IsPositive() {
		return nil
	}
	return valor(soma.Div(pesos))
}

// Resumo é o IQF de um conjunto de recebimentos (o período).
type Resumo struct {
	// Recebimentos: notas e recebimentos físicos; Divergencias: as da doca
	// que entraram na conta (cada uma zera o critério dela).
	Recebimentos, Divergencias                        int
	Prazo, Quantidade, Qualidade, Preco, Documentacao *decimal.Decimal
	Comercial, Atendimento                            *decimal.Decimal
	RNC                                               int
	IQF                                               *decimal.Decimal
	Classe                                            string // A, B, C, D ou "" (sem avaliação ou em avaliação)
	Situacao                                          string
	// EmAvaliacao: tem IQF, mas menos recebimentos que o mínimo da empresa.
	EmAvaliacao bool
}

// pesos de cada recebimento no período: o valor (o da média dos que têm
// valor, para quem não tem — a divergência da doca) vezes o decaimento pela
// idade em meses, contada a partir do recebimento mais novo.
func pesos(avs []Avaliacao, c Criterios) []decimal.Decimal {
	out := make([]decimal.Decimal, len(avs))
	somaValor, comValor := decimal.Zero, 0
	var maisNovo time.Time
	for _, a := range avs {
		if a.Valor.IsPositive() {
			somaValor = somaValor.Add(a.Valor)
			comValor++
		}
		if a.DataEntrada.After(maisNovo) {
			maisNovo = a.DataEntrada
		}
	}
	medio := decimal.NewFromInt(1)
	if comValor > 0 {
		medio = somaValor.Div(decimal.NewFromInt(int64(comValor)))
	}
	fica := 1 - c.DecaimentoMensal.InexactFloat64()/100
	for i, a := range avs {
		p := decimal.NewFromInt(1)
		if c.PonderarPorValor {
			p = medio
			if a.Valor.IsPositive() {
				p = a.Valor
			}
		}
		if idade := mesesEntre(a.DataEntrada, maisNovo); idade > 0 && fica < 1 {
			p = p.Mul(decimal.NewFromFloat(math.Pow(fica, float64(idade))))
		}
		out[i] = p
	}
	return out
}

func mesesEntre(de, ate time.Time) int {
	return (ate.Year()-de.Year())*12 + int(ate.Month()) - int(de.Month())
}

func media(avs []Avaliacao, ws []decimal.Decimal, nota func(Avaliacao) *decimal.Decimal) *decimal.Decimal {
	soma, total := decimal.Zero, decimal.Zero
	for i, a := range avs {
		if v := nota(a); v != nil && ws[i].IsPositive() {
			soma = soma.Add(v.Mul(ws[i]))
			total = total.Add(ws[i])
		}
	}
	if !total.IsPositive() {
		return nil
	}
	return valor(soma.Div(total))
}

// Consolidar calcula o IQF dos recebimentos. comercial e atendimento (0 a 100)
// são as notas do avaliador: entram com o peso delas só quando informadas; o
// atendimento informado vale sobre os checklists dos recebimentos.
func Consolidar(avs []Avaliacao, rnc int, comercial, atendimento *decimal.Decimal, c Criterios) Resumo {
	r := Resumo{RNC: rnc}
	for _, a := range avs {
		if a.Tipo == TipoDivergencia {
			r.Divergencias++
		} else {
			r.Recebimentos++
		}
	}
	ws := pesos(avs, c)
	r.Prazo = media(avs, ws, func(a Avaliacao) *decimal.Decimal { return a.Prazo.Valor })
	r.Quantidade = media(avs, ws, func(a Avaliacao) *decimal.Decimal { return a.Quantidade.Valor })
	r.Qualidade = media(avs, ws, func(a Avaliacao) *decimal.Decimal { return a.Qualidade.Valor })
	r.Preco = media(avs, ws, func(a Avaliacao) *decimal.Decimal { return a.Preco.Valor })
	r.Documentacao = media(avs, ws, func(a Avaliacao) *decimal.Decimal { return a.Documentacao.Valor })
	r.Atendimento = media(avs, ws, func(a Avaliacao) *decimal.Decimal { return a.Atendimento.Valor })
	if len(avs) == 0 {
		return r
	}
	if comercial != nil {
		r.Comercial = valor(*comercial)
	}
	if atendimento != nil {
		r.Atendimento = valor(*atendimento)
	}
	iqf := ponderar([]parcela{
		{r.Prazo, c.PesoPrazo}, {r.Quantidade, c.PesoQuantidade}, {r.Qualidade, c.PesoQualidade},
		{r.Preco, c.PesoPreco}, {r.Documentacao, c.PesoDocumentacao},
		{r.Comercial, c.PesoComercial}, {r.Atendimento, c.PesoAtendimento},
	})
	if iqf == nil {
		return r
	}
	r.IQF = valor(iqf.Sub(c.PenalidadeRNC.Mul(decimal.NewFromInt(int64(rnc)))))
	if r.Recebimentos < c.MinimoRecebimentos {
		r.EmAvaliacao = true
		r.Situacao = fmt.Sprintf("Em avaliação (%d de %d recebimentos)", r.Recebimentos, c.MinimoRecebimentos)
		return r
	}
	r.Classe, r.Situacao = Classificar(*r.IQF, c)
	return r
}

// Classificar põe o IQF na faixa: A aprovado, B aprovado com ressalva,
// C restrito, D bloqueado para novos pedidos (reprovado com o bloqueio desligado).
func Classificar(iqf decimal.Decimal, c Criterios) (classe, situacao string) {
	switch {
	case iqf.GreaterThanOrEqual(c.FaixaA):
		return "A", "Aprovado"
	case iqf.GreaterThanOrEqual(c.FaixaB):
		return "B", "Aprovado com ressalva"
	case iqf.GreaterThanOrEqual(c.FaixaC):
		return "C", "Restrito"
	}
	if c.EfeitoBloqueioD {
		return "D", "Bloqueado para novos pedidos"
	}
	return "D", "Reprovado"
}

// Mes é o IQF dos recebimentos de um mês (AAAA-MM).
type Mes struct {
	Mes string
	Resumo
}

// SerieMensal devolve o IQF mês a mês dos últimos `meses` meses até `ate`,
// o mais antigo primeiro. rncPorMes: RNC de fornecedor abertas em cada mês.
// A barra do mês mostra a classe sem exigir o mínimo de recebimentos.
func SerieMensal(avs []Avaliacao, rncPorMes map[string]int, c Criterios, ate time.Time, meses int) []Mes {
	porMes := map[string][]Avaliacao{}
	for _, a := range avs {
		k := a.DataEntrada.Format("2006-01")
		porMes[k] = append(porMes[k], a)
	}
	c.MinimoRecebimentos = 0
	inicio := time.Date(ate.Year(), ate.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -(meses - 1), 0)
	out := make([]Mes, 0, meses)
	for i := 0; i < meses; i++ {
		k := inicio.AddDate(0, i, 0).Format("2006-01")
		out = append(out, Mes{Mes: k, Resumo: Consolidar(porMes[k], rncPorMes[k], nil, nil, c)})
	}
	return out
}

// ErrRecebimentoNaoEncontrado: o evento não é recebimento avaliado, com
// fornecedor, da empresa da sessão.
var ErrRecebimentoNaoEncontrado = errors.New("recebimento não encontrado: só nota aprovada, recebimento pelo pedido ou divergência do recebimento desta empresa")
