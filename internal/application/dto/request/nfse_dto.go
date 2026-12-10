package request

import "github.com/shopspring/decimal"

// CreateNFSeDTO registers a service invoice (NFS-e) in draft, ready to be
// authorized at the city hall via Focus.
type CreateNFSeDTO struct {
	NumeroRPS            *int64  `json:"numero_rps,omitempty"`
	SerieRPS             *string `json:"serie_rps,omitempty"`
	TipoRPS              int     `json:"tipo_rps"`
	DataEmissao          string  `json:"data_emissao"`
	NaturezaOperacao     int     `json:"natureza_operacao"`
	OptanteSimples       bool    `json:"optante_simples"`
	IncentivadorCultural bool    `json:"incentivador_cultural"`

	// Tomador
	TomadorCnpjCpf         *string `json:"tomador_cnpj_cpf,omitempty"`
	TomadorRazaoSocial     *string `json:"tomador_razao_social,omitempty"`
	TomadorEmail           *string `json:"tomador_email,omitempty"`
	TomadorLogradouro      *string `json:"tomador_logradouro,omitempty"`
	TomadorNumero          *string `json:"tomador_numero,omitempty"`
	TomadorComplemento     *string `json:"tomador_complemento,omitempty"`
	TomadorBairro          *string `json:"tomador_bairro,omitempty"`
	TomadorCodigoMunicipio *string `json:"tomador_codigo_municipio,omitempty"`
	TomadorUF              *string `json:"tomador_uf,omitempty"`
	TomadorCEP             *string `json:"tomador_cep,omitempty"`

	// Serviço
	ItemListaServico          string          `json:"item_lista_servico"`
	CodigoTributarioMunicipio *string         `json:"codigo_tributario_municipio,omitempty"`
	CodigoTributacaoNacional  *string         `json:"codigo_tributacao_nacional,omitempty"`
	CodigoNBS                 *string         `json:"codigo_nbs,omitempty"`
	IBSCBSCST                 *string         `json:"ibscbs_cst,omitempty"`
	IBSCBSClassTrib           *string         `json:"ibscbs_cclass_trib,omitempty"`
	IBSCBSIndicadorOperacao   *string         `json:"ibscbs_indicador_operacao,omitempty"`
	ConsumidorFinal           bool            `json:"consumidor_final"`
	Discriminacao             string          `json:"discriminacao"`
	CodigoMunicipio           string          `json:"codigo_municipio"`
	ValorServicos             decimal.Decimal `json:"valor_servicos"`
	ValorDeducoes             decimal.Decimal `json:"valor_deducoes"`
	AliquotaISS               decimal.Decimal `json:"aliquota_iss"`
	IssRetido                 bool            `json:"iss_retido"`

	SalesOrderCode *int64 `json:"sales_order_code,omitempty"`
	// CustomerCode: com cliente, a autorização gera o título a receber.
	CustomerCode *int64 `json:"customer_code,omitempty"`
	// DataVencimento (AAAA-MM-DD) do título; vazio = emissão + 30 dias.
	DataVencimento *string `json:"data_vencimento,omitempty"`
	Notes          *string `json:"notes,omitempty"`
}

// CancelNFSeDTO carries the cancellation justification.
type CancelNFSeDTO struct {
	Justificativa string `json:"justificativa"`
}
