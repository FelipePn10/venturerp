package request

import (
	"encoding/json"

	"github.com/shopspring/decimal"
)

type CreateProcurementRecordDTO struct {
	RecordType            string          `json:"record_type"`
	Status                string          `json:"status"`
	SupplierCode          *int64          `json:"supplier_code"`
	PurchaseOrderCode     *int64          `json:"purchase_order_code"`
	PurchaseOrderItemCode *int64          `json:"purchase_order_item_code"`
	ItemCode              *int64          `json:"item_code"`
	Mask                  string          `json:"mask"`
	WarehouseID           *int64          `json:"warehouse_id"`
	Quantity              decimal.Decimal `json:"quantity"`
	Reference             *string         `json:"reference"`
	Payload               json.RawMessage `json:"payload"`
}

type UpdateProcurementRecordStatusDTO struct {
	Status string `json:"status"`
}

type DisposeReceivingInspectionDTO struct {
	ApprovedQty            decimal.Decimal `json:"approved_qty"`
	RejectedQty            decimal.Decimal `json:"rejected_qty"`
	QuarantineWarehouseID  *int64          `json:"quarantine_warehouse_id"`
	DestinationWarehouseID *int64          `json:"destination_warehouse_id"`
	Reason                 *string         `json:"reason"`
}

type CreateSupplierScorecardDTO struct {
	SupplierCode     int64   `json:"supplier_code"`
	PeriodStart      string  `json:"period_start"`
	PeriodEnd        string  `json:"period_end"`
	QualityScore     float64 `json:"quality_score"`
	DeliveryScore    float64 `json:"delivery_score"`
	CommercialScore  float64 `json:"commercial_score"`
	ServiceScore     float64 `json:"service_score"`
	TotalReceipts    int     `json:"total_receipts"`
	RejectedReceipts int     `json:"rejected_receipts"`
	LateReceipts     int     `json:"late_receipts"`
	Notes            *string `json:"notes"`
}

// ComputeSupplierScorecardDTO drives IQF auto-computation from real receiving
// inspection and delivery data. CommercialScore/ServiceScore are optional manual
// inputs (they have no objective source yet) and default to 100.
type ComputeSupplierScorecardDTO struct {
	SupplierCode int64  `json:"supplier_code"`
	PeriodStart  string `json:"period_start"`
	PeriodEnd    string `json:"period_end"`
	// Comercial e atendimento (0 a 100): entram no IQF só quando informados.
	CommercialScore *float64 `json:"commercial_score"`
	ServiceScore    *float64 `json:"service_score"`
	Persist         bool     `json:"persist"`
	Notes           *string  `json:"notes"`
}

type CreateApprovalLimitDTO struct {
	EnterpriseCode int64            `json:"-"`
	Scope          string           `json:"scope"`
	ScopeRef       *string          `json:"scope_ref"`
	Currency       string           `json:"currency"`
	AutoApproveMax decimal.Decimal  `json:"auto_approve_max"`
	BlockAbove     *decimal.Decimal `json:"block_above"`
	ValidFrom      string           `json:"valid_from"`
	ValidTo        *string          `json:"valid_to"`
	Notes          *string          `json:"notes"`
}

type CreateSupplierContractDTO struct {
	EnterpriseCode int64                          `json:"-"`
	SupplierCode   int64                          `json:"supplier_code"`
	ContractNumber string                         `json:"contract_number"`
	Description    *string                        `json:"description"`
	Status         string                         `json:"status"`
	Currency       string                         `json:"currency"`
	ValidFrom      string                         `json:"valid_from"`
	ValidTo        *string                        `json:"valid_to"`
	PriceIndex     *string                        `json:"price_index"`
	Notes          *string                        `json:"notes"`
	Items          []SupplierContractItemInputDTO `json:"items"`
}

type SupplierContractItemInputDTO struct {
	ItemCode      int64           `json:"item_code"`
	Mask          string          `json:"mask"`
	Unit          *string         `json:"unit"`
	ContractedQty decimal.Decimal `json:"contracted_qty"`
	UnitPrice     decimal.Decimal `json:"unit_price"`
	MinOrderQty   decimal.Decimal `json:"min_order_qty"`
	Notes         *string         `json:"notes"`
}

type UpdateSupplierContractStatusDTO struct {
	Status string `json:"status"`
}

type ConsumeSupplierContractDTO struct {
	ItemCode int64           `json:"item_code"`
	Mask     string          `json:"mask"`
	Quantity decimal.Decimal `json:"quantity"`
}

// SupplierContractTermsDTO é a programação do contrato (VCON0200): tipo,
// prazo e renovação, índice de reajuste e liberação programada.
type SupplierContractTermsDTO struct {
	ContractKind              string                         `json:"contract_kind"`
	TermMonths                *int                           `json:"term_months,omitempty"`
	AutoRenew                 bool                           `json:"auto_renew"`
	AdjustmentIndex           string                         `json:"adjustment_index"`
	AdjustmentFixedPct        *decimal.Decimal               `json:"adjustment_fixed_pct,omitempty"`
	AdjustmentEveryMonths     int                            `json:"adjustment_every_months"`
	AdjustmentAllowsReduction bool                           `json:"adjustment_allows_reduction"`
	NextAdjustmentDate        *string                        `json:"next_adjustment_date,omitempty"`
	ReleaseEveryMonths        int                            `json:"release_every_months"`
	ReleaseRule               string                         `json:"release_rule"`
	ReleaseDay                int                            `json:"release_day"`
	FirstReleaseCompetence    *string                        `json:"first_release_competence,omitempty"`
	PaymentDays               int                            `json:"payment_days"`
	WarehouseID               *int64                         `json:"warehouse_id,omitempty"`
	Items                     []SupplierContractTermsItemDTO `json:"items"`
}

type SupplierContractTermsItemDTO struct {
	ContractItemID int64           `json:"contract_item_id"`
	ReleaseQty     decimal.Decimal `json:"release_qty"`
}

type ContractNotRenewDTO struct {
	NotRenew bool `json:"not_renew"`
}

// EconomicIndexValueDTO é o valor mensal lançado à mão (vale só para a empresa).
type EconomicIndexValueDTO struct {
	Competence string          `json:"competence"`
	Percent    decimal.Decimal `json:"percent"`
}
