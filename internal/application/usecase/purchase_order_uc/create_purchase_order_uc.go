package purchase_order_uc

import (
	"context"
	"fmt"
	"github.com/shopspring/decimal"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/repository"
)

type CreatePurchaseOrderUseCase struct {
	Repo repository.PurchaseOrderRepository
	Auth ports.AuthService
	// SupplierDefaults is optional. When set, missing header fields (payment
	// term) are defaulted from the supplier's registration. Nil disables it.
	SupplierDefaults ports.SupplierPurchasingDefaultsProvider
	// Almoxarifados completa a linha sem almoxarifado com o do cadastro do item.
	Almoxarifados AlmoxarifadoPadrao
	// Unidade completa quantidade e preço na unidade de estoque do item.
	Unidade *UnidadeInterna
	// Contratos dá o preço da linha de contrato sem preço. Opcional.
	Contratos PrecoDeContrato
}

// AlmoxarifadoPadrao devolve o almoxarifado de suprimentos do cadastro do item
// (nil quando o cadastro não tem).
type AlmoxarifadoPadrao interface {
	AlmoxarifadoPadraoDoItem(ctx context.Context, itemCode int64) (*int64, error)
}

// completarAlmoxarifado preenche o almoxarifado da linha com o do cadastro do
// item e só recusa quando nem o cadastro tem um — com uma mensagem que diz o
// que fazer, não apenas "depósito é obrigatório".
func completarAlmoxarifado(ctx context.Context, fonte AlmoxarifadoPadrao, itemCode int64, atual *int64, linha string) (*int64, error) {
	if atual != nil && *atual > 0 {
		return atual, nil
	}
	if fonte != nil {
		padrao, err := fonte.AlmoxarifadoPadraoDoItem(ctx, itemCode)
		if err != nil {
			return nil, err
		}
		if padrao != nil && *padrao > 0 {
			return padrao, nil
		}
	}
	return nil, errorsuc.NewValidationError(fmt.Sprintf("informe o almoxarifado de entrada %s: o cadastro do item não tem almoxarifado de suprimentos (VENT0200, pasta Suprimentos)", linha))
}

func (uc *CreatePurchaseOrderUseCase) Execute(
	ctx context.Context,
	dto request.CreatePurchaseOrderDTO,
) (*response.PurchaseOrderResponse, error) {
	if !uc.Auth.CanCreatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if dto.SupplierCode == nil || *dto.SupplierCode <= 0 {
		return nil, errorsuc.NewValidationError("fornecedor é obrigatório")
	}
	enterpriseCode, err := uc.Auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	dto.EnterpriseCode = enterpriseCode
	dto.CreatedBy, err = uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}

	emissionDate := time.Now()
	if dto.EmissionDate != "" {
		emissionDate, err = time.Parse("2006-01-02", dto.EmissionDate)
		if err != nil {
			return nil, errorsuc.NewValidationError("data de emissão inválida; use AAAA-MM-DD")
		}
	}

	// Pedido nasce em rascunho: aprovado só pela aprovação, que avalia a
	// alçada. Aceitar a situação do corpo deixava criar um pedido já aprovado.
	status := entity.PurchaseOrderStatusDRAFT
	if dto.Status != "" && entity.PurchaseOrderStatus(dto.Status) != entity.PurchaseOrderStatusDRAFT {
		return nil, errorsuc.NewValidationError("o pedido nasce em rascunho; a aprovação avalia a alçada")
	}
	origin := entity.PurchaseOrderOriginNORMAL
	if dto.Origin != "" {
		origin = entity.PurchaseOrderOrigin(dto.Origin)
	}
	currency := "BRL"
	if dto.CurrencyCode != "" {
		currency = dto.CurrencyCode
	}

	// Default header fields from the supplier registration when not provided.
	paymentTerm := dto.PaymentTermCode
	priceTable := dto.PriceTableCode
	invoiceType := dto.InvoiceTypeCode
	financialAccount := dto.FinancialAccount
	freightType := dto.FreightType
	if uc.SupplierDefaults != nil && dto.SupplierCode != nil {
		def, derr := resolverFornecedorDoTenant(ctx, uc.SupplierDefaults, *dto.SupplierCode, dto.EnterpriseCode)
		if derr != nil {
			return nil, derr
		}
		if paymentTerm == nil {
			paymentTerm = def.PaymentConditionCode
		}
		if priceTable == nil {
			priceTable = def.PurchasePriceTableCode
		}
		if invoiceType == nil {
			invoiceType = def.DefaultInvoiceTypeID
		}
		if financialAccount == nil {
			financialAccount = def.FinancialAccount
		}
		if freightType == "" {
			freightType = def.FreightType
		}
	}

	o := &entity.PurchaseOrder{
		EnterpriseCode:      dto.EnterpriseCode,
		Status:              status,
		Origin:              origin,
		EmissionDate:        emissionDate,
		SupplierCode:        dto.SupplierCode,
		PaymentTermCode:     paymentTerm,
		CurrencyCode:        currency,
		ShippingAddressCode: dto.ShippingAddressCode,
		Notes:               dto.Notes,
		TotalGross:          dto.TotalGross,
		TotalNet:            dto.TotalNet,
		TotalDiscount:       dto.TotalDiscount,
		IsFirm:              dto.IsFirm,
		CreatedBy:           dto.CreatedBy,
		// extended header
		PriceTableCode:              priceTable,
		InvoiceTypeCode:             invoiceType,
		FinancialAccount:            financialAccount,
		RequestTypeCode:             dto.RequestTypeCode,
		FreightType:                 freightType,
		FreightValueType:            dto.FreightValueType,
		FreightValueMode:            dto.FreightValueMode,
		FreightValue:                dto.FreightValue,
		CarrierCode:                 dto.CarrierCode,
		ShippingCarrierID:           dto.ShippingCarrierID,
		RedispatchShippingCarrierID: dto.RedispatchShippingCarrierID,
		BuyerEmployeeCode:           dto.BuyerEmployeeCode,
		RedispatchCarrierCode:       dto.RedispatchCarrierCode,
		RedispatchFreightType:       dto.RedispatchFreightType,
		RedispatchFreightValue:      dto.RedispatchFreightValue,
		AdvanceValue:                dto.AdvanceValue,
		IncotermCode:                dto.IncotermCode,
		TalaoNumber:                 dto.TalaoNumber,
	}

	if dto.DeliveryDate != nil {
		t, parseErr := time.Parse("2006-01-02", *dto.DeliveryDate)
		if parseErr != nil {
			return nil, errorsuc.NewValidationError("data de entrega inválida; use AAAA-MM-DD")
		}
		o.DeliveryDate = &t
	}
	o.CurrencyDate = parsePODate(dto.CurrencyDate)
	o.AdvanceDate = parsePODate(dto.AdvanceDate)
	o.ShipmentDate = parsePODate(dto.ShipmentDate)

	for i := range dto.Items {
		wh, werr := completarAlmoxarifado(ctx, uc.Almoxarifados, dto.Items[i].ItemCode, dto.Items[i].WarehouseID, fmt.Sprintf("na linha %d", i+1))
		if werr != nil && dto.Items[i].ItemCode > 0 {
			return nil, werr
		}
		dto.Items[i].WarehouseID = wh
	}
	for i := range dto.Items {
		preco, perr := precoDoContrato(ctx, uc.Contratos, dto.Items[i].ContractCode, dto.Items[i].ItemCode, dto.Items[i].Mask, dto.Items[i].UnitPrice)
		if perr != nil {
			return nil, perr
		}
		dto.Items[i].UnitPrice = preco
	}
	items, err := canonicalPurchaseOrderItems(dto.Items)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if err := uc.Unidade.Preencher(ctx, it); err != nil {
			return nil, err
		}
	}
	o.AplicarTotais(entity.CalcularTotais(o, items))
	var created *entity.PurchaseOrder
	if len(items) > 0 {
		created, err = uc.Repo.CreateWithItems(ctx, o, items)
	} else {
		created, err = uc.Repo.Create(ctx, o)
	}
	if err != nil {
		return nil, err
	}
	return toPurchaseOrderResponse(created), nil
}

