package purchase_order

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// O saldo da requisição que cada linha do pedido levou fica na própria linha
// (requisition_reserved_qty). SQL direto, como o resto deste repositório: as
// instruções condicionais e a trava na mesma transação não cabem no sqlc.

// situacaoDaLinhaDaRequisicao recalcula a situação da linha da requisição com
// o atendido novo ($novo); a cancelada continua cancelada.
const situacaoDaLinhaDaRequisicao = `CASE
	WHEN i.status = 'CANCELLED' THEN i.status
	WHEN %[1]s + i.cancelled_qty >= i.quantity THEN 'ATTENDED'
	WHEN %[1]s > 0 THEN 'PARTIAL'
	ELSE 'OPEN' END`

// reservarNaGravacao leva o saldo da requisição da linha ligada a ela que
// ainda não reservou (pedido digitado à mão): na mesma transação da gravação,
// e só se a requisição tiver o saldo.
func reservarNaGravacao(ctx context.Context, q pgQuerier, item *entity.PurchaseOrderItem) error {
	if item.PurchaseRequisitionItemID == nil || item.ReservadoDaRequisicao.IsPositive() {
		return nil
	}
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	if err := conferirVinculoComARequisicao(ctx, q, item, empresa); err != nil {
		return err
	}
	novo := "i.attended_qty + $2::numeric"
	var id int64
	err = q.QueryRow(ctx, `UPDATE purchase_requisition_items i
		SET attended_qty = `+novo+`, status = `+fmt.Sprintf(situacaoDaLinhaDaRequisicao, novo)+`
		WHERE i.id = $1 AND $2::numeric > 0 AND i.status <> 'CANCELLED'
		  AND i.attended_qty + i.cancelled_qty + $2::numeric <= i.quantity
		  AND EXISTS (SELECT 1 FROM purchase_requisitions r WHERE r.code = i.requisition_code AND r.enterprise_code = $3)
		RETURNING i.id`, *item.PurchaseRequisitionItemID, item.RequestedQty, empresa).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		var solicitacao int64
		var saldo decimal.Decimal
		if e := q.QueryRow(ctx, `SELECT i.requisition_code, GREATEST(i.quantity - i.attended_qty - i.cancelled_qty, 0)
			  FROM purchase_requisition_items i JOIN purchase_requisitions r ON r.code = i.requisition_code
			 WHERE i.id = $1 AND r.enterprise_code = $2`, *item.PurchaseRequisitionItemID, empresa).Scan(&solicitacao, &saldo); e != nil {
			return errorsuc.NewValidationError("a linha de solicitação ligada ao pedido não existe nesta empresa")
		}
		return errorsuc.NewValidationError(fmt.Sprintf("a solicitação %d tem saldo de %s nesta linha e o pedido pede %s: o resto já foi comprado por outro pedido — atualize a tela",
			solicitacao, qtdBR(saldo), qtdBR(item.RequestedQty)))
	}
	if err != nil {
		return fmt.Errorf("reservando o saldo da linha %d da requisição: %w", *item.PurchaseRequisitionItemID, err)
	}
	item.ReservadoDaRequisicao = item.RequestedQty
	return nil
}

// conferirVinculoComARequisicao: a linha digitada à mão só se liga à linha da
// requisição do mesmo item e na mesma unidade (sem unidade de um dos lados não
// há o que comparar). Senão a reserva tirava da requisição a quantidade de
// outro item, ou contava caixas como peças.
func conferirVinculoComARequisicao(ctx context.Context, q pgQuerier, item *entity.PurchaseOrderItem, empresa int64) error {
	var solicitacao, linha, itemReq int64
	var unReq *string
	err := q.QueryRow(ctx, `SELECT i.requisition_code, i.sequence, i.item_code, NULLIF(TRIM(i.uom), '')
		  FROM purchase_requisition_items i JOIN purchase_requisitions r ON r.code = i.requisition_code
		 WHERE i.id = $1 AND r.enterprise_code = $2`, *item.PurchaseRequisitionItemID, empresa).Scan(&solicitacao, &linha, &itemReq, &unReq)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewValidationError("a linha de solicitação ligada ao pedido não existe nesta empresa")
	}
	if err != nil {
		return fmt.Errorf("lendo a linha %d da requisição: %w", *item.PurchaseRequisitionItemID, err)
	}
	if itemReq != item.ItemCode {
		return errorsuc.NewValidationError(fmt.Sprintf("a linha %d da solicitação %d é de outro item: ligue a linha do pedido à linha do mesmo item", linha, solicitacao))
	}
	if unReq != nil && item.PurchaseUOM != nil && strings.TrimSpace(*item.PurchaseUOM) != "" &&
		!strings.EqualFold(strings.TrimSpace(*item.PurchaseUOM), *unReq) {
		return errorsuc.NewValidationError(fmt.Sprintf("a linha %d da solicitação %d está em %s e a linha do pedido em %s: compre na mesma unidade da solicitação",
			linha, solicitacao, *unReq, strings.TrimSpace(*item.PurchaseUOM)))
	}
	return nil
}

