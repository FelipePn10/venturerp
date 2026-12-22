package production_order

import (
	"context"
	"errors"
	"fmt"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	stockentity "github.com/FelipePn10/panossoerp/internal/domain/stock/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	serierepository "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/serie"
	stockrepository "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shopspring/decimal"
)

// Accept a pool or an existing transaction; nested writes use savepoints.
type productionDB interface {
	sqlc.DBTX
	Begin(context.Context) (pgx.Tx, error)
}

type ProductionOrderRepositoryPGX struct {
	pool productionDB
}

func NewProductionOrderRepositoryPGX(pool productionDB) *ProductionOrderRepositoryPGX {
	return &ProductionOrderRepositoryPGX{pool: pool}
}

func (r *ProductionOrderRepositoryPGX) Create(ctx context.Context, o *entity.ProductionOrder) (*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	row := tx.QueryRow(ctx,
		`INSERT INTO public.production_orders
			(order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
			 status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
			 is_active, created_by, warehouse_id, enterprise_id, origin_type, customer_code, project_id)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,
		 CASE WHEN $2::bigint IS NULL THEN 'MANUAL' WHEN EXISTS(SELECT 1 FROM kanban_cards k WHERE k.item_code=$3 AND k.enterprise_id=$19) THEN 'KANBAN' ELSE 'MRP' END, $20, $21)
		 RETURNING id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		           status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		           is_active, created_at, updated_at, created_by, warehouse_id`,
		o.OrderNumber, o.PlannedOrderID, o.ItemCode, o.Mask,
		pgutil.ToPgNumericFromDecimal(o.PlannedQty),
		pgutil.ToPgNumericFromDecimal(o.ProducedQty),
		pgutil.ToPgNumericFromDecimal(o.ScrappedQty),
		string(o.Status),
		pgDatePtr(o.StartDate), pgDatePtr(o.EndDate),
		o.MachineID, o.CostCenterID, o.EmployeeID,
		o.Priority, o.Notes, o.IsActive, pgutil.ToPgUUID(o.CreatedBy), o.WarehouseID, enterpriseID, o.CustomerCode, o.ProjectID,
	)
	created, err := scanProductionOrder(row)
	if err != nil {
		return nil, err
	}
	if err = createThirdPartyOrdersTx(ctx, tx, enterpriseID, created); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return created, nil
}

func (r *ProductionOrderRepositoryPGX) Update(ctx context.Context, o *entity.ProductionOrder) (*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx,
		`UPDATE public.production_orders
		 SET planned_order_id=$2, item_code=$3, mask=$4, planned_qty=$5, produced_qty=$6, scrapped_qty=$7,
		     status=$8, start_date=$9, end_date=$10, machine_id=$11, cost_center_id=$12, employee_id=$13,
		     priority=$14, notes=$15, is_active=$16, warehouse_id=$17, updated_at=NOW()
		 WHERE id=$1 AND enterprise_id=$18
		 RETURNING id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		           status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		           is_active, created_at, updated_at, created_by, warehouse_id`,
		o.ID, o.PlannedOrderID, o.ItemCode, o.Mask,
		pgutil.ToPgNumericFromDecimal(o.PlannedQty),
		pgutil.ToPgNumericFromDecimal(o.ProducedQty),
		pgutil.ToPgNumericFromDecimal(o.ScrappedQty),
		string(o.Status),
		pgDatePtr(o.StartDate), pgDatePtr(o.EndDate),
		o.MachineID, o.CostCenterID, o.EmployeeID,
		o.Priority, o.Notes, o.IsActive, o.WarehouseID, enterpriseID,
	)
	return scanProductionOrder(row)
}

func (r *ProductionOrderRepositoryPGX) GetByCode(ctx context.Context, id int64) (*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx,
		`SELECT id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		        status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		        is_active, created_at, updated_at, created_by, warehouse_id
		 FROM public.production_orders WHERE id=$1 AND enterprise_id=$2`, id, enterpriseID)
	ordem, err := scanProductionOrder(row)
	if err != nil {
		return nil, err
	}
	if err := r.pool.QueryRow(ctx, `SELECT item_revision FROM public.production_orders WHERE id=$1 AND enterprise_id=$2`, id, enterpriseID).Scan(&ordem.ItemRevision); err != nil {
		return nil, fmt.Errorf("lendo a revisão da ordem: %w", err)
	}
	return ordem, nil
}

func (r *ProductionOrderRepositoryPGX) GetDeliveryByIdempotencyKey(ctx context.Context, key string) (*entity.ProductionDelivery, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var d entity.ProductionDelivery
	err = r.pool.QueryRow(ctx, `SELECT id, production_order_id, quantity, movement_class, warehouse_id, lot, is_final, delivered_at, created_by
		FROM production_deliveries WHERE enterprise_id=$1 AND idempotency_key=$2`, enterpriseID, key).Scan(
		&d.ID, &d.ProductionOrderID, &d.Quantity, &d.MovementClass, &d.WarehouseID, &d.Lot, &d.IsFinal, &d.DeliveredAt, &d.CreatedBy)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *ProductionOrderRepositoryPGX) RegisterDelivery(ctx context.Context, d *entity.ProductionDelivery) (*entity.ProductionOrder, error) {
	return r.RegisterDeliveryWithMovements(ctx, d, nil)
}

