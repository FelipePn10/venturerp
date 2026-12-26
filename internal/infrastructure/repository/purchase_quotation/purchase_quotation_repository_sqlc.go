package purchase_quotation

import (
	"context"
	"errors"
	"fmt"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_quotation/entity"
	domainrepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_quotation/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PurchaseQuotationRepositorySQLC struct {
	q    *sqlc.Queries
	pool *pgxpool.Pool
}

func New(q *sqlc.Queries, pool *pgxpool.Pool) domainrepo.PurchaseQuotationRepository {
	return &PurchaseQuotationRepositorySQLC{q: q, pool: pool}
}

func (r *PurchaseQuotationRepositorySQLC) Create(ctx context.Context, qt *entity.PurchaseQuotation) (*entity.PurchaseQuotation, error) {
	row, err := r.q.CreatePurchaseQuotation(ctx, sqlc.CreatePurchaseQuotationParams{
		Code:           qt.Code,
		EnterpriseCode: qt.EnterpriseCode,
		Notes:          pgutil.ToPgTextFromPtr(qt.Notes),
		CreatedBy:      pgutil.ToPgUUID(qt.CreatedBy),
	})
	if err != nil {
		return nil, fmt.Errorf("creating quotation: %w", err)
	}
	return quotationToEntity(row), nil
}

func (r *PurchaseQuotationRepositorySQLC) CreateWithChildren(ctx context.Context, qt *entity.PurchaseQuotation, items []*entity.PurchaseQuotationItem, supplierCodes []int64) (*entity.PurchaseQuotation, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)
	txRepo := &PurchaseQuotationRepositorySQLC{q: r.q.WithTx(tx), pool: r.pool}
	// Código MAX+1 do banco inteiro: confirmado sob a trava, duas cotações juntas não
	// disputam o mesmo número.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('purchase_quotations.code', 0))`); err != nil {
		return nil, fmt.Errorf("travando a numeração da cotação: %w", err)
	}
	proximo, err := txRepo.NextCode(ctx)
	if err != nil {
		return nil, err
	}
	if proximo > qt.Code {
		qt.Code = proximo
	}
	created, err := txRepo.Create(ctx, qt)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		item.QuotationCode = created.Code
		ci, err := txRepo.AddItem(ctx, item)
		if err != nil {
			return nil, err
		}
		created.Items = append(created.Items, ci)
	}
	for _, sc := range supplierCodes {
		s, err := txRepo.AddSupplier(ctx, &entity.PurchaseQuotationSupplier{QuotationCode: created.Code, SupplierCode: sc})
		if err != nil {
			return nil, err
		}
		created.Suppliers = append(created.Suppliers, s)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return created, nil
}

func (r *PurchaseQuotationRepositorySQLC) GetByCode(ctx context.Context, code int64) (*entity.PurchaseQuotation, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetPurchaseQuotationByCode(ctx, sqlc.GetPurchaseQuotationByCodeParams{Code: code, EnterpriseCode: empresa})
	if err != nil {
		return nil, fmt.Errorf("quotation %d not found: %w", code, err)
	}
	return quotationToEntity(row), nil
}

func (r *PurchaseQuotationRepositorySQLC) List(ctx context.Context, onlyOpen bool) ([]*entity.PurchaseQuotation, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListPurchaseQuotations(ctx, sqlc.ListPurchaseQuotationsParams{Column1: onlyOpen, EnterpriseCode: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.PurchaseQuotation, 0, len(rows))
	for _, row := range rows {
		out = append(out, quotationToEntity(row))
	}
	return out, nil
}

func (r *PurchaseQuotationRepositorySQLC) NextCode(ctx context.Context) (int64, error) {
	if _, err := tenant.Code(ctx); err != nil {
		return 0, err
	}
	v, err := r.q.NextPurchaseQuotationCode(ctx)
	return int64(v), err
}

func (r *PurchaseQuotationRepositorySQLC) UpdateStatus(ctx context.Context, code int64, status string) error {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	linhas, err := r.q.UpdatePurchaseQuotationStatus(ctx, sqlc.UpdatePurchaseQuotationStatusParams{
		Code: code, Status: status, EnterpriseCode: empresa,
	})
	if err != nil {
		return err
	}
	// Zero linhas significa que o código não existe nesta empresa. Antes disso
	// a chamada respondia sucesso sem ter alterado nada.
	if linhas == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("cotação %d não encontrada", code))
	}
	return nil
}

