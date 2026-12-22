package reforma

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

// Ente governamental comprador (tpEnteGov da NT 2025.002, grupo BB). A Focus
// aceita 1 a 4 (consórcio público e Comitê Gestor ficam de fora).
const (
	EnteUniao     = 1
	EnteEstado    = 2
	EnteDF        = 3
	EnteMunicipio = 4
)

// OperacaoGovFornecimento: tpOperGov 1, fornecimento com pagamento posterior —
// a venda comum. Os outros tipos (recebimento do pagamento) exigem uma nota no
// recebimento referenciando a anterior e não são emitidos.
const OperacaoGovFornecimento = 1

// CompraGov é o grupo gCompraGov da nota: ente do cliente e o redutor do ano
// (percentual de redução da alíquota nas compras governamentais, art. 370).
type CompraGov struct {
	Ente    int
	Redutor decimal.Decimal
}

// TributosCompraGov é o gTribCompraGov do item: o que seria devido a cada ente
// sem o art. 473 (com a redução do cClassTrib e o redutor).
type TributosCompraGov struct {
	IBSUF, IBSMun, CBS Tributo
}

// NomeDoEnte para mensagens e tela.
func NomeDoEnte(ente int) string {
	switch ente {
	case EnteUniao:
		return "União"
	case EnteEstado:
		return "Estado"
	case EnteDF:
		return "Distrito Federal"
	case EnteMunicipio:
		return "Município"
	}
	return fmt.Sprintf("ente %d", ente)
}

// CalcularCompraGov monta o grupo do item vendido a ente governamental em
// 2027–2028: o IBS/CBS vai todo para o ente comprador (art. 473 da LC 214/2025)
// — União: tudo na CBS (UB56-20 exc. 6); Estado/DF: o IBS todo na UF (UB18-20);
// Município: o IBS todo no município (UB37-20) — e cada alíquota efetiva leva o
// redutor: p × (1 − pRedAliq) × (1 − pRedutor) (UB28-10). O gRed vai sempre
// (UB26-20). De 2029 em diante a distribuição muda e a venda é recusada.
func CalcularCompraGov(a Aliquotas, c Classificacao, comp ComposicaoBase, g CompraGov, emissao time.Time) (Grupo, error) {
	if err := g.Validar(emissao); err != nil {
		return Grupo{}, err
	}
	return g.calcular(a, c, comp), nil
}

// Validar recusa o que a SEFAZ rejeitaria: ente fora de 1–4, emissão fora de
// 2027–2028 (outra distribuição) e redutor do ano não cadastrado.
func (g CompraGov) Validar(emissao time.Time) error {
	if g.Ente < EnteUniao || g.Ente > EnteMunicipio {
		return domainerr.NewValidation(fmt.Sprintf("ente governamental %d inválido: use 1 União, 2 Estado, 3 Distrito Federal ou 4 Município", g.Ente))
	}
	if ano := emissao.Year(); ano < 2027 || ano > 2028 {
		return domainerr.NewValidation(fmt.Sprintf(
			"venda a ente governamental (%s) em %d: o sistema calcula a compra governamental de 2027 e 2028; a de %d tem outra distribuição entre os entes e ainda não é emitida",
			NomeDoEnte(g.Ente), ano, ano))
	}
	if !g.Redutor.IsPositive() || g.Redutor.GreaterThanOrEqual(cem) {
		return domainerr.NewValidation(fmt.Sprintf(
			"venda a ente governamental (%s): falta o redutor das compras governamentais de %d (VFIS0670 — Reforma Tributária, alíquotas do ano)", NomeDoEnte(g.Ente), emissao.Year()))
	}
	return nil
}

func (g CompraGov) calcular(a Aliquotas, c Classificacao, comp ComposicaoBase) Grupo {
	grupo := Grupo{CST: c.CST, ClassTrib: c.ClassTrib, FonteAliquotas: a.Fonte}
	if !c.ExigeTributacao {
		return grupo
	}
	grupo.ComValores, grupo.ComReducao = true, true
	grupo.Base = comp.Base()
	gov := TributosCompraGov{
		IBSUF:  tributoGov(grupo.Base, a.IBSUF, c.PercReducaoIBS, g.Redutor),
		IBSMun: tributoGov(grupo.Base, a.IBSMun, c.PercReducaoIBS, g.Redutor),
		CBS:    tributoGov(grupo.Base, a.CBS, c.PercReducaoCBS, g.Redutor),
	}
	zero := func(red decimal.Decimal) Tributo { return Tributo{PercReducao: red} }
	// O tributo que recebe as alíquotas dos outros entes é a SOMA das parcelas do
	// gTribCompraGov (alíquota efetiva e valor): recalcular sobre a alíquota somada
	// arredonda diferente e estoura a tolerância de 0,04 da UB82a-20.
	soma := func(red decimal.Decimal, ts ...Tributo) Tributo {
		t := Tributo{PercReducao: red}
		for _, x := range ts {
			t.Aliquota, t.AliquotaEfetiva, t.Valor = t.Aliquota.Add(x.Aliquota), t.AliquotaEfetiva.Add(x.AliquotaEfetiva), t.Valor.Add(x.Valor)
		}
		return t
	}
	switch g.Ente {
	case EnteUniao:
		grupo.IBSUF, grupo.IBSMun = zero(c.PercReducaoIBS), zero(c.PercReducaoIBS)
		grupo.CBS = soma(c.PercReducaoCBS, gov.IBSUF, gov.IBSMun, gov.CBS)
	case EnteEstado, EnteDF:
		grupo.IBSUF = soma(c.PercReducaoIBS, gov.IBSUF, gov.IBSMun)
		grupo.IBSMun = zero(c.PercReducaoIBS)
		grupo.CBS = gov.CBS
	case EnteMunicipio:
		grupo.IBSUF = zero(c.PercReducaoIBS)
		grupo.IBSMun = soma(c.PercReducaoIBS, gov.IBSUF, gov.IBSMun)
		grupo.CBS = gov.CBS
	}
	grupo.IBS = grupo.IBSUF.Valor.Add(grupo.IBSMun.Valor)
	grupo.Gov = &gov
	return grupo
}

func tributoGov(base, aliquota, reducao, redutor decimal.Decimal) Tributo {
	efetiva := aliquota.Mul(cem.Sub(reducao)).Div(cem).Mul(cem.Sub(redutor)).Div(cem).Round(4)
	return Tributo{Aliquota: aliquota, PercReducao: reducao, AliquotaEfetiva: efetiva, Valor: base.Mul(efetiva).Div(cem).Round(2)}
}

// CalcularValidada monta o grupo de uma compra governamental já validada
// (Validar na resolução da nota).
func (g CompraGov) CalcularValidada(a Aliquotas, c Classificacao, comp ComposicaoBase) Grupo {
	return g.calcular(a, c, comp)
}

// ClienteEnte é o cliente da empresa marcado como ente governamental.
type ClienteEnte struct {
	Code int64
	Nome string
	Ente int
}

// RedutorDoAno é o pRedutor cadastrado para o ano.
type RedutorDoAno struct {
	Ano          int
	Redutor      decimal.Decimal
	Observacao   *string
	AtualizadoEm time.Time
}
