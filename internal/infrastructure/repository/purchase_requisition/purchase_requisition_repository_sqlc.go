package purchase_requisition

import (
	"context"
	"errors"
	"fmt"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_requisition/entity"
	domainrepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_requisition/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PurchaseRequisitionRepositorySQLC struct {
	q    *sqlc.Queries
	pool *pgxpool.Pool
}

func New(q *sqlc.Queries, pool *pgxpool.Pool) domainrepo.PurchaseRequisitionRepository {
	return &PurchaseRequisitionRepositorySQLC{q: q, pool: pool}
}

func (r *PurchaseRequisitionRepositorySQLC) Create(ctx context.Context, req *entity.PurchaseRequisition) (*entity.PurchaseRequisition, error) {
	// O código é MAX+1 do banco inteiro: duas requisições juntas pegavam o mesmo número
	// e a segunda caía em erro de duplicidade. Quem grava confirma o número sob a trava.
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("abrindo a numeração da requisição: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('purchase_requisitions.code', 0))`); err != nil {
		return nil, fmt.Errorf("travando a numeração da requisição: %w", err)
	}
	q := r.q.WithTx(tx)
	proximo, err := q.NextPurchaseRequisitionCode(ctx)
	if err != nil {
		return nil, fmt.Errorf("lendo a numeração da requisição: %w", err)
	}
	if int64(proximo) > req.Code {
		req.Code = int64(proximo)
	}
	row, err := q.CreatePurchaseRequisition(ctx, sqlc.CreatePurchaseRequisitionParams{
		Code:                  req.Code,
		EnterpriseCode:        req.EnterpriseCode,
		RequestTypeCode:       req.RequestTypeCode,
		RequesterEmployeeCode: req.RequesterEmployeeCode,
		EmissionDate:          pgutil.ToPgDate(req.EmissionDate),
		Notes:                 pgutil.ToPgTextFromPtr(req.Notes),
		CreatedBy:             pgutil.ToPgUUID(req.CreatedBy),
	})
	if err != nil {
		return nil, fmt.Errorf("creating purchase requisition: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("gravando a requisição: %w", err)
	}
	return reqToEntity(row), nil
}

func (r *PurchaseRequisitionRepositorySQLC) GetByCode(ctx context.Context, code int64) (*entity.PurchaseRequisition, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetPurchaseRequisitionByCode(ctx, sqlc.GetPurchaseRequisitionByCodeParams{Code: code, EnterpriseCode: empresa})
	if err != nil {
		return nil, fmt.Errorf("purchase requisition %d not found: %w", code, err)
	}
	return reqToEntity(row), nil
}

func (r *PurchaseRequisitionRepositorySQLC) List(ctx context.Context, onlyOpen bool) ([]*entity.PurchaseRequisition, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListPurchaseRequisitions(ctx, sqlc.ListPurchaseRequisitionsParams{Column1: onlyOpen, EnterpriseCode: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.PurchaseRequisition, 0, len(rows))
	for _, row := range rows {
		out = append(out, reqToEntity(row))
	}
	return out, nil
}

func (r *PurchaseRequisitionRepositorySQLC) NextCode(ctx context.Context) (int64, error) {
	if _, err := tenant.Code(ctx); err != nil {
		return 0, err
	}
	v, err := r.q.NextPurchaseRequisitionCode(ctx)
	return int64(v), err
}

func (r *PurchaseRequisitionRepositorySQLC) AddItem(ctx context.Context, item *entity.PurchaseRequisitionItem) (*entity.PurchaseRequisitionItem, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.CreatePurchaseRequisitionItem(ctx, sqlc.CreatePurchaseRequisitionItemParams{
		EnterpriseCode:    empresa,
		RequisitionCode:   item.RequisitionCode,
		Sequence:          item.Sequence,
		ItemCode:          item.ItemCode,
		Quantity:          pgutil.ToPgNumericFromDecimal(item.Quantity),
		Uom:               pgutil.ToPgTextFromPtr(item.UOM),
		CostCenterCode:    item.CostCenterCode,
		AccountingAccount: pgutil.ToPgTextFromPtr(item.AccountingAccount),
		SuggestedPrice:    pgutil.ToPgNumericFromDecimal(item.SuggestedPrice),
		DeliveryDate:      pgutil.ToPgDateFromPtr(item.DeliveryDate),
		Application:       pgutil.ToPgTextFromPtr(item.Application),
		UtilizationType:   pgutil.ToPgTextFromPtr(item.UtilizationType),
		WarehouseID:       item.WarehouseID,
		Mask:              item.Mask,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("requisição %d não encontrada", item.RequisitionCode))
	}
	if err != nil {
		return nil, fmt.Errorf("adding requisition item: %w", err)
	}
	return itemToEntity(row), nil
}

func (r *PurchaseRequisitionRepositorySQLC) ListItems(ctx context.Context, requisitionCode int64) ([]*entity.PurchaseRequisitionItem, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListPurchaseRequisitionItems(ctx, sqlc.ListPurchaseRequisitionItemsParams{RequisitionCode: requisitionCode, EnterpriseCode: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.PurchaseRequisitionItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, itemToEntity(row))
	}
	return out, nil
}

func (r *PurchaseRequisitionRepositorySQLC) GetItem(ctx context.Context, id int64) (*entity.PurchaseRequisitionItem, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetPurchaseRequisitionItem(ctx, sqlc.GetPurchaseRequisitionItemParams{ID: id, EnterpriseCode: empresa})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("item de requisição %d não encontrado", id))
	}
	if err != nil {
		return nil, fmt.Errorf("requisition item %d not found: %w", id, err)
	}
	return itemToEntity(row), nil
}

func (r *PurchaseRequisitionRepositorySQLC) RegisterAttendance(ctx context.Context, itemID int64, qty decimal.Decimal) (*entity.PurchaseRequisitionItem, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.RegisterRequisitionItemAttendance(ctx, sqlc.RegisterRequisitionItemAttendanceParams{
		EnterpriseCode: empresa,
		ID:             itemID,
		AttendedQty:    pgutil.ToPgNumericFromDecimal(qty),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("item de requisição %d não encontrado", itemID))
	}
	if err != nil {
		return nil, fmt.Errorf("registering attendance: %w", err)
	}
	return itemToEntity(row), nil
}

func (r *PurchaseRequisitionRepositorySQLC) UpdateStatus(ctx context.Context, code int64, status string) error {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	linhas, err := r.q.UpdatePurchaseRequisitionStatus(ctx, sqlc.UpdatePurchaseRequisitionStatusParams{
		Code: code, Status: status, EnterpriseCode: empresa,
	})
	if err != nil {
		return err
	}
	// Zero linhas significa que o código não existe nesta empresa. Antes disso
	// a chamada respondia sucesso sem ter alterado nada.
	if linhas == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("requisição %d não encontrada", code))
	}
	return nil
}

