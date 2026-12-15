package pagamento

import (
	"time"

	"github.com/shopspring/decimal"
)

// Remessa de pagamento gravada.
type Remessa struct {
	ID              int64           `json:"id"`
	ContaBancariaID int64           `json:"conta_bancaria_id"`
	Conta           string          `json:"bank_account"`
	NSA             int             `json:"nsa"`
	Data            time.Time       `json:"payment_date"`
	Status          string          `json:"status"` // GERADA, CANCELADA
	Total           decimal.Decimal `json:"total"`
	CriadaEm        time.Time       `json:"created_at"`
	Quantidade      int             `json:"items"`
	Pagos           int             `json:"paid"`
	Rejeitados      int             `json:"rejected"`
	Itens           []Item          `json:"lines,omitempty"`
	Conteudo        string          `json:"content,omitempty"`
}

// Item é um título dentro da remessa; o id é o "seu número" do arquivo.
type Item struct {
	ID           int64            `json:"id"`
	ContaPagarID int64            `json:"conta_pagar_id"`
	Documento    string           `json:"document"`
	Meio         Meio             `json:"method"`
	Favorecido   string           `json:"payee"`
	Valor        decimal.Decimal  `json:"amount"`
	Status       string           `json:"status"` // ENVIADO, AGENDADO, PAGO, REJEITADO, CANCELADO
	Ocorrencia   string           `json:"occurrence,omitempty"`
	PagoEm       *time.Time       `json:"paid_at,omitempty"`
	ValorPago    *decimal.Decimal `json:"paid_amount,omitempty"`
}

// ItemRetorno: o que o processamento do retorno precisa saber do item.
type ItemRetorno struct {
	ID, ContaPagarID, ContaBancariaID   int64
	Status, StatusRemessa, StatusTitulo string
	Documento, Favorecido               string
}

// NomeDoBanco pelo código COMPE (cabeçalho do arquivo).
func NomeDoBanco(codigo string) string {
	if n, ok := map[string]string{"001": "BANCO DO BRASIL", "033": "SANTANDER", "104": "CAIXA", "237": "BRADESCO", "341": "ITAU",
		"260": "NU PAGAMENTOS", "077": "BANCO INTER", "748": "SICREDI", "756": "SICOOB", "422": "SAFRA"}[num(codigo, 3)]; ok {
		return n
	}
	return "BANCO " + num(codigo, 3)
}
