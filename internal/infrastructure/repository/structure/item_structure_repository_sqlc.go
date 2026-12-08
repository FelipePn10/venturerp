package structure

import (
	"context"
	"errors"
	"fmt"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	maskservice "github.com/FelipePn10/panossoerp/internal/domain/generate_mask_for_item/mask/service"
	maskvo "github.com/FelipePn10/panossoerp/internal/domain/generate_mask_for_item/valueobject"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/FelipePn10/panossoerp/internal/domain/enums/types"
	"github.com/FelipePn10/panossoerp/internal/domain/structure/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

func (r *ItemStructureRepositorySQLC) Create(
	ctx context.Context,
	s *entity.ItemStructure,
) (*entity.ItemStructure, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}

	row, err := r.q.CreateStructureComponent(ctx, sqlc.CreateStructureComponentParams{
		EnterpriseID:        empresa,
		ParentCode:          s.ParentCode,
		ChildCode:           s.ChildCode,
		ParentMask:          stringPtrToPgText(s.ParentMask),
		Quantity:            s.Quantity,
		UnitOfMeasurement:   string(s.UnitOfMeasurement),
		Health:              sqlc.HealthEnum(s.Health),
		LossPercentage:      s.LossPercentage,
		Sequence:            int32(s.Sequence),
		Notes:               stringPtrToPgText(s.Notes),
		CreatedBy:           pgutil.ToPgUUID(s.CreatedBy),
		Inherit:             s.Inherit,
		StartDate:           pgutil.ToPgDateFromPtr(s.StartDate),
		EndDate:             pgutil.ToPgDateFromPtr(s.EndDate),
		LossFormula:         stringPtrToPgText(s.LossFormula),
		IsCoproduct:         s.IsCoproduct,
		IsFixedQty:          s.IsFixedQty,
		SubstituteGroup:     s.SubstituteGroup,
		SubstitutePriority:  s.SubstitutePriority,
		QuantityFormula:     stringPtrToPgText(s.QuantityFormula),
		QuantityRounding:    entity.NormalizeRounding(s.QuantityRounding),
		QuantityScale:       s.QuantityScale,
		WarehouseCode:       s.WarehouseCode,
		LineWarehouseCode:   s.LineWarehouseCode,
		SetupLoss:           s.SetupLoss,
		CostLossType:        entity.NormalizeCostLossType(s.CostLossType),
		CostLoss:            s.CostLoss,
		CostCenterCode:      s.CostCenterCode,
		IsCriticalMps:       s.IsCriticalMPS,
		GeneratesInspection: s.GeneratesInspection,
		CustomerSupplied:    s.CustomerSupplied,
		QuantityStockUom:    quantidadeDeEstoque(s),
		ConversionFactor:    fatorDeConversao(s),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("item pai ou componente não encontrado nesta empresa")
	}
	if err != nil {
		// O índice único do componente é o erro mais comum aqui: o usuário
		// inclui algo que já está na estrutura. Sem esta tradução, a tela
		// mostrava "duplicate key value violates unique constraint" em inglês.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, errorsuc.NewConflictError("este componente já está na estrutura deste item")
		}
		return nil, fmt.Errorf("gravando o componente da estrutura: %w", err)
	}

	criado := rowToEntity(row)
	r.registrarHistorico(ctx, histInclusao, nil, criado)
	return criado, nil
}

