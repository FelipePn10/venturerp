package response

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type ProcurementRecordResponse struct {
	ID                    int64           `json:"id"`
	RecordType            string          `json:"record_type"`
	Status                string          `json:"status"`
	SupplierCode          *int64          `json:"supplier_code,omitempty"`
	PurchaseOrderCode     *int64          `json:"purchase_order_code,omitempty"`
	PurchaseOrderItemCode *int64          `json:"purchase_order_item_code,omitempty"`
	ItemCode              *int64          `json:"item_code,omitempty"`
	Mask                  string          `json:"mask"`
	WarehouseID           *int64          `json:"warehouse_id,omitempty"`
	Quantity              float64         `json:"quantity"`
	Reference             *string         `json:"reference,omitempty"`
	Payload               json.RawMessage `json:"payload"`
	OpenedAt              time.Time       `json:"opened_at"`
	ClosedAt              *time.Time      `json:"closed_at,omitempty"`
	CreatedBy             *uuid.UUID      `json:"created_by,omitempty"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

type ReceivingInspectionDispositionResponse struct {
	ID                     int64                      `json:"id"`
	RecordID               int64                      `json:"record_id"`
	ApprovedQty            float64                    `json:"approved_qty"`
	RejectedQty            float64                    `json:"rejected_qty"`
	QuarantineWarehouseID  *int64                     `json:"quarantine_warehouse_id,omitempty"`
	DestinationWarehouseID *int64                     `json:"destination_warehouse_id,omitempty"`
	Reason                 *string                    `json:"reason,omitempty"`
	DisposedAt             time.Time                  `json:"disposed_at"`
	DisposedBy             *uuid.UUID                 `json:"disposed_by,omitempty"`
	Inspection             *ProcurementRecordResponse `json:"inspection"`
	Movements              []StockMovementResponse    `json:"movements"`
}

type SupplierScorecardResponse struct {
	ID                 int64     `json:"id"`
	SupplierCode       int64     `json:"supplier_code"`
	PeriodStart        time.Time `json:"period_start"`
	PeriodEnd          time.Time `json:"period_end"`
	QualityScore       *float64  `json:"quality_score"`
	DeliveryScore      *float64  `json:"delivery_score"`
	CommercialScore    *float64  `json:"commercial_score"`
	ServiceScore       *float64  `json:"service_score"`
	OverallScore       float64   `json:"overall_score"`
	TotalReceipts      int       `json:"total_receipts"`
	RejectedReceipts   int       `json:"rejected_receipts"`
	LateReceipts       int       `json:"late_receipts"`
	QuantityScore      *float64  `json:"quantity_score"`
	DocumentationScore *float64  `json:"documentation_score"`
	PriceScore         *float64  `json:"price_score"`
	Automatico         bool      `json:"automatico,omitempty"`
	RNCCount           int       `json:"rnc_count"`
	Classe             *string   `json:"classe,omitempty"`
	// Resumo: o IQF do período com o que não foi avaliado em branco (cálculo).
	Resumo    *IQFResumo `json:"resumo,omitempty"`
	Notes     *string    `json:"notes,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	// Computed indicates the scorecard was derived from real data (IQF auto-compute)
	// rather than entered manually. Persisted is true when it was also saved.
	Computed  bool `json:"computed,omitempty"`
	Persisted bool `json:"persisted,omitempty"`
}

type ApprovalLimitResponse struct {
	ID             int64   `json:"id"`
	EnterpriseCode int64   `json:"enterprise_code"`
	Scope          string  `json:"scope"`
	ScopeRef       *string `json:"scope_ref,omitempty"`
	Currency       string  `json:"currency"`
	// Dinheiro em decimal (não float): a alçada é comparada ao centavo.
	AutoApproveMax decimal.Decimal  `json:"auto_approve_max"`
	BlockAbove     *decimal.Decimal `json:"block_above,omitempty"`
	IsActive       bool             `json:"is_active"`
	ValidFrom      time.Time        `json:"valid_from"`
	ValidTo        *time.Time       `json:"valid_to,omitempty"`
	Notes          *string          `json:"notes,omitempty"`
	CreatedBy      *uuid.UUID       `json:"created_by,omitempty"`
	CreatedAt      time.Time        `json:"created_at"`
}

type SupplierContractResponse struct {
	ID             int64                          `json:"id"`
	EnterpriseCode int64                          `json:"enterprise_code"`
	SupplierCode   int64                          `json:"supplier_code"`
	ContractNumber string                         `json:"contract_number"`
	Description    *string                        `json:"description,omitempty"`
	Status         string                         `json:"status"`
	Currency       string                         `json:"currency"`
	ValidFrom      time.Time                      `json:"valid_from"`
	ValidTo        *time.Time                     `json:"valid_to,omitempty"`
	PriceIndex     *string                        `json:"price_index,omitempty"`
	Notes          *string                        `json:"notes,omitempty"`
	CreatedBy      *uuid.UUID                     `json:"created_by,omitempty"`
	CreatedAt      time.Time                      `json:"created_at"`
	Items          []SupplierContractItemResponse `json:"items"`
}

type SupplierContractItemResponse struct {
	ID            int64           `json:"id"`
	ContractID    int64           `json:"contract_id"`
	ItemCode      int64           `json:"item_code"`
	Mask          string          `json:"mask"`
	Unit          *string         `json:"unit,omitempty"`
	ContractedQty decimal.Decimal `json:"contracted_qty"`
	ConsumedQty   decimal.Decimal `json:"consumed_qty"`
	// CommittedQty: em pedidos de compra aprovados ligados ao contrato.
	CommittedQty decimal.Decimal `json:"committed_qty"`
	RemainingQty decimal.Decimal `json:"remaining_qty"`
	UnitPrice    decimal.Decimal `json:"unit_price"`
	MinOrderQty  decimal.Decimal `json:"min_order_qty"`
	Notes        *string         `json:"notes,omitempty"`
}

