package employee

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/employeeresolution"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
)

// CrewMemberInput é uma pessoa como veio da tela ou do posto: pelo crachá ou
// pelo código (o id interno também é aceito, como no apontamento antigo).
type CrewMemberInput struct {
	// ID é a chave interna já conhecida (o posto guarda o id); sem resolução por código.
	ID       *int64
	CodeOrID *int64
	Badge    string
	PIN      string
	Hours    *decimal.Decimal
}

// CrewInput descreve o apontamento que a equipe vai assinar.
type CrewInput struct {
	Members          []CrewMemberInput
	OrderOperationID *int64
	MachineID        *int64
	Day              time.Time
	// DefaultHours vale para quem veio sem horas próprias.
	DefaultHours decimal.Decimal
}

// Crew é a equipe conferida, pronta para virar horas por pessoa.
type Crew struct {
	Members  []entity.CrewMember
	Warnings []string
	Policy   string
}

// LeaderID é quem fica como operador do apontamento (o primeiro da equipe).
func (c Crew) LeaderID() int64 { return c.Members[0].EmployeeID }

// Entries monta as linhas de horas; quem não tem habilitação fica marcado.
func (c Crew) Entries(orderID int64, orderOperationID, appointmentID *int64, day time.Time, source string, by uuid.UUID) []entity.LaborEntry {
	out := make([]entity.LaborEntry, 0, len(c.Members))
	for _, m := range c.Members {
		e := entity.LaborEntry{ProductionOrderID: orderID, OrderOperationID: orderOperationID, AppointmentID: appointmentID,
			EmployeeID: m.EmployeeID, WorkDate: day, Hours: m.Hours, HourlyCost: m.HourlyCost, Source: source, CreatedBy: by}
		if len(m.Missing) > 0 && c.Policy != entity.QualificationNone {
			falta := strings.Join(m.Missing, ", ")
			e.QualificationMissing = &falta
		}
		out = append(out, e)
	}
	return out
}

// ShopFloorUseCase identifica quem aponta (crachá/PIN) e confere a equipe.
type ShopFloorUseCase struct {
	Repo      repository.ShopFloorRepository
	Employees repository.EmployeeRepository
	Auth      ports.AuthService
}

// PrepareCrew resolve cada pessoa, exige o PIN quando a empresa pede e aplica
// a política de habilitação. O PIN é dispensado para quem aponta por si (o
// login já identifica) e para o administrador lançando por outro.
func (uc *ShopFloorUseCase) PrepareCrew(ctx context.Context, in CrewInput) (*Crew, error) {
	if len(in.Members) == 0 {
		return nil, errorsuc.NewValidationError("informe o operador")
	}
	settings, err := uc.Repo.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	self, _ := uc.SelfID(ctx)
	admin := false
	if a, ok := uc.Auth.(interface{ IsAdmin(context.Context) bool }); ok {
		admin = a.IsAdmin(ctx)
	}

	ids := make([]int64, 0, len(in.Members))
	for _, m := range in.Members {
		var id int64
		switch {
		case m.ID != nil && *m.ID > 0:
			id = *m.ID // Crew abaixo recusa quem não é da empresa
		case strings.TrimSpace(m.Badge) != "":
			e, err := uc.Repo.FindByBadge(ctx, strings.TrimSpace(m.Badge))
			if err != nil {
				return nil, err
			}
			id = e.ID
		case m.CodeOrID != nil && *m.CodeOrID > 0:
			if id, err = employeeresolution.ResolveID(ctx, uc.Employees, *m.CodeOrID); err != nil {
				return nil, err
			}
		default:
			return nil, errorsuc.NewValidationError("informe o crachá ou o código de cada pessoa da equipe")
		}
		switch {
		case m.PIN != "":
			// PIN informado é conferido sempre: errado não passa nem quando não era exigido.
			if err := uc.Repo.VerifyPIN(ctx, id, m.PIN); err != nil {
				return nil, err
			}
		case settings.RequirePIN && id != self && !admin:
			return nil, errorsuc.NewValidationError(fmt.Sprintf("informe o PIN do funcionário %s", uc.nome(ctx, id)))
		}
		ids = append(ids, id)
	}

	day := in.Day
	if day.IsZero() {
		day = time.Now()
	}
	members, err := uc.Repo.Crew(ctx, ids, in.OrderOperationID, in.MachineID, day)
	if err != nil {
		return nil, err
	}
	for i := range members {
		members[i].Hours = in.DefaultHours
		if h := in.Members[i].Hours; h != nil {
			members[i].Hours = *h
		}
	}
	warnings, err := entity.CheckCrew(settings.QualificationPolicy, members)
	if err != nil {
		return nil, err
	}
	return &Crew{Members: members, Warnings: warnings, Policy: settings.QualificationPolicy}, nil
}

// SelfID é o funcionário (ativo) ligado ao login da sessão.
func (uc *ShopFloorUseCase) SelfID(ctx context.Context) (int64, bool) {
	uid, err := uc.Auth.UserID(ctx)
	if err != nil {
		return 0, false
	}
	me, err := uc.Employees.GetByUserID(ctx, uid)
	if err != nil || me == nil || me.Situation != entity.EmployeeActive {
		return 0, false
	}
	return me.ID, true
}

