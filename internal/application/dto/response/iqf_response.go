package response

import (
	"time"

	"github.com/shopspring/decimal"
)

// Notas de 0 a 100 (indicadores percentuais: float de propósito). nil é
// "não avaliado".

type IQFCriterios struct {
	PesoPrazo          float64 `json:"peso_prazo"`
	PesoQuantidade     float64 `json:"peso_quantidade"`
	PesoQualidade      float64 `json:"peso_qualidade"`
	PesoPreco          float64 `json:"peso_preco"`
	PesoDocumentacao   float64 `json:"peso_documentacao"`
	PesoComercial      float64 `json:"peso_comercial"`
	PesoAtendimento    float64 `json:"peso_atendimento"`
	ToleranciaDias     int     `json:"tolerancia_atraso_dias"`
	PontosPorDia       float64 `json:"pontos_por_dia_atraso"`
	PontosPorPctPreco  float64 `json:"pontos_por_pct_preco"`
	PenalidadeRNC      float64 `json:"penalidade_rnc"`
	FaixaA             float64 `json:"faixa_a"`
	FaixaB             float64 `json:"faixa_b"`
	FaixaC             float64 `json:"faixa_c"`
	JanelaMeses        int     `json:"janela_meses"`
	MinimoRecebimentos int     `json:"minimo_recebimentos"`
	PonderarPorValor   bool    `json:"ponderar_por_valor"`
	DecaimentoMensal   float64 `json:"decaimento_mensal"`
	EfeitoAvisoB       bool    `json:"efeito_aviso_b"`
	EfeitoAutorizacaoC bool    `json:"efeito_autorizacao_c"`
	EfeitoBloqueioD    bool    `json:"efeito_bloqueio_d"`
}

type IQFNota struct {
	Valor     *float64 `json:"valor"`
	Motivo    string   `json:"motivo,omitempty"`
	Corrigida bool     `json:"corrigida,omitempty"`
}

// IQFChecklist: a resposta do checklist de atendimento do recebimento.
type IQFChecklist struct {
	Embalagem     bool   `json:"embalagem"`
	Identificacao bool   `json:"identificacao"`
	Agendamento   bool   `json:"agendamento"`
	Observacao    string `json:"observacao,omitempty"`
}

type IQFRecebimento struct {
	// Recebimento: a chave do evento (NF:<id>, PC:<pedido>:<µs>, DV:<id>), usada
	// na correção. Tipo: NOTA, RECEBIMENTO (físico pelo pedido) ou DIVERGENCIA
	// (da doca). Documento: o rótulo para a tela.
	Recebimento   string        `json:"recebimento"`
	Tipo          string        `json:"tipo"`
	Documento     string        `json:"documento"`
	PedidoCode    int64         `json:"purchase_order_code,omitempty"`
	FiscalEntryID int64         `json:"fiscal_entry_id,omitempty"`
	NumeroNF      int64         `json:"numero_nf"`
	Serie         string        `json:"serie"`
	DataEntrada   string        `json:"data_entrada"`
	Prometida     *string       `json:"data_prometida,omitempty"`
	DiasAtraso    int           `json:"dias_atraso"`
	Valor         float64       `json:"valor"`
	Prazo         IQFNota       `json:"prazo"`
	Quantidade    IQFNota       `json:"quantidade"`
	Qualidade     IQFNota       `json:"qualidade"`
	Preco         IQFNota       `json:"preco"`
	Documentacao  IQFNota       `json:"documentacao"`
	Atendimento   IQFNota       `json:"atendimento"`
	Checklist     *IQFChecklist `json:"checklist,omitempty"`
	Nota          *float64      `json:"nota"`
}

type IQFResumo struct {
	Recebimentos int      `json:"recebimentos"`
	Divergencias int      `json:"divergencias"`
	Prazo        *float64 `json:"prazo"`
	Quantidade   *float64 `json:"quantidade"`
	Qualidade    *float64 `json:"qualidade"`
	Preco        *float64 `json:"preco"`
	Documentacao *float64 `json:"documentacao"`
	Comercial    *float64 `json:"comercial,omitempty"`
	Atendimento  *float64 `json:"atendimento,omitempty"`
	RNC          int      `json:"rnc"`
	IQF          *float64 `json:"iqf"`
	// Classe A (aprovado), B (aprovado com ressalva), C (restrito), D
	// (bloqueado/reprovado); vazia sem recebimento ou em avaliação.
	Classe      string `json:"classe"`
	Situacao    string `json:"situacao"`
	EmAvaliacao bool   `json:"em_avaliacao,omitempty"`
}

type IQFMes struct {
	Mes string `json:"mes"`
	IQFResumo
}

// IQFFornecedor é a ficha do fornecedor no período.
type IQFFornecedor struct {
	SupplierCode int64            `json:"supplier_code"`
	SupplierName string           `json:"supplier_name"`
	De           string           `json:"de"`
	Ate          string           `json:"ate"`
	Resumo       IQFResumo        `json:"resumo"`
	Recebimentos []IQFRecebimento `json:"recebimentos"`
	Meses        []IQFMes         `json:"meses"`
	Criterios    IQFCriterios     `json:"criterios"`
}

// IQFDoFornecedor é o IQF de um fornecedor numa lista (VSUP0130, VSUP0500).
type IQFDoFornecedor struct {
	SupplierCode int64 `json:"supplier_code"`
	IQFResumo
}

