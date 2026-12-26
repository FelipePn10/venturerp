package contrato

import (
	"time"

	"github.com/shopspring/decimal"
)

// Liberacao é o que uma competência do contrato gera: o pedido de compra
// aprovado (material) ou o título a pagar (serviço).
type Liberacao struct {
	ContratoID   int64
	Numero       string
	Fornecedor   int64
	Competencia  time.Time
	Data         time.Time
	Vencimento   time.Time
	Almoxarifado *int64
	// PlanoContas: a conta financeira do fornecedor (VSUP0500), para o título.
	PlanoContas *int64
	Itens       []ItemDaLiberacao
}

type ItemDaLiberacao struct {
	Item       int64
	Mascara    string
	Quantidade decimal.Decimal
	Preco      decimal.Decimal
}

// Valor é a soma de quantidade × preço dos itens, em centavos.
func (l Liberacao) Valor() decimal.Decimal {
	v := decimal.Zero
	for _, i := range l.Itens {
		v = v.Add(i.Quantidade.Mul(i.Preco))
	}
	return v.Round(2)
}

// Rotulo identifica a liberação nos documentos: contrato e competência.
func (l Liberacao) Rotulo() string {
	return "contrato " + l.Numero + ", competência " + l.Competencia.Format("01/2006")
}
