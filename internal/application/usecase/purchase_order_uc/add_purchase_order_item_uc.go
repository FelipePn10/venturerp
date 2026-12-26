package purchase_order_uc

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/repository"
)

// AddPurchaseOrderItemUseCase adds an item to a purchase order, resolving the
// unit price (price table), the internal UM/qty/price (conversões por item) and
// the IPI% (classificação fiscal) when not explicitly provided. All three
// providers are optional (nil-safe).
type AddPurchaseOrderItemUseCase struct {
	Repo          repository.PurchaseOrderRepository
	Auth          ports.AuthService
	PriceProvider ports.PurchasePriceProvider
	UOMConverter  ports.UOMConverter
	FiscalClass   ports.FiscalClassificationProvider
	Almoxarifados AlmoxarifadoPadrao
	// Unidade completa quantidade e preço na unidade de estoque do item.
	Unidade *UnidadeInterna
	// Classificacoes completa a classificação fiscal da linha com a do cadastro
	// do item, de onde sai o IPI sugerido. Opcional.
	Classificacoes ClassificacaoFiscalDoItem
	// Contratos dá o preço da linha que aponta para um contrato de fornecedor
	// (VCON0200) e vem sem preço. Opcional.
	Contratos PrecoDeContrato
}

// PrecoDeContrato lê o preço do item no contrato de fornecedor da empresa.
// A conferência do contrato (empresa, fornecedor, situação, vigência, item,
// unidade e saldo na aprovação) é do banco: vale para toda gravação da linha.
type PrecoDeContrato interface {
	PrecoDoContrato(ctx context.Context, contrato, itemCode int64, mask string) (decimal.Decimal, bool, error)
}

// precoDoContrato: o preço contratado para a linha sem preço; o informado vale.
func precoDoContrato(ctx context.Context, c PrecoDeContrato, contrato *int64, itemCode int64, mask string, informado decimal.Decimal) (decimal.Decimal, error) {
	if c == nil || contrato == nil || !informado.IsZero() {
		return informado, nil
	}
	preco, achou, err := c.PrecoDoContrato(ctx, *contrato, itemCode, mask)
	if err != nil || !achou {
		return informado, err
	}
	return preco, nil
}

// ClassificacaoFiscalDoItem lê a classificação fiscal de compra do item.
type ClassificacaoFiscalDoItem interface {
	ClassificacaoFiscalDoItem(ctx context.Context, itemCode int64) (*int64, error)
}

