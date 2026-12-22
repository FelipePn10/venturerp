// Package reforma calcula o grupo IBS/CBS da NF-e na transição da reforma
// tributária (LC 214/2025).
//
// As alíquotas vêm do cadastro da empresa (por ano) e, na falta dele, da lei:
// 2026 tem CBS 0,9% e IBS estadual 0,1% (arts. 343 e 346); 2027 e 2028 têm IBS
// estadual 0,05% e municipal 0,05% (art. 344). A CBS de 2027 e 2028 é a
// alíquota de referência fixada pelo Senado menos 0,1 ponto (art. 347): a de
// 2027 foi fixada em 10,5% (aprovada em 09/12/2026), então vale 10,4%. A de
// 2028 ainda não existe — só se a empresa cadastrar.
//
// O tratamento do item (CST, cClassTrib, redução) vem da tabela oficial de
// classificação tributária: CST sem exigência de tributo (isenção, imunidade,
// não incidência) leva só os códigos, sem o grupo de valores; CST com redução
// aplica o percentual de redução sobre a alíquota.
package reforma

import (
	"fmt"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"

	"github.com/shopspring/decimal"
)

// Aliquotas do IBS (estadual e municipal) e da CBS, em %.
type Aliquotas struct {
	IBSUF, IBSMun, CBS decimal.Decimal
	// Fonte diz de onde vieram: "LEI" ou "EMPRESA".
	Fonte string
}

const (
	FonteLei     = "LEI"
	FonteEmpresa = "EMPRESA"
)

// CBSReferencia2027 é a alíquota de referência da CBS de 2027 fixada pelo
// Senado (art. 353; aprovada em 09/12/2026). A cobrada é ela menos 0,1 ponto.
var CBSReferencia2027 = decimal.RequireFromString("10.5")

// FundamentoLei descreve de onde vêm as alíquotas que o sistema assume sem
// cadastro da empresa.
func FundamentoLei(ano int) string {
	switch ano {
	case 2026:
		return "LC 214/2025, arts. 343 e 346"
	case 2027:
		return "LC 214/2025, arts. 344 e 347; CBS de referência de 10,5% fixada pelo Senado (09/12/2026) menos 0,1 ponto"
	case 2028:
		return "LC 214/2025, art. 344"
	}
	return ""
}

// AliquotasDaLei devolve o que a LC 214/2025 (e a resolução do Senado de 2027)
// fixa para o ano. A CBS volta nil quando ainda não há número publicado
// (2028), e ok é falso fora da transição coberta (2026 a 2028).
func AliquotasDaLei(ano int) (ibsUF, ibsMun decimal.Decimal, cbs *decimal.Decimal, ok bool) {
	switch {
	case ano == 2026:
		c := decimal.RequireFromString("0.9")
		return decimal.RequireFromString("0.1"), decimal.Zero, &c, true
	case ano == 2027:
		c := CBSReferencia2027.Sub(decimal.RequireFromString("0.1"))
		return decimal.RequireFromString("0.05"), decimal.RequireFromString("0.05"), &c, true
	case ano == 2028:
		return decimal.RequireFromString("0.05"), decimal.RequireFromString("0.05"), nil, true
	}
	return decimal.Zero, decimal.Zero, nil, false
}

// ResolverAliquotas: o cadastro da empresa prevalece; sem ele, a lei. Sem CBS
// conhecida a nota não sai — melhor recusar antes da SEFAZ do que transmitir
// tributo com alíquota errada.
func ResolverAliquotas(ano int, cadastro *Aliquotas) (Aliquotas, error) {
	if cadastro != nil {
		a := *cadastro
		a.Fonte = FonteEmpresa
		return a, nil
	}
	ibsUF, ibsMun, cbs, ok := AliquotasDaLei(ano)
	if !ok {
		return Aliquotas{}, domainerr.NewValidation(fmt.Sprintf(
			"alíquotas de IBS/CBS de %d não cadastradas: informe-as em Reforma Tributária › Alíquotas", ano))
	}
	if cbs == nil {
		return Aliquotas{}, domainerr.NewValidation(fmt.Sprintf(
			"a alíquota da CBS de %d não está cadastrada: ela é a alíquota de referência fixada pela União menos 0,1 ponto (LC 214/2025, art. 347) — informe-a em Reforma Tributária › Alíquotas", ano))
	}
	return Aliquotas{IBSUF: ibsUF, IBSMun: ibsMun, CBS: *cbs, Fonte: FonteLei}, nil
}

// Classificacao é a linha da tabela oficial que trata o item.
type Classificacao struct {
	ClassTrib, CST  string
	ExigeTributacao bool
	// Percentuais de redução da alíquota (0 a 100) do IBS e da CBS.
	PercReducaoIBS, PercReducaoCBS decimal.Decimal
}

// CSTPadrao e ClassTribPadrao: tributação integral (CST 000, cClassTrib 000001),
// o caso geral da venda e da devolução de mercadoria.
const (
	CSTPadrao       = "000"
	ClassTribPadrao = "000001"
)

// ClassificacaoPadrao é a tributação integral, sem redução.
func ClassificacaoPadrao() Classificacao {
	return Classificacao{ClassTrib: ClassTribPadrao, CST: CSTPadrao, ExigeTributacao: true}
}