func (r *ItemStructureRepositorySQLC) Update(
	ctx context.Context,
	s *entity.ItemStructure,
) (*entity.ItemStructure, error) {
	// O estado anterior é lido antes da gravação; é a metade "antes" do
	// histórico, que sem isto só mostraria o resultado.
	anterior := r.componenteAtual(ctx, s.ParentCode, s.ChildCode, s.ParentMask)

	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.UpdateStructureComponent(ctx, sqlc.UpdateStructureComponentParams{
		EnterpriseID:        empresa,
		ParentCode:          s.ParentCode,
		ChildCode:           s.ChildCode,
		ParentMask:          stringPtrToPgText(s.ParentMask),
		Quantity:            s.Quantity,
		UnitOfMeasurement:   string(s.UnitOfMeasurement),
		Health:              sqlc.HealthEnum(s.Health),
		LossPercentage:      s.LossPercentage,
		Sequence:            int32(s.Sequence),
		Notes:               stringPtrToPgText(s.Notes),
		StartDate:           pgutil.ToPgDateFromPtr(s.StartDate),
		EndDate:             pgutil.ToPgDateFromPtr(s.EndDate),
		LossFormula:         stringPtrToPgText(s.LossFormula),
		IsCoproduct:         s.IsCoproduct,
		IsFixedQty:          s.IsFixedQty,
		SubstituteGroup:     s.SubstituteGroup,
		SubstitutePriority:  s.SubstitutePriority,
		QuantityFormula:     stringPtrToPgText(s.QuantityFormula),
		QuantityRounding:    entity.NormalizeRounding(s.QuantityRounding),
		QuantityScale:       s.QuantityScale,
		WarehouseCode:       s.WarehouseCode,
		LineWarehouseCode:   s.LineWarehouseCode,
		SetupLoss:           s.SetupLoss,
		CostLossType:        entity.NormalizeCostLossType(s.CostLossType),
		CostLoss:            s.CostLoss,
		CostCenterCode:      s.CostCenterCode,
		IsCriticalMps:       s.IsCriticalMPS,
		GeneratesInspection: s.GeneratesInspection,
		CustomerSupplied:    s.CustomerSupplied,
		Inherit:             s.Inherit,
		QuantityStockUom:    quantidadeDeEstoque(s),
		ConversionFactor:    fatorDeConversao(s),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("componente não encontrado na estrutura deste item")
	}
	if err != nil {
		return nil, fmt.Errorf("updating structure: %w", err)
	}

	alterado := rowToEntity(row)
	r.registrarHistorico(ctx, histAlteracao, anterior, alterado)
	return alterado, nil
}

func (r *ItemStructureRepositorySQLC) Delete(
	ctx context.Context,
	id int64,
) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	n, err := r.q.DeactivateStructureComponent(ctx, sqlc.DeactivateStructureComponentParams{ID: id, EnterpriseID: empresa})
	if err != nil {
		return fmt.Errorf("removendo componente da estrutura: %w", err)
	}
	if n == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("componente %d não encontrado", id))
	}
	return nil
}

func (r *ItemStructureRepositorySQLC) DeleteByCodes(ctx context.Context, parentCode, childCode int64, parentMask *string) error {
	anterior := r.componenteAtual(ctx, parentCode, childCode, parentMask)
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	affected, err := r.q.DeactivateStructureComponentByCodes(ctx, sqlc.DeactivateStructureComponentByCodesParams{
		ParentCode: parentCode, ChildCode: childCode, ParentMask: stringPtrToPgText(parentMask), EnterpriseID: enterpriseID,
	})
	if err != nil {
		return fmt.Errorf("removendo componente da estrutura: %w", err)
	}
	if affected == 0 {
		return errorsuc.NewNotFoundError("componente não encontrado na empresa autenticada")
	}
	if anterior != nil {
		r.registrarHistorico(ctx, histExclusao, anterior, nil)
	}
	return nil
}

func (r *ItemStructureRepositorySQLC) GetByID(
	ctx context.Context,
	id int64,
) (*entity.ItemStructure, error) {

	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetStructureComponentByID(ctx, sqlc.GetStructureComponentByIDParams{ID: id, EnterpriseID: empresa})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("componente %d não encontrado", id))
	}
	if err != nil {
		return nil, fmt.Errorf("fetching structure: %w", err)
	}

	return rowToEntity(row), nil
}

func (r *ItemStructureRepositorySQLC) GetAllDirectChildren(
	ctx context.Context,
	parentCode int64,
) ([]*entity.ItemStructure, error) {

	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.GetAllDirectChildren(ctx, sqlc.GetAllDirectChildrenParams{ParentCode: parentCode, EnterpriseID: empresa})
	if err != nil {
		return nil, fmt.Errorf("fetching children: %w", err)
	}

	return mapDirectChildrenRows(rows), nil
}

func (r *ItemStructureRepositorySQLC) GetDirectChildrenForMask(
	ctx context.Context,
	parentCode int64,
	mask string,
) ([]*entity.ItemStructure, error) {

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
		return nil, fmt.Errorf("fetching children by mask: %w", err)
	}

	return mapDirectChildrenWithMask(rows), nil
}

func (r *ItemStructureRepositorySQLC) ItemExists(
	ctx context.Context,
	itemCode int64,
) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	return r.q.ItemExists(ctx, sqlc.ItemExistsParams{Code: itemCode, EnterpriseID: empresa})
}

