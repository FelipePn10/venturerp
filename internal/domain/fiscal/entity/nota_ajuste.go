package entity

import "github.com/shopspring/decimal"

// Finalidades da reforma tributária (NT 2025.002).
const (
	FinalidadeNotaCredito = 5
	FinalidadeNotaDebito  = 6
)

// AbatimentoDaNota é o efeito financeiro da nota de crédito autorizada.
type AbatimentoDaNota struct {
	JaFeito        bool
	Abatido        decimal.Decimal
	CreditoCliente decimal.Decimal
	AdiantamentoID *int64
}

// NotaDeAjuste: finalidade 5 ou 6.
func (e *FiscalExit) NotaDeAjuste() bool {
	return e.Finalidade == FinalidadeNotaCredito || e.Finalidade == FinalidadeNotaDebito
}
