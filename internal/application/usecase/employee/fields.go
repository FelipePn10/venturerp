package employee

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
	"github.com/google/uuid"
)

// optDate lê AAAA-MM-DD; "" limpa; data inválida é erro (não some calada).
func optDate(campo, s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("%s inválida: use AAAA-MM-DD", campo))
	}
	return &t, nil
}

func fmtDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

func optID(v int64) *int64 {
	if v <= 0 {
		return nil
	}
	return &v
}

func optUUID(campo, s string) (*uuid.UUID, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	u, err := uuid.Parse(s)
	if err != nil {
		return nil, errorsuc.NewValidationError(campo + " inválido")
	}
	return &u, nil
}

// applyFields copia para o funcionário só os campos que vieram.
func applyFields(ctx context.Context, repo repository.EmployeeRepository, e *entity.Employee, f request.EmployeeFieldsDTO) error {
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	set(&e.Name, f.Name)
	set(&e.SocialName, f.SocialName)
	set(&e.TerminationReason, f.TerminationReason)
	set(&e.TerminationNotes, f.TerminationNotes)
	set(&e.ContractType, f.ContractType)
	set(&e.WorkShift, f.WorkShift)
	set(&e.WorkEmail, f.WorkEmail)
	set(&e.WorkPhone, f.WorkPhone)
	set(&e.Notes, f.Notes)
	if f.ParticipatesBudget != nil {
		e.ParticipatesBudget = *f.ParticipatesBudget
	}
	var err error
	if f.AdmissionDate != nil {
		if e.AdmissionDate, err = optDate("data de admissão", *f.AdmissionDate); err != nil {
			return err
		}
	}
	if f.TerminationDate != nil {
		if e.TerminationDate, err = optDate("data de desligamento", *f.TerminationDate); err != nil {
			return err
		}
	}
	if f.JobPositionID != nil {
		e.JobPositionID = optID(*f.JobPositionID)
	}
	if f.CostCenterID != nil {
		e.CostCenterID = optID(*f.CostCenterID)
	}
	if f.DepartmentCode != nil {
		e.DepartmentCode = strings.TrimSpace(*f.DepartmentCode)
	}
	if f.UserID != nil {
		if e.UserID, err = optUUID("usuário", *f.UserID); err != nil {
			return err
		}
	}
	if f.WeeklyHours != nil {
		e.WeeklyHours = f.WeeklyHours
		if f.WeeklyHours.IsZero() {
			e.WeeklyHours = nil
		}
	}
	// HourlyCost do corpo é ignorado: o custo-hora é calculado (salário ÷ jornada).
	if f.ManagerCode != nil {
		e.ManagerEmployeeID = nil
		if *f.ManagerCode > 0 {
			m, err := repo.GetByCode(ctx, *f.ManagerCode)
			if err != nil {
				return errorsuc.NewValidationError(fmt.Sprintf("gestor %d não é funcionário desta empresa", *f.ManagerCode))
			}
			e.ManagerEmployeeID = &m.ID
		}
	}
	return applyRoles(e, f)
}

// applyRoles: a lista nova substitui a gravada. Sem lista, os campos antigos
// (`role` e `technical_assistant`) ainda acrescentam o papel correspondente.
func applyRoles(e *entity.Employee, f request.EmployeeFieldsDTO) error {
	if f.Roles != nil {
		roles := make([]entity.EmployeeRole, 0, len(*f.Roles))
		for _, r := range *f.Roles {
			from, err := optDate("início do papel", deref(r.ValidFrom))
			if err != nil {
				return err
			}
			until, err := optDate("fim do papel", deref(r.ValidUntil))
			if err != nil {
				return err
			}
			roles = append(roles, entity.EmployeeRole{Role: r.Role, ValidFrom: from, ValidUntil: until})
		}
		e.Roles = roles
		return nil
	}
	add := func(role string) {
		if !e.HasRole(role, time.Now()) {
			e.Roles = append(e.Roles, entity.EmployeeRole{Role: role})
		}
	}
	if f.TechnicalAssistant != nil {
		if *f.TechnicalAssistant {
			add(entity.RoleTecnico)
		} else {
			e.Roles = removeRole(e.Roles, entity.RoleTecnico)
		}
	}
	if f.Role != nil {
		if r, err := entity.CanonicalRole(*f.Role); err == nil && r != entity.RolePlanejador {
			add(r)
		}
	}
	return nil
}

func removeRole(in []entity.EmployeeRole, role string) []entity.EmployeeRole {
	out := in[:0]
	for _, r := range in {
		if r.Role != role {
			out = append(out, r)
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// checkManager recusa gestor inativo (salvo o que já estava gravado) e
// hierarquia circular (A gere B que gere A).
func checkManager(ctx context.Context, repo repository.EmployeeRepository, e *entity.Employee, previous *int64) error {
	if e.ManagerEmployeeID == nil {
		return nil
	}
	all, err := repo.List(ctx)
	if err != nil {
		return err
	}
	byID := make(map[int64]*entity.Employee, len(all))
	for _, x := range all {
		byID[x.ID] = x
	}
	m, ok := byID[*e.ManagerEmployeeID]
	if !ok {
		return errorsuc.NewValidationError("o gestor não é funcionário desta empresa")
	}
	if m.Situation != entity.EmployeeActive && (previous == nil || *previous != m.ID) {
		return errorsuc.NewValidationError(fmt.Sprintf("o gestor %s está inativo", m.Name))
	}
	for cur, steps := m, 0; cur != nil && steps <= len(all); steps++ {
		if e.ID != 0 && cur.ID == e.ID {
			return errorsuc.NewValidationError("a hierarquia ficaria circular: o gestor escolhido responde a este funcionário")
		}
		if cur.ManagerEmployeeID == nil {
			break
		}
		cur = byID[*cur.ManagerEmployeeID]
	}
	return nil
}
