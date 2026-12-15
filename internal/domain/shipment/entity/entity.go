package entity

import (
	"fmt"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/shopspring/decimal"

	"github.com/google/uuid"
)

type ShipmentStatus string

const (
	ShipmentStatusOpen      ShipmentStatus = "OPEN"
	ShipmentStatusSeparated ShipmentStatus = "SEPARATED"
	ShipmentStatusConferred ShipmentStatus = "CONFERRED"
	ShipmentStatusShipped   ShipmentStatus = "SHIPPED"
	ShipmentStatusCancelled ShipmentStatus = "CANCELLED"
)

type LoadStatus string

const (
	LoadStatusPlanned   LoadStatus = "PLANNED"
	LoadStatusReleased  LoadStatus = "RELEASED"
	LoadStatusLoading   LoadStatus = "LOADING"
	LoadStatusLoaded    LoadStatus = "LOADED"
	LoadStatusShipped   LoadStatus = "SHIPPED"
	LoadStatusCancelled LoadStatus = "CANCELLED"
)

var allowedLoadTransitions = map[LoadStatus][]LoadStatus{
	LoadStatusPlanned:   {LoadStatusReleased, LoadStatusCancelled},
	LoadStatusReleased:  {LoadStatusLoading, LoadStatusCancelled},
	LoadStatusLoading:   {LoadStatusLoaded, LoadStatusReleased, LoadStatusCancelled},
	LoadStatusLoaded:    {LoadStatusShipped, LoadStatusLoading, LoadStatusCancelled},
	LoadStatusShipped:   {},
	LoadStatusCancelled: {},
}

func (s LoadStatus) CanTransitionTo(next LoadStatus) bool {
	for _, allowed := range allowedLoadTransitions[s] {
		if allowed == next {
			return true
		}
	}
	return false
}

// allowedTransitions is the romaneio state machine. A romaneio flows
// OPEN → SEPARATED → CONFERRED → SHIPPED; it can be cancelled from any state
// before it is shipped. SHIPPED and CANCELLED are terminal.
var allowedTransitions = map[ShipmentStatus][]ShipmentStatus{
	ShipmentStatusOpen:      {ShipmentStatusSeparated, ShipmentStatusCancelled},
	ShipmentStatusSeparated: {ShipmentStatusConferred, ShipmentStatusOpen, ShipmentStatusCancelled},
	ShipmentStatusConferred: {ShipmentStatusShipped, ShipmentStatusSeparated, ShipmentStatusCancelled},
	ShipmentStatusShipped:   {},
	ShipmentStatusCancelled: {},
}

// CanTransitionTo reports whether moving from the current status to next is a
// legal romaneio transition.
func (s ShipmentStatus) CanTransitionTo(next ShipmentStatus) bool {
	for _, allowed := range allowedTransitions[s] {
		if allowed == next {
			return true
		}
	}
	return false
}

type ShipmentReferenceType string

const (
	ShipmentRefSalesOrder      ShipmentReferenceType = "SALES_ORDER"
	ShipmentRefPurchaseOrder   ShipmentReferenceType = "PURCHASE_ORDER"
	ShipmentRefProductionOrder ShipmentReferenceType = "PRODUCTION_ORDER"
)

// Freight modality (responsável pelo frete).
const (
	FreightCIF        = "CIF"       // emitente paga
	FreightFOB        = "FOB"       // destinatário paga
	FreightThirdParty = "TERCEIROS" // terceiros
	FreightNone       = "SEM_FRETE"
)

// Shipment is a dispatch note (romaneio de carregamento / expedição) that
// supports polymorphic references to sales orders, purchase orders, and
// production orders. It models the physical outbound logistics (separation,
// conferência, packing into volumes and dispatch) — the fiscal stock write-down
// stays on the NF-e (saída fiscal); the romaneio only reserves stock.
type Shipment struct {
	ID                  int64
	Code                int64
	ReferenceType       *ShipmentReferenceType
	SalesOrderCode      *int64
	PurchaseOrderCode   *int64
	ProductionOrderCode *int64
	CarrierCode         *int64 // portador de cobrança (legado)
	ShippingCarrierID   *int64 // transportadora (shipping_carriers)
	Status              ShipmentStatus
	TotalVolumes        int

	// Pesos e cubagem totais (líquido e bruto são distintos).
	TotalNetWeight   decimal.Decimal
	TotalGrossWeight decimal.Decimal
	TotalCubageM3    decimal.Decimal

	// Dados da viagem / transporte.
	FreightModality   *string
	FreightValue      decimal.Decimal
	InsuranceValue    decimal.Decimal
	VehiclePlate      *string
	DriverName        *string
	DriverDocument    *string
	DriverEmployeeID  *int64 // motorista da casa (funcionário); vazio = terceiro
	ANTTCode          *string
	Seals             *string
	EstimatedDelivery *time.Time

	// Quem separou e quem conferiu (função Conferente / separador); opcionais.
	SeparatorEmployeeID *int64
	CheckerEmployeeID   *int64

	// Vínculo com a NF-e (saída fiscal) deste carregamento.
	FiscalExitID *int64
	NFeNumber    *int64
	NFeKey       *string

	Notes       *string
	SeparatedAt *time.Time
	ConferredAt *time.Time
	ShippedAt   *time.Time
	CancelledAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	CreatedBy   uuid.UUID
	UpdatedBy   *uuid.UUID

	Items   []*ShipmentItem
	Volumes []*ShipmentVolume
}

