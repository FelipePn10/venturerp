package production_order

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	stockrepository "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// MaterialAvailability lê, para as OFs informadas, cada material a baixar com o
// saldo livre do depósito e o que as OFs abertas anteriores já vão consumir do
// mesmo item. "Anterior" é quem começa antes (sem início = fim da fila) ou, no
// mesmo dia, foi criada antes — é a fila que o almoxarifado atende. A peça
// reservada para uma OF (a que a OF filha entregou, OF_COMPONENTE) está fora do
// saldo livre: conta como dela e não pesa na fila das outras.
func (r *ProductionOrderRepositoryPGX) MaterialAvailability(ctx context.Context, orderIDs []int64) ([]entity.MaterialAvailabilityLine, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT m.production_order_id, m.id, m.item_code, COALESCE(i.business_code::text, ''), COALESCE(i.name, ''),
		       COALESCE(m.mask, ''), COALESCE(m.uom, ''), m.warehouse_id, m.quantity, m.attended_quantity,
		       COALESCE((SELECT SUM(b.quantity - b.reserved_qty) FROM stock_balances b
		                  WHERE b.enterprise_id = $1 AND b.item_code = m.item_code
		                    AND COALESCE(b.mask, '') = COALESCE(m.mask, '')
		                    AND (m.warehouse_id IS NULL OR b.warehouse_id = m.warehouse_id)), 0)
		       - COALESCE((SELECT SUM(b.quantity) FROM stock_lot_balances b
		                  WHERE b.enterprise_id = $1 AND b.item_code = m.item_code AND b.quantity > 0
		                    AND COALESCE(b.mask, '') = COALESCE(m.mask, '')
		                    AND (m.warehouse_id IS NULL OR b.warehouse_id = m.warehouse_id)
		                    AND `+stockrepository.LoteForaDoDisponivelSQL+`), 0),
		       COALESCE((SELECT SUM(GREATEST(o.quantity - o.attended_quantity
		                                     - COALESCE((SELECT SUM(r.quantity) FROM stock_reservations r
		                                                  WHERE r.enterprise_id = $1 AND r.reference_type = 'OF_COMPONENTE'
		                                                    AND r.reference_code = op.id AND r.reference_item_code = o.id
		                                                    AND r.status = 'ACTIVE'), 0), 0))
		                   FROM production_order_materials o
		                   JOIN production_orders op ON op.id = o.production_order_id AND op.enterprise_id = $1
		                  WHERE o.enterprise_id = $1 AND o.material_kind = 'DEMAND'
		                    AND o.item_code = m.item_code AND COALESCE(o.mask, '') = COALESCE(m.mask, '')
		                    AND (m.warehouse_id IS NULL OR o.warehouse_id IS NULL OR o.warehouse_id = m.warehouse_id)
		                    AND op.is_active AND op.status IN ('OPEN', 'RELEASED', 'IN_PROGRESS')
		                    AND op.id <> po.id
		                    AND (COALESCE(op.start_date, 'infinity'::date) < COALESCE(po.start_date, 'infinity'::date)
		                         OR (COALESCE(op.start_date, 'infinity'::date) = COALESCE(po.start_date, 'infinity'::date) AND op.id < po.id))), 0),
		       COALESCE((SELECT SUM(r.quantity) FROM stock_reservations r
		                  WHERE r.enterprise_id = $1 AND r.reference_type = 'OF_COMPONENTE'
		                    AND r.reference_code = po.id AND r.reference_item_code = m.id AND r.status = 'ACTIVE'), 0),
		       COALESCE(cp.a_caminho, 0), cp.chegada, cp.pedido,
		       COALESCE((SELECT SUM(q.quantidade) FROM quality_inspection_lots q
		                  WHERE q.enterprise_id = $1 AND q.item_code = m.item_code AND q.mask = COALESCE(m.mask, '')
		                    AND q.origem = 'RECEBIMENTO' AND q.status = 'ABERTO'
		                    AND (m.warehouse_id IS NULL OR q.warehouse_id IS NULL OR q.warehouse_id = m.warehouse_id)), 0)
		  FROM production_order_materials m
		  JOIN production_orders po ON po.id = m.production_order_id AND po.enterprise_id = $1
		  LEFT JOIN items i ON i.code = m.item_code AND i.enterprise_id = $1
		  -- A caminho: saldo dos pedidos aprovados, convertido para a unidade de
		  -- estoque pela razão interna/pedida da linha.
		  LEFT JOIN LATERAL (
		        SELECT SUM((poi.requested_qty - poi.received_qty - poi.cancelled_qty)
		                   * COALESCE(NULLIF(poi.internal_qty, 0) / NULLIF(poi.requested_qty, 0), 1)) a_caminho,
		               MIN(COALESCE(poi.promised_date, poi.delivery_date, pc.delivery_date)) chegada,
		               (ARRAY_AGG(pc.order_number ORDER BY COALESCE(poi.promised_date, poi.delivery_date, pc.delivery_date) NULLS LAST, pc.code))[1] pedido
		          FROM purchase_orders pc
		          JOIN enterprise e ON e.code = pc.enterprise_code AND e.id = $1
		          JOIN purchase_order_items poi ON poi.purchase_order_code = pc.code
		         WHERE pc.is_active AND poi.is_active AND pc.status IN ('APPROVED', 'PARTIAL') AND poi.status IN ('OPEN', 'PARTIAL')
		           AND poi.item_code = m.item_code AND COALESCE(poi.mask, '') = COALESCE(m.mask, '')
		           AND poi.requested_qty - poi.received_qty - poi.cancelled_qty > 0
		           AND (m.warehouse_id IS NULL OR poi.warehouse_id IS NULL OR poi.warehouse_id = m.warehouse_id)) cp ON TRUE
		 WHERE m.enterprise_id = $1 AND m.material_kind = 'DEMAND' AND po.id = ANY($2::bigint[])
		 ORDER BY m.production_order_id, m.id`, enterpriseID, orderIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.MaterialAvailabilityLine{}
	for rows.Next() {
		var l entity.MaterialAvailabilityLine
		if err := rows.Scan(&l.ProductionOrderID, &l.MaterialID, &l.ItemCode, &l.BusinessCode, &l.Description,
			&l.Mask, &l.UOM, &l.WarehouseID, &l.Required, &l.Issued, &l.FreeStock, &l.CommittedEarlier, &l.ReservedForOrder,
			&l.IncomingPurchase, &l.NextArrival, &l.NextArrivalOrder, &l.InInspection); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