func (r *ItemStructureRepositorySQLC) HasCyclicReference(
	ctx context.Context,
	startCode, targetCode int64,
) (bool, error) {

	return r.q.HasCyclicReference(ctx, sqlc.HasCyclicReferenceParams{
		Column1: startCode,
		Column2: targetCode,
	})
}

func (r *ItemStructureRepositorySQLC) SequenceExists(
	ctx context.Context,
	parentCode int64,
	sequence int,
	parentMask *string,
) (bool, error) {

	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	return r.q.SequenceExists(ctx, sqlc.SequenceExistsParams{
		EnterpriseID: empresa,
		ParentCode:   parentCode,
		Sequence:     int32(sequence),
		ParentMask:   stringPtrToPgText(parentMask),
	})
}

func (r *ItemStructureRepositorySQLC) GetItemCodeAndDesc(
	ctx context.Context,
	itemCode int64,
) (int64, string, error) {

	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, "", err
	}
	row, err := r.q.GetItemCodeAndDescription(ctx, sqlc.GetItemCodeAndDescriptionParams{Code: itemCode, EnterpriseID: empresa})
	if err != nil {
		return 0, "", fmt.Errorf("fetching item: %w", err)
	}

	return row.Code, row.Description, nil
}

func (r *ItemStructureRepositorySQLC) LoadBOMForRoots(
	ctx context.Context,
	rootCodes []int64,
) (map[int64][]*entity.ItemStructure, error) {

	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	edges, err := r.q.LoadBOMForRoots(ctx, rootCodes, empresa)
	if err != nil {
		return nil, fmt.Errorf("loading BOM for roots: %w", err)
	}

	adjacency := make(map[int64][]*entity.ItemStructure, len(edges))
	for _, e := range edges {
		child := &entity.ItemStructure{
			ParentCode:             e.ParentCode,
			ChildCode:              e.ChildCode,
			Quantity:               pgutil.FromPgNumericToDecimal(e.Quantity),
			LossPercentage:         pgutil.FromPgNumericToDecimal(e.LossPercentage),
			IsCoproduct:            e.IsCoproduct,
			CustomerSupplied:       e.CustomerSupplied,
			IsFixedQty:             e.IsFixedQty,
			SubstituteGroup:        e.SubstituteGroup,
			SubstitutePriority:     e.SubstitutePriority,
			IsActive:               true,
			StartDate:              pgutil.FromPgDateToPtr(e.StartDate),
			EndDate:                pgutil.FromPgDateToPtr(e.EndDate),
			ConversionFactor:       pgutil.FromPgNumericToDecimal(e.ConversionFactor),
			QuantityRounding:       e.QuantityRounding,
			QuantityScale:          e.QuantityScale,
			RouteOperationSequence: e.RouteOperationSequence,
		}
		if e.QuantityFormula.Valid && e.QuantityFormula.String != "" {
			f := e.QuantityFormula.String
			child.QuantityFormula = &f
		}
		if e.ParentMask.Valid {
			v := e.ParentMask.String
			child.ParentMask = &v
		}
		adjacency[e.ParentCode] = append(adjacency[e.ParentCode], child)
	}
	return adjacency, nil
}

func (r *ItemStructureRepositorySQLC) GetMaskAnswersByItemAndValue(
	ctx context.Context,
	itemCode int64,
	maskValue string,
) ([]maskvo.MaskAnswer, error) {
	return nil, fmt.Errorf("not implemented: use StructureQueryRepository")
}

func (r *ItemStructureRepositorySQLC) GetItemQuestions(
	ctx context.Context,
	itemCode int64,
) ([]maskservice.ItemQuestion, error) {
	return nil, fmt.Errorf("not implemented: use StructureQueryRepository")
}

