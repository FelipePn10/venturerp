package repository

import (
	"context"
	"github.com/shopspring/decimal"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/google/uuid"
)

type EmployeeRepository interface {
	// Create numera quando o código vem 0.
	Create(ctx context.Context, e *entity.Employee) (*entity.Employee, error)
	Update(ctx context.Context, e *entity.Employee) (*entity.Employee, error)
	GetByCode(ctx context.Context, code int64) (*entity.Employee, error)
	// SalaryOf lê salário e tipo nos dados pessoais (vazio quando não há).
	SalaryOf(ctx context.Context, code int64) (*decimal.Decimal, string, error)
	// SetHourlyCost grava o custo-hora calculado.
	SetHourlyCost(ctx context.Context, code int64, v decimal.Decimal) error
	GetByUserID(ctx context.Context, userID uuid.UUID) (*entity.Employee, error)
	List(ctx context.Context) ([]*entity.Employee, error)
	// ListByRole devolve os ativos com o papel valendo hoje.
	ListByRole(ctx context.Context, role string) ([]*entity.Employee, error)
	Deactivate(ctx context.Context, code int64) error
	History(ctx context.Context, code int64) ([]entity.AssignmentChange, error)
	// CompanyUsers são os logins da empresa, para o vínculo com o funcionário.
	CompanyUsers(ctx context.Context) ([]entity.CompanyUser, error)

	GetPersonalData(ctx context.Context, code int64) (*entity.PersonalData, error)
	SavePersonalData(ctx context.Context, code int64, p *entity.PersonalData, by uuid.UUID) error
	ListDependents(ctx context.Context, code int64) ([]entity.Dependent, error)
	SaveDependent(ctx context.Context, code int64, d *entity.Dependent) (*entity.Dependent, error)
	DeleteDependent(ctx context.Context, code, id int64) error

	ListJobPositions(ctx context.Context) ([]entity.JobPosition, error)
	SaveJobPosition(ctx context.Context, j *entity.JobPosition) (*entity.JobPosition, error)
	DeleteJobPosition(ctx context.Context, id int64) error
}

// ShopFloorRepository guarda o que o chão de fábrica usa do funcionário:
// crachá/PIN, habilitações e as horas por pessoa. Tudo pela empresa da sessão.
type ShopFloorRepository interface {
	GetSettings(ctx context.Context) (entity.ShopFloorSettings, error)
	SaveSettings(ctx context.Context, s entity.ShopFloorSettings, by uuid.UUID) error

	ListQualifications(ctx context.Context) ([]entity.Qualification, error)
	GetQualification(ctx context.Context, id int64) (*entity.Qualification, error)
	// SaveQualification grava a habilitação e troca as operações/máquinas que a exigem.
	SaveQualification(ctx context.Context, q *entity.Qualification) (*entity.Qualification, error)
	DeleteQualification(ctx context.Context, id int64) error
	ListEmployeeQualifications(ctx context.Context, employeeID int64) ([]entity.EmployeeQualification, error)
	SaveEmployeeQualification(ctx context.Context, g *entity.EmployeeQualification) (*entity.EmployeeQualification, error)
	DeleteEmployeeQualification(ctx context.Context, employeeID, id int64) error

	SetBadge(ctx context.Context, employeeID int64, badge *string) error
	// SetPIN grava o hash do PIN (vazio apaga) e destrava o crachá.
	SetPIN(ctx context.Context, employeeID int64, pin string) error
	// VerifyPIN confere o PIN, conta os erros e trava o crachá após MaxPINAttempts.
	VerifyPIN(ctx context.Context, employeeID int64, pin string) error
	FindByBadge(ctx context.Context, badge string) (*entity.Employee, error)

	// Crew lê as pessoas, com custo-hora e as habilitações exigidas pela etapa
	// da OF (operação do roteiro) e pela máquina que elas não têm válidas no dia.
	Crew(ctx context.Context, employeeIDs []int64, orderOperationID, machineID *int64, day time.Time) ([]entity.CrewMember, error)
	// RecordLabor grava as horas por pessoa (use o repositório da transação).
	RecordLabor(ctx context.Context, entries []entity.LaborEntry) error
}