func (uc *ShopFloorUseCase) nome(ctx context.Context, id int64) string {
	if m, err := uc.Repo.Crew(ctx, []int64{id}, nil, nil, time.Now()); err == nil && len(m) == 1 {
		return m[0].Name
	}
	return fmt.Sprint(id)
}

// ── Cadastros do chão de fábrica ──

func (uc *ShopFloorUseCase) canEdit(ctx context.Context) error {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return errorsuc.ErrUnauthorized
	}
	return nil
}

func (uc *ShopFloorUseCase) Settings(ctx context.Context) (entity.ShopFloorSettings, error) {
	return uc.Repo.GetSettings(ctx)
}

// SaveSettings: as regras valem para a fábrica inteira; só o administrador muda.
func (uc *ShopFloorUseCase) SaveSettings(ctx context.Context, s entity.ShopFloorSettings) (entity.ShopFloorSettings, error) {
	if a, ok := uc.Auth.(interface{ IsAdmin(context.Context) bool }); !ok || !a.IsAdmin(ctx) {
		return s, errorsuc.ErrUnauthorized
	}
	if err := s.Normalize(); err != nil {
		return s, err
	}
	uid, err := uc.Auth.UserID(ctx)
	if err != nil {
		return s, errorsuc.ErrUnauthorized
	}
	if err := uc.Repo.SaveSettings(ctx, s, uid); err != nil {
		return s, err
	}
	return uc.Repo.GetSettings(ctx)
}

func (uc *ShopFloorUseCase) Qualifications(ctx context.Context) ([]entity.Qualification, error) {
	return uc.Repo.ListQualifications(ctx)
}

func (uc *ShopFloorUseCase) SaveQualification(ctx context.Context, q entity.Qualification) (*entity.Qualification, error) {
	if err := uc.canEdit(ctx); err != nil {
		return nil, err
	}
	if err := q.Normalize(); err != nil {
		return nil, err
	}
	return uc.Repo.SaveQualification(ctx, &q)
}

func (uc *ShopFloorUseCase) DeleteQualification(ctx context.Context, id int64) error {
	if err := uc.canEdit(ctx); err != nil {
		return err
	}
	return uc.Repo.DeleteQualification(ctx, id)
}

func (uc *ShopFloorUseCase) employee(ctx context.Context, code int64) (*entity.Employee, error) {
	return uc.Employees.GetByCode(ctx, code)
}

func (uc *ShopFloorUseCase) EmployeeQualifications(ctx context.Context, code int64) ([]entity.EmployeeQualification, error) {
	e, err := uc.employee(ctx, code)
	if err != nil {
		return nil, err
	}
	return uc.Repo.ListEmployeeQualifications(ctx, e.ID)
}

func (uc *ShopFloorUseCase) GrantQualification(ctx context.Context, code int64, g entity.EmployeeQualification) (*entity.EmployeeQualification, error) {
	if err := uc.canEdit(ctx); err != nil {
		return nil, err
	}
	e, err := uc.employee(ctx, code)
	if err != nil {
		return nil, err
	}
	q, err := uc.Repo.GetQualification(ctx, g.QualificationID)
	if err != nil {
		var nf *errorsuc.NotFoundError
		if errors.As(err, &nf) {
			return nil, errorsuc.NewValidationError("a habilitação informada não existe nesta empresa")
		}
		return nil, err
	}
	g.EmployeeID = e.ID
	if g.CreatedBy, err = uc.Auth.UserID(ctx); err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	if err := g.Normalize(q.ValidityMonths); err != nil {
		return nil, err
	}
	return uc.Repo.SaveEmployeeQualification(ctx, &g)
}

func (uc *ShopFloorUseCase) RevokeQualification(ctx context.Context, code, id int64) error {
	if err := uc.canEdit(ctx); err != nil {
		return err
	}
	e, err := uc.employee(ctx, code)
	if err != nil {
		return err
	}
	return uc.Repo.DeleteEmployeeQualification(ctx, e.ID, id)
}

// SetBadge troca o crachá (vazio tira).
func (uc *ShopFloorUseCase) SetBadge(ctx context.Context, code int64, badge string) error {
	if err := uc.canEdit(ctx); err != nil {
		return err
	}
	b, err := entity.NormalizeBadge(badge)
	if err != nil {
		return err
	}
	e, err := uc.employee(ctx, code)
	if err != nil {
		return err
	}
	return uc.Repo.SetBadge(ctx, e.ID, b)
}

// SetPIN: quem cadastra funcionário define/zera o PIN de qualquer um; o
// próprio funcionário (login vinculado) troca o dele.
func (uc *ShopFloorUseCase) SetPIN(ctx context.Context, code int64, pin string) error {
	e, err := uc.employee(ctx, code)
	if err != nil {
		return err
	}
	if !uc.Auth.CanCreateEmployee(ctx) {
		uid, err := uc.Auth.UserID(ctx)
		if err != nil || e.UserID == nil || *e.UserID != uid {
			return errorsuc.ErrUnauthorized
		}
	}
	if pin != "" {
		if err := entity.ValidatePIN(pin); err != nil {
			return err
		}
	}
	return uc.Repo.SetPIN(ctx, e.ID, pin)
}
