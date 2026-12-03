package request

import "github.com/shopspring/decimal"

// FinanciamentoDTO é o contrato de financiamento/empréstimo. Para simular só
// as condições (sistema, valores, taxa, parcelas e primeiro vencimento) contam.
type FinanciamentoDTO struct {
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
	ValorParcela           decimal.Decimal `json:"valor_parcela"`
	PlanoContasPrincipalID int64           `json:"plano_contas_principal_id"`
	PlanoContasJurosID     *int64          `json:"plano_contas_juros_id,omitempty"`
	CentroCustoID          *int64          `json:"centro_custo_id,omitempty"`
	Observacao             *string         `json:"observacao,omitempty"`
}
