package employee

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
)

type UpdateEmployeeUseCase struct {
	Repo repository.EmployeeRepository
	Auth ports.AuthService
}

// Execute mescla: o que não veio no corpo continua como está.
func (uc *UpdateEmployeeUseCase) Execute(ctx context.Context, dto request.UpdateEmployeeDTO) (*response.EmployeeResponse, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	e, err := uc.Repo.GetByCode(ctx, dto.Code)
	if err != nil {
		return nil, err
	}
	previousManager := e.ManagerEmployeeID
	loginAntes, ativoAntes := e.UserID, e.Situation == entity.EmployeeActive && e.TerminationDate == nil
	if dto.Situation != nil && strings.TrimSpace(*dto.Situation) != "" {
		sit := entity.EmployeeSituation(strings.ToUpper(strings.TrimSpace(*dto.Situation)))
		if sit != entity.EmployeeActive && sit != entity.EmployeeInactive {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("situação inválida: %s", *dto.Situation))
		}
		e.Situation = sit
	}
	if err := applyFields(ctx, uc.Repo, e, dto.EmployeeFieldsDTO); err != nil {
		return nil, err
	}
	// Reativar com desligamento já ocorrido não faz sentido: o desligamento manda.
	if err := e.Normalize(time.Now()); err != nil {
		return nil, err
	}
	if err := checkManager(ctx, uc.Repo, e, previousManager); err != nil {
		return nil, err
	}
	if e.Situation != entity.EmployeeActive || e.TerminationDate != nil {
		if err := naoDesligaASiMesmo(e, actor); err != nil {
			return nil, err
		}
	}
	trocouLogin := (loginAntes == nil) != (e.UserID == nil) || (loginAntes != nil && e.UserID != nil && *loginAntes != *e.UserID)
	desligou := ativoAntes && (e.Situation != entity.EmployeeActive || e.TerminationDate != nil)
	if trocouLogin || desligou {
		if err := soAdminDesligaAdmin(ctx, uc.Auth, uc.Repo, loginAntes); err != nil {
			return nil, err
		}
	}
	salario, tipo, err := uc.Repo.SalaryOf(ctx, e.Code)
	if err != nil {
		return nil, err
	}
	e.HourlyCost = entity.HourlyCostOf(salario, tipo, e.WeeklyHours)
	e.UpdatedBy = &actor
	updated, err := uc.Repo.Update(ctx, e)
	if err != nil {
		return nil, err
	}
	return toEmployeeResponse(updated), nil
}