// ─── Mappers ──────────────────────────────────────────────────────────────────

func reqToEntity(row sqlc.PurchaseRequisition) *entity.PurchaseRequisition {
	return &entity.PurchaseRequisition{
		ID:                    row.ID,
		Code:                  row.Code,
		EnterpriseCode:        row.EnterpriseCode,
		RequestTypeCode:       row.RequestTypeCode,
		RequesterEmployeeCode: row.RequesterEmployeeCode,
		EmissionDate:          pgutil.FromPgDate(row.EmissionDate),
		Status:                entity.RequisitionStatus(row.Status),
		Notes:                 pgutil.FromPgTextPtr(row.Notes),
		IsActive:              row.IsActive,
		CreatedAt:             pgutil.FromPgTimestamptz(row.CreatedAt),
		CreatedBy:             pgutil.FromPgUUID(row.CreatedBy),
		UpdatedAt:             pgutil.FromPgTimestamptz(row.UpdatedAt),
	}
}

func itemToEntity(row sqlc.PurchaseRequisitionItem) *entity.PurchaseRequisitionItem {
	return &entity.PurchaseRequisitionItem{
		ID:                row.ID,
		RequisitionCode:   row.RequisitionCode,
		Sequence:          row.Sequence,
		ItemCode:          row.ItemCode,
		Quantity:          pgutil.FromPgNumericToDecimal(row.Quantity),
		AttendedQty:       pgutil.FromPgNumericToDecimal(row.AttendedQty),
		CancelledQty:      pgutil.FromPgNumericToDecimal(row.CancelledQty),
		UOM:               pgutil.FromPgTextPtr(row.Uom),
		CostCenterCode:    row.CostCenterCode,
		AccountingAccount: pgutil.FromPgTextPtr(row.AccountingAccount),
		SuggestedPrice:    pgutil.FromPgNumericToDecimal(row.SuggestedPrice),
		DeliveryDate:      pgutil.FromPgDateToPtr(row.DeliveryDate),
		WarehouseID:       row.WarehouseID,
		Mask:              row.Mask,
		Application:       pgutil.FromPgTextPtr(row.Application),
		UtilizationType:   pgutil.FromPgTextPtr(row.UtilizationType),
		Status:            entity.RequisitionStatus(row.Status),
		IsActive:          row.IsActive,
		CreatedAt:         pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

// ReservarAtendimento leva qty do saldo do item numa só instrução: só passa se
// o saldo ainda cobre qty (não cancelado, empresa da sessão). Duas gerações ao
// mesmo tempo disputam a linha no banco — a segunda já vê o saldo consumido.
// false = o saldo não cobre mais (outro pedido atendeu antes).
func (r *PurchaseRequisitionRepositorySQLC) ReservarAtendimento(ctx context.Context, itemID int64, qty decimal.Decimal) (bool, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return false, err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE purchase_requisition_items i
		SET attended_qty = i.attended_qty + $2::numeric,
		    status = CASE WHEN i.attended_qty + $2::numeric + i.cancelled_qty >= i.quantity THEN 'ATTENDED' ELSE 'PARTIAL' END
		WHERE i.id = $1 AND $2::numeric > 0
		  AND i.status <> 'CANCELLED'
		  AND i.attended_qty + i.cancelled_qty + $2::numeric <= i.quantity
		  AND EXISTS (SELECT 1 FROM purchase_requisitions r
		               WHERE r.code = i.requisition_code AND r.enterprise_code = $3)`,
		itemID, pgutil.ToPgNumericFromDecimal(qty), empresa)
	if err != nil {
		return false, fmt.Errorf("reservando o saldo do item %d da requisição: %w", itemID, err)
	}
	return tag.RowsAffected() == 1, nil
}

// DevolverAtendimento desfaz uma reserva (o pedido não chegou a ser gravado)
// ou devolve o saldo de um pedido cancelado: a requisição volta a pedir.
func (r *PurchaseRequisitionRepositorySQLC) DevolverAtendimento(ctx context.Context, itemID int64, qty decimal.Decimal) error {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `UPDATE purchase_requisition_items i
		SET attended_qty = GREATEST(i.attended_qty - $2::numeric, 0),
		    status = CASE
		        WHEN i.status = 'CANCELLED' THEN i.status
		        WHEN GREATEST(i.attended_qty - $2::numeric, 0) + i.cancelled_qty >= i.quantity THEN 'ATTENDED'
		        WHEN GREATEST(i.attended_qty - $2::numeric, 0) > 0 THEN 'PARTIAL'
		        ELSE 'OPEN' END
		WHERE i.id = $1 AND $2::numeric > 0
		  AND EXISTS (SELECT 1 FROM purchase_requisitions r
		               WHERE r.code = i.requisition_code AND r.enterprise_code = $3)`,
		itemID, pgutil.ToPgNumericFromDecimal(qty), empresa)
	if err != nil {
		return fmt.Errorf("devolvendo o saldo do item %d da requisição: %w", itemID, err)
	}
	return nil
}

// CodigoDoItem traz o código do item como a tela mostra (o de negócio, ou o
// interno quando não há), só de item desta empresa.
func (r *PurchaseRequisitionRepositorySQLC) CodigoDoItem(ctx context.Context, item int64) (string, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return "", err
	}
	var codigo string
	err = r.pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(TRIM(business_code), ''), code::text)
		  FROM items WHERE code = $1 AND enterprise_id = $2`, item, empresa).Scan(&codigo)
	return codigo, err
}
