package purchase_quotation_uc

import (
	"context"
	"fmt"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	plannedrepo "github.com/FelipePn10/panossoerp/internal/domain/planned_order/repository"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_quotation/entity"
	qrepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_quotation/repository"
	reqrepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_requisition/repository"
)

type PurchaseQuotationUseCase struct {
	repo    qrepo.PurchaseQuotationRepository
	reqs    reqrepo.PurchaseRequisitionRepository
	planned plannedrepo.PlannedOrderRepository
	auth    ports.AuthService
	// SupplierDefaults recusa convidar fornecedor inativo ou bloqueado para
	// pedido. Opcional: nil não confere.
	SupplierDefaults ports.SupplierPurchasingDefaultsProvider
}

func NewPurchaseQuotationUseCase(
	repo qrepo.PurchaseQuotationRepository,
	reqs reqrepo.PurchaseRequisitionRepository,
	planned plannedrepo.PlannedOrderRepository, auth ...ports.AuthService,
) *PurchaseQuotationUseCase {
	uc := &PurchaseQuotationUseCase{repo: repo, reqs: reqs, planned: planned}
	if len(auth) > 0 {
		uc.auth = auth[0]
	}
	return uc
}

// Create releases requisition items / planned orders into a new quotation.
func (uc *PurchaseQuotationUseCase) Create(ctx context.Context, dto request.CreatePurchaseQuotationDTO) (*response.PurchaseQuotationResponse, error) {
	if uc.auth != nil {
		enterpriseCode, err := uc.auth.EnterpriseCode(ctx)
		if err != nil {
			return nil, err
		}
		actor, err := uc.auth.UserID(ctx)
		if err != nil {
			return nil, err
		}
		dto.EnterpriseCode, dto.CreatedBy = enterpriseCode, actor
	}
	code, err := uc.repo.NextCode(ctx)
	if err != nil {
		return nil, fmt.Errorf("generating code: %w", err)
	}
	q, err := entity.NewPurchaseQuotation(code, dto.EnterpriseCode, dto.CreatedBy)
	if err != nil {
		return nil, err
	}
	q.Notes = dto.Notes

	// As origens são lidas antes de gravar qualquer coisa; a gravação da
	// cotação com itens e fornecedores é uma transação só.
	var items []*entity.PurchaseQuotationItem
	seq := int32(0)
	for _, reqItemID := range dto.RequisitionItemIDs {
		ri, gerr := uc.reqs.GetItem(ctx, reqItemID)
		if gerr != nil {
			return nil, fmt.Errorf("requisition item %d: %w", reqItemID, gerr)
		}
		// Linha sem saldo (já comprada ou cancelada) não vai para cotação:
		// entrava com quantidade zero e pedia preço de nada ao fornecedor.
		if !ri.Balance().IsPositive() {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("a linha %d (item %d) da requisição %d já foi atendida: não há saldo para cotar", ri.ID, ri.ItemCode, ri.RequisitionCode))
		}
		seq++
		srcCode := ri.RequisitionCode
		srcItem := ri.ID
		items = append(items, &entity.PurchaseQuotationItem{
			QuotationCode: code,
			Sequence:      seq,
			ItemCode:      ri.ItemCode,
			Quantity:      ri.Balance(),
			UOM:           ri.UOM,
			DeliveryDate:  ri.DeliveryDate,
			SourceType:    entity.SourceRequisition,
			SourceCode:    &srcCode,
			SourceItemID:  &srcItem,
		})
	}

	for _, poCode := range dto.PlannedOrderCodes {
		po, gerr := uc.planned.GetByCode(ctx, poCode)
		if gerr != nil {
			return nil, fmt.Errorf("planned order %d: %w", poCode, gerr)
		}
		// A ordem planejada ainda é float (etapa 4): converte na fronteira.
		qty := po.QuantityCorrected
		if !qty.IsPositive() {
			qty = po.Quantity
		}
		seq++
		src := po.Code
		need := po.NeedDate
		items = append(items, &entity.PurchaseQuotationItem{
			QuotationCode: code,
			Sequence:      seq,
			ItemCode:      po.ItemCode,
			Quantity:      qty,
			DeliveryDate:  &need,
			SourceType:    entity.SourcePlannedOrder,
			SourceCode:    &src,
		})
	}

	created, err := uc.repo.CreateWithChildren(ctx, q, items, dto.SupplierCodes)
	if err != nil {
		return nil, err
	}

	return toQuotationResponse(created), nil
}

