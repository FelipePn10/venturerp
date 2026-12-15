package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Vínculos com direito a férias e 13º (CLT, aprendiz e temporário).
var ProvisionContracts = []string{"CLT", "APRENDIZ", "TEMPORARIO"}

// PayrollProvision é a provisão de férias e 13º de um mês, já com encargos.
type PayrollProvision struct {
	ID         int64           `json:"id"`
	Competence time.Time       `json:"competence"`
	Status     string          `json:"status"` // ATIVA, ESTORNADA (vazio = prévia)
	Regime     string          `json:"regime"`
	ChargesPct decimal.Decimal `json:"charges_pct"`
	Vacation   decimal.Decimal `json:"vacation"`
	Thirteenth decimal.Decimal `json:"thirteenth"`
	People     int             `json:"people"`
	CreatedAt  *time.Time      `json:"created_at,omitempty"`
	Lines      []ProvisionLine `json:"lines,omitempty"`
	Warnings   []string        `json:"warnings,omitempty"`
}

type ProvisionLine struct {
	EmployeeID     int64           `json:"employee_id"`
	EmployeeCode   int64           `json:"employee_code"`
	EmployeeName   string          `json:"employee_name"`
	CostCenterID   *int64          `json:"cost_center_id,omitempty"`
	CostCenterName string          `json:"cost_center_name,omitempty"`
	Salary         decimal.Decimal `json:"salary"`
	Vacation       decimal.Decimal `json:"vacation"`
	Thirteenth     decimal.Decimal `json:"thirteenth"`
}

// ProvisionBalance é o saldo acumulado: provisões ativas menos o que as folhas pagaram.
type ProvisionBalance struct {
	Vacation       decimal.Decimal `json:"vacation"`
	Thirteenth     decimal.Decimal `json:"thirteenth"`
	VacationPaid   decimal.Decimal `json:"vacation_paid"`
	ThirteenthPaid decimal.Decimal `json:"thirteenth_paid"`
}