// IQFRankingLinha: um fornecedor no painel da VAVF0300. Tendencia é o IQF dos
// últimos 3 meses menos o do período (positivo = melhorando); nil sem dado.
type IQFRankingLinha struct {
	Posicao      int      `json:"posicao"`
	SupplierCode int64    `json:"supplier_code"`
	SupplierName string   `json:"supplier_name"`
	Tendencia    *float64 `json:"tendencia"`
	IQFResumo
}

// IQFRanking: o painel dos fornecedores com recebimento no período.
type IQFRanking struct {
	De        string            `json:"de"`
	Ate       string            `json:"ate"`
	PorClasse map[string]int    `json:"por_classe"`
	Linhas    []IQFRankingLinha `json:"linhas"`
	Criterios IQFCriterios      `json:"criterios"`
}

// IQFRegistro: quem fez e quando.
type IQFRegistro struct {
	Usuario string    `json:"usuario"`
	Em      time.Time `json:"em"`
}

// IQFDetalheRecebimento: o recebimento aberto na VAVF0300 — o que chegou, a
// avaliação de cada critério com o motivo, a inspeção, a divergência da doca e
// a trilha de quem corrigiu ou respondeu o checklist. Quantidades e valores
// vão como decimal (texto).
type IQFDetalheRecebimento struct {
	Avaliacao    IQFRecebimento        `json:"avaliacao"`
	SupplierCode int64                 `json:"supplier_code"`
	SupplierName string                `json:"supplier_name"`
	PedidoNumero string                `json:"pedido_numero,omitempty"`
	Modelo       string                `json:"modelo,omitempty"`
	ChaveAcesso  string                `json:"chave_acesso,omitempty"`
	Emissao      *string               `json:"data_emissao,omitempty"`
	TemXML       bool                  `json:"tem_xml"`
	Lancamento   IQFRegistro           `json:"lancamento"`
	Aprovacao    *IQFRegistro          `json:"aprovacao,omitempty"`
	Itens        []IQFItemRecebido     `json:"itens"`
	Inspecoes    []IQFInspecao         `json:"inspecoes"`
	Divergencia  *IQFDivergenciaDaDoca `json:"divergencia,omitempty"`
	Trilha       []IQFEventoDaTrilha   `json:"trilha"`
}

type IQFItemRecebido struct {
	ItemCode         int64            `json:"item_code"`
	Descricao        string           `json:"descricao"`
	Mascara          string           `json:"mascara,omitempty"`
	Quantidade       decimal.Decimal  `json:"quantidade"`
	Unidade          string           `json:"unidade,omitempty"`
	PrecoNota        *decimal.Decimal `json:"preco_nota,omitempty"`
	RecebidoAntes    decimal.Decimal  `json:"recebido_antes"`
	PedidoLinha      int64            `json:"pedido_linha,omitempty"`
	LinhaPresumida   bool             `json:"linha_presumida,omitempty"`
	QtdPedida        *decimal.Decimal `json:"qtd_pedida,omitempty"`
	UnidadePedido    string           `json:"unidade_pedido,omitempty"`
	PrecoPedido      *decimal.Decimal `json:"preco_pedido,omitempty"`
	Prometida        *string          `json:"data_prometida,omitempty"`
	ToleranciaPct    decimal.Decimal  `json:"tolerancia_pct"`
	Lote             string           `json:"lote,omitempty"`
	Certificado      string           `json:"certificado,omitempty"`
	ExigeCertificado bool             `json:"exige_certificado"`
	Almoxarifado     int64            `json:"almoxarifado,omitempty"`
}

type IQFInspecao struct {
	Numero      string          `json:"numero"`
	Situacao    string          `json:"situacao"`
	ItemCode    int64           `json:"item_code"`
	Lote        string          `json:"lote,omitempty"`
	Quantidade  decimal.Decimal `json:"quantidade"`
	Inspetor    string          `json:"inspetor,omitempty"`
	Decisao     string          `json:"decisao,omitempty"`
	Aceita      decimal.Decimal `json:"aceita"`
	Retrabalho  decimal.Decimal `json:"retrabalho"`
	Rejeitada   decimal.Decimal `json:"rejeitada"`
	Sucata      decimal.Decimal `json:"sucata"`
	Amostragem  *bool           `json:"aceito_amostragem,omitempty"`
	AfetaIQF    *bool           `json:"afeta_iqf,omitempty"`
	Motivo      string          `json:"motivo,omitempty"`
	DecididaPor *IQFRegistro    `json:"decidida_por,omitempty"`
}

type IQFDivergenciaDaDoca struct {
	Aviso         string           `json:"aviso,omitempty"`
	Tipo          string           `json:"tipo"`
	ItemCode      int64            `json:"item_code,omitempty"`
	Descricao     string           `json:"descricao,omitempty"`
	Esperada      *decimal.Decimal `json:"esperada,omitempty"`
	Real          *decimal.Decimal `json:"real,omitempty"`
	PrecoEsperado *decimal.Decimal `json:"preco_esperado,omitempty"`
	PrecoReal     *decimal.Decimal `json:"preco_real,omitempty"`
	Resolucao     string           `json:"resolucao,omitempty"`
	ResolvidaEm   *time.Time       `json:"resolvida_em,omitempty"`
	Observacao    string           `json:"observacao,omitempty"`
}

type IQFEventoDaTrilha struct {
	Acao          string           `json:"acao"`
	Criterio      string           `json:"criterio,omitempty"`
	Nota          *decimal.Decimal `json:"nota,omitempty"`
	Motivo        string           `json:"motivo,omitempty"`
	Embalagem     *bool            `json:"embalagem,omitempty"`
	Identificacao *bool            `json:"identificacao,omitempty"`
	Agendamento   *bool            `json:"agendamento,omitempty"`
	IQFRegistro
}
