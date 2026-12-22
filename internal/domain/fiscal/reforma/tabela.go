package reforma

import (
	"fmt"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// ClassificacaoOficial é uma linha da tabela nacional de classificação
// tributária do IBS/CBS (cClassTrib), com o CST a que pertence.
type ClassificacaoOficial struct {
	Classificacao
	CSTDescricao      string
	Descricao         string
	ReducaoAliquota   bool
	Diferimento       bool
	TipoAliquota      int
	TributacaoRegular bool
	AceitaNFe         bool
	VigenciaInicio    time.Time
	VigenciaFim       *time.Time
	URLLegislacao     *string
	VersaoTabela      string
}

// cstsSuportados são os CST cujo grupo o emissor monta por completo: o grupo
// padrão (gIBSCBS), a redução de alíquota (gRed) ou nenhum grupo de valores. Os
// demais exigem grupos que o emissor ainda não preenche (IT 2025.002, tabela
// CST: ind_gDif, ind_gIBSCBSMono, ind_gTransfCred, ind_gAjusteCompet,
// ind_gCredPresIBSZFM, ind_RedutorBC, alíquota fixa) — a nota sairia
// incompleta e a SEFAZ rejeitaria.
var cstsSuportados = map[string]bool{"000": true, "010": true, "011": true, "200": true, "400": true, "410": true, "550": true}

// CSTSuportadoNaEmissao diz se o emissor monta o grupo do CST.
func CSTSuportadoNaEmissao(cst string) bool { return cstsSuportados[cst] }

// SuportadaNaEmissao: o emissor monta todos os grupos que a classificação exige.
// Com tributação regular (ind_gTribRegular da IT 2025.002: as 550xxx e as
// 200022/200024), o gTribRegular é obrigatório (Focus, "IBS e CBS", CST 200 e
// 550) e o emissor ainda não o preenche — nem há exemplo oficial do conteúdo.
func (c ClassificacaoOficial) SuportadaNaEmissao() bool {
	return CSTSuportadoNaEmissao(c.CST) && !c.TributacaoRegular
}

// MotivoNaoSuportada explica por que a classificação não pode ir na nota.
func (c ClassificacaoOficial) MotivoNaoSuportada() string {
	if c.TributacaoRegular {
		return fmt.Sprintf("o cClassTrib %s exige o grupo de tributação regular (gTribRegular), que a emissão ainda não preenche: use outra classificação ou fale com o suporte", c.ClassTrib)
	}
	return fmt.Sprintf("o CST %s (%s) exige grupos do IBS/CBS que a emissão ainda não preenche (diferimento, monofásico, crédito, ajuste ou alíquota fixa): use um cClassTrib de CST 000, 010, 011, 200, 400 ou 410", c.CST, c.CSTDescricao)
}

// ValidarParaNFe recusa a classificação que a SEFAZ rejeitaria na NF-e da data:
// fora da vigência, não admitida no modelo 55 ou com grupo que o emissor não monta.
func (c ClassificacaoOficial) ValidarParaNFe(emissao time.Time) error {
	if !c.AceitaNFe {
		return domainerr.NewValidation(fmt.Sprintf("o cClassTrib %s (%s) não é admitido na NF-e", c.ClassTrib, c.Descricao))
	}
	if !c.SuportadaNaEmissao() {
		return domainerr.NewValidation(c.MotivoNaoSuportada())
	}
	return c.ValidarVigencia(emissao)
}

// ValidarParaOutroDocumento: CT-e e demais documentos que não são NF-e — o
// grupo precisa ser montável e a classificação vigente; "aceita NF-e" não conta.
func (c ClassificacaoOficial) ValidarParaOutroDocumento(emissao time.Time) error {
	if !c.SuportadaNaEmissao() {
		return domainerr.NewValidation(c.MotivoNaoSuportada())
	}
	return c.ValidarVigencia(emissao)
}

// ValidarVigencia recusa a classificação fora da vigência na data de emissão
// (vale para qualquer documento: NF-e, NFS-e, CT-e).
func (c ClassificacaoOficial) ValidarVigencia(emissao time.Time) error {
	dia := emissao.Truncate(24 * time.Hour)
	if dia.Before(c.VigenciaInicio) {
		return domainerr.NewValidation(fmt.Sprintf("o cClassTrib %s só vale a partir de %s", c.ClassTrib, c.VigenciaInicio.Format("02/01/2006")))
	}
	if c.VigenciaFim != nil && dia.After(*c.VigenciaFim) {
		return domainerr.NewValidation(fmt.Sprintf("o cClassTrib %s deixou de valer em %s", c.ClassTrib, c.VigenciaFim.Format("02/01/2006")))
	}
	return nil
}

// AliquotasCadastradas são as alíquotas que a empresa gravou para um ano.
type AliquotasCadastradas struct {
	Ano        int
	Aliquotas  Aliquotas
	Fundamento string
	UpdatedAt  time.Time
	UpdatedBy  uuid.UUID
}

// ValidarCadastro: percentuais entre 0 e 100 e fundamento informado (a
// alíquota da CBS de 2027 é ato da União; quem cadastra diz qual).
func ValidarCadastro(ano int, a Aliquotas, fundamento string) error {
	if ano < 2026 || ano > 2100 {
		return domainerr.NewValidation("o ano das alíquotas vai de 2026 em diante")
	}
	cem := decimal.NewFromInt(100)
	for nome, v := range map[string]decimal.Decimal{"IBS estadual": a.IBSUF, "IBS municipal": a.IBSMun, "CBS": a.CBS} {
		if v.IsNegative() || !v.LessThan(cem) {
			return domainerr.NewValidation(fmt.Sprintf("a alíquota do %s deve ficar entre 0 e 100%%", nome))
		}
	}
	if len([]rune(fundamento)) < 3 {
		return domainerr.NewValidation("informe o fundamento das alíquotas (lei, resolução ou ato que as fixou)")
	}
	return nil
}

// CFOPClassificacao é o cClassTrib padrão de um CFOP na empresa.
type CFOPClassificacao struct {
	CFOP       string
	ClassTrib  string
	Descricao  string
	Observacao *string
	UpdatedAt  time.Time
	UpdatedBy  uuid.UUID
}

// Candidatos são os cClassTrib que podem tratar uma linha da nota, um por
// origem; vazio quando a origem não informa.
type Candidatos struct {
	DoItem, DoCFOP, DaClassificacao string
	// Espelho e AnoOrigem: na devolução, o cClassTrib que a linha da nota
	// devolvida levou e o ano dessa nota (as alíquotas do espelho).
	Espelho   string
	AnoOrigem int
	// CreditoOrigem: na devolução de compra, o IBS+CBS que a linha de entrada
	// creditou, proporcional à quantidade devolvida (nil sem nota de entrada).
	CreditoOrigem *decimal.Decimal
}

// LinhaCandidata é uma linha de operação ainda sem nota (pedido, orçamento,
// simulação, nota em criação): o cClassTrib vem do CFOP e da classificação
// fiscal do item vigente na data.
type LinhaCandidata struct {
	ItemCode  *int64
	NCM, CFOP string
}

// RetratoItem é o grupo IBS/CBS transmitido em uma linha da nota.
type RetratoItem struct {
	ItemID int64
	Origem string
	Grupo  Grupo
}

// Modo de convivência dos dois modelos na NF-e de saída da empresa.
type Modo string

const (
	// ModoAutomatico: modelo atual + grupo IBS/CBS do regime normal (padrão).
	ModoAutomatico Modo = "AUTOMATICO"
	// ModoSomenteAtual: só o modelo atual (ICMS, IPI, PIS/COFINS), sem o grupo.
	// Vale só para documento emitido até 28/02/2027 (Modo.DesligaGrupoEm).
	ModoSomenteAtual Modo = "SOMENTE_ATUAL"
)

// Cobranca diz como o preço de venda trata o IBS/CBS a partir de 2027. Na
// NF-e ele é sempre "por fora" (vItem e vNFTot somam IBS e CBS — NT
// 2026.008); a escolha é da formação do preço:
//   - CobrancaPorFora: o preço negociado é o valor do produto (vProd) e o
//     cliente paga preço + IBS + CBS.
//   - CobrancaEmbutida: o preço negociado já contém o IBS/CBS; a nota tira o
//     tributo do preço (vProd = preço − IBS − CBS) e o cliente paga o
//     negociado.
type Cobranca string

const (
	CobrancaPorFora  Cobranca = "POR_FORA"
	CobrancaEmbutida Cobranca = "EMBUTIDO"
)

// Parametros é o modo da empresa e quem o definiu.
type Parametros struct {
	// Cobranca: vazio = POR_FORA.
	Cobranca Cobranca
	Modo     Modo
	Motivo   *string
	// Simples: só vale para empresa optante do Simples Nacional.
	Simples   ParametrosSimples
	UpdatedAt *time.Time
	UpdatedBy *uuid.UUID
}
