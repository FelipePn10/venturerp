package sales_order

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// CondicaoPedidoRepo troca só a condição de pagamento da capa do pedido — o PUT
// do pedido regrava a capa inteira, inclusive a situação. Roda na transação da
// troca, junto com a nova análise de crédito.
type CondicaoPedidoRepo struct{ db sqlc.DBTX }

func NewCondicaoPedidoRepo(db sqlc.DBTX) *CondicaoPedidoRepo { return &CondicaoPedidoRepo{db: db} }

// TravarCapa lê a situação, a condição atual e o bloqueio do pedido da empresa,
// travando a linha até o fim da transação.
func (r *CondicaoPedidoRepo) TravarCapa(ctx context.Context, code int64) (string, *int64, bool, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return "", nil, false, err
	}
	var status string
	var cond *int64
	var bloqueado bool
	err = r.db.QueryRow(ctx, `
		SELECT status, payment_term_code, COALESCE(is_blocked, false) FROM sales_orders
		 WHERE code = $1 AND enterprise_code = $2 AND is_active
		   FOR UPDATE`, code, empresa).Scan(&status, &cond, &bloqueado)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, false, errorsuc.NewNotFoundError(fmt.Sprintf("pedido de venda %d não encontrado", code))
	}
	if err != nil {
		return "", nil, false, fmt.Errorf("lendo o pedido %d: %w", code, err)
	}
	return status, cond, bloqueado, nil
}

// GravarCondicao troca a condição e registra no histórico do pedido. A troca
// só acontece em pedido da empresa ainda não faturado nem cancelado.
func (r *CondicaoPedidoRepo) GravarCondicao(ctx context.Context, code, condicao int64, autor uuid.UUID, complemento string) error {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE sales_orders SET payment_term_code = $1, updated_at = NOW()
		 WHERE code = $2 AND enterprise_code = $3 AND is_active AND status NOT IN ('F', 'CANCELLED')`,
		condicao, code, empresa)
	if err != nil {
		return fmt.Errorf("gravando a condição de pagamento do pedido %d: %w", code, err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewValidationError(fmt.Sprintf("pedido %d não encontrado ou já faturado/cancelado", code))
	}
	if _, err := r.db.Exec(ctx, `
		INSERT INTO sales_order_events (sales_order_code, event_type, reason, complement, created_by)
		VALUES ($1, 'PAYMENT_TERM', 'condição de pagamento alterada', $2, $3)`,
		code, complemento, autor); err != nil {
		return fmt.Errorf("registrando a troca da condição no histórico do pedido %d: %w", code, err)
	}
	return nil
}