// RegisterDeliveryWithMovements settles the delivery header, production order,
// stock movements and balance snapshots in one database transaction.
func (r *ProductionOrderRepositoryPGX) RegisterDeliveryWithMovements(ctx context.Context, d *entity.ProductionDelivery, movements []*stockentity.StockMovement) (*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := sqlc.New(tx)
	locked, err := q.LockProductionExecution(ctx, sqlc.LockProductionExecutionParams{ID: d.ProductionOrderID, EnterpriseID: &enterpriseID})
	if err != nil {
		return nil, err
	}
	if locked.Status == "COMPLETED" || locked.Status == "CANCELLED" {
		return nil, errorsuc.NewValidationError("não é possível entregar produção de uma ordem encerrada ou cancelada")
	}
	if d.Foto != nil {
		if err := NewProductionOrderRepositoryPGX(tx).conferirFoto(ctx, d.ProductionOrderID, *d.Foto); err != nil {
			return nil, err
		}
	}
	if d.IsFinal {
		pending, err := q.ProductionOperationsPending(ctx, d.ProductionOrderID)
		if err != nil {
			return nil, err
		}
		if pending {
			return nil, errorsuc.NewValidationError("conclua todas as etapas do roteiro antes da entrega final")
		}

		var qualityPending bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM quality_inspection_lots l LEFT JOIN quality_lot_decisions d ON d.lot_id=l.id
			 WHERE l.production_order_id=$1 AND l.enterprise_id=$2 AND l.origem IN('PROCESSO','FINAL')
			   AND (l.status='ABERTO' OR (l.status='DECIDIDO' AND d.decisao='REJEITADO')))`, d.ProductionOrderID, enterpriseID).Scan(&qualityPending); err != nil {
			return nil, err
		}
		if qualityPending {
			return nil, errorsuc.NewValidationError("conclua a avaliação da qualidade antes da entrega final")
		}
		var servicesPending bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM production_order_service_links link JOIN purchase_orders po ON po.code=link.purchase_order_code WHERE link.production_order_id=$1 AND link.enterprise_id=$2 AND po.status NOT IN('RECEIVED','CANCELLED'))`, d.ProductionOrderID, enterpriseID).Scan(&servicesPending); err != nil {
			return nil, err
		}
		if servicesPending {
			return nil, errorsuc.NewValidationError("conclua ou cancele os pedidos de serviço de terceiros antes da entrega final")
		}
	}
	var deliveryID int64
	err = tx.QueryRow(ctx, `INSERT INTO production_deliveries
		(production_order_id, enterprise_id, idempotency_key, quantity, movement_class, warehouse_id, lot, is_final, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, d.ProductionOrderID, enterpriseID, d.IdempotencyKey, d.Quantity, d.MovementClass, d.WarehouseID, d.Lot, d.IsFinal, d.CreatedBy).Scan(&deliveryID)
	if err != nil {
		return nil, fmt.Errorf("registering production delivery: %w", err)
	}
	lines := d.Lines
	if len(lines) == 0 && d.Quantity.IsPositive() {
		lines = []entity.ProductionDeliveryLine{{MovementClass: d.MovementClass, Quantity: d.Quantity}}
	}
	for _, line := range lines {
		if _, err := tx.Exec(ctx, `INSERT INTO production_delivery_lines
			(production_delivery_id, movement_class, quantity) VALUES ($1,$2,$3)`,
			deliveryID, line.MovementClass, line.Quantity); err != nil {
			return nil, fmt.Errorf("registering production delivery line: %w", err)
		}
	}
	// O produto entra por último: o valor dele inclui o que esta entrega baixou.
	ehProduto := func(m *stockentity.StockMovement) bool {
		return m.MovementType == stockentity.MovementTypeProductionEntry || m.MovementType == stockentity.MovementTypePlannedProductionEntry ||
			m.MovementType == stockentity.MovementTypeProductionExcess
	}
	for _, movement := range movements {
		if ehProduto(movement) {
			continue
		}
		if err := stockrepository.CreateMovementTx(ctx, tx, enterpriseID, movement); err != nil {
			return nil, err
		}
		// A baixa automática da entrega é consumo da OF (lista de consumos e
		// "atendido" do material, pelo gatilho da migração 479).
		if movement.ItemCode != locked.ItemCode && (movement.MovementType == stockentity.MovementTypePlannedRequisition || movement.MovementType == stockentity.MovementTypeOut) {
			if _, err := tx.Exec(ctx, `INSERT INTO public.production_consumptions
				(production_order_id, item_code, consumed_qty, warehouse_id, lot, consumption_date, notes, created_by)
				VALUES ($1,$2,$3,$4,$5,CURRENT_DATE,'Baixa automática da entrega',$6)`,
				d.ProductionOrderID, movement.ItemCode, movement.Quantity, movement.WarehouseID, movement.Lot, d.CreatedBy); err != nil {
				return nil, fmt.Errorf("registrando o consumo automático do material %d: %w", movement.ItemCode, err)
			}
		}
	}
	var planejado, entregue decimal.Decimal
	if err := tx.QueryRow(ctx,
		`SELECT o.planned_qty, COALESCE((SELECT SUM(x.quantity) FROM production_deliveries x WHERE x.production_order_id=o.id AND x.enterprise_id=o.enterprise_id), 0)
		   FROM production_orders o WHERE o.id=$1 AND o.enterprise_id=$2`, d.ProductionOrderID, enterpriseID).Scan(&planejado, &entregue); err != nil {
		return nil, fmt.Errorf("lendo o saldo a produzir da ordem: %w", err)
	}
	unitario, err := custoUnitarioDaEntrega(ctx, tx, enterpriseID, d.ProductionOrderID, locked.ItemCode, locked.Mask,
		planejado.Sub(entregue).Add(d.Quantity), d.Quantity, d.IsFinal)
	if err != nil {
		return nil, err
	}
	for _, movement := range movements {
		if !ehProduto(movement) {
			continue
		}
		movement.UnitPrice = unitario
		movement.ValorizarPelaMedia = !unitario.IsPositive()
		if err := stockrepository.CreateMovementTx(ctx, tx, enterpriseID, movement); err != nil {
			return nil, err
		}
	}
	// Item com número de série: as séries nascem em estoque nesta transação.
	if d.ItemCode > 0 && d.Quantity.IsPositive() {
		var por *uuid.UUID
		if d.CreatedBy != uuid.Nil {
			por = &d.CreatedBy
		}
		gravadas, err := serierepository.EntradaPelaProducaoTx(ctx, tx, enterpriseID, d.ProductionOrderID, d.ItemCode, d.Mask,
			d.WarehouseID, d.Lot, d.Quantity, d.NumerosSerie, por, time.Now())
		if err != nil {
			return nil, err
		}
		d.SeriesGravadas = gravadas
	}
	// O produzido para amostra, feira, projeto… fica reservado para a demanda
	// da OF: nenhum pedido de venda o pega antes da saída. Reserva só o que
	// entrou de fato (a OF de beneficiamento não dá entrada), na linha de saldo
	// e no lote do movimento.
	for _, movement := range movements {
		if movement.ItemCode != d.ItemCode {
			continue // coproduto e requisição de componente
		}
		paraDemanda, err := stockrepository.ReservarEntradaDaOFTx(ctx, tx, enterpriseID, d.ProductionOrderID, movement, d.CreatedBy)
		if err != nil {
			return nil, err
		}
		// O componente fabricado fica reservado para a OF pai que ele
		// abastece: a OF de outro pedido não o leva.
		resta := stockentity.SignedQuantity(movement.MovementType, movement.Quantity).Sub(paraDemanda)
		if _, err := stockrepository.ReservarParaOFPaiTx(ctx, tx, enterpriseID, d.ProductionOrderID, movement, resta, d.CreatedBy); err != nil {
			return nil, err
		}
	}
	status := "IN_PROGRESS"
	if d.IsFinal {
		status = "COMPLETED"
	}
	row := tx.QueryRow(ctx, `UPDATE production_orders SET produced_qty=GREATEST(produced_qty,
		(SELECT COALESCE(SUM(quantity),0) FROM production_deliveries WHERE enterprise_id=$4 AND production_order_id=$3)), status=$1,
		end_date=CASE WHEN $2 THEN CURRENT_DATE ELSE end_date END, updated_at=NOW()
		WHERE id=$3 AND enterprise_id=$4
		RETURNING id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		is_active, created_at, updated_at, created_by, warehouse_id`, status, d.IsFinal, d.ProductionOrderID, enterpriseID)
	order, err := scanProductionOrder(row)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return order, nil
}

func (r *ProductionOrderRepositoryPGX) HasPendingServicePurchaseOrders(ctx context.Context, productionOrderID int64) (bool, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var pending bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM production_order_service_links link
		JOIN purchase_orders po ON po.code=link.purchase_order_code
		WHERE link.enterprise_id=$1 AND link.production_order_id=$2
		AND po.status NOT IN ('RECEIVED','CANCELLED'))`, enterpriseID, productionOrderID).Scan(&pending)
	return pending, err
}