// devolverReservas devolve à requisição o que as linhas reservaram e ainda não
// chegou (no máximo o reservado) e zera a reserva — devolver de novo não faz
// nada. Sem linha: todas as linhas abertas do pedido; com linha: só ela.
func devolverReservas(ctx context.Context, tx pgx.Tx, empresa, pedido int64, linha *int64) error {
	novo := "GREATEST(i.attended_qty - s.q, 0)"
	_, err := tx.Exec(ctx, `WITH alvo AS (
			SELECT l.code, l.purchase_requisition_item_id AS rid,
			       LEAST(l.requisition_reserved_qty, GREATEST(l.requested_qty - l.received_qty - l.cancelled_qty, 0)) AS q
			  FROM purchase_order_items l
			 WHERE l.purchase_order_code = $1
			   AND ($2::bigint IS NULL AND l.status <> 'CANCELLED' OR l.code = $2::bigint)
			   AND l.requisition_reserved_qty > 0
			   AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code = l.purchase_order_code AND po.enterprise_code = $3)
			 FOR UPDATE OF l
		), zera AS (
			UPDATE purchase_order_items l SET requisition_reserved_qty = 0, updated_at = NOW()
			  FROM alvo WHERE l.code = alvo.code
			RETURNING alvo.rid, alvo.q
		), s AS (SELECT rid, SUM(q) AS q FROM zera WHERE q > 0 GROUP BY rid)
		UPDATE purchase_requisition_items i
		   SET attended_qty = `+novo+`, status = `+fmt.Sprintf(situacaoDaLinhaDaRequisicao, novo)+`
		  FROM s
		 WHERE i.id = s.rid
		   AND EXISTS (SELECT 1 FROM purchase_requisitions r WHERE r.code = i.requisition_code AND r.enterprise_code = $3)`,
		pedido, linha, empresa)
	if err != nil {
		return fmt.Errorf("devolvendo à requisição o saldo do pedido %d: %w", pedido, err)
	}
	return nil
}

// ajustarReservaPelaQuantidade acompanha na requisição a quantidade da linha
// alterada: aumentar leva mais saldo (recusa se a requisição não tiver),
// diminuir devolve. Roda na transação da alteração, com a linha travada.
func ajustarReservaPelaQuantidade(ctx context.Context, tx pgx.Tx, empresa int64, item *entity.PurchaseOrderItem) error {
	var antes, reservado decimal.Decimal
	var rid *int64
	err := tx.QueryRow(ctx, `SELECT l.requested_qty, l.requisition_reserved_qty, l.purchase_requisition_item_id
		  FROM purchase_order_items l
		 WHERE l.code = $1 AND l.is_active
		   AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code = l.purchase_order_code AND po.enterprise_code = $2)
		 FOR UPDATE OF l`, item.Code, empresa).Scan(&antes, &reservado, &rid)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError(fmt.Sprintf("item %d do pedido de compra não encontrado", item.Code))
	}
	if err != nil {
		return fmt.Errorf("lendo a reserva da linha %d: %w", item.Code, err)
	}
	if rid == nil || item.RequestedQty.Equal(antes) {
		return nil
	}
	alvo := decimal.Max(reservado.Add(item.RequestedQty.Sub(antes)), decimal.Zero)
	delta := alvo.Sub(reservado)
	if delta.IsZero() {
		return nil
	}
	novo := "i.attended_qty + $2::numeric"
	guarda := ""
	if delta.IsPositive() {
		guarda = "AND i.status <> 'CANCELLED' AND i.attended_qty + i.cancelled_qty + $2::numeric <= i.quantity"
	} else {
		novo = "GREATEST(i.attended_qty + $2::numeric, 0)"
	}
	tag, err := tx.Exec(ctx, `UPDATE purchase_requisition_items i
		SET attended_qty = `+novo+`, status = `+fmt.Sprintf(situacaoDaLinhaDaRequisicao, novo)+`
		WHERE i.id = $1 `+guarda+`
		  AND EXISTS (SELECT 1 FROM purchase_requisitions r WHERE r.code = i.requisition_code AND r.enterprise_code = $3)`,
		*rid, delta, empresa)
	if err != nil {
		return fmt.Errorf("acompanhando na requisição a quantidade da linha %d: %w", item.Code, err)
	}
	if tag.RowsAffected() == 0 && delta.IsPositive() {
		return errorsuc.NewValidationError(fmt.Sprintf("a linha %d veio da requisição e ela não tem saldo para mais %s: aumente a requisição ou compre a diferença em outra linha",
			item.Sequence, qtdBR(delta)))
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_order_items SET requisition_reserved_qty = $2 WHERE code = $1`, item.Code, alvo); err != nil {
		return fmt.Errorf("gravando a reserva da linha %d: %w", item.Code, err)
	}
	item.ReservadoDaRequisicao = alvo
	return nil
}

// qtdBR escreve a quantidade como a tela: vírgula decimal, sem zeros sobrando.
func qtdBR(v decimal.Decimal) string {
	return strings.Replace(v.Round(4).String(), ".", ",", 1)
}