func (uc *PurchaseQuotationUseCase) Get(ctx context.Context, code int64) (*response.PurchaseQuotationResponse, error) {
	q, err := uc.repo.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	items, err := uc.repo.ListItems(ctx, code)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.Prices, err = uc.repo.ListPricesByItem(ctx, it.ID); err != nil {
			return nil, err
		}
	}
	q.Items = items
	if q.Suppliers, err = uc.repo.ListSuppliers(ctx, code); err != nil {
		return nil, err
	}
	return toQuotationResponse(q), nil
}

func (uc *PurchaseQuotationUseCase) List(ctx context.Context, onlyOpen bool) ([]*response.PurchaseQuotationResponse, error) {
	qs, err := uc.repo.List(ctx, onlyOpen)
	if err != nil {
		return nil, err
	}
	return toQuotationResponses(qs), nil
}

func (uc *PurchaseQuotationUseCase) AddSupplier(ctx context.Context, dto request.AddQuotationSupplierDTO) (*response.PurchaseQuotationSupplierResponse, error) {
	if uc.SupplierDefaults != nil {
		def, err := uc.SupplierDefaults.GetPurchasingDefaults(ctx, dto.SupplierCode, 0)
		if err == nil && def != nil {
			if motivo := def.ImpedimentoParaCompra(); motivo != "" {
				return nil, errorsuc.NewValidationError(motivo)
			}
		}
		// Fornecedor de fora da empresa: o INSERT abaixo já recusa com "não encontrado".
	}
	s, err := uc.repo.AddSupplier(ctx, &entity.PurchaseQuotationSupplier{QuotationCode: dto.QuotationCode, SupplierCode: dto.SupplierCode})
	if err != nil {
		return nil, err
	}
	return toQuotationSupplierResponse(s), nil
}

func (uc *PurchaseQuotationUseCase) RecordPrice(ctx context.Context, dto request.RecordQuotationPriceDTO) (*response.PurchaseQuotationPriceResponse, error) {
	item, err := uc.repo.GetItem(ctx, dto.QuotationItemID)
	if err != nil {
		return nil, err
	}
	// Preço novo em cotação encerrada a reabria como "cotada" (QA-032).
	q, err := uc.repo.GetByCode(ctx, item.QuotationCode)
	if err != nil {
		return nil, err
	}
	if q.Status == entity.QuotationClosed || q.Status == entity.QuotationCancelled {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a cotação %d já foi encerrada ou cancelada: não recebe mais preço", item.QuotationCode))
	}
	price, err := uc.repo.UpsertPrice(ctx, &entity.PurchaseQuotationPrice{
		QuotationItemID: dto.QuotationItemID,
		SupplierCode:    dto.SupplierCode,
		UnitPrice:       dto.UnitPrice,
		LeadTimeDays:    dto.LeadTimeDays,
		PaymentTermCode: dto.PaymentTermCode,
		Notes:           dto.Notes,
	})
	if err != nil {
		return nil, err
	}
	if err := uc.repo.UpdateStatus(ctx, item.QuotationCode, string(entity.QuotationQuoted)); err != nil {
		return nil, fmt.Errorf("marcando cotação %d como cotada: %w", item.QuotationCode, err)
	}
	return toQuotationPriceResponse(price), nil
}

func (uc *PurchaseQuotationUseCase) SelectPrice(ctx context.Context, priceID int64) (*response.PurchaseQuotationPriceResponse, error) {
	price, err := uc.repo.SelectPrice(ctx, priceID)
	if err != nil {
		return nil, err
	}
	return toQuotationPriceResponse(price), nil
}
