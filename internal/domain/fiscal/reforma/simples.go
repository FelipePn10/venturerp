package reforma

import (
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

// Simples Nacional na NF-e a partir de 2027 (NT 2026.005).
//
// Sem a opção pelo regime regular do IBS/CBS, cada item leva o código de
// atividade (cAtivSN) e a composição do IBS e da CBS recolhidos no DAS
// (gTribSN: alíquota efetiva e valor), sem o grupo de valores do regime
// regular (gIBSCBS) — e esse valor não soma no total da nota, porque já está
// no preço. Com a opção, a nota leva tpRegimeIBSCBS = 1, o cAtivSN e os grupos
// normais, como uma empresa do regime normal.

// AtividadeNaoTributavel: cAtivSN da operação não tributável (remessa,
// retorno, linha cujo CST não exige o IBS/CBS).
const AtividadeNaoTributavel = "90"

// AtividadePadrao: revenda ou venda de industrializado pelo contribuinte,
// Anexo I — a de quase toda metalúrgica e moveleira do Simples.
const AtividadePadrao = "01"

// SimplesObrigatorioDesde: a NF-e do Simples passa a exigir o IBS/CBS
// (Ato Conjunto RFB/CGIBS nº 7/2026, § 1º, II). Antes é opcional.
var SimplesObrigatorioDesde = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)

// ParametrosSimples: o que a empresa do Simples informa (VFIS0670). As
// alíquotas efetivas são em % e vêm do cálculo do DAS do mês (contador).
type ParametrosSimples struct {
	AliqIBS, AliqCBS *decimal.Decimal
	// Atividade: cAtivSN das linhas tributadas (01 a 04); vazio = 01.
	Atividade     string
	RegimeRegular bool
}

// Pronto: dá para emitir com o IBS/CBS do Simples.
func (p ParametrosSimples) Pronto() bool {
	return p.RegimeRegular || (p.AliqIBS != nil && p.AliqCBS != nil)
}

// ConferirParaEmissao recusa, a partir de 01/03/2027, a nota do Simples sem
// a alíquota efetiva: a SEFAZ exige o gTribSN e o valor iria zerado.
func (p ParametrosSimples) ConferirParaEmissao(emissao time.Time) error {
	if p.Pronto() || emissao.Before(SimplesObrigatorioDesde) {
		return nil
	}
	return errors.New("a partir de 01/03/2027 a NF-e do Simples Nacional exige o IBS e a CBS do DAS: cadastre as alíquotas efetivas na tela da reforma tributária (VFIS0670)")
}

// GrupoSimples é o cAtivSN e o gTribSN de um item.
type GrupoSimples struct {
	Atividade string
	// ComValores falso: linha não tributável — vai só o cAtivSN 90.
	ComValores   bool
	Base         decimal.Decimal
	AliqIBS, IBS decimal.Decimal
	AliqCBS, CBS decimal.Decimal
}

// CalcularSimples aplica a alíquota efetiva do DAS sobre a base da reforma.
// A redução da classificação não se aplica: a alíquota já é a efetiva.
func CalcularSimples(p ParametrosSimples, c Classificacao, comp ComposicaoBase) GrupoSimples {
	if !c.ExigeTributacao {
		return GrupoSimples{Atividade: AtividadeNaoTributavel}
	}
	g := GrupoSimples{Atividade: p.Atividade, ComValores: true, Base: comp.Base()}
	if g.Atividade == "" {
		g.Atividade = AtividadePadrao
	}
	if p.AliqIBS != nil {
		g.AliqIBS = *p.AliqIBS
	}
	if p.AliqCBS != nil {
		g.AliqCBS = *p.AliqCBS
	}
	g.IBS = g.Base.Mul(g.AliqIBS).Div(cem).Round(2)
	g.CBS = g.Base.Mul(g.AliqCBS).Div(cem).Round(2)
	return g
}