type PurchaseMovementHistoryResponse struct {
	SupplierCode      *int64     `json:"supplier_code,omitempty"`
	PurchaseOrderCode int64      `json:"purchase_order_code"`
	OrderNumber       int64      `json:"order_number"`
	ItemCode          int64      `json:"item_code"`
	Mask              string     `json:"mask"`
	RequestedQty      float64    `json:"requested_qty"`
	ReceivedQty       float64    `json:"received_qty"`
	CancelledQty      float64    `json:"cancelled_qty"`
	OpenQty           float64    `json:"open_qty"`
	UnitPrice         float64    `json:"unit_price"`
	Status            string     `json:"status"`
	EmissionDate      time.Time  `json:"emission_date"`
	DeliveryDate      *time.Time `json:"delivery_date,omitempty"`
}

// SupplierContractTermsResponse é a programação do contrato com o que ela já
// gerou (liberações) e o histórico (reajustes, renovações, esperas).
type SupplierContractTermsResponse struct {
	ContractID                int64                               `json:"contract_id"`
	Saved                     bool                                `json:"saved"`
	ContractKind              string                              `json:"contract_kind"`
	TermMonths                *int                                `json:"term_months,omitempty"`
	AutoRenew                 bool                                `json:"auto_renew"`
	NotRenew                  bool                                `json:"not_renew"`
	AdjustmentIndex           string                              `json:"adjustment_index"`
	AdjustmentFixedPct        *decimal.Decimal                    `json:"adjustment_fixed_pct,omitempty"`
	AdjustmentEveryMonths     int                                 `json:"adjustment_every_months"`
	AdjustmentAllowsReduction bool                                `json:"adjustment_allows_reduction"`
	NextAdjustmentDate        *string                             `json:"next_adjustment_date,omitempty"`
	ReleaseEveryMonths        int                                 `json:"release_every_months"`
	ReleaseRule               string                              `json:"release_rule"`
	ReleaseDay                int                                 `json:"release_day"`
	NextReleaseCompetence     *string                             `json:"next_release_competence,omitempty"`
	NextReleaseDate           *string                             `json:"next_release_date,omitempty"`
	PaymentDays               int                                 `json:"payment_days"`
	WarehouseID               *int64                              `json:"warehouse_id,omitempty"`
	Items                     []SupplierContractTermsItemResponse `json:"items"`
	Releases                  []SupplierContractReleaseResponse   `json:"releases"`
	Events                    []SupplierContractEventResponse     `json:"events"`
}

type SupplierContractTermsItemResponse struct {
	ContractItemID int64           `json:"contract_item_id"`
	ItemCode       int64           `json:"item_code"`
	Mask           string          `json:"mask"`
	UnitPrice      decimal.Decimal `json:"unit_price"`
	ReleaseQty     decimal.Decimal `json:"release_qty"`
}

type SupplierContractReleaseResponse struct {
	Competence        string `json:"competence"`
	ReleaseDate       string `json:"release_date"`
	Kind              string `json:"kind"`
	Status            string `json:"status"`
	PurchaseOrderCode *int64 `json:"purchase_order_code,omitempty"`
	// PurchaseOrderStatus é a situação de hoje do pedido gerado.
	PurchaseOrderStatus string           `json:"purchase_order_status,omitempty"`
	PayableID           *int64           `json:"payable_id,omitempty"`
	Amount              *decimal.Decimal `json:"amount,omitempty"`
	Error               string           `json:"error,omitempty"`
	Attempts            int              `json:"attempts"`
}

type SupplierContractEventResponse struct {
	Event         string           `json:"event"`
	ReferenceDate string           `json:"reference_date,omitempty"`
	IndexCode     string           `json:"index_code,omitempty"`
	WindowFrom    string           `json:"window_from,omitempty"`
	WindowTo      string           `json:"window_to,omitempty"`
	Percent       *decimal.Decimal `json:"percent,omitempty"`
	OldValidTo    string           `json:"old_valid_to,omitempty"`
	NewValidTo    string           `json:"new_valid_to,omitempty"`
	Message       string           `json:"message"`
	At            time.Time        `json:"at"`
}

// ContractProcessingResponse resume um processamento dos contratos programados.
type ContractProcessingResponse struct {
	PurchaseOrders int      `json:"purchase_orders"`
	Payables       int      `json:"payables"`
	Renewals       int      `json:"renewals"`
	Adjustments    int      `json:"adjustments"`
	WaitingIndex   int      `json:"waiting_index"`
	Failures       []string `json:"failures"`
}

// EconomicIndexResponse é o índice com os valores dos últimos meses.
type EconomicIndexResponse struct {
	Code        string                       `json:"code"`
	Name        string                       `json:"name"`
	BCBSeries   *int                         `json:"bcb_series,omitempty"`
	Description string                       `json:"description"`
	Values      []EconomicIndexValueResponse `json:"values"`
}

type EconomicIndexValueResponse struct {
	Competence string          `json:"competence"`
	Percent    decimal.Decimal `json:"percent"`
	// Source: BCB (oficial) ou MANUAL (lançado nesta empresa; vence o oficial).
	Source   string           `json:"source"`
	Official *decimal.Decimal `json:"official,omitempty"`
}
