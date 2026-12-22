package reforma

import (
	"time"

	"github.com/shopspring/decimal"
)

// ClassTribResiduos: fornecimento ou aquisição de resíduos sólidos (art. 170).
const ClassTribResiduos = "410016"

// LinhaCreditoPresumido é uma linha de compra de resíduos sólidos com o crédito
// presumido a apropriar (cCredPres 03, por evento no portal da RFB).
type LinhaCreditoPresumido struct {
	Origem     string // PROPRIA (NF-e de entrada emitida pela empresa) ou RECEBIDA
	NotaID     int64
	Numero     int64
	Data       time.Time
	Fornecedor string
	NCM        string
	Descricao  string
	Valor      decimal.Decimal
	PercCBS    decimal.Decimal
	PercIBS    decimal.Decimal
	CreditoCBS decimal.Decimal
	CreditoIBS decimal.Decimal
	// Excluida: motivo de a linha não gerar crédito (ex.: sucata de cobre).
	Excluida string
}
