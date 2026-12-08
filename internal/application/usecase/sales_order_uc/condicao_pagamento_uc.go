package sales_order_uc

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	custentity "github.com/FelipePn10/panossoerp/internal/domain/customer/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/sales_order/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/sales_order/repository"
)

// CondicaoDoPedido troca só a condição da capa, na transação da troca.
type CondicaoDoPedido interface {
	TravarCapa(ctx context.Context, code int64) (status string, condicao *int64, bloqueado bool, err error)
	GravarCondicao(ctx context.Context, code, condicao int64, autor uuid.UUID, complemento string) error
}

// CondicoesDePagamento lê o cadastro de condições (VFIN0110).
type CondicoesDePagamento interface {
	GetPaymentConditionByCode(ctx context.Context, code int64) (*custentity.PaymentCondition, error)
}

// AnaliseDeCredito é a mesma análise da confirmação do pedido.
type AnaliseDeCredito interface {
	Check(ctx context.Context, code int64, pedidos repository.SalesOrderRepository) (bool, error)
}

// AlterarCondicaoPagamentoUseCase troca a condição de pagamento de um pedido já
// gravado e ainda não faturado. A condição decide as parcelas e os títulos da
// nota (que a lê do pedido na prévia e na autorização) e o tipo de análise de
// crédito: pedido já confirmado passa de novo pela análise, porque uma condição
// mais longa pode passar do limite que a anterior respeitava.
type AlterarCondicaoPagamentoUseCase struct {
	Repo       repository.SalesOrderRepository
	Auth       ports.AuthService
	Condicoes  CondicoesDePagamento
	Credito    AnaliseDeCredito
	Transacao  EmTransacao
	Aprovacoes Aprovacoes
}

// ResultadoCondicao diz se a troca mandou o pedido para a liberação de crédito.
type ResultadoCondicao struct {
	BloqueadoPorCredito bool `json:"bloqueado_por_credito"`
}

func (uc *AlterarCondicaoPagamentoUseCase) Execute(ctx context.Context, code, condicao int64) (*ResultadoCondicao, error) {
	if !uc.Auth.CanUpdateSalesOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if condicao <= 0 {
		return nil, errorsuc.NewValidationError("escolha a condição de pagamento")
	}
	nova, err := uc.condicao(ctx, condicao)
	if err != nil {
		return nil, err
	}
	if !nova.IsActive {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a condição de pagamento %d (%s) está inativa", nova.Code, nova.Description))
	}
	autor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	if uc.Transacao == nil {
		return nil, errors.New("troca da condição de pagamento sem transação configurada")
	}

	res := &ResultadoCondicao{}
	err = uc.Transacao(ctx, func(r ConfirmacaoRepos) error {
		if r.Condicao == nil {
			return errors.New("troca da condição de pagamento sem repositório da capa")
		}
		status, atual, bloqueado, err := r.Condicao.TravarCapa(ctx, code)
		if err != nil {
			return err
		}
		switch entity.SalesOrderStatus(status) {
		case entity.SalesOrderStatusInvoiced:
			return errorsuc.NewValidationError(fmt.Sprintf("o pedido %d já foi faturado: a condição de pagamento não muda mais", code))
		case entity.SalesOrderStatusCancelled:
			return errorsuc.NewValidationError(fmt.Sprintf("o pedido %d está cancelado: a condição de pagamento não muda mais", code))
		}
		// Rascunho e pedido em análise passam pela análise na confirmação ou na
		// liberação. Pedido bloqueado com liberação pendente espera por ela (outra
		// análise abriria uma segunda solicitação); bloqueado SEM liberação — a
		// solicitação falhou depois do commit — é analisado de novo, para a
		// retentativa abrir a liberação que faltou. O confirmado livre é conferido agora.
		analisar := entity.SalesOrderStatus(status) == entity.SalesOrderStatusOrder && uc.Credito != nil
		semLiberacao := false
		if analisar && bloqueado {
			if uc.Aprovacoes == nil {
				analisar = false
			} else {
				pendente, err := outraPendente(ctx, uc.Aprovacoes, code, "")
				if err != nil {
					return fmt.Errorf("lendo a liberação pendente do pedido %d: %w", code, err)
				}
				analisar, semLiberacao = pendente == nil, pendente == nil
			}
		}
		if atual != nil && *atual == condicao {
			if !semLiberacao {
				return nil
			}
			return uc.analisar(ctx, code, r, res)
		}
		anterior := "nenhuma"
		if atual != nil {
			anterior = fmt.Sprint(*atual)
			if c, err := uc.condicao(ctx, *atual); err == nil {
				anterior = fmt.Sprintf("%d — %s", c.Code, c.Description)
			}
		}
		complemento := fmt.Sprintf("de %s para %d — %s", anterior, nova.Code, nova.Description)
		if err := r.Condicao.GravarCondicao(ctx, code, condicao, autor, complemento); err != nil {
			return err
		}
		if !analisar {
			return nil
		}
		return uc.analisar(ctx, code, r, res)
	})
	if err != nil {
		return nil, err
	}
	if res.BloqueadoPorCredito && uc.Aprovacoes != nil {
		// Depois do commit: a solicitação aponta para o pedido já bloqueado. Se ela
		// falhar, gravar de novo a mesma condição refaz a análise e reabre a liberação.
		if err := solicitarLiberacao(ctx, uc.Aprovacoes, uc.Repo, code); err != nil {
			return nil, errorsuc.NewValidationError(fmt.Sprintf(
				"a condição foi gravada e o pedido %d foi bloqueado pelo crédito, mas a solicitação de liberação não pôde ser aberta: escolha a mesma condição de novo no pedido para abrir a liberação, ou libere o pedido pelo botão Desbloquear", code))
		}
	}
	return res, nil
}

// analisar refaz a análise de crédito na transação da troca; reprovado, o
// pedido fica bloqueado e a liberação é pedida depois do commit.
func (uc *AlterarCondicaoPagamentoUseCase) analisar(ctx context.Context, code int64, r ConfirmacaoRepos, res *ResultadoCondicao) error {
	aprovado, err := uc.Credito.Check(ctx, code, r.Pedidos)
	if err != nil {
		return errorsuc.NewValidationError("não foi possível conferir o crédito do cliente agora — a condição não foi trocada; tente de novo (" + err.Error() + ")")
	}
	res.BloqueadoPorCredito = !aprovado
	return nil
}

func (uc *AlterarCondicaoPagamentoUseCase) condicao(ctx context.Context, code int64) (*custentity.PaymentCondition, error) {
	c, err := uc.Condicoes.GetPaymentConditionByCode(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a condição de pagamento %d não existe: confira em VFIN0110 — Condições de Pagamento", code))
	}
	return c, err
}
