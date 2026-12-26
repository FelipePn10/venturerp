package supplier_uc

import (
	"context"
	"fmt"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
)

func contaDoDTO(dto request.SupplierBankAccountDTO) (*entity.SupplierBankAccount, error) {
	c, err := entity.NewSupplierBankAccount(entity.SupplierBankAccountInput{
		BankCode: dto.BankCode, Agency: dto.Agency, AgencyDigit: dto.AgencyDigit, Account: dto.Account,
		AccountDigit: dto.AccountDigit, AccountType: dto.AccountType, HolderName: dto.HolderName,
		HolderDocument: dto.HolderDocument, PixKeyType: dto.PixKeyType, PixKey: dto.PixKey, IsDefault: dto.IsDefault,
	})
	if err != nil {
		return nil, err
	}
	c.ID = dto.ID
	return c, nil
}

// AddBankAccount grava uma conta ou chave PIX do fornecedor.
func (uc *SupplierUseCase) AddBankAccount(ctx context.Context, dto request.SupplierBankAccountDTO) (*response.SupplierBankAccountResponse, error) {
	if dto.SupplierCode <= 0 {
		return nil, errorsuc.NewValidationError("informe o fornecedor da conta")
	}
	c, err := contaDoDTO(dto)
	if err != nil {
		return nil, err
	}
	if uc.auth != nil {
		if u, err := uc.auth.UserID(ctx); err == nil {
			c.CreatedBy = &u
		}
	}
	salva, err := uc.repo.AddBankAccount(ctx, dto.SupplierCode, c)
	if err != nil {
		return nil, err
	}
	return toBankAccountResponse(salva), nil
}

// UpdateBankAccount altera a conta; a conta tem de ser do fornecedor informado.
func (uc *SupplierUseCase) UpdateBankAccount(ctx context.Context, dto request.SupplierBankAccountDTO) (*response.SupplierBankAccountResponse, error) {
	if dto.ID <= 0 || dto.SupplierCode <= 0 {
		return nil, errorsuc.NewValidationError("informe a conta e o fornecedor")
	}
	c, err := contaDoDTO(dto)
	if err != nil {
		return nil, err
	}
	salva, err := uc.repo.UpdateBankAccount(ctx, dto.SupplierCode, c)
	if err != nil {
		return nil, err
	}
	return toBankAccountResponse(salva), nil
}

func (uc *SupplierUseCase) ListBankAccounts(ctx context.Context, supplierCode int64) ([]*response.SupplierBankAccountResponse, error) {
	lista, err := uc.repo.ListBankAccounts(ctx, supplierCode)
	if err != nil {
		return nil, err
	}
	out := make([]*response.SupplierBankAccountResponse, 0, len(lista))
	for _, c := range lista {
		out = append(out, toBankAccountResponse(c))
	}
	return out, nil
}

// ConfirmBankAccount: a segunda pessoa confirma a conta incluída ou alterada —
// só então a remessa paga nela (dupla confirmação).
func (uc *SupplierUseCase) ConfirmBankAccount(ctx context.Context, id int64) (*response.SupplierBankAccountResponse, error) {
	if id <= 0 {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("conta bancária %d inválida", id))
	}
	c, err := uc.repo.ConfirmBankAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	return toBankAccountResponse(c), nil
}

// DeactivateBankAccount inativa a conta (fica no histórico dos pagamentos já feitos).
func (uc *SupplierUseCase) DeactivateBankAccount(ctx context.Context, id int64) error {
	if id <= 0 {
		return errorsuc.NewValidationError(fmt.Sprintf("conta bancária %d inválida", id))
	}
	return uc.repo.DeactivateBankAccount(ctx, id)
}