type ShipmentItem struct {
	ID                 int64
	ShipmentID         int64
	Sequence           int
	ItemCode           int64
	SalesOrderItemCode *int64
	WarehouseID        *int64
	Quantity           decimal.Decimal // quantidade planejada a expedir
	ConferredQty       decimal.Decimal // quantidade conferida (real)
	IsConferred        bool
	UnitNetWeight      decimal.Decimal
	UnitGrossWeight    decimal.Decimal
	Notes              *string
	CreatedAt          time.Time
}

// HasDivergence reports whether a conferred line's checked quantity differs from
// the planned quantity (sobra ou falta na separação).
func (it *ShipmentItem) HasDivergence() bool {
	return it.IsConferred && !it.ConferredQty.Equal(it.Quantity)
}

// ShipmentVolume is one physical handling unit (volume) of the load, with its
// packaging, weights and dimensions — the romaneio's packing detail.
type ShipmentVolume struct {
	ID           int64
	ShipmentID   int64
	VolumeNumber int
	PackageType  string
	NetWeight    decimal.Decimal
	GrossWeight  decimal.Decimal
	LengthCm     decimal.Decimal
	WidthCm      decimal.Decimal
	HeightCm     decimal.Decimal
	CubageM3     decimal.Decimal
	Marking      *string
	Contents     *string
	CreatedAt    time.Time
}

// Cubage computes the volume's cubage in m³ from its dimensions (cm), used when
// the caller does not supply one explicitly.
func (v *ShipmentVolume) Cubage() decimal.Decimal {
	cem := decimal.NewFromInt(100)
	return v.LengthCm.Div(cem).Mul(v.WidthCm.Div(cem)).Mul(v.HeightCm.Div(cem))
}

// ShipmentEvent is one audit entry in the romaneio's lifecycle.
type ShipmentEvent struct {
	ID         int64
	ShipmentID int64
	Event      string
	Note       *string
	CreatedBy  *uuid.UUID
	CreatedAt  time.Time
}

// ShipmentLoad is the dispatch-planning "carga": it groups one or more
// romaneios/NF-es into a vehicle/route/box lifecycle.
type ShipmentLoad struct {
	ID                int64
	Code              int64
	Status            LoadStatus
	Description       *string
	CarrierCode       *int64 // portador de cobrança (legado)
	ShippingCarrierID *int64 // transportadora (shipping_carriers)
	VehiclePlate      *string
	DriverName        *string
	DriverDocument    *string
	DriverEmployeeID  *int64 // motorista da casa (funcionário); vazio = terceiro
	RouteCode         *string
	Origin            *string
	Destination       *string
	DispatchBoxCode   *string
	PlannedShipDate   *time.Time
	EstimatedDelivery *time.Time
	StartedLoadingAt  *time.Time
	LoadedAt          *time.Time
	ReleasedAt        *time.Time
	ShippedAt         *time.Time
	CancelledAt       *time.Time
	TotalShipments    int
	TotalFiscalNotes  int
	TotalVolumes      int
	TotalNetWeight    decimal.Decimal
	TotalGrossWeight  decimal.Decimal
	TotalCubageM3     decimal.Decimal
	Notes             *string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	CreatedBy         uuid.UUID
	UpdatedBy         *uuid.UUID

	Shipments    []*ShipmentLoadShipment
	FiscalNotes  []*ShipmentLoadFiscalNote
	Instructions []*DeliveryInstruction
}

type ShipmentLoadShipment struct {
	ID           int64
	LoadID       int64
	LoadCode     int64
	ShipmentID   int64
	ShipmentCode int64
	Sequence     int
	CreatedAt    time.Time
}

type ShipmentLoadFiscalNote struct {
	ID           int64
	LoadID       int64
	LoadCode     int64
	ShipmentID   *int64
	ShipmentCode *int64
	FiscalExitID int64
	NFeNumber    *int64
	NFeKey       *string
	Sequence     int
	CreatedAt    time.Time
}

type DeliveryInstruction struct {
	ID          int64
	LoadID      *int64
	LoadCode    *int64
	CustomerID  *int64
	Title       string
	Instruction string
	Priority    int
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type DispatchBox struct {
	ID          int64
	Code        string
	Description *string
	WarehouseID *int64
	Zone        *string
	Active      bool
	CurrentLoad *int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ValidateForShipping checks the romaneio can be dispatched: every line conferred
// and, unless divergences are explicitly accepted, no quantity divergences.
func (s *Shipment) ValidateForShipping(acceptDivergences bool) error {
	if len(s.Items) == 0 {
		return domainerr.NewValidation(fmt.Sprintf("romaneio %d não possui itens", s.Code))
	}
	for _, it := range s.Items {
		if !it.IsConferred {
			return domainerr.NewValidation(fmt.Sprintf("item %d (seq %d) ainda não conferido", it.ItemCode, it.Sequence))
		}
		if it.HasDivergence() && !acceptDivergences {
			return domainerr.NewValidation(fmt.Sprintf("item %d (seq %d) com divergência: planejado %s, conferido %s", it.ItemCode, it.Sequence, it.Quantity.StringFixed(4), it.ConferredQty.StringFixed(4)))
		}
	}
	return nil
}

// NotaDoRomaneio nomeia a NF-e ligada ao romaneio nas mensagens: o rascunho
// ainda não tem número (vem na autorização) — antes saía "NF-e 0".
func (s *Shipment) NotaDoRomaneio() string {
	if s.NFeNumber != nil && *s.NFeNumber > 0 {
		return fmt.Sprintf("a NF-e %d", *s.NFeNumber)
	}
	if s.FiscalExitID != nil {
		return fmt.Sprintf("uma NF-e em rascunho (id %d)", *s.FiscalExitID)
	}
	return "uma NF-e"
}
