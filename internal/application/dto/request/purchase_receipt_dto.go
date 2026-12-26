package request

import "github.com/shopspring/decimal"

// ReceivePurchaseOrderDTO registers the physical receipt of purchase order
// lines and posts inbound stock movements for the received quantities.
type ReceivePurchaseOrderDTO struct {
	PurchaseOrderCode int64                         `json:"-"`
	Items             []ReceivePurchaseOrderItemDTO `json:"items"`
	Notes             *string                       `json:"notes,omitempty"`
}

type ReceivePurchaseOrderItemDTO struct {
	PurchaseOrderItemCode int64           `json:"purchase_order_item_code"`
	Quantity              decimal.Decimal `json:"quantity"`
	WarehouseID           int64           `json:"warehouse_id"`
	Lot                   *string         `json:"lot,omitempty"`
	SerialNumber          *string         `json:"serial_number,omitempty"`
	Batch                 *string         `json:"batch,omitempty"`
	ExpirationDate        *string         `json:"expiration_date,omitempty"`
	// HeatNumber (corrida) e Certificate: exigidos pelo cadastro do item.
	HeatNumber  *string `json:"heat_number,omitempty"`
	Certificate *string `json:"certificate,omitempty"`
	// SecondaryQuantity: o peso real da balança, em item com segunda unidade.
	SecondaryQuantity *decimal.Decimal `json:"secondary_quantity,omitempty"`
	// ChecklistConfirmed: quem recebe confirma o check list do item.
	ChecklistConfirmed bool    `json:"checklist_confirmed,omitempty"`
	Notes              *string `json:"notes,omitempty"`
}

// ConferenciaDoRecebimentoDTO é a conferência da doca (VAVR0200): por linha do
// pedido, o que devia chegar nesta entrega e o que chegou. O que está bom entra
// no estoque; falta, excesso, avaria e item errado viram divergências do IQF.
// Quantidades na unidade de compra da linha.
type ConferenciaDoRecebimentoDTO struct {
	PurchaseOrderCode int64 `json:"-"`
	// Key é gerada pela tela ao abrir a conferência: o mesmo envio repetido
	// (clique duplo, rede que reenvia) é recusado em vez de gravar duas vezes.
	Key      *string                 `json:"key,omitempty"`
	NoticeID *int64                  `json:"notice_id,omitempty"`
	Notes    *string                 `json:"notes,omitempty"`
	Lines    []ConferenciaDaLinhaDTO `json:"lines"`
}

// ArquivoDaConferenciaDTO: foto, vídeo ou documento já enviado (arquivos) e
// preso à linha conferida. LAUDO vira laudo do fornecedor (origem: entrega).
type ArquivoDaConferenciaDTO struct {
	ArquivoID string  `json:"arquivo_id"`
	Tipo      string  `json:"tipo"`
	Legenda   *string `json:"legenda,omitempty"`
}

type ConferenciaDaLinhaDTO struct {
	PurchaseOrderItemCode int64                     `json:"purchase_order_item_code"`
	ExpectedQty           decimal.Decimal           `json:"expected_qty"`
	ArrivedQty            decimal.Decimal           `json:"arrived_qty"`
	DamagedQty            decimal.Decimal           `json:"damaged_qty"`
	WrongItem             bool                      `json:"wrong_item,omitempty"`
	WarehouseID           int64                     `json:"warehouse_id"`
	Lot                   *string                   `json:"lot,omitempty"`
	ExpirationDate        *string                   `json:"expiration_date,omitempty"`
	HeatNumber            *string                   `json:"heat_number,omitempty"`
	Certificate           *string                   `json:"certificate,omitempty"`
	ChecklistConfirmed    bool                      `json:"checklist_confirmed,omitempty"`
	Notes                 *string                   `json:"notes,omitempty"`
	Files                 []ArquivoDaConferenciaDTO `json:"files,omitempty"`
}
