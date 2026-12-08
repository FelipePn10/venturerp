package standard_cost

import (
	"context"
	"errors"
	"fmt"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/standard_cost/entity"
	domainrepo "github.com/FelipePn10/panossoerp/internal/domain/standard_cost/repository"
	structentity "github.com/FelipePn10/panossoerp/internal/domain/structure/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type StandardCostRepositorySQLC struct {
	q *sqlc.Queries
	// pool serve as consultas escritas à mão (esquema de rateio, histórico e a
	// conferência de posse do item). O sqlc não expressa filtro condicional nem
	// leitura de JSONB com clareza.
	pool *pgxpool.Pool
}

// New monta o repositório. O pool é obrigatório: sem ele a conferência de posse do
// item não roda, e é ela que impede uma empresa ler ou sobrescrever o custo de um
// item de outra.
func New(q *sqlc.Queries, pool *pgxpool.Pool) domainrepo.StandardCostRepository {
	return &StandardCostRepositorySQLC{q: q, pool: pool}
}

// O custo-padrão do item (upsert, leitura e listagem) fica em
// `rateio_repository.go`, escrito à mão: a consulta do sqlc cobre apenas material,
// mão de obra e overhead, e a apuração passou a ter seis componentes.

// ─── work_center_costs ────────────────────────────────────────────────────────

func (r *StandardCostRepositorySQLC) UpsertWorkCenterCost(ctx context.Context, wcc *entity.WorkCenterCost) (*entity.WorkCenterCost, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.UpsertWorkCenterCost(ctx, sqlc.UpsertWorkCenterCostParams{
		EnterpriseID:       empresa,
		WorkCenterID:       wcc.WorkCenterID,
		CostPerHour:        pgutil.ToPgNumericFromDecimal(wcc.CostPerHour),
		MachineCostPerHour: pgutil.ToPgNumericFromDecimal(wcc.MachineCostPerHour),
		LaborCostPerHour:   pgutil.ToPgNumericFromDecimal(wcc.LaborCostPerHour),
		Currency:           orDefault(wcc.Currency, "BRL"),
		UpdatedBy:          pgutil.ToPgUUID(wcc.UpdatedBy),
	})
	if err != nil {
		// Centro de trabalho de outra empresa (ou inexistente): o banco recusa com
		// 23503; vira "não encontrado", não erro interno (QA-037).
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("centro de trabalho %d não encontrado nesta empresa", wcc.WorkCenterID))
		}
		return nil, fmt.Errorf("upserting work center cost: %w", err)
	}
	return wccRowToEntity(row), nil
}

func (r *StandardCostRepositorySQLC) GetWorkCenterCost(ctx context.Context, workCenterID int64) (*entity.WorkCenterCost, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetWorkCenterCost(ctx, workCenterID, empresa)
	if err != nil {
		return nil, fmt.Errorf("fetching work center cost for CT %d: %w", workCenterID, err)
	}
	return wccRowToEntity(row), nil
}

func (r *StandardCostRepositorySQLC) ListWorkCenterCosts(ctx context.Context) ([]*entity.WorkCenterCost, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListWorkCenterCosts(ctx, empresa)
	if err != nil {
		return nil, fmt.Errorf("listing work center costs: %w", err)
	}
	out := make([]*entity.WorkCenterCost, 0, len(rows))
	for _, row := range rows {
		out = append(out, wccRowToEntity(row))
	}
	return out, nil
}

// ─── item_purchase_costs ──────────────────────────────────────────────────────

func (r *StandardCostRepositorySQLC) UpsertItemPurchaseCost(ctx context.Context, ipc *entity.ItemPurchaseCost) (*entity.ItemPurchaseCost, error) {
	if err := r.ConferirItemDaEmpresa(ctx, ipc.ItemCode); err != nil {
		return nil, err
	}
	row, err := r.q.UpsertItemPurchaseCost(ctx, sqlc.UpsertItemPurchaseCostParams{
		ItemCode:  ipc.ItemCode,
		UnitCost:  pgutil.ToPgNumericFromDecimal(ipc.UnitCost),
		Currency:  orDefault(ipc.Currency, "BRL"),
		UpdatedBy: pgutil.ToPgUUID(ipc.UpdatedBy),
	})
	if err != nil {
		return nil, fmt.Errorf("upserting purchase cost for item %d: %w", ipc.ItemCode, err)
	}
	return ipcRowToEntity(row), nil
}

func (r *StandardCostRepositorySQLC) GetItemPurchaseCost(ctx context.Context, itemCode int64) (*entity.ItemPurchaseCost, error) {
	if err := r.ConferirItemDaEmpresa(ctx, itemCode); err != nil {
		return nil, err
	}
	row, err := r.q.GetItemPurchaseCost(ctx, itemCode)
	if err != nil {
		return nil, fmt.Errorf("fetching purchase cost for item %d: %w", itemCode, err)
	}
	return ipcRowToEntity(row), nil
}

// ─── cost_rollup_log ──────────────────────────────────────────────────────────

