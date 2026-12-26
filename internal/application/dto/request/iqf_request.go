package request

type IQFCriteriosDTO struct {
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

// IQFCorrecaoDTO: nota do avaliador (0 a 100) num critério de um recebimento.
// Recebimento é a chave do evento avaliado (NF:<id>, PC:<pedido>:<µs>, DV:<id>);
// sem ela, FiscalEntryID vale como "NF:<id>".
type IQFCorrecaoDTO struct {
	Recebimento   string  `json:"recebimento"`
	FiscalEntryID int64   `json:"fiscal_entry_id"`
	Criterio      string  `json:"criterio"`
	Nota          float64 `json:"nota"`
	Motivo        string  `json:"motivo"`
}

// IQFChecklistDTO: o checklist do atendimento de um recebimento (NF:<id> ou
// PC:<pedido>:<µs>). true = conforme.
type IQFChecklistDTO struct {
	Recebimento   string `json:"recebimento"`
	Embalagem     bool   `json:"embalagem"`
	Identificacao bool   `json:"identificacao"`
	Agendamento   bool   `json:"agendamento"`
	Observacao    string `json:"observacao"`
}