func rowToEntity(row sqlc.ItemStructure) *entity.ItemStructure {
	e := &entity.ItemStructure{
		WarehouseCode:       row.WarehouseCode,
		LineWarehouseCode:   row.LineWarehouseCode,
		SetupLoss:           row.SetupLoss,
		CostLossType:        row.CostLossType,
		CostLoss:            row.CostLoss,
		CostCenterCode:      row.CostCenterCode,
		IsCriticalMPS:       row.IsCriticalMps,
		GeneratesInspection: row.GeneratesInspection,
		CustomerSupplied:    row.CustomerSupplied,
		QuantityStockUOM:    pgutil.FromPgNumericToDecimal(row.QuantityStockUom),
		ConversionFactor:    pgutil.FromPgNumericToDecimal(row.ConversionFactor),
		ID:                  row.ID,
		ParentCode:          row.ParentCode,
		ChildCode:           row.ChildCode,
		Quantity:            row.Quantity,
		LossPercentage:      row.LossPercentage,
		UnitOfMeasurement:   types.TypeUnitOfMeasurementItem(row.UnitOfMeasurement),
		Health:              types.Health(row.Health),
		Sequence:            int(row.Sequence),
		IsActive:            row.IsActive,
		Inherit:             row.Inherit,
		CreatedBy:           pgutil.FromPgUUID(row.CreatedBy),
		CreatedAt:           pgutil.FromPgTimestamptz(row.CreatedAt),
		UpdatedAt:           pgutil.FromPgTimestamptz(row.UpdatedAt),
		StartDate:           pgutil.FromPgDateToPtr(row.StartDate),
		EndDate:             pgutil.FromPgDateToPtr(row.EndDate),
		IsCoproduct:         row.IsCoproduct,
		IsFixedQty:          row.IsFixedQty,
		SubstituteGroup:     row.SubstituteGroup,
		SubstitutePriority:  row.SubstitutePriority,
	}

	if row.ParentMask.Valid {
		v := row.ParentMask.String
		e.ParentMask = &v
	}

	if row.Notes.Valid {
		v := row.Notes.String
		e.Notes = &v
	}

	if row.LossFormula.Valid {
		v := row.LossFormula.String
		e.LossFormula = &v
	}

	if row.QuantityFormula.Valid {
		v := row.QuantityFormula.String
		e.QuantityFormula = &v
	}
	e.QuantityRounding, e.QuantityScale = row.QuantityRounding, row.QuantityScale

	return e
}

func mapDirectChildrenRows(rows []sqlc.GetAllDirectChildrenRow) []*entity.ItemStructure {
	out := make([]*entity.ItemStructure, 0, len(rows))

	for _, row := range rows {
		e := &entity.ItemStructure{
			ID:                     row.ID,
			ParentCode:             row.ParentCode,
			ChildCode:              row.ChildCode,
			ChildDescription:       row.ChildDescription,
			StockUnitOfMeasurement: types.TypeUnitOfMeasurementItem(row.ChildStockUom),
			QuantityStockUOM:       pgutil.FromPgNumericToDecimal(row.QuantityStockUom),
			ConversionFactor:       pgutil.FromPgNumericToDecimal(row.ConversionFactor),
			Quantity:               row.Quantity,
			LossPercentage:         row.LossPercentage,
			UnitOfMeasurement:      types.TypeUnitOfMeasurementItem(row.UnitOfMeasurement),
			Health:                 types.Health(row.Health),
			Sequence:               int(row.Sequence),
			IsActive:               row.IsActive,
			Inherit:                row.Inherit,
			CreatedBy:              pgutil.FromPgUUID(row.CreatedBy),
			CreatedAt:              pgutil.FromPgTimestamptz(row.CreatedAt),
			UpdatedAt:              pgutil.FromPgTimestamptz(row.UpdatedAt),
			StartDate:              pgutil.FromPgDateToPtr(row.StartDate),
			EndDate:                pgutil.FromPgDateToPtr(row.EndDate),
			IsCoproduct:            row.IsCoproduct,
			CustomerSupplied:       row.CustomerSupplied,
			IsFixedQty:             row.IsFixedQty,
			SubstituteGroup:        row.SubstituteGroup,
			SubstitutePriority:     row.SubstitutePriority,
			WarehouseCode:          row.WarehouseCode,
			LineWarehouseCode:      row.LineWarehouseCode,
			SetupLoss:              row.SetupLoss,
			CostLossType:           row.CostLossType,
			CostLoss:               row.CostLoss,
			CostCenterCode:         row.CostCenterCode,
			IsCriticalMPS:          row.IsCriticalMps,
			GeneratesInspection:    row.GeneratesInspection,
		}

		if row.ParentMask.Valid {
			v := row.ParentMask.String
			e.ParentMask = &v
		}

		if row.Notes.Valid {
			v := row.Notes.String
			e.Notes = &v
		}

		if row.LossFormula.Valid {
			v := row.LossFormula.String
			e.LossFormula = &v
		}

		if row.QuantityFormula.Valid {
			v := row.QuantityFormula.String
			e.QuantityFormula = &v
		}
		e.QuantityRounding, e.QuantityScale = row.QuantityRounding, row.QuantityScale

		out = append(out, e)
	}

	return out
}

