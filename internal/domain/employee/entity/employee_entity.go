package entity

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type EmployeeSituation string

const (
	EmployeeActive   EmployeeSituation = "ACTIVE"
	EmployeeInactive EmployeeSituation = "INACTIVE"
)

// Tipos de vínculo aceitos (migração 530).
var ContractTypes = []string{"CLT", "APRENDIZ", "ESTAGIO", "TEMPORARIO", "TERCEIRO", "AUTONOMO", "PJ", "SOCIO"}

var WorkShifts = []string{"DIURNO", "NOTURNO", "MISTO", "REVEZAMENTO"}

var TerminationReasons = []string{"PEDIDO_DEMISSAO", "SEM_JUSTA_CAUSA", "JUSTA_CAUSA", "ACORDO",
	"FIM_CONTRATO", "APOSENTADORIA", "FALECIMENTO", "OUTRO"}

type Employee struct {
	ID           int64
	EnterpriseID int64
	Code         int64
	Name         string
	SocialName   string
	Situation    EmployeeSituation
	// ParticipatesBudget continua no cadastro (orçamento por funcionário).
	ParticipatesBudget bool
	// Role é o campo antigo, texto livre. Só leitura: o que a pessoa faz no
	// sistema está em Roles.
	Role string

	AdmissionDate     *time.Time
	TerminationDate   *time.Time
	TerminationReason string
	TerminationNotes  string
	ContractType      string
	JobPositionID     *int64
	DepartmentID      *uuid.UUID // somente leitura; grava-se pelo código
	DepartmentCode    string
	CostCenterID      *int64
	ManagerEmployeeID *int64
	WorkShift         string
	WeeklyHours       *decimal.Decimal
	HourlyCost        decimal.Decimal
	UserID            *uuid.UUID
	WorkEmail         string
	WorkPhone         string
	Notes             string

	Roles []EmployeeRole

	// Somente leitura, preenchidos pela consulta para a tela.
	JobPositionName string
	DepartmentName  string
	CostCenterCode  string
	ManagerName     string
	ManagerCode     *int64
	UserEmail       string
	BadgeCode       string // crachá (único na empresa)
	HasPIN          bool   // o PIN nunca sai do banco; só se ele existe

	CreatedAt time.Time
	UpdatedAt time.Time
	CreatedBy uuid.UUID
	UpdatedBy *uuid.UUID
}

// TechnicalAssistant mantém o campo antigo da resposta: é ter o papel TECNICO.
func (e *Employee) TechnicalAssistant() bool { return e.HasRole(RoleTecnico, time.Now()) }

// HasRole diz se o papel vale na data.
func (e *Employee) HasRole(role string, on time.Time) bool {
	for _, r := range e.Roles {
		if r.Role == role && r.ValidOn(on) {
			return true
		}
	}
	return false
}

// AssignmentChange é uma linha do histórico de lotação.
type AssignmentChange struct {
	ChangedAt         time.Time
	ChangedBy         *uuid.UUID
	ChangedByEmail    string
	ContractType      string
	JobPositionID     *int64
	JobPositionName   string
	DepartmentID      *uuid.UUID // somente leitura; grava-se pelo código
	DepartmentCode    string
	DepartmentName    string
	CostCenterID      *int64
	CostCenterCode    string
	ManagerEmployeeID *int64
	ManagerName       string
	HourlyCost        *decimal.Decimal
	Situation         string
}

// CompanyUser é um login da empresa, com o funcionário a que já está ligado.
type CompanyUser struct {
	UserID       uuid.UUID
	Name         string
	Email        string
	Active       bool
	EmployeeCode *int64
	EmployeeName string
}

// JobPosition é o cargo do catálogo da empresa.
type JobPosition struct {
	ID          int64
	Code        string
	Name        string
	CBO         string
	Description string
	Active      bool
}
