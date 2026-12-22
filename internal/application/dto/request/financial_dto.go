package request

import "github.com/shopspring/decimal"

type CreateContaBancariaDTO struct {
	Banco        string          `json:"banco"`
	Agencia      string          `json:"agencia"`
	Conta        string          `json:"conta"`
	Digito       *string         `json:"digito,omitempty"`
	Descricao    string          `json:"descricao"`
	Titular      *string         `json:"titular,omitempty"`
	SaldoInicial decimal.Decimal `json:"saldo_inicial"`
	ChavePix     *string         `json:"chave_pix,omitempty"`
	TipoChavePix *string         `json:"tipo_chave_pix,omitempty"`
}

type CreateCondicaoPagamentoDTO struct {
	Nome     string `json:"nome"`
	Parcelas string `json:"parcelas"`
}

type CreatePlanoContasDTO struct {
	Codigo     string  `json:"codigo"`
	Descricao  string  `json:"descricao"`
	Tipo       string  `json:"tipo"`
	Natureza   string  `json:"natureza"`
	ParentCode *string `json:"parent_code,omitempty"`
	Nivel      int32   `json:"nivel"`
}

type CreateCentroCustoDTO struct {
	Codigo    string `json:"codigo"`
	Descricao string `json:"descricao"`
	Tipo      string `json:"tipo"`
}

type CreateContaPagarDTO struct {
	NumeroDocumento string          `json:"numero_documento"`
	TipoDocumento   string          `json:"tipo_documento"`
	FornecedorID    *int64          `json:"fornecedor_id,omitempty"`
	FiscalEntryID   *int64          `json:"fiscal_entry_id,omitempty"`
	PurchaseOrderID *int64          `json:"purchase_order_id,omitempty"`
	DataEmissao     string          `json:"data_emissao"`
	DataVencimento  string          `json:"data_vencimento"`
	ValorBruto      decimal.Decimal `json:"valor_bruto"`
	Desconto        decimal.Decimal `json:"desconto"`
	ParcelaNumero   int32           `json:"parcela_numero"`
	ParcelaTotal    int32           `json:"parcela_total"`
	FormaPagamento  *string         `json:"forma_pagamento,omitempty"`
	PlanoContasID   *int64          `json:"plano_contas_id,omitempty"`
	CentroCustoID   *int64          `json:"centro_custo_id,omitempty"`
	Observacao      *string         `json:"observacao,omitempty"`
	// Rateios distribui o título por plano de contas / centro de custo. A soma
	// tem de fechar com o valor bruto.
	Rateios []RateioContaPagarDTO `json:"rateios,omitempty"`
}

// CreateContaPagarParceladaDTO é um título dividido em parcelas livres: entrada
// em %, parcelas e saldo no fim saem da tela já em valor e vencimento. A soma
// precisa fechar com o valor líquido do título.
type CreateContaPagarParceladaDTO struct {
	CreateContaPagarDTO
	Parcelas []ParcelaContaPagarDTO `json:"parcelas"`
}

type ParcelaContaPagarDTO struct {
	DataVencimento string          `json:"data_vencimento"`
	Valor          decimal.Decimal `json:"valor"`
}

type RateioContaPagarDTO struct {
	PlanoContasID int64           `json:"plano_contas_id"`
	CentroCustoID *int64          `json:"centro_custo_id,omitempty"`
	Valor         decimal.Decimal `json:"valor"`
}

// ListContasPagarFilter é a consulta da carteira a pagar.
//
// Os campos saem da QUERY STRING, não do corpo: a rota é GET, e um filtro no
// corpo de um GET não chega — nenhum cliente HTTP o envia por padrão, e o efeito
// era a tela mostrar a carteira inteira com o filtro aparentemente aplicado.
type ListContasPagarFilter struct {
	Status       *string `json:"status,omitempty"`
	FornecedorID *int64  `json:"fornecedor_id,omitempty"`
	StartDate    *string `json:"start_date,omitempty"`
	EndDate      *string `json:"end_date,omitempty"`
	// DateField escolhe a data do período: VENCIMENTO (padrão) ou EMISSAO.
	// Cobrança pergunta "o que vence nesta semana"; conferência com o fornecedor
	// pergunta "o que ele faturou no mês" — são datas diferentes.
	DateField     *string          `json:"date_field,omitempty"`
	Documento     *string          `json:"documento,omitempty"`
	TipoDocumento *string          `json:"tipo_documento,omitempty"`
	PlanoContasID *int64           `json:"plano_contas_id,omitempty"`
	CentroCustoID *int64           `json:"centro_custo_id,omitempty"`
	ValorMinimo   *decimal.Decimal `json:"valor_minimo,omitempty"`
	ValorMaximo   *decimal.Decimal `json:"valor_maximo,omitempty"`
	// SomenteVencidos: em aberto com vencimento anterior a hoje. É a pergunta que
	// mais se faz na tela e a que dava mais trabalho montar à mão.
	SomenteVencidos *bool   `json:"somente_vencidos,omitempty"`
	StatusAprovacao *string `json:"status_aprovacao,omitempty"`
}

type ApproveContaPagarDTO struct {
	MotivoRejeicao *string `json:"motivo_rejeicao,omitempty"`
}

