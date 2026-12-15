package production_order_uc

import (
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	"github.com/shopspring/decimal"
	"time"
)

// ToProductionOrderResponse é o contrato da OF na API (snake_case). Iniciar,
// alterar, entregar, encerrar, cancelar e criar devolviam a entidade crua, que
// saía em PascalCase — diferente do que a consulta da mesma ordem devolve.
func ToProductionOrderResponse(o *entity.ProductionOrder) *response.ProductionOrderResponse {
	return toProductionOrderResponse(o)
}

func toProductionOrderResponse(o *entity.ProductionOrder) *response.ProductionOrderResponse {
	if o == nil {
		return nil
	}
	return &response.ProductionOrderResponse{
		CostPending:    o.CostPending,
		ItemRevision:   o.ItemRevision,
		ID:             o.ID,
		OrderNumber:    o.OrderNumber,
		PlannedOrderID: o.PlannedOrderID,
		ItemCode:       o.ItemCode,
		Mask:           o.Mask,
		PlannedQty:     o.PlannedQty.InexactFloat64(),
		ProducedQty:    o.ProducedQty.InexactFloat64(),
		ScrappedQty:    o.ScrappedQty.InexactFloat64(),
		Status:         string(o.Status),
		StartDate:      o.StartDate,
		EndDate:        o.EndDate,
		MachineID:      o.MachineID,
		CostCenterID:   o.CostCenterID,
		EmployeeID:     o.EmployeeID,
		Priority:       o.Priority,
		Notes:          o.Notes,
		IsActive:       o.IsActive,
		CreatedAt:      o.CreatedAt,
		UpdatedAt:      o.UpdatedAt,
		CreatedBy:      o.CreatedBy,
		Warnings:       o.AvisosDoInicio,
	}
}

func toProductionOrderResponses(list []*entity.ProductionOrder) []*response.ProductionOrderResponse {
	out := make([]*response.ProductionOrderResponse, 0, len(list))
	for _, o := range list {
		out = append(out, toProductionOrderResponse(o))
	}
	return out
}

func toProductionAppointmentResponse(a *entity.ProductionAppointment) *response.ProductionAppointmentResponse {
	if a == nil {
		return nil
	}
	crew := make([]response.AppointmentWorkerResponse, 0, len(a.Crew))
	for _, w := range a.Crew {
		crew = append(crew, response.AppointmentWorkerResponse{EmployeeID: w.EmployeeID, Name: w.Name,
			Hours: w.Hours.StringFixed(2), QualificationMissing: w.QualificationMissing})
	}
	return &response.ProductionAppointmentResponse{
		OperationID:       a.OperationID,
		Crew:              crew,
		Warnings:          a.Warnings,
		ID:                a.ID,
		ProductionOrderID: a.ProductionOrderID,
		MachineID:         a.MachineID,
		EmployeeID:        a.EmployeeID,
		AppointmentDate:   a.AppointmentDate,
		StartTime:         a.StartTime,
		EndTime:           a.EndTime,
		ProducedQty:       a.ProducedQty.InexactFloat64(),
		ScrappedQty:       a.ScrappedQty.InexactFloat64(),
		ScrapReason:       a.ScrapReason,
		Notes:             a.Notes,
		CreatedAt:         a.CreatedAt,
		UpdatedAt:         a.UpdatedAt,
		CreatedBy:         a.CreatedBy,
	}
}

func toProductionAppointmentResponses(list []*entity.ProductionAppointment) []*response.ProductionAppointmentResponse {
	out := make([]*response.ProductionAppointmentResponse, 0, len(list))
	for _, a := range list {
		out = append(out, toProductionAppointmentResponse(a))
	}
	return out
}

func toProductionConsumptionResponse(c *entity.ProductionConsumption) *response.ProductionConsumptionResponse {
	if c == nil {
		return nil
	}
	return &response.ProductionConsumptionResponse{
		ID:                c.ID,
		ProductionOrderID: c.ProductionOrderID,
		AppointmentID:     c.AppointmentID,
		ItemCode:          c.ItemCode,
		ConsumedQty:       c.ConsumedQty.InexactFloat64(),
		WarehouseID:       c.WarehouseID,
		Lot:               c.Lot,
		ConsumptionDate:   c.ConsumptionDate,
		Notes:             c.Notes,
		CreatedAt:         c.CreatedAt,
		CreatedBy:         c.CreatedBy,
	}
}

func toProductionConsumptionResponses(list []*entity.ProductionConsumption) []*response.ProductionConsumptionResponse {
	out := make([]*response.ProductionConsumptionResponse, 0, len(list))
	for _, c := range list {
		out = append(out, toProductionConsumptionResponse(c))
	}
	return out
}

// ToProductionOrderCostResponse traduz o fechamento de custo para o contrato da
// API, com nomes estáveis em snake_case.
func ToProductionOrderCostResponse(c *entity.ProductionOrderCost) *response.ProductionOrderCostResponse {
	if c == nil {
		return nil
	}
	out := &response.ProductionOrderCostResponse{
		ProductionOrderID: c.ProductionOrderID,
		ProducedQty:       c.ProducedQty.InexactFloat64(),
		MaterialCostReal:  c.MaterialCostReal.InexactFloat64(),
		LaborCostReal:     c.LaborCostReal.InexactFloat64(),
		OverheadCostReal:  c.OverheadCostReal.InexactFloat64(),
		TotalCostReal:     c.TotalCostReal.InexactFloat64(),
		UnitCostReal:      c.UnitCostReal.InexactFloat64(),
		MaterialCostStd:   c.MaterialCostStd.InexactFloat64(),
		LaborCostStd:      c.LaborCostStd.InexactFloat64(),
		OverheadCostStd:   c.OverheadCostStd.InexactFloat64(),
		TotalCostStd:      c.TotalCostStd.InexactFloat64(),
		MaterialVariance:  c.MaterialVariance.InexactFloat64(),
		LaborVariance:     c.LaborVariance.InexactFloat64(),
		OverheadVariance:  c.OverheadVariance.InexactFloat64(),
		TotalVariance:     c.TotalVariance.InexactFloat64(),
		Currency:          c.Currency,

		MachineCostReal:     c.MachineCostReal.InexactFloat64(),
		MachineCostStd:      c.MachineCostStd.InexactFloat64(),
		MachineVariance:     c.MachineVariance.InexactFloat64(),
		SubcontractCostReal: c.SubcontractCostReal.InexactFloat64(),
		SubcontractCostStd:  c.SubcontractCostStd.InexactFloat64(),
		SubcontractVariance: c.SubcontractVariance.InexactFloat64(),
	}
	if !c.TotalCostStd.IsZero() {
		out.VariancePct = c.TotalVariance.Div(c.TotalCostStd).Mul(decimal.NewFromInt(100)).InexactFloat64()
	}
	if !c.SettledAt.IsZero() {
		out.SettledAt = c.SettledAt.Format(time.RFC3339)
	}
	return out
}

// ToProductionAppointmentResponse e ToProductionConsumptionResponse: o mesmo
// contrato das listagens, para o lançamento não responder em PascalCase.
func ToProductionAppointmentResponse(a *entity.ProductionAppointment) *response.ProductionAppointmentResponse {
	return toProductionAppointmentResponse(a)
}

func ToProductionConsumptionResponse(c *entity.ProductionConsumption) *response.ProductionConsumptionResponse {
	return toProductionConsumptionResponse(c)
}