func (r *PurchaseQuotationRepositorySQLC) AddItem(ctx context.Context, item *entity.PurchaseQuotationItem) (*entity.PurchaseQuotationItem, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.CreatePurchaseQuotationItem(ctx, sqlc.CreatePurchaseQuotationItemParams{
		EnterpriseCode: empresa,
		QuotationCode:  item.QuotationCode,
		Sequence:       item.Sequence,
		ItemCode:       item.ItemCode,
		Quantity:       pgutil.ToPgNumericFromDecimal(item.Quantity),
		Uom:            pgutil.ToPgTextFromPtr(item.UOM),
		DeliveryDate:   pgutil.ToPgDateFromPtr(item.DeliveryDate),
		SourceType:     string(item.SourceType),
		SourceCode:     item.SourceCode,
		SourceItemID:   item.SourceItemID,
		IsConfigured:   item.IsConfigured,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("cotação %d não encontrada", item.QuotationCode))
	}
	if err != nil {
		return nil, fmt.Errorf("adding quotation item: %w", err)
	}
	return itemToEntity(row), nil
}

func (r *PurchaseQuotationRepositorySQLC) ListItems(ctx context.Context, quotationCode int64) ([]*entity.PurchaseQuotationItem, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListPurchaseQuotationItems(ctx, sqlc.ListPurchaseQuotationItemsParams{QuotationCode: quotationCode, EnterpriseCode: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.PurchaseQuotationItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, itemToEntity(row))
	}
	return out, nil
}

func (r *PurchaseQuotationRepositorySQLC) GetItem(ctx context.Context, itemID int64) (*entity.PurchaseQuotationItem, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetPurchaseQuotationItem(ctx, sqlc.GetPurchaseQuotationItemParams{ID: itemID, EnterpriseCode: empresa})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("item de cotação %d não encontrado", itemID))
	}
	if err != nil {
		return nil, fmt.Errorf("quotation item %d not found: %w", itemID, err)
	}
	return itemToEntity(row), nil
}

func (r *PurchaseQuotationRepositorySQLC) AddSupplier(ctx context.Context, s *entity.PurchaseQuotationSupplier) (*entity.PurchaseQuotationSupplier, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.CreatePurchaseQuotationSupplier(ctx, sqlc.CreatePurchaseQuotationSupplierParams{
		QuotationCode:  s.QuotationCode,
		SupplierCode:   s.SupplierCode,
		EnterpriseCode: empresa,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("cotação %d ou fornecedor %d não encontrado na empresa", s.QuotationCode, s.SupplierCode))
	}
	if err != nil {
		return nil, fmt.Errorf("adding quotation supplier: %w", err)
	}
	return &entity.PurchaseQuotationSupplier{ID: row.ID, QuotationCode: row.QuotationCode, SupplierCode: row.SupplierCode, InvitedAt: pgutil.FromPgTimestamptz(row.InvitedAt)}, nil
}

