package request

type ExplodeRouteDTO struct {
	OrderID int64 `json:"order_id"`
	RouteID int64 `json:"route_id"`
}

type AdvanceOperationDTO struct {
	Reason      string  `json:"reason"`
	OperationID int64   `json:"operation_id"`
	Status      string  `json:"status"` // IN_PROGRESS | PAUSED | INTERRUPTED | DONE | SKIPPED
	ActualHours float64 `json:"actual_hours"`
	// ProducedQty (pieces) drives tool-life consumption for GOLPES/PECAS tools when
	// the operation is completed (DONE). HORAS tools consume ActualHours instead.
	ProducedQty float64 `json:"produced_qty"`
	// Quem executou: o operador (código ou crachá, com PIN) e a equipe. Sem
	// ninguém, vale o funcionário do login; as horas do trecho vão para cada um.
	EmployeeID *int64          `json:"employee_id,omitempty"`
	Badge      string          `json:"badge,omitempty"`
	PIN        string          `json:"pin,omitempty"`
	Crew       []CrewMemberDTO `json:"crew,omitempty"`
}