func (r *ProductionOrderRepositoryPGX) LinkServiceRequisition(ctx context.Context, productionOrderID, requisitionCode int64) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	command, err := r.pool.Exec(ctx, `INSERT INTO production_order_service_requisition_links
		(production_order_id,purchase_requisition_code,enterprise_id)
		SELECT po.id,$2,$3 FROM production_orders po
		JOIN enterprise e ON e.id=$3
		JOIN purchase_requisitions pr ON pr.code=$2 AND pr.enterprise_code=e.code
		WHERE po.id=$1 AND po.enterprise_id=$3
		ON CONFLICT DO NOTHING`, productionOrderID, requisitionCode, enterpriseID)
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		var exists bool
		err = r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM production_order_service_requisition_links
			WHERE enterprise_id=$1 AND production_order_id=$2 AND purchase_requisition_code=$3)`, enterpriseID, productionOrderID, requisitionCode).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
	}
	return nil
}

func (r *ProductionOrderRepositoryPGX) CurrentEnterpriseCode(ctx context.Context) (int64, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var code int64
	err = r.pool.QueryRow(ctx, `SELECT code FROM enterprise WHERE id=$1`, enterpriseID).Scan(&code)
	return code, err
}

func (r *ProductionOrderRepositoryPGX) ValidateProductionRelease(ctx context.Context, itemCode int64) error {
	return r.ValidateProductionReleaseForOrder(ctx, itemCode, "", decimal.Zero)
}

// ValidateProductionReleaseForOrder valida contra o roteiro que a OP desta
// máscara e quantidade vai usar.
func (r *ProductionOrderRepositoryPGX) ValidateProductionReleaseForOrder(ctx context.Context, itemCode int64, mask string, qty decimal.Decimal) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var enabled bool
	if err := opcional(r.pool.QueryRow(ctx, `SELECT UPPER(value) IN ('S','SIM','1','TRUE','YES') FROM planning_params
		WHERE enterprise_id=$1 AND (param_number=45 OR param_key='OBRIGAR_CONTROLE_ESTOQUE_TERCEIROS') LIMIT 1`, enterpriseID).Scan(&enabled)); err != nil {
		return fmt.Errorf("lendo o parâmetro 45: %w", err)
	}
	if !enabled {
		return nil
	}
	var reporting, issue string
	if err := r.pool.QueryRow(ctx, `SELECT production_reporting_type,material_issue_timing FROM items
		WHERE code=$1 AND enterprise_id=$2`, itemCode, enterpriseID).Scan(&reporting, &issue); err != nil {
		return err
	}
	if reporting == "ORDER" && issue == "REGISTRATION_RELEASE" {
		return errorsuc.NewValidationError("a ordem não pode ser liberada: ela aponta com baixa no cadastro ou na liberação")
	}
	rows, err := r.pool.Query(ctx, `SELECT operation.origin::text,
		COALESCE(route_operation.third_party_remittance,operation.third_party_remittance)
		FROM manufacturing_routes route
		JOIN route_operations route_operation ON route_operation.route_id=route.id AND route_operation.is_active
		JOIN operations operation ON operation.id=route_operation.operation_id AND operation.is_active
		-- O mesmo roteiro que a OP explode (erp_roteiro_vigente). Antes valia
		-- qualquer roteiro padrão do item, de qualquer empresa e fora da vigência.
		WHERE route.id = erp_roteiro_vigente($2, $1, $3::text, CURRENT_DATE, NULLIF($4::numeric, 0))
		  AND route_operation.situation NOT IN ('INATIVA','FANTASMA')`, itemCode, enterpriseID, mask, qty)
	if err != nil {
		return err
	}
	defer rows.Close()
	total, external := 0, 0
	invalidRemittance := false
	for rows.Next() {
		var origin, remittance string
		if err := rows.Scan(&origin, &remittance); err != nil {
			return err
		}
		total++
		if origin == "EXTERNA" || origin == "TERCEIROS" {
			external++
			invalidRemittance = invalidRemittance || remittance != "DEMAND_ITEMS"
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if external > 0 && total > external {
		return errorsuc.NewValidationError("a ordem não pode ser liberada: operações de terceiros não podem conviver com outras operações")
	}
	if invalidRemittance {
		return errorsuc.NewValidationError("a ordem não pode ser liberada: a remessa a terceiros deve usar itens de demanda")
	}
	return nil
}

func (r *ProductionOrderRepositoryPGX) LinkServicePurchaseOrder(ctx context.Context, requisitionItemID, purchaseOrderCode int64) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	command, err := tx.Exec(ctx, `INSERT INTO production_order_service_links
		(production_order_id,purchase_order_code,enterprise_id)
		SELECT link.production_order_id,$2,$3
		FROM purchase_requisition_items item
		JOIN production_order_service_requisition_links link
		  ON link.purchase_requisition_code=item.requisition_code AND link.enterprise_id=$3
		JOIN enterprise e ON e.id=$3
		JOIN purchase_orders po ON po.code=$2 AND po.enterprise_code=e.code
		WHERE item.id=$1
		ON CONFLICT DO NOTHING`, requisitionItemID, purchaseOrderCode, enterpriseID)
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		var serviceRequisition bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM purchase_requisition_items item
			JOIN production_order_service_requisition_links req_link ON req_link.purchase_requisition_code=item.requisition_code AND req_link.enterprise_id=$1
			WHERE item.id=$2)`, enterpriseID, requisitionItemID).Scan(&serviceRequisition)
		if err != nil {
			return err
		}
		// Ordinary purchase requisitions have no manufacturing-service origin.
		// Linking is intentionally a no-op for them; only service requisitions
		// participate in the OF -> requisition -> purchase-order traceability.
		if !serviceRequisition {
			return tx.Commit(ctx)
		}
		var exists bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM purchase_requisition_items item
			JOIN production_order_service_requisition_links req_link ON req_link.purchase_requisition_code=item.requisition_code AND req_link.enterprise_id=$1
			JOIN production_order_service_links po_link ON po_link.production_order_id=req_link.production_order_id AND po_link.enterprise_id=$1 AND po_link.purchase_order_code=$3
			WHERE item.id=$2)`, enterpriseID, requisitionItemID, purchaseOrderCode).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
	}
	// A OS liberada pelo pedido passa a ser do fornecedor DO PEDIDO — o que a
	// fonte de suprimento (VSUP0130) já conferiu. Manter o do roteiro deixava a
	// OS com um fornecedor diferente do pedido e a trava da OS recusava a
	// liberação depois do pedido gravado.
	_, err = tx.Exec(ctx, `UPDATE third_party_service_orders service_order
		SET purchase_order_code=$3,status='RELEASED_WITH_PO',updated_at=NOW(),
		    supplier_code=COALESCE((SELECT po.supplier_code FROM purchase_orders po
		        JOIN enterprise e ON e.code=po.enterprise_code AND e.id=$1 WHERE po.code=$3), service_order.supplier_code)
		FROM purchase_requisition_items item
		JOIN production_order_service_requisition_links req_link
		  ON req_link.purchase_requisition_code=item.requisition_code AND req_link.enterprise_id=$1
		WHERE item.id=$2 AND service_order.enterprise_id=$1
		  AND service_order.production_order_id=req_link.production_order_id`, enterpriseID, requisitionItemID, purchaseOrderCode)
	if err != nil {
		return err
	}
	// Legacy service requisition links may predate the dedicated external-service
	// order. The purchase-order link is still valid; update the service order only
	// when one exists.
	return tx.Commit(ctx)
}

func (r *ProductionOrderRepositoryPGX) TreatProductionExcess(ctx context.Context) (bool, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var value string
	err = r.pool.QueryRow(ctx, `SELECT value FROM planning_params WHERE enterprise_id=$1 AND param_key='production_excess_treatment'`, enterpriseID).Scan(&value)
	if err != nil {
		return false, nil
	}
	switch value {
	case "S", "SIM", "1", "TRUE", "true":
		return true, nil
	}
	return false, nil
}

func (r *ProductionOrderRepositoryPGX) GetDeliveredQuantity(ctx context.Context, productionOrderID int64) (decimal.Decimal, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return decimal.Zero, err
	}
	var quantity decimal.Decimal
	err = r.pool.QueryRow(ctx, `SELECT COALESCE(SUM(quantity),0) FROM production_deliveries WHERE enterprise_id=$1 AND production_order_id=$2`, enterpriseID, productionOrderID).Scan(&quantity)
	return quantity, err
}

func (r *ProductionOrderRepositoryPGX) ListDeliveries(ctx context.Context, productionOrderID int64) ([]*entity.ProductionDelivery, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id, production_order_id, idempotency_key, quantity, movement_class,
		warehouse_id, lot, is_final, delivered_at, created_by FROM production_deliveries
		WHERE enterprise_id=$1 AND production_order_id=$2 ORDER BY delivered_at,id`, enterpriseID, productionOrderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []*entity.ProductionDelivery
	for rows.Next() {
		d := &entity.ProductionDelivery{}
		if err := rows.Scan(&d.ID, &d.ProductionOrderID, &d.IdempotencyKey, &d.Quantity, &d.MovementClass,
			&d.WarehouseID, &d.Lot, &d.IsFinal, &d.DeliveredAt, &d.CreatedBy); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

func (r *ProductionOrderRepositoryPGX) GetItemAutomaticIssue(ctx context.Context, itemCode int64) (bool, int64, error) {
	var automatic bool
	var warehouseID int64
	err := r.pool.QueryRow(ctx, `SELECT warehouse_automatic_low, warehouse_code FROM items WHERE code=$1`, itemCode).Scan(&automatic, &warehouseID)
	return automatic, warehouseID, err
}

func (r *ProductionOrderRepositoryPGX) List(ctx context.Context) ([]*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		        status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		        is_active, created_at, updated_at, created_by, warehouse_id
		 FROM public.production_orders WHERE enterprise_id=$1 ORDER BY id DESC`, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("listing production orders: %w", err)
	}
	defer rows.Close()

	var orders []*entity.ProductionOrder
	for rows.Next() {
		o, err := scanProductionOrderFromRows(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, o)
	}
	return orders, rows.Err()
}

func (r *ProductionOrderRepositoryPGX) CreateFromPlannedOrder(ctx context.Context, plannedOrderID int64) (*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	nextNum, err := r.GetNextOrderNumber(ctx)
	if err != nil {
		return nil, fmt.Errorf("numerando a ordem de produção: %w", err)
	}

	row := r.pool.QueryRow(ctx,
		`INSERT INTO public.production_orders
			(order_number, planned_order_id, item_code, mask, planned_qty, status, is_active, created_by, warehouse_id, enterprise_id, origin_type)
		 SELECT $1, po.id, po.item_code, COALESCE(po.mask, ''), po.quantity, 'OPEN', TRUE, po.created_by, po.warehouse_code, po.enterprise_id,
		 CASE WHEN EXISTS(SELECT 1 FROM kanban_cards k WHERE k.item_code=po.item_code AND k.enterprise_id=po.enterprise_id) THEN 'KANBAN' ELSE 'MRP' END
		 FROM public.planned_orders po WHERE po.id = $2 AND po.enterprise_id=$3
		 RETURNING id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		           status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		           is_active, created_at, updated_at, created_by, warehouse_id`,
		nextNum, plannedOrderID, enterpriseID,
	)
	return scanProductionOrder(row)
}

func (r *ProductionOrderRepositoryPGX) Start(ctx context.Context, id int64, startDate time.Time) (*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx,
		`UPDATE public.production_orders
		 SET status='IN_PROGRESS', start_date=$2, updated_at=NOW()
		 WHERE id=$1 AND enterprise_id=$3 AND status='OPEN'
		 RETURNING id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		           status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		           is_active, created_at, updated_at, created_by, warehouse_id`,
		id, startDate, enterpriseID,
	)
	return scanProductionOrder(row)
}

func (r *ProductionOrderRepositoryPGX) AddAppointment(ctx context.Context, a *entity.ProductionAppointment) (*entity.ProductionAppointment, error) {
	order, err := r.GetByCode(ctx, a.ProductionOrderID)
	if err != nil {
		return nil, err
	}
	if order.Status != entity.StatusInProgress {
		return nil, errorsuc.NewValidationError("a ordem de produção precisa estar em andamento para receber apontamento")
	}
	// O refugo apontado vai para a OF na mesma instrução: o leitor do posto já
	// somava e a tela não — a OF mostrava refugo diferente conforme por onde
	// se apontou.
	row := r.pool.QueryRow(ctx,
		`WITH apontamento AS (
		   INSERT INTO public.production_appointments
			(production_order_id, machine_id, employee_id, appointment_date,
			 start_time, end_time, produced_qty, scrapped_qty, scrap_reason, notes, created_by, operation_id)
		   VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		   RETURNING id, production_order_id, machine_id, employee_id, appointment_date,
		           start_time, end_time, produced_qty, scrapped_qty, scrap_reason, notes,
		           created_at, updated_at, created_by
		 ), refugo AS (
		   UPDATE public.production_orders o SET scrapped_qty = o.scrapped_qty + a.scrapped_qty, updated_at = NOW()
		     FROM apontamento a WHERE o.id = a.production_order_id AND a.scrapped_qty > 0
		 )
		 SELECT * FROM apontamento`,
		a.ProductionOrderID, a.MachineID, a.EmployeeID, a.AppointmentDate,
		a.StartTime, a.EndTime,
		pgutil.ToPgNumericFromDecimal(a.ProducedQty),
		pgutil.ToPgNumericFromDecimal(a.ScrappedQty),
		a.ScrapReason, a.Notes, pgutil.ToPgUUID(a.CreatedBy), a.OperationID,
	)

	var startTime, endTime, scrapReason, notes *string
	var machineID, employeeID *int64
	var id, prodOrderID int64
	var appointmentDate time.Time
	var producedQty, scrappedQty decimal.Decimal
	var createdAt, updatedAt time.Time
	var createdBy uuid.UUID

	err = row.Scan(&id, &prodOrderID, &machineID, &employeeID, &appointmentDate,
		&startTime, &endTime, &producedQty, &scrappedQty, &scrapReason, &notes,
		&createdAt, &updatedAt, &createdBy)
	if err != nil {
		return nil, fmt.Errorf("adding appointment: %w", err)
	}

	return &entity.ProductionAppointment{
		ID:                id,
		ProductionOrderID: prodOrderID,
		MachineID:         machineID,
		EmployeeID:        employeeID,
		AppointmentDate:   appointmentDate,
		StartTime:         startTime,
		EndTime:           endTime,
		ProducedQty:       producedQty,
		ScrappedQty:       scrappedQty,
		ScrapReason:       scrapReason,
		Notes:             notes,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
		CreatedBy:         createdBy,
		OperationID:       a.OperationID,
	}, nil
}

func (r *ProductionOrderRepositoryPGX) AddConsumption(ctx context.Context, c *entity.ProductionConsumption) (*entity.ProductionConsumption, error) {
	if _, err := r.GetByCode(ctx, c.ProductionOrderID); err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx,
		`INSERT INTO public.production_consumptions
			(production_order_id, appointment_id, item_code, consumed_qty,
			 warehouse_id, lot, consumption_date, notes, created_by)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		 RETURNING id, production_order_id, appointment_id, item_code, consumed_qty,
		           warehouse_id, lot, consumption_date, notes, created_at, created_by`,
		c.ProductionOrderID, c.AppointmentID, c.ItemCode,
		pgutil.ToPgNumericFromDecimal(c.ConsumedQty),
		c.WarehouseID, c.Lot, c.ConsumptionDate, c.Notes,
		pgutil.ToPgUUID(c.CreatedBy),
	)

	var appointmentID, warehouseID *int64
	var lot, notes *string
	var id, prodOrderID, itemCode int64
	var consumedQty decimal.Decimal
	var consumptionDate, createdAt time.Time
	var createdBy uuid.UUID

	err := row.Scan(&id, &prodOrderID, &appointmentID, &itemCode, &consumedQty,
		&warehouseID, &lot, &consumptionDate, &notes, &createdAt, &createdBy)
	if err != nil {
		return nil, fmt.Errorf("adding consumption: %w", err)
	}

	return &entity.ProductionConsumption{
		ID:                id,
		ProductionOrderID: prodOrderID,
		AppointmentID:     appointmentID,
		ItemCode:          itemCode,
		ConsumedQty:       consumedQty,
		WarehouseID:       warehouseID,
		Lot:               lot,
		ConsumptionDate:   consumptionDate,
		Notes:             notes,
		CreatedAt:         createdAt,
		CreatedBy:         createdBy,
	}, nil
}

func (r *ProductionOrderRepositoryPGX) Complete(ctx context.Context, id int64, endDate time.Time) (*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx,
		`UPDATE public.production_orders
		 SET status='COMPLETED', end_date=$2, updated_at=NOW()
		 WHERE id=$1 AND enterprise_id=$3 AND status='IN_PROGRESS'
		 RETURNING id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		           status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		           is_active, created_at, updated_at, created_by, warehouse_id`,
		id, endDate, enterpriseID,
	)
	return scanProductionOrder(row)
}

func (r *ProductionOrderRepositoryPGX) Close(ctx context.Context, id int64) (*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx,
		`UPDATE public.production_orders
		 SET status='CLOSED', updated_at=NOW()
		 WHERE id=$1 AND enterprise_id=$2 AND status='COMPLETED'
		 RETURNING id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		           status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		           is_active, created_at, updated_at, created_by, warehouse_id`,
		id, enterpriseID,
	)
	order, err := scanProductionOrder(row)
	if errors.Is(err, pgx.ErrNoRows) {
		// Antes a recusa voltava "registro não encontrado" mesmo com a OF ali.
		return nil, r.porQueNao(ctx, id, enterpriseID, "encerrar", map[string]string{
			"OPEN": "a ordem ainda não foi iniciada", "IN_PROGRESS": "a ordem está em produção: entregue ao estoque e conclua antes de encerrar",
			"CLOSED": "a ordem já está encerrada", "CANCELLED": "a ordem está cancelada",
		})
	}
	return order, err
}

// porQueNao explica a recusa pela situação da OF (ou diz que ela não existe na empresa).
func (r *ProductionOrderRepositoryPGX) porQueNao(ctx context.Context, id, enterpriseID int64, acao string, motivos map[string]string) error {
	var status string
	if err := r.pool.QueryRow(ctx, `SELECT status FROM production_orders WHERE id=$1 AND enterprise_id=$2`, id, enterpriseID).Scan(&status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError(fmt.Sprintf("ordem de produção %d não encontrada", id))
		}
		return err
	}
	if m, ok := motivos[status]; ok {
		return errorsuc.NewValidationError(fmt.Sprintf("não é possível %s a OF %d: %s", acao, id, m))
	}
	return errorsuc.NewValidationError(fmt.Sprintf("não é possível %s a OF %d na situação %s", acao, id, status))
}

// Cancel cancela a OF que ainda não movimentou nada e fecha o que ficou
// pendurado nela, na mesma transação: a OS de terceiro que não saiu (sem
// remessa) é cancelada e o lote de inspeção aberto da OF é cancelado. Antes a
// OF cancelava sozinha — a OS seguia "Firme" no VTPS0100 e o lote seguia na fila
// da qualidade de uma ordem que não existe mais.
func (r *ProductionOrderRepositoryPGX) Cancel(ctx context.Context, id int64) (*entity.ProductionOrder, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var status, origem string
	if err := tx.QueryRow(ctx, `SELECT status, COALESCE(origin_type,'') FROM production_orders WHERE id=$1 AND enterprise_id=$2 FOR UPDATE`, id, enterpriseID).Scan(&status, &origem); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("ordem de produção %d não encontrada", id))
		}
		return nil, err
	}
	recusa := func(m string) (*entity.ProductionOrder, error) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("não é possível cancelar a OF %d: %s", id, m))
	}
	switch status {
	case "COMPLETED", "CLOSED":
		return recusa("a ordem já foi concluída")
	case "CANCELLED":
		return recusa("a ordem já está cancelada")
	}
	if origem == "KANBAN" || origem == "COMMERCIAL" {
		return recusa("a ordem nasceu do kanban ou do pedido de venda e é cancelada pela origem")
	}
	var apontamentos, consumos, movimentos, remessas int
	if err := tx.QueryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM production_appointments WHERE production_order_id=$1),
		(SELECT COUNT(*) FROM production_consumptions WHERE production_order_id=$1),
		(SELECT COUNT(*) FROM stock_movements WHERE enterprise_id=$2 AND reference_type='PRODUCTION_ORDER' AND reference_code=$1 AND reversed_by_movement_id IS NULL),
		(SELECT COUNT(*) FROM third_party_service_movements m JOIN third_party_service_orders so ON so.id=m.service_order_id
		  WHERE so.production_order_id=$1 AND so.enterprise_id=$2)`, id, enterpriseID).Scan(&apontamentos, &consumos, &movimentos, &remessas); err != nil {
		return nil, err
	}
	switch {
	case remessas > 0:
		return recusa("há peças movimentadas com o terceiro (VTPS0100): receba ou devolva antes")
	case apontamentos > 0:
		return recusa(fmt.Sprintf("há %d apontamento(s) de produção; conclua a ordem com o que foi produzido", apontamentos))
	case consumos > 0 || movimentos > 0:
		return recusa("há material ou produto movimentado no estoque para esta ordem; estorne os movimentos antes")
	}

	row := tx.QueryRow(ctx,
		`UPDATE public.production_orders
		 SET status='CANCELLED', is_active=FALSE, updated_at=NOW()
		 WHERE id=$1 AND enterprise_id=$2
		 RETURNING id, order_number, planned_order_id, item_code, mask, planned_qty, produced_qty, scrapped_qty,
		           status, start_date, end_date, machine_id, cost_center_id, employee_id, priority, notes,
		           is_active, created_at, updated_at, created_by, warehouse_id`,
		id, enterpriseID,
	)
	order, err := scanProductionOrder(row)
	if err != nil {
		return nil, err
	}
	// Quem cancela a OF assina o cancelamento da OS; sem sessão (rotina), o
	// autor da OS.
	if _, err := tx.Exec(ctx, `WITH alvo AS (
		SELECT id, status FROM third_party_service_orders
		 WHERE production_order_id=$1 AND enterprise_id=$2 AND status NOT IN ('COMPLETED','CANCELLED') FOR UPDATE
	), canceladas AS (
		UPDATE third_party_service_orders so SET status='CANCELLED', updated_at=NOW()
		  FROM alvo WHERE so.id=alvo.id
		RETURNING so.id, alvo.status AS anterior, so.created_by
	) INSERT INTO third_party_service_order_history(enterprise_id,service_order_id,event_type,previous_status,new_status,actor_id)
	  SELECT $2, c.id, 'STATUS_CHANGE', c.anterior, 'CANCELLED', COALESCE(NULLIF($3,'')::uuid, c.created_by)
	    FROM canceladas c`, id, enterpriseID, tenant.Ator(ctx)); err != nil {
		return nil, fmt.Errorf("cancelando as ordens de serviço da OF: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE quality_inspection_lots SET status='CANCELADO',
		motivo_cancelamento=COALESCE(motivo_cancelamento, 'OF cancelada'), updated_at=NOW()
		WHERE production_order_id=$1 AND enterprise_id=$2 AND status='ABERTO'`, id, enterpriseID); err != nil {
		return nil, fmt.Errorf("cancelando os lotes de inspeção da OF: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return order, nil
}

func (r *ProductionOrderRepositoryPGX) GetAppointments(ctx context.Context, productionOrderID int64) ([]*entity.ProductionAppointment, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, production_order_id, machine_id, employee_id, appointment_date,
		        start_time, end_time, produced_qty, scrapped_qty, scrap_reason, notes,
		        created_at, updated_at, created_by
		 FROM public.production_appointments
		 WHERE production_order_id=$1 AND EXISTS (SELECT 1 FROM production_orders po WHERE po.id=$1 AND po.enterprise_id=$2)
		 ORDER BY id DESC`, productionOrderID, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("listing appointments: %w", err)
	}
	defer rows.Close()

	var appointments []*entity.ProductionAppointment
	for rows.Next() {
		var startTime, endTime, scrapReason, notes *string
		var machineID, employeeID *int64
		var id, prodOrderID int64
		var appointmentDate time.Time
		var producedQty, scrappedQty decimal.Decimal
		var createdAt, updatedAt time.Time
		var createdBy uuid.UUID

		err := rows.Scan(&id, &prodOrderID, &machineID, &employeeID, &appointmentDate,
			&startTime, &endTime, &producedQty, &scrappedQty, &scrapReason, &notes,
			&createdAt, &updatedAt, &createdBy)
		if err != nil {
			return nil, fmt.Errorf("scanning appointment: %w", err)
		}

		appointments = append(appointments, &entity.ProductionAppointment{
			ID:                id,
			ProductionOrderID: prodOrderID,
			MachineID:         machineID,
			EmployeeID:        employeeID,
			AppointmentDate:   appointmentDate,
			StartTime:         startTime,
			EndTime:           endTime,
			ProducedQty:       producedQty,
			ScrappedQty:       scrappedQty,
			ScrapReason:       scrapReason,
			Notes:             notes,
			CreatedAt:         createdAt,
			UpdatedAt:         updatedAt,
			CreatedBy:         createdBy,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return appointments, r.carregarEquipes(ctx, productionOrderID, appointments)
}

// carregarEquipes junta a cada apontamento as pessoas e horas lançadas nele.
func (r *ProductionOrderRepositoryPGX) carregarEquipes(ctx context.Context, ordem int64, list []*entity.ProductionAppointment) error {
	if len(list) == 0 {
		return nil
	}
	porID := make(map[int64]*entity.ProductionAppointment, len(list))
	for _, a := range list {
		porID[a.ID] = a
	}
	rows, err := r.pool.Query(ctx,
		`SELECT l.appointment_id, l.employee_id, e.name, l.hours, l.qualification_missing
		   FROM public.production_labor_entries l JOIN public.employees e ON e.id = l.employee_id
		  WHERE l.production_order_id = $1 AND l.appointment_id IS NOT NULL
		  ORDER BY l.appointment_id, l.id`, ordem)
	if err != nil {
		return fmt.Errorf("listing appointment crews: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var apontamento int64
		var w entity.AppointmentWorker
		var horas pgtype.Numeric
		if err := rows.Scan(&apontamento, &w.EmployeeID, &w.Name, &horas, &w.QualificationMissing); err != nil {
			return err
		}
		w.Hours = pgutil.FromPgNumericToDecimal(horas)
		if a := porID[apontamento]; a != nil {
			a.Crew = append(a.Crew, w)
		}
	}
	return rows.Err()
}

func (r *ProductionOrderRepositoryPGX) GetConsumptions(ctx context.Context, productionOrderID int64) ([]*entity.ProductionConsumption, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, production_order_id, appointment_id, item_code, consumed_qty,
		        warehouse_id, lot, consumption_date, notes, created_at, created_by
		 FROM public.production_consumptions
		 WHERE production_order_id=$1 AND EXISTS (SELECT 1 FROM production_orders po WHERE po.id=$1 AND po.enterprise_id=$2)
		 ORDER BY id DESC`, productionOrderID, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("listing consumptions: %w", err)
	}
	defer rows.Close()

	var consumptions []*entity.ProductionConsumption
	for rows.Next() {
		var appointmentID, warehouseID *int64
		var lot, notes *string
		var id, prodOrderID, itemCode int64
		var consumedQty decimal.Decimal
		var consumptionDate, createdAt time.Time
		var createdBy uuid.UUID

		err := rows.Scan(&id, &prodOrderID, &appointmentID, &itemCode, &consumedQty,
			&warehouseID, &lot, &consumptionDate, &notes, &createdAt, &createdBy)
		if err != nil {
			return nil, fmt.Errorf("scanning consumption: %w", err)
		}

		consumptions = append(consumptions, &entity.ProductionConsumption{
			ID:                id,
			ProductionOrderID: prodOrderID,
			AppointmentID:     appointmentID,
			ItemCode:          itemCode,
			ConsumedQty:       consumedQty,
			WarehouseID:       warehouseID,
			Lot:               lot,
			ConsumptionDate:   consumptionDate,
			Notes:             notes,
			CreatedAt:         createdAt,
			CreatedBy:         createdBy,
		})
	}
	return consumptions, rows.Err()
}

// ComputeActualCostInputs aggregates the actual material and labor cost incurred
// by an order. Material é o que o estoque baixou para a ordem (o valor do movimento,
// no custo da data do consumo), menos o que voltou; consumo sem almoxarifado não
// gera movimento e entra pelo custo médio atual. Labor is the sum of appointed
// durations × the cost/hour of the work center the appointment's machine belongs
// to (a work center is a machine_type, which is what work_center_costs keys on).
func (r *ProductionOrderRepositoryPGX) ComputeActualCostInputs(ctx context.Context, productionOrderID int64) (decimal.Decimal, decimal.Decimal, error) {
	real, err := custoRealDaOrdem(ctx, r.pool, productionOrderID)
	if err != nil {
		return decimal.Zero, decimal.Zero, err
	}
	return real.MaterialCostReal, real.MachineCostReal.Add(real.LaborCostReal).Add(real.SubcontractCostReal), nil
}

// CustoRealDaOrdem é o custo real da OF aberto pelos componentes do padrão.
func (r *ProductionOrderRepositoryPGX) CustoRealDaOrdem(ctx context.Context, productionOrderID int64) (entity.ActualCostInputs, error) {
	return custoRealDaOrdem(ctx, r.pool, productionOrderID)
}

// maoDeObraPorPessoa soma as horas × custo-hora das pessoas; o chamador
// completa o filtro. "w" é o custo do centro da etapa.
const maoDeObraPorPessoa = `SELECT count(*) AS n,
	        SUM(l.hours * COALESCE(NULLIF(l.hourly_cost, 0), w.labor_cost_per_hour, 0)) AS custo
	   FROM public.production_labor_entries l
	  WHERE l.hours > 0`

const maoDeObraPorPessoaApontamento = `SELECT count(*) AS n,
	        SUM(l.hours * COALESCE(NULLIF(l.hourly_cost, 0), wcc.labor_cost_per_hour, 0)) AS custo
	   FROM public.production_labor_entries l
	  WHERE l.hours > 0 AND l.appointment_id = a.id AND l.source = 'APONTAMENTO'`

// leitorDeLinha aceita o pool ou a transação de quem chamou.
type leitorDeLinha interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// custoRealDaOrdem junta o que a OF gastou de fato, nos componentes do
// custo-padrão:
//
//   - material: o que saiu do estoque para a OF (OUT/REP) menos o que voltou
//     (IN de item que não é o produto), mais consumo lançado sem almoxarifado
//     valorizado pelo médio;
//   - máquina e mão de obra: horas apontadas nas ETAPAS × taxa de máquina e de
//     mão de obra do centro da etapa (VCUS0100). OF sem horas em etapa (sem
//     roteiro) usa o apontamento com início/fim na máquina, como antes. Antes só
//     o apontamento com início/fim e máquina contava — as horas das etapas, que
//     é como a fábrica aponta, davam custo zero;
//   - terceiros: peças recebidas de volta na OS × preço do serviço — o do pedido
//     de compra da OS; sem pedido, o da VTER0100 (fornecedor da OS, sem o
//     imposto recuperável); sem preço, o custo por peça do roteiro.
//
// Mão de obra por pessoa (horas da equipe com o custo-hora congelado no
// lançamento): a etapa — ou, sem horas em etapa, o apontamento — que tem horas
// por pessoa vale por elas; quem não tem custo-hora usa a taxa do centro. Sem
// horas por pessoa, vale a taxa do centro, como antes.
func custoRealDaOrdem(ctx context.Context, q leitorDeLinha, productionOrderID int64) (entity.ActualCostInputs, error) {
	var real entity.ActualCostInputs
	err := q.QueryRow(ctx,
		`SELECT COALESCE((SELECT SUM(m.total_price) FROM public.stock_movements m
		                   JOIN public.production_orders o ON o.id = m.reference_code AND o.enterprise_id = m.enterprise_id
		                  WHERE m.reference_type = 'PRODUCTION_ORDER' AND m.reference_code = $1
		                    AND m.movement_type IN ('OUT','REP') AND m.reversed_by_movement_id IS NULL), 0)
		      - COALESCE((SELECT SUM(m.total_price) FROM public.stock_movements m
		                   JOIN public.production_orders o ON o.id = m.reference_code AND o.enterprise_id = m.enterprise_id
		                  WHERE m.reference_type = 'PRODUCTION_ORDER' AND m.reference_code = $1
		                    AND m.movement_type = 'IN' AND m.item_code <> o.item_code AND m.reversed_by_movement_id IS NULL), 0)
		      + COALESCE((SELECT SUM(c.consumed_qty * COALESCE(sb.avg_cost, 0))
		                    FROM public.production_consumptions c
		                    JOIN public.production_orders o ON o.id = c.production_order_id
		                    LEFT JOIN LATERAL (
		                        SELECT b.avg_cost FROM public.stock_balances b
		                         WHERE b.item_code = c.item_code AND b.enterprise_id = o.enterprise_id
		                         ORDER BY b.updated_at DESC LIMIT 1
		                    ) sb ON TRUE
		                   WHERE c.production_order_id = $1 AND c.warehouse_id IS NULL), 0)`, productionOrderID).Scan(&real.MaterialCostReal)
	if err != nil {
		return real, fmt.Errorf("computing actual material cost: %w", err)
	}

	var horasNasEtapas decimal.Decimal
	err = q.QueryRow(ctx,
		`SELECT COALESCE(SUM(op.actual_hours), 0),
		        COALESCE(SUM(op.actual_hours * COALESCE(NULLIF(w.machine_cost_per_hour, 0), w.cost_per_hour, 0)), 0),
		        COALESCE(SUM(CASE WHEN p.n > 0 THEN p.custo
		                          ELSE op.actual_hours * COALESCE(w.labor_cost_per_hour, 0) END), 0)
		   FROM public.production_order_operations op
		   JOIN public.production_orders o ON o.id = op.production_order_id AND o.enterprise_id = op.enterprise_id
		   LEFT JOIN public.work_center_costs w ON w.work_center_id = op.work_center_id AND w.enterprise_id = op.enterprise_id
		   LEFT JOIN LATERAL (`+maoDeObraPorPessoa+` AND l.order_operation_id = op.id AND l.source IN ('ETAPA', 'LEITURA')) p ON TRUE
		  WHERE op.production_order_id = $1 AND (op.work_center_id IS NOT NULL OR p.n > 0)`, productionOrderID).
		Scan(&horasNasEtapas, &real.MachineCostReal, &real.LaborCostReal)
	if err != nil {
		return real, fmt.Errorf("computing actual conversion cost: %w", err)
	}
	if !horasNasEtapas.IsPositive() {
		err = q.QueryRow(ctx,
			`SELECT COALESCE(SUM(EXTRACT(EPOCH FROM (a.end_time - a.start_time + CASE WHEN a.end_time < a.start_time THEN INTERVAL '24 hours' ELSE INTERVAL '0' END)) / 3600.0 * COALESCE(NULLIF(wcc.machine_cost_per_hour, 0), wcc.cost_per_hour, 0)), 0),
			        COALESCE(SUM(CASE WHEN p.n > 0 THEN p.custo
			                          ELSE COALESCE(EXTRACT(EPOCH FROM (a.end_time - a.start_time + CASE WHEN a.end_time < a.start_time THEN INTERVAL '24 hours' ELSE INTERVAL '0' END)) / 3600.0, 0) * COALESCE(wcc.labor_cost_per_hour, 0) END), 0)
			   FROM public.production_appointments a
			   JOIN public.production_orders o ON o.id = a.production_order_id
			   LEFT JOIN public.machines m ON m.id = a.machine_id
			   LEFT JOIN public.machine_types mt ON mt.code = m.machine_type_code AND mt.enterprise_id = o.enterprise_id
			   LEFT JOIN public.work_center_costs wcc ON wcc.work_center_id = mt.id AND wcc.enterprise_id = o.enterprise_id
			   LEFT JOIN LATERAL (`+maoDeObraPorPessoaApontamento+`) p ON TRUE
			  WHERE a.production_order_id = $1
			    AND ((a.start_time IS NOT NULL AND a.end_time IS NOT NULL AND wcc.work_center_id IS NOT NULL) OR p.n > 0)`, productionOrderID).Scan(&real.MachineCostReal, &real.LaborCostReal)
		if err != nil {
			return real, fmt.Errorf("computing actual labor cost: %w", err)
		}
	}

	err = q.QueryRow(ctx,
		`SELECT COALESCE(SUM(so.fulfilled_quantity * COALESCE(
		     (SELECT COALESCE(NULLIF(poi.internal_price, 0), poi.unit_price) FROM public.purchase_order_items poi
		       WHERE poi.purchase_order_code = so.purchase_order_code AND poi.item_code = so.service_item_code
		         AND poi.status <> 'CANCELLED' ORDER BY poi.code LIMIT 1),
		     (SELECT p.unit_price * (1 - COALESCE(p.tax_percent, 0) / 100) / NULLIF(COALESCE(p.conversion_factor, 1), 0)
		        FROM public.third_party_service_prices p
		       WHERE p.enterprise_id = so.enterprise_id AND p.is_active AND p.item_code = so.item_code
		         AND p.operation_id = so.operation_id AND p.supplier_code = so.supplier_code
		         AND (p.mask = '' OR p.mask = so.mask) AND p.reference_date <= COALESCE(so.due_date, CURRENT_DATE)
		       ORDER BY (p.mask = so.mask) DESC, p.preferred DESC, p.reference_date DESC LIMIT 1),
		     ro.cost_per_unit, opr.cost_per_unit, 0)), 0)
		   FROM public.third_party_service_orders so
		   JOIN public.production_orders o ON o.id = so.production_order_id AND o.enterprise_id = so.enterprise_id
		   LEFT JOIN public.route_operations ro ON ro.id = so.route_operation_id
		   LEFT JOIN public.operations opr ON opr.id = so.operation_id AND opr.enterprise_id = so.enterprise_id
		  WHERE so.production_order_id = $1 AND so.status <> 'CANCELLED'`, productionOrderID).Scan(&real.SubcontractCostReal)
	if err != nil {
		return real, fmt.Errorf("computing actual third-party cost: %w", err)
	}
	return real, nil
}

// SettleCost upserts the cost settlement of a production order (one row per OF).
func (r *ProductionOrderRepositoryPGX) SettleCost(ctx context.Context, c *entity.ProductionOrderCost) (*entity.ProductionOrderCost, error) {
	row := r.pool.QueryRow(ctx,
		`INSERT INTO public.production_order_costs
			(production_order_id, produced_qty,
			 material_cost_real, labor_cost_real, overhead_cost_real, total_cost_real, unit_cost_real,
			 material_cost_std, labor_cost_std, overhead_cost_std, total_cost_std,
			 material_variance, labor_variance, overhead_variance, total_variance,
			 currency, settled_by,
			 machine_cost_real, machine_cost_std, machine_variance,
			 subcontract_cost_real, subcontract_cost_std, subcontract_variance)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)
		 ON CONFLICT (production_order_id) DO UPDATE SET
			 produced_qty       = EXCLUDED.produced_qty,
			 material_cost_real = EXCLUDED.material_cost_real,
			 labor_cost_real    = EXCLUDED.labor_cost_real,
			 overhead_cost_real = EXCLUDED.overhead_cost_real,
			 total_cost_real    = EXCLUDED.total_cost_real,
			 unit_cost_real     = EXCLUDED.unit_cost_real,
			 material_cost_std  = EXCLUDED.material_cost_std,
			 labor_cost_std     = EXCLUDED.labor_cost_std,
			 overhead_cost_std  = EXCLUDED.overhead_cost_std,
			 total_cost_std     = EXCLUDED.total_cost_std,
			 material_variance  = EXCLUDED.material_variance,
			 labor_variance     = EXCLUDED.labor_variance,
			 overhead_variance  = EXCLUDED.overhead_variance,
			 total_variance     = EXCLUDED.total_variance,
			 currency           = EXCLUDED.currency,
			 machine_cost_real     = EXCLUDED.machine_cost_real,
			 machine_cost_std      = EXCLUDED.machine_cost_std,
			 machine_variance      = EXCLUDED.machine_variance,
			 subcontract_cost_real = EXCLUDED.subcontract_cost_real,
			 subcontract_cost_std  = EXCLUDED.subcontract_cost_std,
			 subcontract_variance  = EXCLUDED.subcontract_variance,
			 settled_at         = NOW(),
			 settled_by         = EXCLUDED.settled_by
		 RETURNING id, settled_at`,
		c.ProductionOrderID, pgutil.ToPgNumericFromDecimal(c.ProducedQty),
		pgutil.ToPgNumericFromDecimal(c.MaterialCostReal), pgutil.ToPgNumericFromDecimal(c.LaborCostReal),
		pgutil.ToPgNumericFromDecimal(c.OverheadCostReal), pgutil.ToPgNumericFromDecimal(c.TotalCostReal),
		pgutil.ToPgNumericFromDecimal(c.UnitCostReal),
		pgutil.ToPgNumericFromDecimal(c.MaterialCostStd), pgutil.ToPgNumericFromDecimal(c.LaborCostStd),
		pgutil.ToPgNumericFromDecimal(c.OverheadCostStd), pgutil.ToPgNumericFromDecimal(c.TotalCostStd),
		pgutil.ToPgNumericFromDecimal(c.MaterialVariance), pgutil.ToPgNumericFromDecimal(c.LaborVariance),
		pgutil.ToPgNumericFromDecimal(c.OverheadVariance), pgutil.ToPgNumericFromDecimal(c.TotalVariance),
		c.Currency, pgutil.ToPgUUID(c.SettledBy),
		pgutil.ToPgNumericFromDecimal(c.MachineCostReal), pgutil.ToPgNumericFromDecimal(c.MachineCostStd), pgutil.ToPgNumericFromDecimal(c.MachineVariance),
		pgutil.ToPgNumericFromDecimal(c.SubcontractCostReal), pgutil.ToPgNumericFromDecimal(c.SubcontractCostStd), pgutil.ToPgNumericFromDecimal(c.SubcontractVariance),
	)
	if err := row.Scan(&c.ID, &c.SettledAt); err != nil {
		return nil, fmt.Errorf("settling production order cost: %w", err)
	}
	return c, nil
}

func (r *ProductionOrderRepositoryPGX) GetCost(ctx context.Context, productionOrderID int64) (*entity.ProductionOrderCost, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var c entity.ProductionOrderCost
	err = r.pool.QueryRow(ctx,
		`SELECT c.id, c.production_order_id, c.produced_qty,
		        c.material_cost_real, c.labor_cost_real, c.overhead_cost_real, c.total_cost_real, c.unit_cost_real,
		        c.material_cost_std, c.labor_cost_std, c.overhead_cost_std, c.total_cost_std,
		        c.material_variance, c.labor_variance, c.overhead_variance, c.total_variance,
		        c.currency, c.settled_at, c.settled_by,
		        c.machine_cost_real, c.machine_cost_std, c.machine_variance,
		        c.subcontract_cost_real, c.subcontract_cost_std, c.subcontract_variance
		 FROM public.production_order_costs c
		 -- A apuração não tem empresa: vale a da OF. Sem o filtro, o custo de
		 -- OF de outra empresa era lido pelo id.
		 JOIN public.production_orders o ON o.id = c.production_order_id AND o.enterprise_id = $2
		 WHERE c.production_order_id = $1`, productionOrderID, enterpriseID,
	).Scan(&c.ID, &c.ProductionOrderID, &c.ProducedQty,
		&c.MaterialCostReal, &c.LaborCostReal, &c.OverheadCostReal, &c.TotalCostReal, &c.UnitCostReal,
		&c.MaterialCostStd, &c.LaborCostStd, &c.OverheadCostStd, &c.TotalCostStd,
		&c.MaterialVariance, &c.LaborVariance, &c.OverheadVariance, &c.TotalVariance,
		&c.Currency, &c.SettledAt, &c.SettledBy,
		&c.MachineCostReal, &c.MachineCostStd, &c.MachineVariance,
		&c.SubcontractCostReal, &c.SubcontractCostStd, &c.SubcontractVariance)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("apuração de custo não encontrada para a ordem de produção %d", productionOrderID))
		}
		return nil, fmt.Errorf("getting production order cost: %w", err)
	}
	return &c, nil
}

// AlmoxarifadoDaEmpresa diz se o almoxarifado é da empresa da sessão.
func (r *ProductionOrderRepositoryPGX) AlmoxarifadoDaEmpresa(ctx context.Context, id int64) (bool, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var ok bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM warehouse WHERE id = $1 AND enterprise_id = $2)`, id, enterpriseID).Scan(&ok); err != nil {
		return false, fmt.Errorf("checking warehouse %d: %w", id, err)
	}
	return ok, nil
}

func (r *ProductionOrderRepositoryPGX) GetNextOrderNumber(ctx context.Context) (int64, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var num int64
	err = r.pool.QueryRow(ctx,
		`INSERT INTO production_order_number_counters(enterprise_id,last_number)
 SELECT $1,COALESCE(MAX(order_number),0)+1 FROM production_orders WHERE enterprise_id=$1
 ON CONFLICT(enterprise_id) DO UPDATE SET last_number=GREATEST(production_order_number_counters.last_number,EXCLUDED.last_number-1)+1
 RETURNING last_number`, enterpriseID).Scan(&num)
	if err != nil {
		return 0, err
	}
	return num, nil
}

func pgDatePtr(t *time.Time) *time.Time {
	return t
}

func scanProductionOrder(row pgx.Row) (*entity.ProductionOrder, error) {
	return scanProductionOrderFromRows(row)
}

func scanProductionOrderFromRows(row pgx.Row) (*entity.ProductionOrder, error) {
	var id, orderNumber, itemCode int64
	var plannedOrderID, machineID, costCenterID, employeeID, warehouseID *int64
	var mask, status string
	var priority, notes *string
	var plannedQty, producedQty, scrappedQty decimal.Decimal
	var startDate, endDate *time.Time
	var isActive bool
	var createdAt, updatedAt time.Time
	var createdBy uuid.UUID

	err := row.Scan(&id, &orderNumber, &plannedOrderID, &itemCode, &mask,
		&plannedQty, &producedQty, &scrappedQty, &status,
		&startDate, &endDate, &machineID, &costCenterID, &employeeID,
		&priority, &notes, &isActive, &createdAt, &updatedAt, &createdBy, &warehouseID)
	if err != nil {
		return nil, fmt.Errorf("scanning production order: %w", err)
	}

	return &entity.ProductionOrder{
		ID:             id,
		OrderNumber:    orderNumber,
		PlannedOrderID: plannedOrderID,
		ItemCode:       itemCode,
		Mask:           mask,
		PlannedQty:     plannedQty,
		ProducedQty:    producedQty,
		ScrappedQty:    scrappedQty,
		Status:         entity.ProductionOrderStatus(status),
		StartDate:      startDate,
		EndDate:        endDate,
		MachineID:      machineID,
		CostCenterID:   costCenterID,
		EmployeeID:     employeeID,
		WarehouseID:    warehouseID,
		Priority:       priority,
		Notes:          notes,
		IsActive:       isActive,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
		CreatedBy:      createdBy,
	}, nil
}

func (r *ProductionOrderRepositoryPGX) HasGeneratedProduction(ctx context.Context, plannedID int64) (bool, error) {
	enterprise, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var exists bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM production_orders WHERE enterprise_id=$1 AND planned_order_id=$2)`, enterprise, plannedID).Scan(&exists)
	return exists, err
}

// MarcarCustoPendente grava (ou limpa, com motivo nil) o motivo de a OF estar
// sem custo real apurado.
func (r *ProductionOrderRepositoryPGX) MarcarCustoPendente(ctx context.Context, id int64, motivo *string) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE public.production_orders SET custo_pendente=$3 WHERE id=$1 AND enterprise_id=$2`, id, enterpriseID, motivo)
	if err != nil {
		return fmt.Errorf("gravando o custo pendente da OF %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("ordem de fabricação não encontrada")
	}
	return nil
}

// CustoPendente lê o motivo de a OF estar sem custo real apurado (nil = apurado
// ou ainda não encerrada).
func (r *ProductionOrderRepositoryPGX) CustoPendente(ctx context.Context, id int64) (*string, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var motivo *string
	if err := r.pool.QueryRow(ctx, `SELECT custo_pendente FROM public.production_orders WHERE id=$1 AND enterprise_id=$2`, id, enterpriseID).Scan(&motivo); err != nil {
		return nil, fmt.Errorf("lendo o custo pendente da OF %d: %w", id, err)
	}
	return motivo, nil
}

// CustoUnitarioDaEntrega é o valor da entrega fora de transação, para consulta.
func (r *ProductionOrderRepositoryPGX) CustoUnitarioDaEntrega(ctx context.Context, order *entity.ProductionOrder, qty decimal.Decimal, final bool) (decimal.Decimal, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return decimal.Zero, err
	}
	return custoUnitarioDaEntrega(ctx, r.pool, enterpriseID, order.ID, order.ItemCode, order.Mask, order.PlannedQty.Sub(order.ProducedQty), qty, final)
}

// custoUnitarioDaEntrega diz por quanto a peça entra no estoque. O que a ordem já
// gastou (material baixado e mão de obra apontada) menos o que as entregas anteriores
// levaram é o custo a entregar: a entrega final leva tudo, a parcial, a sua parte do
// que falta produzir. Sem custo apurado vale o custo-padrão; sem padrão, zero, e o
// movimento entra pelo médio do item. Antes a entrada era sempre a custo zero: o
// produto acabado diluía o médio e saía na venda sem custo.
func custoUnitarioDaEntrega(ctx context.Context, q leitorDeLinha, enterpriseID, ordem, item int64, mask string, falta, qty decimal.Decimal, final bool) (decimal.Decimal, error) {
	if !qty.IsPositive() {
		return decimal.Zero, nil
	}
	real, err := custoRealDaOrdem(ctx, q, ordem)
	if err != nil {
		return decimal.Zero, err
	}
	// O indireto entra na peça como na liquidação: absorvido sobre a conversão
	// real, na razão do padrão do item.
	var stdConv, stdIndireto decimal.Decimal
	if err := q.QueryRow(ctx,
		`SELECT COALESCE(setup_cost,0)+COALESCE(machine_cost,0)+COALESCE(labor_cost,0), COALESCE(overhead_cost,0)
		   FROM public.item_standard_costs WHERE item_code=$1 AND mask=$2`, item, mask).Scan(&stdConv, &stdIndireto); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return decimal.Zero, fmt.Errorf("lendo o indireto padrão do item: %w", err)
	}
	indireto := decimal.Zero
	if stdConv.IsPositive() {
		indireto = real.Conversion().Mul(stdIndireto).Div(stdConv)
	}
	gasto := real.MaterialCostReal.Add(real.Conversion()).Add(real.SubcontractCostReal).Add(indireto)
	var entregue decimal.Decimal
	if err := q.QueryRow(ctx,
		`SELECT COALESCE(SUM(total_price), 0) FROM public.stock_movements
		  WHERE enterprise_id=$1 AND reference_type='PRODUCTION_ORDER' AND reference_code=$2
		    AND movement_type IN ('EP','EPP','EPE') AND reversed_by_movement_id IS NULL`, enterpriseID, ordem).Scan(&entregue); err != nil {
		return decimal.Zero, fmt.Errorf("lendo o valor já entregue da ordem: %w", err)
	}
	if restante := gasto.Sub(entregue); restante.IsPositive() {
		base := qty
		if !final && falta.GreaterThan(qty) {
			base = falta
		}
		return restante.DivRound(base, stockentity.CasasCusto), nil
	}
	var padrao decimal.Decimal
	err = q.QueryRow(ctx,
		`SELECT COALESCE(total_cost, 0) FROM public.item_standard_costs WHERE item_code=$1 AND mask=$2 ORDER BY calculated_at DESC LIMIT 1`,
		item, mask).Scan(&padrao)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return decimal.Zero, fmt.Errorf("lendo o custo-padrão do item: %w", err)
	}
	return padrao, nil
}

