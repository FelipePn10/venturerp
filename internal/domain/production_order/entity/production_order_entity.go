package entity

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type ProductionOrderStatus string

const (
	StatusOpen       ProductionOrderStatus = "OPEN"
	StatusInProgress ProductionOrderStatus = "IN_PROGRESS"
	StatusCompleted  ProductionOrderStatus = "COMPLETED"
	StatusClosed     ProductionOrderStatus = "CLOSED"
	StatusCancelled  ProductionOrderStatus = "CANCELLED"
)

type ProductionOrder struct {
	// Cliente e projeto informados na criação (OF manual). A OF do pedido, da
	// demanda ou filha de outra OF herda os dois no banco (migração 506).
	CustomerCode *int64
	ProjectID    *int64
	// ItemRevision: a revisão do item quando a OF nasceu.
	ItemRevision   *string
	ID             int64
	OrderNumber    int64
	PlannedOrderID *int64
	ItemCode       int64
	Mask           string
	PlannedQty     decimal.Decimal
	ProducedQty    decimal.Decimal
	ScrappedQty    decimal.Decimal
	Status         ProductionOrderStatus
	StartDate      *time.Time
	EndDate        *time.Time
	MachineID      *int64
	CostCenterID   *int64
	EmployeeID     *int64
	WarehouseID    *int64
	Priority       *string
	Notes          *string
	IsActive       bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
	CreatedBy      uuid.UUID
	// CostPending: a OF foi encerrada, mas a apuração do custo real falhou
	// (motivo). Vazio quando o custo foi apurado.
	CostPending *string
	// VinculoDemanda liga a OF nova à demanda independente que ela cobre,
	// na mesma transação da criação ("Gerar OF agora" da VPLA0102). Só na
	// criação; a leitura não o preenche.
	VinculoDemanda *VinculoDemanda
	// AvisosDoInicio: o que a conferência do início (parâmetro 52, modo
	// AVISAR) encontrou — componente sem saldo, OF filha aberta. Só no início.
	AvisosDoInicio []string
}

// VinculoDemanda é a demanda que a OF cobre e quanto dela. OrdensVistas é
// quantas ordens a demanda tinha quando a quantidade foi decidida: se outra
// ordem foi ligada nesse meio tempo, a criação é recusada (sem OF em dobro).
type VinculoDemanda struct {
	DemandID     int64
	Quantidade   decimal.Decimal
	OrdensVistas int
}

type ProductionAppointment struct {
	ID                int64
	ProductionOrderID int64
	MachineID         *int64
	EmployeeID        *int64
	AppointmentDate   time.Time
	StartTime         *string
	EndTime           *string
	ProducedQty       decimal.Decimal
	ScrappedQty       decimal.Decimal
	ScrapReason       *string
	Notes             *string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	CreatedBy         uuid.UUID
	// OperationID é a etapa da OF apontada (production_order_operations.id).
	OperationID *int64
	// Crew são as pessoas e horas do apontamento (horas por pessoa).
	Crew []AppointmentWorker
	// Warnings: avisos do apontamento (habilitação vencida…); não são gravados.
	Warnings []string
}

// AppointmentWorker é uma pessoa da equipe de um apontamento.
type AppointmentWorker struct {
	EmployeeID           int64
	Name                 string
	Hours                decimal.Decimal
	QualificationMissing *string
}

type ProductionConsumption struct {
	ID                int64
	ProductionOrderID int64
	AppointmentID     *int64
	ItemCode          int64
	ConsumedQty       decimal.Decimal
	WarehouseID       *int64
	Lot               *string
	ConsumptionDate   time.Time
	Notes             *string
	CreatedAt         time.Time
	CreatedBy         uuid.UUID
}

type ProductionDelivery struct {
	ID                int64
	ProductionOrderID int64
	Quantity          decimal.Decimal
	IdempotencyKey    string
	MovementClass     string
	WarehouseID       int64
	Lot               *string
	IsFinal           bool
	DeliveredAt       time.Time
	CreatedBy         uuid.UUID
	Lines             []ProductionDeliveryLine
	// ItemCode/Mask: o item entregue, para criar as séries na mesma transação.
	ItemCode int64
	Mask     *string
	// NumerosSerie informadas na entrega (item que controla série).
	NumerosSerie []string
	// SeriesGravadas: as séries criadas (informadas ou geradas pela máscara).
	SeriesGravadas []string
	// Foto: o que a OF tinha quando as baixas automáticas foram calculadas;
	// conferida de novo sob a trava da OF (nil = não confere).
	Foto *FotoDasBaixas
}

// FotoDasBaixas é o que já saiu (por material), foi entregue e apontado na OF.
// As baixas automáticas são calculadas sobre ela; se outro lançamento da mesma
// OF a mudou antes da gravação, as duas baixariam a mesma fração (QA-036).
type FotoDasBaixas struct {
	Baixado  map[int64]decimal.Decimal
	Entregue decimal.Decimal
	Apontado decimal.Decimal
}

// Igual compara duas fotos da mesma OF.
func (f FotoDasBaixas) Igual(o FotoDasBaixas) bool {
	if !f.Entregue.Equal(o.Entregue) || !f.Apontado.Equal(o.Apontado) {
		return false
	}
	for item, q := range f.Baixado {
		if !q.Equal(o.Baixado[item]) {
			return false
		}
	}
	for item, q := range o.Baixado {
		if !q.Equal(f.Baixado[item]) {
			return false
		}
	}
	return true
}

type ProductionDeliveryLine struct {
	MovementClass string
	Quantity      decimal.Decimal
}
