package response

import (
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/google/uuid"
)

type EmployeeRoleResponse struct {
	Role       string  `json:"role"`
	ValidFrom  *string `json:"valid_from,omitempty"`
	ValidUntil *string `json:"valid_until,omitempty"`
	Active     bool    `json:"active"`
}

// EmployeeResponse is the API representation of an employee.
type EmployeeResponse struct {
	ID                 int64                  `json:"id"`
	Code               int64                  `json:"code"`
	Name               string                 `json:"name"`
	SocialName         string                 `json:"social_name,omitempty"`
	Situation          string                 `json:"situation"`
	ParticipatesBudget bool                   `json:"participates_budget"`
	TechnicalAssistant bool                   `json:"technical_assistant"`
	Role               string                 `json:"role"`
	AdmissionDate      *string                `json:"admission_date,omitempty"`
	TerminationDate    *string                `json:"termination_date,omitempty"`
	TerminationReason  string                 `json:"termination_reason,omitempty"`
	TerminationNotes   string                 `json:"termination_notes,omitempty"`
	ContractType       string                 `json:"contract_type"`
	JobPositionID      *int64                 `json:"job_position_id,omitempty"`
	JobPositionName    string                 `json:"job_position_name,omitempty"`
	DepartmentID       *uuid.UUID             `json:"department_id,omitempty"`
	DepartmentCode     string                 `json:"department_code,omitempty"`
	DepartmentName     string                 `json:"department_name,omitempty"`
	CostCenterID       *int64                 `json:"cost_center_id,omitempty"`
	CostCenterCode     string                 `json:"cost_center_code,omitempty"`
	ManagerEmployeeID  *int64                 `json:"manager_employee_id,omitempty"`
	ManagerCode        *int64                 `json:"manager_code,omitempty"`
	ManagerName        string                 `json:"manager_name,omitempty"`
	WorkShift          string                 `json:"work_shift,omitempty"`
	WeeklyHours        *string                `json:"weekly_hours,omitempty"`
	HourlyCost         string                 `json:"hourly_cost"`
	UserID             *uuid.UUID             `json:"user_id,omitempty"`
	UserEmail          string                 `json:"user_email,omitempty"`
	BadgeCode          string                 `json:"badge_code,omitempty"`
	HasPIN             bool                   `json:"has_pin"`
	WorkEmail          string                 `json:"work_email,omitempty"`
	WorkPhone          string                 `json:"work_phone,omitempty"`
	Notes              string                 `json:"notes,omitempty"`
	Roles              []EmployeeRoleResponse `json:"roles"`
	CreatedAt          time.Time              `json:"created_at"`
	UpdatedAt          time.Time              `json:"updated_at"`
	CreatedBy          uuid.UUID              `json:"created_by"`
}

type EmployeeAssignmentResponse struct {
	ChangedAt       time.Time `json:"changed_at"`
	ChangedByEmail  string    `json:"changed_by_email,omitempty"`
	ContractType    string    `json:"contract_type,omitempty"`
	JobPositionName string    `json:"job_position_name,omitempty"`
	DepartmentName  string    `json:"department_name,omitempty"`
	CostCenterCode  string    `json:"cost_center_code,omitempty"`
	ManagerName     string    `json:"manager_name,omitempty"`
	HourlyCost      *string   `json:"hourly_cost,omitempty"`
	Situation       string    `json:"situation,omitempty"`
}

// EmployeePersonalDataResponse devolve os mesmos campos da gravação.
type EmployeePersonalDataResponse struct {
	request.EmployeePersonalDataDTO
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	// HourlyCost é calculado (salário ÷ horas do mês pela jornada) e só o RH vê.
	HourlyCost string `json:"hourly_cost"`
}

type EmployeeDependentResponse = request.EmployeeDependentDTO

type EmployeeCompanyUserResponse struct {
	UserID       string `json:"user_id"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	Active       bool   `json:"active"`
	EmployeeCode *int64 `json:"employee_code,omitempty"`
	EmployeeName string `json:"employee_name,omitempty"`
}

type EmployeeJobPositionResponse struct {
	ID          int64  `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	CBO         string `json:"cbo,omitempty"`
	Description string `json:"description,omitempty"`
	Active      bool   `json:"active"`
}