func (r *StandardCostRepositorySQLC) InsertRollupLog(ctx context.Context, entry *entity.CostRollupLogEntry) error {
	_, err := r.q.InsertRollupLog(ctx, sqlc.InsertRollupLogParams{
		ItemCode:     entry.ItemCode,
		Mask:         entry.Mask,
		BOMLevel:     int32(entry.BOMLevel),
		MaterialCost: pgutil.ToPgNumericFromDecimal(entry.MaterialCost),
		LaborCost:    pgutil.ToPgNumericFromDecimal(entry.LaborCost),
		OverheadCost: pgutil.ToPgNumericFromDecimal(entry.OverheadCost),
	})
	return err
}

// ─── BOM helpers ──────────────────────────────────────────────────────────────

func (r *StandardCostRepositorySQLC) GetDirectChildren(ctx context.Context, parentCode int64, mask string) ([]domainrepo.BOMChild, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.GetDirectChildrenForMask(ctx, sqlc.GetDirectChildrenForMaskParams{
		EnterpriseID: empresa,
		ParentCode:   parentCode,
		ParentMask:   pgutil.ToPgTextFromString(mask),
	})
	if err != nil {
		return nil, fmt.Errorf("fetching BOM children for item %d: %w", parentCode, err)
	}
	// Só o que vale hoje, e a linha da máscara substitui a genérica do mesmo
	// componente: antes o custo somava as duas e linhas vencidas (QA-034).
	hoje := time.Now()
	vigente := func(row sqlc.GetDirectChildrenForMaskRow) bool {
		vig := structentity.ItemStructure{}
		if row.StartDate.Valid {
			vig.StartDate = &row.StartDate.Time
		}
		if row.EndDate.Valid {
			vig.EndDate = &row.EndDate.Time
		}
		return row.IsActive && vig.VigenteEm(hoje)
	}
	// Só a linha da máscara VIGENTE substitui a genérica: vencida ou futura,
	// a genérica continua valendo.
	daMascara := map[int64]bool{}
	for _, row := range rows {
		if row.ParentMask.Valid && vigente(row) {
			daMascara[row.ChildCode] = true
		}
	}
	out := make([]domainrepo.BOMChild, 0, len(rows))
	for _, row := range rows {
		if !vigente(row) || (!row.ParentMask.Valid && daMascara[row.ChildCode]) {
			continue
		}
		out = append(out, domainrepo.BOMChild{
			ChildCode:          row.ChildCode,
			Quantity:           row.Quantity,
			ConversionFactor:   pgutil.FromPgNumericToDecimal(row.ConversionFactor),
			LossPercentage:     row.LossPercentage,
			IsCoproduct:        row.IsCoproduct,
			IsFixedQty:         row.IsFixedQty,
			CustomerSupplied:   row.CustomerSupplied,
			SubstituteGroup:    row.SubstituteGroup,
			SubstitutePriority: row.SubstitutePriority,
		})
	}
	return out, nil
}

func (r *StandardCostRepositorySQLC) GetRouteHoursByItem(ctx context.Context, itemCode int64, mask string) (float64, error) {
	return r.q.GetRouteHoursForItem(ctx, itemCode, mask)
}

// ─── mappers ──────────────────────────────────────────────────────────────────

func isCostRowToEntity(row sqlc.DBItemStandardCost) *entity.ItemStandardCost {
	return &entity.ItemStandardCost{
		ID:           row.ID,
		ItemCode:     row.ItemCode,
		Mask:         row.Mask,
		MaterialCost: pgutil.FromPgNumericToDecimal(row.MaterialCost),
		LaborCost:    pgutil.FromPgNumericToDecimal(row.LaborCost),
		OverheadCost: pgutil.FromPgNumericToDecimal(row.OverheadCost),
		TotalCost:    pgutil.FromPgNumericToDecimal(row.TotalCost),
		Currency:     row.Currency,
		CalculatedAt: pgutil.FromPgTimestamptz(row.CalculatedAt),
		CalculatedBy: pgutil.FromPgUUID(row.CalculatedBy),
	}
}

func wccRowToEntity(row sqlc.DBWorkCenterCost) *entity.WorkCenterCost {
	return &entity.WorkCenterCost{
		ID:                 row.ID,
		WorkCenterID:       row.WorkCenterID,
		CostPerHour:        pgutil.FromPgNumericToDecimal(row.CostPerHour),
		MachineCostPerHour: pgutil.FromPgNumericToDecimal(row.MachineCostPerHour),
		LaborCostPerHour:   pgutil.FromPgNumericToDecimal(row.LaborCostPerHour),
		Currency:           row.Currency,
		UpdatedAt:          pgutil.FromPgTimestamptz(row.UpdatedAt),
		UpdatedBy:          pgutil.FromPgUUID(row.UpdatedBy),
	}
}

func ipcRowToEntity(row sqlc.DBItemPurchaseCost) *entity.ItemPurchaseCost {
	return &entity.ItemPurchaseCost{
		ID:        row.ID,
		ItemCode:  row.ItemCode,
		UnitCost:  pgutil.FromPgNumericToDecimal(row.UnitCost),
		Currency:  row.Currency,
		UpdatedAt: pgutil.FromPgTimestamptz(row.UpdatedAt),
		UpdatedBy: pgutil.FromPgUUID(row.UpdatedBy),
	}
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
