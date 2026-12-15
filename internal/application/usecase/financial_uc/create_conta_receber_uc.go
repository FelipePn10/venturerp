package financial_uc

import (
	"context"
	"github.com/FelipePn10/panossoerp/internal/pkg/datetime"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/repository"
	"github.com/shopspring/decimal"
)

type CreateContaReceberUseCase struct {
	Repo repository.FinancialRepository
	Auth ports.AuthService
}

func (uc *CreateContaReceberUseCase) Execute(
	ctx context.Context, dto request.CreateContaReceberDTO,
) (*entity.ContaReceber, error) {
	if !uc.Auth.CanCreateContaReceber(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}

	userID, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}

	dataEmissao, msg := datetime.Obrigatoria("data de emissão", dto.DataEmissao)
	if msg != "" {
		return nil, errorsuc.NewValidationError(msg)
	}
	dataVencimento, msg := datetime.Obrigatoria("data de vencimento", dto.DataVencimento)
	if msg != "" {
		return nil, errorsuc.NewValidationError(msg)
	}

	// QA-085: título de valor zero/negativo ou com desconto que come o valor
	// inteiro entrava e distorcia o contas a receber.
	if !dto.ValorBruto.IsPositive() {
		return nil, errorsuc.NewValidationError("o valor do título deve ser maior que zero")
	}
	if dto.Desconto.IsNegative() || dto.Desconto.GreaterThanOrEqual(dto.ValorBruto) {
		return nil, errorsuc.NewValidationError("o desconto não pode ser negativo nem chegar ao valor do título")
	}

	c := &entity.ContaReceber{
		NumeroDocumento: dto.NumeroDocumento,
		ClienteID:       dto.ClienteID,
		FiscalExitID:    dto.FiscalExitID,
		SalesOrderID:    dto.SalesOrderID,
		DataLancamento:  time.Now(),
		DataEmissao:     dataEmissao,
		DataVencimento:  dataVencimento,
		ValorBruto:      dto.ValorBruto,
		Desconto:        dto.Desconto,
		Juros:           decimal.Zero,
		Multa:           decimal.Zero,
		ValorRecebido:   decimal.Zero,
		ParcelaNumero:   dto.ParcelaNumero,
		ParcelaTotal:    dto.ParcelaTotal,
		FormaPagamento:  dto.FormaPagamento,
		PlanoContasID:   dto.PlanoContasID,
		CentroCustoID:   dto.CentroCustoID,
		Status:          entity.ContaReceberStatusPendente,
		IsActive:        true,
		CriadoPor:       userID,
	}

	c.CreatedAt = time.Now()
	c.UpdatedAt = time.Now()

	created, err := uc.Repo.CreateContaReceber(ctx, c)
	if err != nil {
		return nil, err
	}
	return created, nil
}