// BaixasDaOrdem diz quanto de cada componente a ordem já baixou (menos o que voltou),
// quanto já entregou e quanto apontou. A baixa automática da entrega e o backflush do
// apontamento descontam isso: sem o desconto, a mesma peça saía duas vezes.
func (r *ProductionOrderRepositoryPGX) BaixasDaOrdem(ctx context.Context, ordem int64) (map[int64]decimal.Decimal, decimal.Decimal, decimal.Decimal, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, decimal.Zero, decimal.Zero, err
	}
	rows, err := r.pool.Query(ctx,
		`SELECT m.item_code, SUM(CASE WHEN m.movement_type = 'IN' THEN -m.quantity ELSE m.quantity END)
		   FROM public.stock_movements m
		   JOIN public.production_orders o ON o.id = m.reference_code AND o.enterprise_id = m.enterprise_id
		  WHERE m.enterprise_id=$1 AND m.reference_type='PRODUCTION_ORDER' AND m.reference_code=$2
		    AND m.movement_type IN ('OUT','REP','IN') AND m.item_code <> o.item_code AND m.reversed_by_movement_id IS NULL
		  GROUP BY m.item_code`, enterpriseID, ordem)
	if err != nil {
		return nil, decimal.Zero, decimal.Zero, fmt.Errorf("lendo as baixas da ordem: %w", err)
	}
	defer rows.Close()
	baixado := map[int64]decimal.Decimal{}
	for rows.Next() {
		var item int64
		var q decimal.Decimal
		if err := rows.Scan(&item, &q); err != nil {
			return nil, decimal.Zero, decimal.Zero, fmt.Errorf("lendo as baixas da ordem: %w", err)
		}
		baixado[item] = q
	}
	if err := rows.Err(); err != nil {
		return nil, decimal.Zero, decimal.Zero, err
	}
	var entregue, apontado decimal.Decimal
	if err := r.pool.QueryRow(ctx,
		`SELECT COALESCE((SELECT SUM(quantity) FROM production_deliveries WHERE production_order_id=$1 AND enterprise_id=$2), 0),
		        COALESCE((SELECT SUM(produced_qty) FROM production_appointments WHERE production_order_id=$1), 0)`, ordem, enterpriseID).Scan(&entregue, &apontado); err != nil {
		return nil, decimal.Zero, decimal.Zero, fmt.Errorf("lendo o produzido da ordem: %w", err)
	}
	return baixado, entregue, apontado, nil
}

