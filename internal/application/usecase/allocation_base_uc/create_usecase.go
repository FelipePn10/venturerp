package allocation_base_uc

import (
	"context"
	"fmt"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/allocation_base/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/allocation_base/repository"
)

type CreateAllocationBaseUseCase struct {
	Repo repository.AllocationBaseRepository
	Auth ports.AuthService
}

func (uc *CreateAllocationBaseUseCase) Execute(
	ctx context.Context,
	dto request.CreateAllocationBaseDTO,
) (*response.AllocationBaseResponse, error) {
	if !uc.Auth.CreateAllocation(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}

	ab := &entity.AllocationBase{
		Code:        dto.Code,
		Description: dto.Description,
		Period:      dto.Period,
		Observation: dto.Observation,
		CreatedBy:   dto.CreatedBy,
	}

	itens := make([]*entity.AllocationBaseItem, 0, len(dto.Items))
	for _, item := range dto.Items {
		itens = append(itens, &entity.AllocationBaseItem{CostCenterCode: item.CostCenterCode, Amount: item.Amount, Percentage: item.Percentage})
	}
	// Base e linhas na mesma transação quando o repositório oferece.
	if t, ok := uc.Repo.(interface {
		CriarComItens(context.Context, *entity.AllocationBase, []*entity.AllocationBaseItem) (*entity.AllocationBase, error)
	}); ok {
		result, err := t.CriarComItens(ctx, ab, itens)
		if err != nil {
			return nil, err
		}
		return toAllocationBaseResponse(result), nil
	}

	result, err := uc.Repo.Create(ctx, ab)
	if err != nil {
		return nil, err
	}

	for _, item := range dto.Items {
		_, err := uc.Repo.AddItem(ctx, &entity.AllocationBaseItem{
			AllocationBaseCode: result.Code,
			CostCenterCode:     item.CostCenterCode,
			Amount:             item.Amount,
			Percentage:         item.Percentage,
		})
		if err != nil {
			return nil, fmt.Errorf("adding base item: %w", err)
		}
	}

	return toAllocationBaseResponse(result), nil
}
