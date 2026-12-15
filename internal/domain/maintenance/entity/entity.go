package entity

import (
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"time"

	"github.com/google/uuid"
)

type Frequency string
type OrderStatus string

const (
	FrequencyDaily      Frequency = "DAILY"
	FrequencyWeekly     Frequency = "WEEKLY"
	FrequencyMonthly    Frequency = "MONTHLY"
	FrequencyCustomDays Frequency = "CUSTOM_DAYS"

	OrderStatusPlanned    OrderStatus = "PLANNED"
	OrderStatusInProgress OrderStatus = "IN_PROGRESS"
	OrderStatusDone       OrderStatus = "DONE"
	OrderStatusCancelled  OrderStatus = "CANCELLED"
)

type MaintenancePlan struct {
	ID              int64
	Code            int64
	MachineID       int64
	WorkCenterID    *int64
	Description     string
	Frequency       Frequency
	FrequencyDays   int
	EstimatedHours  float64
	LastExecutedAt  *time.Time
	NextScheduledAt *time.Time
	IsActive        bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
	CreatedBy       uuid.UUID
}

type MaintenanceOrder struct {
	ID             int64
	PlanID         int64
	MachineID      *int64
	WorkCenterID   *int64
	ScheduledDate  time.Time
	EstimatedHours float64
	ActualHours    *float64
	Status         OrderStatus
	StartedAt      *time.Time
	CompletedAt    *time.Time
	Notes          *string
	IsActive       bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func NewMaintenancePlan(
	machineID int64,
	workCenterID *int64,
	description string,
	frequency Frequency,
	frequencyDays int,
	estimatedHours float64,
	createdBy uuid.UUID,
) (*MaintenancePlan, error) {
	if machineID <= 0 {
		return nil, domainerr.NewValidation("informe a máquina")
	}
	if description == "" {
		return nil, domainerr.NewValidation("informe a descrição")
	}
	if frequencyDays <= 0 {
		return nil, domainerr.NewValidation("a frequência em dias deve ser maior que zero")
	}
	if estimatedHours <= 0 {
		return nil, domainerr.NewValidation("as horas estimadas devem ser maiores que zero")
	}
	nextScheduled := time.Now().AddDate(0, 0, frequencyDays)
	return &MaintenancePlan{
		MachineID:       machineID,
		WorkCenterID:    workCenterID,
		Description:     description,
		Frequency:       frequency,
		FrequencyDays:   frequencyDays,
		EstimatedHours:  estimatedHours,
		NextScheduledAt: &nextScheduled,
		IsActive:        true,
		CreatedBy:       createdBy,
	}, nil
}

func NewMaintenanceOrder(
	planID int64,
	machineID *int64,
	workCenterID *int64,
	scheduledDate time.Time,
	estimatedHours float64,
) (*MaintenanceOrder, error) {
	if planID <= 0 {
		return nil, domainerr.NewValidation("informe o plano")
	}
	if scheduledDate.IsZero() {
		return nil, domainerr.NewValidation("informe a data programada")
	}
	if estimatedHours <= 0 {
		return nil, domainerr.NewValidation("as horas estimadas devem ser maiores que zero")
	}
	return &MaintenanceOrder{
		PlanID:         planID,
		MachineID:      machineID,
		WorkCenterID:   workCenterID,
		ScheduledDate:  scheduledDate,
		EstimatedHours: estimatedHours,
		Status:         OrderStatusPlanned,
		IsActive:       true,
	}, nil
}

// transicoes: PLANNED → IN_PROGRESS/DONE/CANCELLED; IN_PROGRESS → DONE/CANCELLED.
// DONE e CANCELLED são finais (QA-077: aceitava DONE → PLANNED e CANCELLED → DONE).
var transicoes = map[OrderStatus][]OrderStatus{
	OrderStatusPlanned:    {OrderStatusInProgress, OrderStatusDone, OrderStatusCancelled},
	OrderStatusInProgress: {OrderStatusDone, OrderStatusCancelled},
}

// PodeIrPara diz se a ordem pode passar da situação s para a nova.
func (s OrderStatus) PodeIrPara(nova OrderStatus) bool {
	for _, p := range transicoes[s] {
		if p == nova {
			return true
		}
	}
	return false
}