// ConferirBaixasTravada trava a OF na transação do apontamento e confere que
// nada mudou desde que as baixas automáticas foram calculadas (QA-036).
func (r *ProductionOrderRepositoryPGX) ConferirBaixasTravada(ctx context.Context, ordem int64, foto entity.FotoDasBaixas) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := r.pool.Exec(ctx, `SELECT 1 FROM production_orders WHERE id=$1 AND enterprise_id=$2 FOR UPDATE`, ordem, enterpriseID); err != nil {
		return fmt.Errorf("travando a ordem: %w", err)
	}
	return r.conferirFoto(ctx, ordem, foto)
}

func (r *ProductionOrderRepositoryPGX) conferirFoto(ctx context.Context, ordem int64, foto entity.FotoDasBaixas) error {
	baixado, entregue, apontado, err := r.BaixasDaOrdem(ctx, ordem)
	if err != nil {
		return err
	}
	if !foto.Igual(entity.FotoDasBaixas{Baixado: baixado, Entregue: entregue, Apontado: apontado}) {
		return errorsuc.NewConflictError("a ordem acabou de receber outro apontamento, entrega ou consumo: confira e lance de novo")
	}
	return nil
}

// DestinoDaOFFilha: o almoxarifado em que a OF pai baixa a peça que a OF filha
// (desta ordem planejada) vai produzir. É onde a filha deve entregar: entregue
// em outro, a baixa na OF pai falhava. Sem OF pai com o material, nil.
func (r *ProductionOrderRepositoryPGX) DestinoDaOFFilha(ctx context.Context, plannedOrderID, itemCode int64) (*int64, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var almox int64
	err = r.pool.QueryRow(ctx, `
		SELECT mat.warehouse_id
		  FROM production_chain_links l
		  JOIN planned_orders filha ON filha.id = l.child_planned_order_id AND filha.enterprise_id = l.enterprise_id
		  JOIN production_orders pai ON pai.enterprise_id = l.enterprise_id
		       AND (pai.id = l.parent_production_order_id
		            OR (l.parent_production_order_id IS NULL AND pai.planned_order_id = l.parent_planned_order_id))
		  JOIN production_order_materials mat ON mat.production_order_id = pai.id AND mat.enterprise_id = pai.enterprise_id
		       AND mat.material_kind = 'DEMAND' AND mat.item_code = $3 AND mat.warehouse_id IS NOT NULL
		       -- a linha da máscara que a filha produz (é a que a reserva da OF pai casa)
		       AND COALESCE(mat.mask, '') = COALESCE(filha.mask, '')
		  JOIN warehouse w ON w.id = mat.warehouse_id AND w.enterprise_id = l.enterprise_id
		 WHERE l.enterprise_id = $1 AND l.child_planned_order_id = $2
		 ORDER BY COALESCE(pai.start_date, 'infinity'::date), pai.id, mat.id
		 LIMIT 1`, enterpriseID, plannedOrderID, itemCode).Scan(&almox)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lendo o almoxarifado da OF pai: %w", err)
	}
	return &almox, nil
}