func (r *PurchaseQuotationRepositorySQLC) ListSuppliers(ctx context.Context, quotationCode int64) ([]*entity.PurchaseQuotationSupplier, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListPurchaseQuotationSuppliers(ctx, sqlc.ListPurchaseQuotationSuppliersParams{QuotationCode: quotationCode, EnterpriseCode: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.PurchaseQuotationSupplier, 0, len(rows))
	for _, row := range rows {
		out = append(out, &entity.PurchaseQuotationSupplier{ID: row.ID, QuotationCode: row.QuotationCode, SupplierCode: row.SupplierCode, InvitedAt: pgutil.FromPgTimestamptz(row.InvitedAt)})
	}
	return out, nil
}

func (r *PurchaseQuotationRepositorySQLC) UpsertPrice(ctx context.Context, p *entity.PurchaseQuotationPrice) (*entity.PurchaseQuotationPrice, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.UpsertPurchaseQuotationPrice(ctx, sqlc.UpsertPurchaseQuotationPriceParams{
		EnterpriseCode:  empresa,
		QuotationItemID: p.QuotationItemID,
		SupplierCode:    p.SupplierCode,
		UnitPrice:       pgutil.ToPgNumericFromDecimal(p.UnitPrice),
		LeadTimeDays:    p.LeadTimeDays,
		PaymentTermCode: p.PaymentTermCode,
		Notes:           pgutil.ToPgTextFromPtr(p.Notes),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("item de cotação %d ou fornecedor %d não encontrado na empresa", p.QuotationItemID, p.SupplierCode))
	}
	if err != nil {
		return nil, fmt.Errorf("upserting quotation price: %w", err)
	}
	return priceToEntity(row), nil
}

func (r *PurchaseQuotationRepositorySQLC) ListPricesByItem(ctx context.Context, quotationItemID int64) ([]*entity.PurchaseQuotationPrice, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListPurchaseQuotationPricesByItem(ctx, sqlc.ListPurchaseQuotationPricesByItemParams{QuotationItemID: quotationItemID, EnterpriseCode: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.PurchaseQuotationPrice, 0, len(rows))
	for _, row := range rows {
		out = append(out, priceToEntity(row))
	}
	return out, nil
}

func (r *PurchaseQuotationRepositorySQLC) ListSelectedPrices(ctx context.Context, quotationCode int64) ([]*entity.PurchaseQuotationPrice, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSelectedQuotationPrices(ctx, sqlc.ListSelectedQuotationPricesParams{QuotationCode: quotationCode, EnterpriseCode: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.PurchaseQuotationPrice, 0, len(rows))
	for _, row := range rows {
		out = append(out, priceToEntity(row))
	}
	return out, nil
}

// SelectPrice clears the selection for the item and selects the given price,
// atomically.
func (r *PurchaseQuotationRepositorySQLC) SelectPrice(ctx context.Context, priceID int64) (*entity.PurchaseQuotationPrice, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	// O preço só é selecionado se for de cotação da empresa autenticada; as
	// escritas abaixo usam o item lido aqui.
	price, err := r.q.GetPurchaseQuotationPrice(ctx, sqlc.GetPurchaseQuotationPriceParams{ID: priceID, EnterpriseCode: empresa})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("preço de cotação %d não encontrado", priceID))
	}
	if err != nil {
		return nil, fmt.Errorf("quotation price %d not found: %w", priceID, err)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)
	qtx := r.q.WithTx(tx)
	if err := qtx.ClearSelectionForItem(ctx, price.QuotationItemID); err != nil {
		return nil, fmt.Errorf("clearing selection: %w", err)
	}
	row, err := qtx.SetPriceSelected(ctx, priceID)
	if err != nil {
		return nil, fmt.Errorf("selecting price: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return priceToEntity(row), nil
}

// ─── Mappers ──────────────────────────────────────────────────────────────────

func quotationToEntity(row sqlc.PurchaseQuotation) *entity.PurchaseQuotation {
	return &entity.PurchaseQuotation{
		ID:             row.ID,
		Code:           row.Code,
		EnterpriseCode: row.EnterpriseCode,
		Status:         entity.QuotationStatus(row.Status),
		EmissionDate:   pgutil.FromPgDate(row.EmissionDate),
		Notes:          pgutil.FromPgTextPtr(row.Notes),
		IsActive:       row.IsActive,
		CreatedAt:      pgutil.FromPgTimestamptz(row.CreatedAt),
		CreatedBy:      pgutil.FromPgUUID(row.CreatedBy),
		UpdatedAt:      pgutil.FromPgTimestamptz(row.UpdatedAt),
	}
}

func itemToEntity(row sqlc.PurchaseQuotationItem) *entity.PurchaseQuotationItem {
	return &entity.PurchaseQuotationItem{
		ID:            row.ID,
		QuotationCode: row.QuotationCode,
		Sequence:      row.Sequence,
		ItemCode:      row.ItemCode,
		Quantity:      pgutil.FromPgNumericToDecimal(row.Quantity),
		UOM:           pgutil.FromPgTextPtr(row.Uom),
		DeliveryDate:  pgutil.FromPgDateToPtr(row.DeliveryDate),
		SourceType:    entity.QuotationSourceType(row.SourceType),
		SourceCode:    row.SourceCode,
		SourceItemID:  row.SourceItemID,
		IsConfigured:  row.IsConfigured,
		CreatedAt:     pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

func priceToEntity(row sqlc.PurchaseQuotationPrice) *entity.PurchaseQuotationPrice {
	return &entity.PurchaseQuotationPrice{
		ID:              row.ID,
		QuotationItemID: row.QuotationItemID,
		SupplierCode:    row.SupplierCode,
		UnitPrice:       pgutil.FromPgNumericToDecimal(row.UnitPrice),
		LeadTimeDays:    row.LeadTimeDays,
		PaymentTermCode: row.PaymentTermCode,
		Notes:           pgutil.FromPgTextPtr(row.Notes),
		IsSelected:      row.IsSelected,
		CreatedAt:       pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

// TomarParaGerar encerra a cotação aberta (ou cotada) numa instrução só e
// devolve a situação que ela tinha: de duas gerações ao mesmo tempo, só a
// primeira leva a cotação; a outra vê "encerrada" e não grava pedido.
func (r *PurchaseQuotationRepositorySQLC) TomarParaGerar(ctx context.Context, code int64) (string, bool, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return "", false, err
	}
	var anterior string
	err = r.pool.QueryRow(ctx, `WITH antes AS (
		    SELECT id, status FROM purchase_quotations
		     WHERE code = $1 AND enterprise_code = $2 FOR UPDATE)
		UPDATE purchase_quotations q SET status = 'CLOSED', updated_at = now()
		  FROM antes
		 WHERE q.id = antes.id AND q.status IN ('OPEN','QUOTED')
		RETURNING antes.status`, code, empresa).Scan(&anterior)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("travando a cotação %d para gerar os pedidos: %w", code, err)
	}
	return anterior, true, nil
}

// DevolverSituacao reabre a cotação tomada que não gerou pedido nenhum.
func (r *PurchaseQuotationRepositorySQLC) DevolverSituacao(ctx context.Context, code int64, situacao string) error {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	if _, err := r.pool.Exec(ctx, `UPDATE purchase_quotations SET status = $3, updated_at = now()
		 WHERE code = $1 AND enterprise_code = $2 AND status = 'CLOSED'`, code, empresa, situacao); err != nil {
		return fmt.Errorf("reabrindo a cotação %d: %w", code, err)
	}
	return nil
}

// PedidosGeradosPorFornecedor: os pedidos ativos que já saíram desta cotação,
// por fornecedor. A geração refeita depois de uma falha pula quem já tem.
func (r *PurchaseQuotationRepositorySQLC) PedidosGeradosPorFornecedor(ctx context.Context, code int64) (map[int64]int64, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT po.supplier_code, MIN(po.code)
		  FROM purchase_orders po
		  JOIN purchase_order_items i ON i.purchase_order_code = po.code AND i.quotation_code = $1 AND i.status <> 'CANCELLED'
		 WHERE po.enterprise_code = $2 AND po.is_active AND po.status <> 'CANCELLED' AND po.supplier_code IS NOT NULL
		 GROUP BY po.supplier_code`, code, empresa)
	if err != nil {
		return nil, fmt.Errorf("lendo os pedidos já gerados da cotação %d: %w", code, err)
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var f, p int64
		if err := rows.Scan(&f, &p); err != nil {
			return nil, err
		}
		out[f] = p
	}
	return out, rows.Err()
}