func canonicalPurchaseOrderItems(inputs []request.CreatePurchaseOrderItemDTO) ([]*entity.PurchaseOrderItem, error) {
	items := make([]*entity.PurchaseOrderItem, 0, len(inputs))
	for i, input := range inputs {
		if input.ItemCode <= 0 || !input.RequestedQty.IsPositive() {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("item e quantidade positiva são obrigatórios na linha %d", i+1))
		}
		if input.WarehouseID == nil || *input.WarehouseID <= 0 {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("depósito é obrigatório na linha %d", i+1))
		}
		if input.UnitPrice.IsNegative() || input.DiscountPct.IsNegative() || input.DiscountPct.GreaterThan(decimal.NewFromInt(100)) {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("preço ou desconto inválido na linha %d", i+1))
		}
		line := &entity.PurchaseOrderItem{
			Sequence: i + 1, ItemCode: input.ItemCode, Mask: input.Mask,
			RequestedQty: input.RequestedQty, UnitPrice: input.UnitPrice,
			TotalPrice:  entity.TotalDaLinha(input.RequestedQty, input.UnitPrice, input.DiscountPct),
			DiscountPct: input.DiscountPct, ICMSPct: input.ICMSPct, ICMSSTPct: input.ICMSSTPct,
			TolerancePct: input.TolerancePct, Status: entity.PurchaseOrderItemStatusOPEN,
			PurchaseUOM: input.PurchaseUOM, InternalUOM: input.InternalUOM,
			WarehouseID: input.WarehouseID,
			InternalQty: input.RequestedQty, InternalPrice: input.UnitPrice,
			OperationTypeCode: input.OperationTypeCode, InvoiceTypeCode: input.InvoiceTypeCode,
			AccountingAccount: input.AccountingAccount, CostCenterCode: input.CostCenterCode,
			FiscalClassificationCode: input.FiscalClassificationCode,
			RequesterEmployeeCode:    input.RequesterEmployeeCode, ContractCode: input.ContractCode,
			QuotationCode: input.QuotationCode, UtilizationType: input.UtilizationType,
			PlannedOrderCode: input.PlannedOrderCode, DemandType: input.DemandType,
			DemandCode: input.DemandCode, SalesOrderCode: input.SalesOrderCode,
			ProductionOrderID:         input.ProductionOrderID,
			PurchaseRequisitionCode:   input.PurchaseRequisitionCode,
			PurchaseRequisitionItemID: input.PurchaseRequisitionItemID,
			Notes:                     input.Notes, IsActive: true,
		}
		if input.IPIPct != nil {
			line.IPIPct = *input.IPIPct
		}
		if input.DeliveryDate != nil {
			d, err := time.Parse("2006-01-02", *input.DeliveryDate)
			if err != nil {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("data de entrega inválida na linha %d", i+1))
			}
			line.DeliveryDate = &d
		}
		if input.PromisedDate != nil {
			d, err := time.Parse("2006-01-02", *input.PromisedDate)
			if err != nil {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("data prometida inválida na linha %d", i+1))
			}
			line.PromisedDate = &d
		}
		items = append(items, line)
	}
	return items, nil
}

func parsePODate(s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	t, err := time.Parse("2006-01-02", *s)
	if err != nil {
		return nil
	}
	return &t
}