type BaixarContaPagarDTO struct {
	ContaBancariaID int64           `json:"conta_bancaria_id"`
	ValorPago       decimal.Decimal `json:"valor_pago"`
	// Desconto obtido na quitação (abate a dívida sem sair do caixa).
	Desconto      decimal.Decimal `json:"desconto"`
	DataPagamento string          `json:"data_pagamento"`
	Observacao    *string         `json:"observacao,omitempty"`
	// ValorTotalDoBanco: retorno bancário — ValorPago é o que o banco debitou
	// (principal + encargos reais); não se estimam juros e multa.
	ValorTotalDoBanco bool `json:"-"`
}

type CreateContaReceberDTO struct {
	NumeroDocumento *string         `json:"numero_documento,omitempty"`
	ClienteID       *int64          `json:"cliente_id,omitempty"`
	FiscalExitID    *int64          `json:"fiscal_exit_id,omitempty"`
	SalesOrderID    *int64          `json:"sales_order_id,omitempty"`
	DataEmissao     string          `json:"data_emissao"`
	DataVencimento  string          `json:"data_vencimento"`
	ValorBruto      decimal.Decimal `json:"valor_bruto"`
	Desconto        decimal.Decimal `json:"desconto"`
	ParcelaNumero   int32           `json:"parcela_numero"`
	ParcelaTotal    int32           `json:"parcela_total"`
	FormaPagamento  *string         `json:"forma_pagamento,omitempty"`
	PlanoContasID   *int64          `json:"plano_contas_id,omitempty"`
	CentroCustoID   *int64          `json:"centro_custo_id,omitempty"`
	Observacao      *string         `json:"observacao,omitempty"`
}

// ListContasReceberFilter é a consulta da carteira a receber. Mesma disciplina de
// ListContasPagarFilter: os campos vêm da query string.
type ListContasReceberFilter struct {
	Status          *string          `json:"status,omitempty"`
	ClienteID       *int64           `json:"cliente_id,omitempty"`
	StartDate       *string          `json:"start_date,omitempty"`
	EndDate         *string          `json:"end_date,omitempty"`
	DateField       *string          `json:"date_field,omitempty"`
	Documento       *string          `json:"documento,omitempty"`
	SalesOrderID    *int64           `json:"sales_order_id,omitempty"`
	FiscalExitID    *int64           `json:"fiscal_exit_id,omitempty"`
	ValorMinimo     *decimal.Decimal `json:"valor_minimo,omitempty"`
	ValorMaximo     *decimal.Decimal `json:"valor_maximo,omitempty"`
	SomenteVencidos *bool            `json:"somente_vencidos,omitempty"`
}

type BaixarContaReceberDTO struct {
	ContaBancariaID int64           `json:"conta_bancaria_id"`
	ValorRecebido   decimal.Decimal `json:"valor_recebido"`
	// Desconto concedido ao cliente na quitação.
	Desconto        decimal.Decimal `json:"desconto"`
	DataRecebimento string          `json:"data_recebimento"`
	Observacao      *string         `json:"observacao,omitempty"`
	// EncargosInformados: juros/multa que o banco cobrou (retorno CNAB). Uso
	// interno — com ele a baixa não recalcula pela configuração.
	EncargosInformados *decimal.Decimal `json:"-"`
}

type GetFluxoCaixaDTO struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

type GetFluxoProjetadoDTO struct {
	StartDate string `json:"start_date"`
}

type ApurarImpostosDTO struct {
	Competencia string `json:"competencia"`
}

// CreateAdiantamentoDTO registers an advance payment (to a supplier) or advance
// receipt (from a customer). The cash movement happens immediately.
type CreateAdiantamentoDTO struct {
	Tipo             string          `json:"tipo"` // PAGAR | RECEBER
	ParceiroID       *int64          `json:"parceiro_id,omitempty"`
	ContaBancariaID  int64           `json:"conta_bancaria_id"`
	NumeroDocumento  *string         `json:"numero_documento,omitempty"`
	DataAdiantamento string          `json:"data_adiantamento"`
	ValorOriginal    decimal.Decimal `json:"valor_original"`
	Descricao        *string         `json:"descricao,omitempty"`
}

// AplicarAdiantamentoDTO applies an advance balance onto a conta a pagar / receber.
type AplicarAdiantamentoDTO struct {
	ContaTipo     string          `json:"conta_tipo"` // PAGAR | RECEBER
	ContaID       int64           `json:"conta_id"`
	Valor         decimal.Decimal `json:"valor"`
	DataAplicacao *string         `json:"data_aplicacao,omitempty"`
}

// UpdatePlanoContasDTO altera um plano de contas. Descrição e situação mudam a
// qualquer momento; código, tipo, natureza e conta-pai só enquanto nada usa o
// plano (o caso de uso recusa com a lista do que usa).
type UpdatePlanoContasDTO struct {
	Codigo     string  `json:"codigo"`
	Descricao  string  `json:"descricao"`
	Tipo       string  `json:"tipo"`
	Natureza   string  `json:"natureza"`
	ParentCode *string `json:"parent_code,omitempty"`
	// Nulo mantém a situação atual.
	IsActive *bool `json:"is_active,omitempty"`
	// ExigeCentroCusto: nulo mantém.
	ExigeCentroCusto *bool `json:"exige_centro_custo,omitempty"`
}

// UpdateCentroCustoDTO segue a mesma regra do plano de contas.
type UpdateCentroCustoDTO struct {
	Codigo    string `json:"codigo"`
	Descricao string `json:"descricao"`
	Tipo      string `json:"tipo"`
	IsActive  *bool  `json:"is_active,omitempty"`
}