func mapDirectChildrenWithMask(rows []sqlc.GetDirectChildrenForMaskRow) []*entity.ItemStructure {
	out := make([]*entity.ItemStructure, 0, len(rows))

	for _, row := range rows {
		e := &entity.ItemStructure{
			ID:                     row.ID,
			ParentCode:             row.ParentCode,
			ChildCode:              row.ChildCode,
			ChildDescription:       row.ChildDescription,
			StockUnitOfMeasurement: types.TypeUnitOfMeasurementItem(row.ChildStockUom),
			QuantityStockUOM:       pgutil.FromPgNumericToDecimal(row.QuantityStockUom),
			ConversionFactor:       pgutil.FromPgNumericToDecimal(row.ConversionFactor),
			Quantity:               row.Quantity,
			LossPercentage:         row.LossPercentage,
			UnitOfMeasurement:      types.TypeUnitOfMeasurementItem(row.UnitOfMeasurement),
			Health:                 types.Health(row.Health),
			Sequence:               int(row.Sequence),
			IsActive:               row.IsActive,
			Inherit:                row.Inherit,
			CreatedBy:              pgutil.FromPgUUID(row.CreatedBy),
			CreatedAt:              pgutil.FromPgTimestamptz(row.CreatedAt),
			UpdatedAt:              pgutil.FromPgTimestamptz(row.UpdatedAt),
			StartDate:              pgutil.FromPgDateToPtr(row.StartDate),
			EndDate:                pgutil.FromPgDateToPtr(row.EndDate),
			IsCoproduct:            row.IsCoproduct,
			CustomerSupplied:       row.CustomerSupplied,
			IsFixedQty:             row.IsFixedQty,
			SubstituteGroup:        row.SubstituteGroup,
			SubstitutePriority:     row.SubstitutePriority,
			WarehouseCode:          row.WarehouseCode,
			LineWarehouseCode:      row.LineWarehouseCode,
			SetupLoss:              row.SetupLoss,
			CostLossType:           row.CostLossType,
			CostLoss:               row.CostLoss,
			CostCenterCode:         row.CostCenterCode,
			IsCriticalMPS:          row.IsCriticalMps,
			GeneratesInspection:    row.GeneratesInspection,
		}

		if row.ParentMask.Valid {
			v := row.ParentMask.String
			e.ParentMask = &v
		}

		if row.Notes.Valid {
			v := row.Notes.String
			e.Notes = &v
		}

		if row.LossFormula.Valid {
			v := row.LossFormula.String
			e.LossFormula = &v
		}

		if row.QuantityFormula.Valid {
			v := row.QuantityFormula.String
			e.QuantityFormula = &v
		}
		e.QuantityRounding, e.QuantityScale = row.QuantityRounding, row.QuantityScale

		out = append(out, e)
	}

	return out
}

func stringPtrToPgText(v *string) pgtype.Text {
	if v == nil {
		return pgtype.Text{}
	}
	return pgutil.ToPgText(*v)
}

// A quantidade convertida e o fator entram com valor sempre definido: nulo na
// coluna significaria "ninguém converteu", e um consumidor distraído leria
// zero — a ordem nasceria sem componente. Quando o caso de uso não calculou
// (unidades iguais), a própria quantidade e o fator 1 são a resposta certa.
func quantidadeDeEstoque(s *entity.ItemStructure) pgtype.Numeric {
	if s.QuantityStockUOM.IsPositive() {
		return pgutil.ToPgNumericFromDecimal(s.QuantityStockUOM)
	}
	return pgutil.ToPgNumericFromDecimal(s.Quantity)
}

func fatorDeConversao(s *entity.ItemStructure) pgtype.Numeric {
	if s.ConversionFactor.IsPositive() {
		return pgutil.ToPgNumericFromDecimal(s.ConversionFactor)
	}
	return pgutil.ToPgNumericFromFloat64(1)
}
