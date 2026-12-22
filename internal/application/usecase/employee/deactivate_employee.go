package employee

import (
	"context"
	"fmt"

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
	if err := soAdminDesligaAdmin(ctx, uc.Auth, uc.Repo, e.UserID); err != nil {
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

// soAdminDesligaAdmin: desligar, inativar ou trocar o login do funcionário de
// um administrador bloqueia o acesso dele — decisão de administrador.
func soAdminDesligaAdmin(ctx context.Context, auth ports.AuthService, repo any, login *uuid.UUID) error {
	if login == nil || ehAdmin(ctx, auth) {
		return nil
	}
	r, ok := repo.(interface {
		LoginEhAdministrador(context.Context, uuid.UUID) (bool, error)
	})
	if !ok {
		return nil
	}
	adm, err := r.LoginEhAdministrador(ctx, *login)
	if err != nil {
		return err
	}
	if adm {
		return fmt.Errorf("%w: o login deste funcionário é de administrador — só outro administrador o desliga, inativa ou troca o login", errorsuc.ErrUnauthorized)
	}
	return nil
}
