package employee

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
	"github.com/google/uuid"
)

type DeactivateEmployeeUseCase struct {
	Repo repository.EmployeeRepository
	Auth ports.AuthService
}

func (uc *DeactivateEmployeeUseCase) Execute(ctx context.Context, code int64) error {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return errorsuc.ErrUnauthorized
	}
	e, err := uc.Repo.GetByCode(ctx, code)
	if err != nil {
		return err
	}
	if err := naoDesligaASiMesmo(e, actor); err != nil {
		return err
	}
	return uc.Repo.Deactivate(ctx, code)
}

// naoDesligaASiMesmo: desligar ou inativar o funcionário bloqueia o login
// ligado a ele nesta empresa — quem está logado não tranca a própria porta.
func naoDesligaASiMesmo(e *entity.Employee, actor uuid.UUID) error {
	if e.UserID != nil && *e.UserID == actor {
		return errorsuc.NewValidationError("você não pode desligar nem inativar o próprio cadastro: o seu login seria bloqueado nesta empresa; peça a outra pessoa")
	}
	return nil
}
