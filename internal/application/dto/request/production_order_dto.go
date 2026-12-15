package request

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	prodentity "github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
)

// CreateProductionOrderDTO: o item chega pelo código de negócio (texto), como a
// tela de ordem de fabricação (VPRO0900) o conhece.
type CreateProductionOrderDTO struct {
	OrderNumber    *int64          `json:"order_number,omitempty"`
	PlannedOrderID *int64          `json:"planned_order_id,omitempty"`
	ItemCode       TextCode        `json:"item_code"`
	Mask           string          `json:"mask"`
	PlannedQty     decimal.Decimal `json:"planned_qty"`
	StartDate      *string         `json:"start_date,omitempty"`
	EndDate        *string         `json:"end_date,omitempty"`
	MachineID      *int64          `json:"machine_id,omitempty"`
	CostCenterID   *int64          `json:"cost_center_id,omitempty"`
	EmployeeID     *int64          `json:"employee_id,omitempty"`
	WarehouseID    *int64          `json:"warehouse_id,omitempty"`
	Priority       *string         `json:"priority,omitempty"`
	Notes          *string         `json:"notes,omitempty"`
	// Cliente e projeto da OF manual (a OF do pedido/demanda/OF pai herda).
	CustomerCode *int64    `json:"customer_code,omitempty"`
	ProjectCode  *string   `json:"project_code,omitempty"`
	CreatedBy    uuid.UUID `json:"-"`
	// VinculoDemanda: só a demanda independente preenche (não vem da tela).
	VinculoDemanda *prodentity.VinculoDemanda `json:"-"`
}

type StartProductionOrderDTO struct {
	ID        int64  `json:"id"`
	StartDate string `json:"start_date"`
}

type MaintainProductionOrderDTO struct {
	ID         int64            `json:"id"`
	PlannedQty *decimal.Decimal `json:"planned_qty,omitempty"`
	StartDate  *string          `json:"start_date,omitempty"`
	EndDate    *string          `json:"end_date,omitempty"`
	MachineID  *int64           `json:"machine_id,omitempty"`
	Priority   *string          `json:"priority,omitempty"`
	Notes      *string          `json:"notes,omitempty"`
}

type AddAppointmentDTO struct {
	ProductionOrderID int64           `json:"production_order_id"`
	MachineID         *int64          `json:"machine_id,omitempty"`
	EmployeeID        *int64          `json:"employee_id,omitempty"`
	AppointmentDate   string          `json:"appointment_date"`
	StartTime         *string         `json:"start_time,omitempty"`
	EndTime           *string         `json:"end_time,omitempty"`
	ProducedQty       decimal.Decimal `json:"produced_qty"`
	ScrappedQty       decimal.Decimal `json:"scrapped_qty"`
	ScrapReason       *string         `json:"scrap_reason,omitempty"`
	Notes             *string         `json:"notes,omitempty"`
	CreatedBy         uuid.UUID       `json:"-"`
	// Backflush         WarehouseID, when set, triggers backflush: the BOM
	// components are auto-consumed (OUT) from this warehouse in proportion to the
	// produced quantity. Omit to disable backflush for this appointment.
	BackflushWarehouseID *int64 `json:"backflush_warehouse_id,omitempty"`

	// Chão de fábrica: a etapa da OF apontada, o crachá/PIN do operador, as
	// horas dele e o resto da equipe. Sem horas, vale o intervalo início–fim.
	OperationID *int64           `json:"operation_id,omitempty"`
	Badge       string           `json:"badge,omitempty"`
	PIN         string           `json:"pin,omitempty"`
	Hours       *decimal.Decimal `json:"hours,omitempty"`
	Crew        []CrewMemberDTO  `json:"crew,omitempty"`
}

// CrewMemberDTO é mais uma pessoa no apontamento, pelo código ou pelo crachá.
type CrewMemberDTO struct {
	EmployeeID *int64           `json:"employee_id,omitempty"`
	Badge      string           `json:"badge,omitempty"`
	PIN        string           `json:"pin,omitempty"`
	Hours      *decimal.Decimal `json:"hours,omitempty"`
}

type AddConsumptionDTO struct {
	ProductionOrderID int64           `json:"production_order_id"`
	AppointmentID     *int64          `json:"appointment_id,omitempty"`
	ItemCode          int64           `json:"item_code"`
	ConsumedQty       decimal.Decimal `json:"consumed_qty"`
	WarehouseID       *int64          `json:"warehouse_id,omitempty"`
	Lot               *string         `json:"lot,omitempty"`
	ConsumptionDate   string          `json:"consumption_date"`
	Notes             *string         `json:"notes,omitempty"`
	CreatedBy         uuid.UUID       `json:"-"`
}

type CompleteProductionOrderDTO struct {
	ID      int64  `json:"id"`
	EndDate string `json:"end_date"`
	// WarehouseID is the finished-goods warehouse that receives the produced
	// quantity. When set, completing the order posts an IN stock movement.
	WarehouseID *int64 `json:"warehouse_id,omitempty"`
	// Lot is the finished-goods lot produced by this order. When set, it is
	// stamped on the IN movement so the produced lot is traceable back to the
	// consumed (raw-material) lots through the order genealogy.
	Lot            *string          `json:"lot,omitempty"`
	Quantity       *decimal.Decimal `json:"quantity,omitempty"`
	Final          bool             `json:"final"`
	IdempotencyKey string           `json:"idempotency_key"`
	// NumerosSerie: uma série por unidade entregue, quando o item controla
	// série (VATC0110). Vazio com máscara no perfil: o sistema gera.
	NumerosSerie []string `json:"numeros_serie,omitempty"`
}

// ReturnScrapDTO returns the scrap/offcut of a production order to stock as a
// valued by-product (IN movement of the scrap item at the informed unit value).
type ReturnScrapDTO struct {
	ProductionOrderID int64   `json:"production_order_id"`
	ScrapItemCode     int64   `json:"scrap_item_code"`
	Mask              string  `json:"mask,omitempty"`
	WarehouseID       int64   `json:"warehouse_id"`
	Quantity          float64 `json:"quantity"`
	UnitValue         float64 `json:"unit_value,omitempty"`
	Lot               *string `json:"lot,omitempty"`
	Notes             *string `json:"notes,omitempty"`
}

type CloseProductionOrderDTO struct {
	ID int64 `json:"id"`
}

type CancelProductionOrderDTO struct {
	ID int64 `json:"id"`
}

// ProductionOrderOriginDTO: cliente (código) e projeto (código) da OF.
// Cliente 0 ou ausente e projeto vazio = sem.
type ProductionOrderOriginDTO struct {
	CustomerCode *int64  `json:"customer_code,omitempty"`
	ProjectCode  *string `json:"project_code,omitempty"`
}
