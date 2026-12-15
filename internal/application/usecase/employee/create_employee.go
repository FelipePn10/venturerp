package employee

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
)

type CreateEmployeeUseCase struct {
	Repo repository.EmployeeRepository
	Auth ports.AuthService
}

func (uc *CreateEmployeeUseCase) Execute(ctx context.Context, dto request.CreateEmployeeDTO) (*response.EmployeeResponse, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	e := entity.Employee{Code: dto.Code}
	if err := applyFields(ctx, uc.Repo, &e, dto.EmployeeFieldsDTO); err != nil {
		return nil, err
	}
	created, err := entity.NewEmployee(e, actor)
	if err != nil {
		return nil, err
	}
	if err := checkManager(ctx, uc.Repo, created, nil); err != nil {
		return nil, err
	}
	saved, err := uc.Repo.Create(ctx, created)
	if err != nil {
		return nil, err
	}
	return toEmployeeResponse(saved), nil
}
