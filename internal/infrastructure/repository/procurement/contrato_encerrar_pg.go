package procurement

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/entity"
)

// JanelaDoEncerramento: o que vence ou chega nestes dias impede encerrar ou
// cancelar o contrato. Depois dela, o saldo dos pedidos do contrato é cancelado.
const JanelaDoEncerramento = 30

// EncerrarContrato passa o contrato a CLOSED ou CANCELLED numa transação:
//
//  1. trava o contrato e confere o que pende nos próximos 30 dias — linha de
//     pedido do contrato com saldo e entrega até lá (ou sem data), pedido
//     aguardando aprovação com linha do contrato, liberação gerando ou que
//     falhou, liberação programada até lá (contrato ativo) e título do
//     contrato em aberto vencendo até lá. Havendo algo, recusa com a lista;
//  2. cancela o saldo das linhas do contrato com entrega depois da janela e
//     refaz a situação da linha e do pedido;
//  3. grava a situação e o histórico (ENCERRADO/CANCELADO) com o que saiu.
func (r *Repository) EncerrarContrato(ctx context.Context, id int64, status string, hoje time.Time, ator uuid.UUID) (*entity.SupplierContract, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	limite := hoje.AddDate(0, 0, JanelaDoEncerramento)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var numero, atual string
	err = tx.QueryRow(ctx, `SELECT contract_number, status FROM supplier_contracts WHERE id=$1 AND enterprise_code=$2 FOR UPDATE`, id, emp).Scan(&numero, &atual)
	if err == pgx.ErrNoRows {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("contrato %d não encontrado", id))
	}
	if err != nil {
		return nil, err
	}
	// Trava as linhas do contrato: nenhum recebimento ou aprovação corre junto.
	if _, err := tx.Exec(ctx, `SELECT i.code FROM purchase_order_items i JOIN purchase_orders po ON po.code = i.purchase_order_code
		WHERE i.contract_code = $1 AND po.enterprise_code = $2 ORDER BY i.code FOR UPDATE OF i, po`, id, emp); err != nil {
		return nil, err
	}

	var entregas, aprovar, liberacoes, titulos []string
	var programada bool
	err = tx.QueryRow(ctx, `
		SELECT
		  COALESCE((SELECT array_agg(DISTINCT po.order_number::text) FROM purchase_order_items i
		              JOIN purchase_orders po ON po.code = i.purchase_order_code AND po.enterprise_code = $2
		             WHERE i.contract_code = $1 AND po.status IN ('APPROVED','PARTIAL') AND i.is_active AND i.status IN ('OPEN','PARTIAL')
		               AND i.requested_qty - i.received_qty - i.cancelled_qty > 0
		               AND COALESCE(i.promised_date, i.delivery_date, po.delivery_date, $3::date) <= $3::date), '{}'),
		  COALESCE((SELECT array_agg(DISTINCT po.order_number::text) FROM purchase_order_items i
		              JOIN purchase_orders po ON po.code = i.purchase_order_code AND po.enterprise_code = $2
		             WHERE i.contract_code = $1 AND po.status = 'REQUESTED' AND i.is_active), '{}'),
		  COALESCE((SELECT array_agg(to_char(l.competence, 'MM/YYYY') || CASE l.status WHEN 'FALHOU' THEN ' (falhou)' ELSE ' (gerando)' END ORDER BY l.competence)
		              FROM supplier_contract_releases l WHERE l.contract_id = $1 AND l.enterprise_code = $2 AND l.status IN ('GERANDO','FALHOU')), '{}'),
		  COALESCE((SELECT array_agg(cp.numero_documento || ' (vence ' || to_char(cp.data_vencimento, 'DD/MM/YYYY') || ')' ORDER BY cp.data_vencimento)
		              FROM supplier_contract_releases l JOIN contas_pagar cp ON cp.id = l.payable_id
		             WHERE l.contract_id = $1 AND l.enterprise_code = $2 AND cp.is_active
		               AND cp.status IN ('PENDENTE','APROVADO','VENCIDO') AND cp.data_vencimento <= $3::date), '{}'),
		  -- A próxima liberação programada não acontece antes do dia dela na
		  -- competência (o dia útil só a empurra para depois).
		  EXISTS (SELECT 1 FROM supplier_contract_terms t JOIN supplier_contracts c ON c.id = t.contract_id
		           WHERE t.contract_id = $1 AND t.enterprise_code = $2 AND c.status = 'ACTIVE'
		             AND t.release_every_months IS NOT NULL AND t.next_release_competence IS NOT NULL
		             AND t.next_release_competence + (LEAST(t.release_day, 28) - 1) <= $3::date)`,
		id, emp, limite.Format("2006-01-02")).Scan(&entregas, &aprovar, &liberacoes, &titulos, &programada)
	if err != nil {
		return nil, fmt.Errorf("conferindo as pendências do contrato: %w", err)
	}
	var pend []string
	if len(entregas) > 0 {
		pend = append(pend, "pedido com entrega em até 30 dias "+strings.Join(entregas, ", ")+" (receba ou cancele o saldo)")
	}
	if len(aprovar) > 0 {
		pend = append(pend, "pedido aguardando aprovação "+strings.Join(aprovar, ", ")+" (aprove ou cancele)")
	}
	if len(liberacoes) > 0 {
		pend = append(pend, "liberação "+strings.Join(liberacoes, ", ")+" (gere de novo ou resolva na programação)")
	}
	if programada {
		pend = append(pend, "liberação programada para os próximos 30 dias (marque para não renovar ou aguarde a liberação)")
	}
	if len(titulos) > 0 {
		pend = append(pend, "título do contrato em aberto vencendo em até 30 dias "+strings.Join(titulos, ", "))
	}
	if len(pend) > 0 {
		verbo := "encerrado"
		if status == "CANCELLED" {
			verbo = "cancelado"
		}
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o contrato %s tem o que entregar ou pagar nos próximos 30 dias e não pode ser %s: %s",
			numero, verbo, strings.Join(pend, "; ")))
	}

	// Saldo das linhas com entrega depois da janela: cancelado.
	rows, err := tx.Query(ctx, `
		UPDATE purchase_order_items i
		   SET cancelled_qty = i.cancelled_qty + (i.requested_qty - i.received_qty - i.cancelled_qty),
		       status = CASE WHEN i.received_qty > 0 THEN 'RECEIVED' ELSE 'CANCELLED' END, updated_at = NOW()
		  FROM purchase_orders po
		 WHERE po.code = i.purchase_order_code AND po.enterprise_code = $2 AND i.contract_code = $1
		   AND po.status IN ('DRAFT','APPROVED','PARTIAL') AND i.is_active AND i.status IN ('OPEN','PARTIAL')
		   AND i.requested_qty - i.received_qty - i.cancelled_qty > 0
		RETURNING po.code, po.order_number`, id, emp)
	if err != nil {
		return nil, fmt.Errorf("cancelando o saldo dos pedidos do contrato: %w", err)
	}
	pedidos := map[int64]int64{}
	for rows.Next() {
		var code, num int64
		if err := rows.Scan(&code, &num); err != nil {
			rows.Close()
			return nil, err
		}
		pedidos[code] = num
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	nums := make([]string, 0, len(pedidos))
	for code, num := range pedidos {
		nums = append(nums, fmt.Sprint(num))
		// A capa: todas as linhas fechadas → recebido (ou cancelado, se nada chegou).
		if _, err := tx.Exec(ctx, `UPDATE purchase_orders po
			   SET status = CASE WHEN x.todas AND x.alguma THEN 'RECEIVED' WHEN x.todas THEN 'CANCELLED' WHEN x.alguma THEN 'PARTIAL' ELSE po.status END,
			       updated_at = NOW()
			  FROM (SELECT COALESCE(bool_and(status IN ('RECEIVED','CANCELLED')), false) AS todas, COALESCE(bool_or(received_qty > 0), false) AS alguma
			          FROM purchase_order_items WHERE purchase_order_code = $1 AND is_active) x
			 WHERE po.code = $1 AND po.enterprise_code = $2 AND po.status IN ('DRAFT','APPROVED','PARTIAL')`, code, emp); err != nil {
			return nil, fmt.Errorf("refazendo a situação do pedido %d: %w", num, err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE supplier_contracts SET status=$3, updated_at=NOW() WHERE id=$1 AND enterprise_code=$2`, id, emp, status); err != nil {
		return nil, fmt.Errorf("gravando a situação do contrato: %w", err)
	}
	evento, msg := "ENCERRADO", "Contrato encerrado"
	if status == "CANCELLED" {
		evento, msg = "CANCELADO", "Contrato cancelado"
	}
	if len(nums) > 0 {
		msg += "; saldo cancelado nos pedidos " + strings.Join(nums, ", ")
	} else {
		msg += "; nenhum saldo de pedido em aberto"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO supplier_contract_events(enterprise_code, contract_id, event, reference_date, message, created_by)
		VALUES ($1,$2,$3,$4::date,$5,$6)`, emp, id, evento, hoje.Format("2006-01-02"), msg, ator); err != nil {
		return nil, fmt.Errorf("registrando o encerramento no histórico: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.GetSupplierContract(ctx, id)
}