func (uc *AddPurchaseOrderItemUseCase) Execute(ctx context.Context, dto request.CreatePurchaseOrderItemDTO) (*response.PurchaseOrderItemResponse, error) {
	if !uc.Auth.CanCreatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if dto.ItemCode <= 0 {
		return nil, errorsuc.NewValidationError("escolha o item")
	}
	if !dto.RequestedQty.IsPositive() {
		return nil, errorsuc.NewValidationError("a quantidade deve ser maior que zero")
	}
	if dto.UnitPrice.IsNegative() || dto.DiscountPct.IsNegative() || dto.DiscountPct.GreaterThan(decimal.NewFromInt(100)) {
		return nil, errorsuc.NewValidationError("preço ou desconto inválido")
	}

	po, err := uc.Repo.GetByCode(ctx, dto.PurchaseOrderCode)
	if err != nil {
		return nil, err
	}
	if !po.IsActive {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o pedido %d está cancelado", po.Code))
	}
	if err := po.Editavel(); err != nil {
		return nil, errorsuc.NewValidationError(err.Error())
	}
	dto.WarehouseID, err = completarAlmoxarifado(ctx, uc.Almoxarifados, dto.ItemCode, dto.WarehouseID, "da linha")
	if err != nil {
		return nil, err
	}

	// 1) Preço: o do contrato, quando a linha aponta para um; senão o da
	// tabela de preço.
	unitPrice, err := precoDoContrato(ctx, uc.Contratos, dto.ContractCode, dto.ItemCode, dto.Mask, dto.UnitPrice)
	if err != nil {
		return nil, err
	}
	purchaseUOM := dto.PurchaseUOM
	if unitPrice.IsZero() && po.PriceTableCode != nil && uc.PriceProvider != nil {
		price, uom, found, perr := uc.PriceProvider.GetItemPrice(ctx, *po.PriceTableCode, dto.ItemCode, po.SupplierCode)
		if perr != nil {
			return nil, perr
		}
		if found {
			unitPrice = price
			if purchaseUOM == nil && uom != "" {
				u := uom
				purchaseUOM = &u
			}
		}
	}

	// 2) IPI% — from the fiscal classification when not informed. Sem a
	// classificação na linha vale a do cadastro do item, como a tela promete;
	// antes a linha ficava com IPI zero.
	if dto.FiscalClassificationCode == nil && uc.Classificacoes != nil {
		code, cerr := uc.Classificacoes.ClassificacaoFiscalDoItem(ctx, dto.ItemCode)
		if cerr != nil {
			return nil, cerr
		}
		dto.FiscalClassificationCode = code
	}
	ipiPct := decimal.Zero
	if dto.IPIPct != nil {
		ipiPct = *dto.IPIPct
	} else if dto.FiscalClassificationCode != nil && uc.FiscalClass != nil {
		if rate, found, ferr := uc.FiscalClass.GetIPIRate(ctx, *dto.FiscalClassificationCode); ferr == nil && found {
			ipiPct = rate
		}
	}

	total := entity.TotalDaLinha(dto.RequestedQty, unitPrice, dto.DiscountPct)

	// Próxima sequência: a maior + 1 (contar as linhas repetia o número de
	// uma linha depois que outra era removida).
	existing, err := uc.Repo.ListItems(ctx, po.Code)
	if err != nil {
		return nil, err
	}
	seq := 1
	for _, l := range existing {
		if l.Sequence >= seq {
			seq = l.Sequence + 1
		}
	}

	item := &entity.PurchaseOrderItem{
		PurchaseOrderCode:         po.Code,
		Sequence:                  seq,
		ItemCode:                  dto.ItemCode,
		Mask:                      dto.Mask,
		RequestedQty:              dto.RequestedQty,
		UnitPrice:                 unitPrice,
		TotalPrice:                total,
		DiscountPct:               dto.DiscountPct,
		IPIPct:                    ipiPct,
		ICMSPct:                   dto.ICMSPct,
		ICMSSTPct:                 dto.ICMSSTPct,
		TolerancePct:              dto.TolerancePct,
		Status:                    entity.PurchaseOrderItemStatusOPEN,
		PurchaseUOM:               purchaseUOM,
		InternalUOM:               dto.InternalUOM,
		WarehouseID:               dto.WarehouseID,
		OperationTypeCode:         dto.OperationTypeCode,
		InvoiceTypeCode:           dto.InvoiceTypeCode,
		AccountingAccount:         dto.AccountingAccount,
		CostCenterCode:            dto.CostCenterCode,
		FiscalClassificationCode:  dto.FiscalClassificationCode,
		RequesterEmployeeCode:     dto.RequesterEmployeeCode,
		ContractCode:              dto.ContractCode,
		QuotationCode:             dto.QuotationCode,
		PlannedOrderCode:          dto.PlannedOrderCode,
		DemandType:                dto.DemandType,
		DemandCode:                dto.DemandCode,
		SalesOrderCode:            dto.SalesOrderCode,
		ProductionOrderID:         dto.ProductionOrderID,
		PurchaseRequisitionCode:   dto.PurchaseRequisitionCode,
		PurchaseRequisitionItemID: dto.PurchaseRequisitionItemID,
		UtilizationType:           dto.UtilizationType,
		Notes:                     dto.Notes,
		IsActive:                  true,
	}
	if item.DeliveryDate, err = dataOpcional(dto.DeliveryDate, "entrega"); err != nil {
		return nil, err
	}
	if item.PromisedDate, err = dataOpcional(dto.PromisedDate, "prometida"); err != nil {
		return nil, err
	}

	// 3) Unidade, quantidade e preço internos — unidade de estoque do cadastro.
	unidade := uc.Unidade
	if unidade == nil && uc.UOMConverter != nil {
		unidade = &UnidadeInterna{Conversor: uc.UOMConverter}
	}
	if err := unidade.Preencher(ctx, item); err != nil {
		return nil, err
	}

	created, err := uc.Repo.CreateItem(ctx, item)
	if err != nil {
		return nil, err
	}
	if _, err := regravarComTotais(ctx, uc.Repo, po); err != nil {
		return nil, err
	}
	return toPurchaseOrderItemResponse(created), nil
}
