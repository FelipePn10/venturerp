package financial_uc

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/repository"
)

type ApproveContaPagarUseCase struct {
	Repo repository.FinancialRepository
	Auth ports.AuthService
}

func (uc *ApproveContaPagarUseCase) Execute(ctx context.Context, id int64) error {
	if !uc.Auth.CanApproveContaPagar(ctx) {
		return errorsuc.ErrUnauthorized
	}

	userID, err := uc.Auth.UserID(ctx)
	if err != nil {
		return err
	}

	// Só o título que ainda aguarda aprovação é aprovado. Aprovar o pago ou o
	// cancelado o devolvia para "aprovado": a dívida quitada voltava a constar
	// em aberto e podia ser paga de novo.
	cp, err := uc.Repo.GetContaPagar(ctx, id)
	if err != nil {
		return err
	}
	if cp.Status != entity.ContaPagarStatusPendente && cp.Status != entity.ContaPagarStatusVencido {
		return errorsuc.NewValidationError(fmt.Sprintf("só título pendente ou vencido pode ser aprovado; este está %s", cp.Status))
	}
	if err := uc.conferirAprovadorDiferente(ctx, id, cp.CriadoPor, userID); err != nil {
		return err
	}
	return uc.Repo.ApproveContaPagar(ctx, id, userID)
}

// regraDoLancador é a regra opcional da empresa: quem digitou o título no
// contas a pagar não o aprova (segregação de funções). Título gerado pela nota,
// pelo pedido ou pelo frete já passou por outra aprovação e fica de fora.
type regraDoLancador interface {
	AprovadorDiferenteDoLancador(ctx context.Context) (bool, error)
	TituloLancadoAMao(ctx context.Context, id int64) (bool, error)
}

func (uc *ApproveContaPagarUseCase) conferirAprovadorDiferente(ctx context.Context, id int64, lancador, aprovador uuid.UUID) error {
	regra, ok := uc.Repo.(regraDoLancador)
	if !ok || lancador == uuid.Nil || lancador != aprovador {
		return nil
	}
	exige, err := regra.AprovadorDiferenteDoLancador(ctx)
	if err != nil || !exige {
		return err
	}
	manual, err := regra.TituloLancadoAMao(ctx, id)
	if err != nil || !manual {
		return err
	}
	return errorsuc.NewForbiddenError("quem lançou o título não o aprova nesta empresa: peça a aprovação a outra pessoa do financeiro")
}

// Reject recusa o título pendente com o motivo (QA-065: antes a tela chamava a
// aprovação e o título rejeitado ficava liberado para pagamento).
func (uc *ApproveContaPagarUseCase) Reject(ctx context.Context, id int64, motivo string) error {
	if !uc.Auth.CanApproveContaPagar(ctx) {
		return errorsuc.ErrUnauthorized
	}
	userID, err := uc.Auth.UserID(ctx)
	if err != nil {
		return err
	}
	motivo = strings.TrimSpace(motivo)
	if len([]rune(motivo)) < 5 {
		return errorsuc.NewValidationError("informe o motivo da rejeição (ao menos 5 caracteres)")
	}
	cp, err := uc.Repo.GetContaPagar(ctx, id)
	if err != nil {
		return err
	}
	if cp.Status != entity.ContaPagarStatusPendente && cp.Status != entity.ContaPagarStatusVencido {
		return errorsuc.NewValidationError(fmt.Sprintf("só título pendente ou vencido pode ser rejeitado; este está %s", cp.Status))
	}
	return uc.Repo.RejectContaPagar(ctx, id, userID, motivo)
}
