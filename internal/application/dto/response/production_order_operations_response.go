package response

import "time"

type ProductionOrderOperationResponse struct {
	ExecutionHistory  []ProductionOperationEvent `json:"execution_history,omitempty"`
	CanStart          bool                       `json:"can_start"`
	ID                int64                      `json:"id"`
	ProductionOrderID int64                      `json:"production_order_id"`
	RouteOperationID  *int64                     `json:"route_operation_id,omitempty"`
	Sequence          int                        `json:"sequence"`
	OperationName     string                     `json:"operation_name"`
	WorkCenterID      *int64                     `json:"work_center_id,omitempty"`
	PlannedHours      float64                    `json:"planned_hours"`
	SetupHours        float64                    `json:"setup_hours"`
	ActualHours       float64                    `json:"actual_hours"`
	Status            string                     `json:"status"`
	StartedAt         *time.Time                 `json:"started_at,omitempty"`
	CompletedAt       *time.Time                 `json:"completed_at,omitempty"`
	Notes             *string                    `json:"notes,omitempty"`
	// ToolAlerts lists tools that reached their useful-life limit while completing
	// this operation (populated on DONE). Empty otherwise.
	ToolAlerts []string `json:"tool_alerts,omitempty"`
	// QualificationAlerts: quem executou sem a habilitação exigida (política "avisar").
	QualificationAlerts []string `json:"qualification_alerts,omitempty"`
	// Warnings são pendências que NÃO impedem a ordem de existir, mas que alguém
	// precisa resolver — hoje, etapa marcada como ponto de inspeção sem plano
	// ativo. Recusar a ordem por isso pararia a fábrica por uma lacuna de
	// cadastro de outro módulo; omitir faria o controle sumir em silêncio.
	Warnings []string `json:"warnings,omitempty"`
	// ServiceOrderCode: a etapa está com o terceiro (OS aberta no VTPS0100) e
	// anda pela OS — remessa e recebimento —, não pelos botões do posto.
	ServiceOrderCode *int64 `json:"service_order_code,omitempty"`
	// RunningSince: a etapa está em andamento desde este instante (o trecho
	// atual, depois da última retomada) — o cronômetro do posto.
	RunningSince *time.Time `json:"running_since,omitempty"`
	// RecordedHours/RecordedQty: o que a transição gravou (pausa, interrupção
	// ou conclusão). HoursFromClock = as horas vieram do cronômetro da etapa,
	// não digitadas; QtyProposed = as peças são a quantidade da ordem.
	RecordedHours  float64 `json:"recorded_hours,omitempty"`
	HoursFromClock bool    `json:"hours_from_clock,omitempty"`
	RecordedQty    float64 `json:"recorded_qty,omitempty"`
	QtyProposed    bool    `json:"qty_proposed,omitempty"`
}

type ProductionOperationEvent struct {
	ID             int64     `json:"id"`
	PreviousStatus string    `json:"previous_status"`
	Status         string    `json:"status"`
	Actor          string    `json:"actor"`
	OccurredAt     time.Time `json:"occurred_at"`
	ActualHours    float64   `json:"actual_hours"`
}
