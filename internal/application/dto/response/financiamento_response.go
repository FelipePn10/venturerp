package response

import (
	"time"

	"github.com/shopspring/decimal"
)

type FinanciamentoParcelaResponse struct {
	Numero         int             `json:"numero"`
	DataVencimento string          `json:"data_vencimento"`
	Valor          decimal.Decimal `json:"valor"`
	Principal      decimal.Decimal `json:"principal"`
	Juros          decimal.Decimal `json:"juros"`
	SaldoDevedor   decimal.Decimal `json:"saldo_devedor"`
	ContaPagarID   *int64          `json:"conta_pagar_id,omitempty"`
	StatusTitulo   *string         `json:"status_titulo,omitempty"`
	ValorPago      decimal.Decimal `json:"valor_pago"`
	DataPagamento  *string         `json:"data_pagamento,omitempty"`
}

// FinanciamentoSimulacaoResponse é o cronograma calculado, antes de gravar.
type FinanciamentoSimulacaoResponse struct {
	Sistema         string                         `json:"sistema"`
	ValorFinanciado decimal.Decimal                `json:"valor_financiado"`
	TaxaMensal      decimal.Decimal                `json:"taxa_mensal"`
	TaxaAnual       decimal.Decimal                `json:"taxa_anual"`
	ValorParcela    decimal.Decimal                `json:"valor_parcela"`
	TotalJuros      decimal.Decimal                `json:"total_juros"`
	TotalPagar      decimal.Decimal                `json:"total_pagar"`
	Parcelas        []FinanciamentoParcelaResponse `json:"parcelas"`
}

type FinanciamentoResponse struct {
	ID                     int64           `json:"id"`
	NumeroContrato         string          `json:"numero_contrato"`
	Descricao              string          `json:"descricao"`
	Tipo                   string          `json:"tipo"`
	Sistema                string          `json:"sistema"`
	FornecedorID           *int64          `json:"fornecedor_id,omitempty"`
	Credor                 *string         `json:"credor,omitempty"`
	ContaBancariaID        *int64          `json:"conta_bancaria_id,omitempty"`
	FormaPagamento         *string         `json:"forma_pagamento,omitempty"`
	DataContratacao        string          `json:"data_contratacao"`
	PrimeiroVencimento     string          `json:"primeiro_vencimento"`
	QuantidadeParcelas     int             `json:"quantidade_parcelas"`
	ValorFinanciado        decimal.Decimal `json:"valor_financiado"`
	TaxaMensal             decimal.Decimal `json:"taxa_mensal"`
	TaxaAnual              decimal.Decimal `json:"taxa_anual"`
	ValorParcela           decimal.Decimal `json:"valor_parcela"`
	TotalJuros             decimal.Decimal `json:"total_juros"`
	TotalPagar             decimal.Decimal `json:"total_pagar"`
	PlanoContasPrincipalID int64           `json:"plano_contas_principal_id"`
	PlanoContasJurosID     *int64          `json:"plano_contas_juros_id,omitempty"`
	CentroCustoID          *int64          `json:"centro_custo_id,omitempty"`
	// Status: ATIVO, QUITADO (todas pagas ou encerrado com parcelas pagas) ou CANCELADO.
	Status     string    `json:"status"`
	Observacao *string   `json:"observacao,omitempty"`
	CreatedAt  time.Time `json:"created_at"`

	ParcelasPagas      int             `json:"parcelas_pagas"`
	ParcelasEmAberto   int             `json:"parcelas_em_aberto"`
	ParcelasCanceladas int             `json:"parcelas_canceladas"`
	TotalPago          decimal.Decimal `json:"total_pago"`
	// SaldoDevedor: principal das parcelas ainda em aberto.
	SaldoDevedor      decimal.Decimal `json:"saldo_devedor"`
	ProximoVencimento *string         `json:"proximo_vencimento,omitempty"`

	Parcelas []FinanciamentoParcelaResponse `json:"parcelas,omitempty"`
}