// Origem do cClassTrib aplicado ao item, na ordem de precedência.
const (
	OrigemItem          = "ITEM_DA_NOTA"
	OrigemCFOP          = "CFOP"
	OrigemClassificacao = "CLASSIFICACAO_FISCAL"
	OrigemPadrao        = "PADRAO"
	// OrigemEspelho: devolução — o cClassTrib da linha da nota devolvida (NT 2026.005, 2.4).
	OrigemEspelho = "ESPELHO"
)

// EscolherClassTrib aplica a precedência: o que foi dito na linha da nota vale
// mais que o padrão da operação (CFOP), que vale mais que o do produto
// (classificação fiscal). Sem nenhum, a tributação integral. Bonificação,
// transferência e exportação são decididas pela operação, por isso o CFOP vence
// o produto.
func EscolherClassTrib(doItem, doCFOP, daClassificacao string) (string, string) {
	switch {
	case doItem != "":
		return doItem, OrigemItem
	case doCFOP != "":
		return doCFOP, OrigemCFOP
	case daClassificacao != "":
		return daClassificacao, OrigemClassificacao
	}
	return ClassTribPadrao, OrigemPadrao
}

// Tributo é o IBS estadual, o IBS municipal ou a CBS de um item.
type Tributo struct {
	Aliquota, PercReducao, AliquotaEfetiva, Valor decimal.Decimal
}

// Grupo é o IBS/CBS calculado de um item.
type Grupo struct {
	CST, ClassTrib string
	// ComValores falso: CST sem exigência de tributo — vão só os códigos.
	ComValores         bool
	Base               decimal.Decimal
	IBSUF, IBSMun, CBS Tributo
	IBS                decimal.Decimal
	ComReducao         bool
	FonteAliquotas     string
	// Gov: gTribCompraGov (venda a ente governamental), nil fora dela.
	Gov *TributosCompraGov
}

// ComposicaoBase são os valores do item que formam a base do IBS/CBS.
//
// A base é o valor da operação (LC 214/2025, art. 12): produto, frete,
// seguro, outras despesas e imposto de importação, menos o desconto
// incondicional (§ 2º, III). De 2026 a 2032 o ICMS, o ISS, o PIS e a COFINS
// incidentes na operação não a integram (§ 2º, V) — inclusive o ICMS da
// partilha (DIFAL) e o FCP. O IPI fica de fora (§ 2º, II), e o ICMS-ST também,
// porque não compõe o valor do produto. É a composição da antiga regra de
// validação UB16-10 da NT 2025.002 (vProd + vServ + vFrete + vSeg + vOutro +
// vII − vDesc − vPIS − vCOFINS − vICMS − vICMSUFDest − vFCP − vFCPUFDest −
// vICMSMono − vISSQN).
//
// ICMS é o DESTACADO (vICMS da nota): no CST 51 é o da operação menos o
// diferido.
type ComposicaoBase struct {
	Produto, Frete, Seguro, Outras, ImpostoImportacao, Desconto decimal.Decimal
	ICMS, ICMSUFDest, FCP, FCPUFDest, ISS                       decimal.Decimal
	PIS, COFINS                                                 decimal.Decimal
}

// Base devolve a base do IBS/CBS, nunca negativa, em centavos.
func (c ComposicaoBase) Base() decimal.Decimal {
	b := c.Produto.Add(c.Frete).Add(c.Seguro).Add(c.Outras).Add(c.ImpostoImportacao).Sub(c.Desconto).
		Sub(c.ICMS).Sub(c.ICMSUFDest).Sub(c.FCP).Sub(c.FCPUFDest).Sub(c.ISS).Sub(c.PIS).Sub(c.COFINS)
	if b.IsNegative() {
		return decimal.Zero
	}
	return b.Round(2)
}

// Calcular monta o grupo do item sobre a composição da base.
func Calcular(a Aliquotas, c Classificacao, comp ComposicaoBase) Grupo {
	g := Grupo{CST: c.CST, ClassTrib: c.ClassTrib, FonteAliquotas: a.Fonte}
	if !c.ExigeTributacao {
		return g
	}
	g.ComValores = true
	g.Base = comp.Base()
	g.ComReducao = c.PercReducaoIBS.IsPositive() || c.PercReducaoCBS.IsPositive()
	g.IBSUF = tributo(g.Base, a.IBSUF, c.PercReducaoIBS)
	g.IBSMun = tributo(g.Base, a.IBSMun, c.PercReducaoIBS)
	g.CBS = tributo(g.Base, a.CBS, c.PercReducaoCBS)
	g.IBS = g.IBSUF.Valor.Add(g.IBSMun.Valor)
	return g
}

var cem = decimal.NewFromInt(100)

func tributo(base, aliquota, reducao decimal.Decimal) Tributo {
	efetiva := aliquota.Mul(cem.Sub(reducao)).Div(cem).Round(4)
	return Tributo{Aliquota: aliquota, PercReducao: reducao, AliquotaEfetiva: efetiva,
		Valor: base.Mul(efetiva).Div(cem).Round(2)}
}
