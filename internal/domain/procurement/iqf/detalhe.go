package iqf

import (
	"time"

	"github.com/shopspring/decimal"
)

// Registro: quem fez e quando ("" quando o sistema não guardou o usuário).
type Registro struct {
	Usuario string
	Em      time.Time
}

// Detalhe é o recebimento aberto na VAVF0300: o que chegou, a inspeção, a
// divergência da doca e a trilha de quem corrigiu ou respondeu o checklist.
// A nota de cada critério vem do motor (Avaliar) — o detalhe traz os fatos que
// a explicam.
type Detalhe struct {
	Chave        string
	Tipo         Tipo
	SupplierCode int64
	// Data em que o recebimento é avaliado (entrada da nota, data do
	// recebimento pelo pedido ou dia em que a divergência foi registrada).
	Data time.Time

	PedidoCode   int64 // 0 = sem pedido
	PedidoNumero string

	// Nota de entrada (Tipo NOTA).
	FiscalEntryID int64
	NumeroNF      int64
	Serie         string
	Modelo        string
	ChaveAcesso   string
	Emissao       *time.Time
	TemXML        bool
	Valor         decimal.Decimal

	Lancamento Registro
	Aprovacao  *Registro

	Itens       []ItemRecebido
	Inspecoes   []InspecaoDoRecebimento
	Divergencia *DivergenciaDaDoca
	Trilha      []EventoDaTrilha
}

// ItemRecebido: uma linha do que chegou, com a linha do pedido que ela atende.
type ItemRecebido struct {
	ItemCode   int64
	Descricao  string
	Mascara    string
	Quantidade decimal.Decimal
	Unidade    string
	// Preço cobrado na nota (nil no recebimento pelo pedido).
	PrecoNota *decimal.Decimal
	// Já tinha chegado pelo pedido antes da nota (só nota).
	RecebidoAntes decimal.Decimal

	PedidoLinha int64 // 0 = item sem pedido
	// LinhaPresumida: entrada antiga, sem a linha gravada, num pedido com mais
	// de uma linha do item — a linha mostrada é a primeira, não a certa.
	LinhaPresumida   bool
	QtdPedida        *decimal.Decimal
	UnidadePedido    string
	PrecoPedido      *decimal.Decimal
	Prometida        *time.Time
	ToleranciaPct    decimal.Decimal
	Lote             string
	Certificado      string
	ExigeCertificado bool
	Almoxarifado     int64
}

// InspecaoDoRecebimento: o lote de inspeção ligado ao recebimento e a decisão.
type InspecaoDoRecebimento struct {
	Numero      string
	Situacao    string
	ItemCode    int64
	Lote        string
	Quantidade  decimal.Decimal
	Inspetor    string
	Decisao     string
	Aceita      decimal.Decimal
	Retrabalho  decimal.Decimal
	Rejeitada   decimal.Decimal
	Sucata      decimal.Decimal
	Amostragem  *bool
	AfetaIQF    *bool
	Motivo      string
	DecididaPor *Registro
}

// DivergenciaDaDoca: a divergência registrada no aviso de recebimento.
type DivergenciaDaDoca struct {
	Aviso          string
	Tipo           string
	ItemCode       int64
	Descricao      string
	Esperada, Real *decimal.Decimal
	PrecoEsperado  *decimal.Decimal
	PrecoReal      *decimal.Decimal
	Resolucao      string
	ResolvidaEm    *time.Time
	Observacao     string
}

// EventoDaTrilha: CORRECAO, CORRECAO_DESFEITA ou CHECKLIST.
type EventoDaTrilha struct {
	Acao                                  string
	Criterio                              string
	Nota                                  *decimal.Decimal
	Motivo                                string
	Embalagem, Identificacao, Agendamento *bool
	Registro
}
