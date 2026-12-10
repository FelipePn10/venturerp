package sales_quotation_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/representativevalidation"
	orderentity "github.com/FelipePn10/panossoerp/internal/domain/sales_order/entity"
	orderrepo "github.com/FelipePn10/panossoerp/internal/domain/sales_order/repository"
	quoteentity "github.com/FelipePn10/panossoerp/internal/domain/sales_quotation/entity"
)

// AlcadaDoPedido: a alçada de desconto do pedido (sales_order_uc.PoliticaDoPedido).
type AlcadaDoPedido interface {
	ConferirDesconto(ctx context.Context, pct decimal.Decimal) error
	AplicarAlcada(ctx context.Context, code int64) error
}

type ConvertUseCase struct {
	Quotes *UseCase
	UOW    ports.SalesQuotationConversionUnitOfWork
	// Alcada: o desconto das linhas convertidas respeita a alçada do pedido —
	// sem isso, converter o orçamento contornava a alçada. Opcional.
	Alcada AlcadaDoPedido
	// Confirmar passa o pedido convertido pela mesma confirmação da VVND0200
	// (crédito, pedido de compra do cliente, linhas, reserva de estoque). Sem
	// ele (testes), o pedido nasce com o status pedido, como antes.
	Confirmar ConfirmadorDePedido
}

// ConfirmadorDePedido: sales_order_uc.ChangeStatusSalesOrderUseCase.
type ConfirmadorDePedido interface {
	Execute(ctx context.Context, dto request.ChangeStatusDTO) error
}

func (uc *ConvertUseCase) Execute(ctx context.Context, dto request.ConvertSalesQuotationDTO) (*response.SalesOrderResponse, error) {
	if !uc.Quotes.Auth.CanCreateSalesOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	createdBy, err := uc.Quotes.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	q, err := uc.Quotes.Repo.GetByCode(ctx, dto.Code)
	if err != nil {
		return nil, err
	}
	if err := representativevalidation.Validate(ctx, uc.Quotes.Representatives, q.RepresentativeCode); err != nil {
		return nil, err
	}
	if q.ConvertedSalesOrderCode != nil {
		return nil, errorsuc.NewValidationError("o orçamento já foi convertido")
	}
	if q.PurchaseOrderNumber != nil && len([]rune(strings.TrimSpace(*q.PurchaseOrderNumber))) > 15 {
		return nil, errorsuc.NewValidationError("o pedido de compra do cliente no orçamento passa de 15 caracteres (limite da NF-e); corrija antes de converter")
	}
	if q.Status == quoteentity.SalesQuotationStatusCancelled || q.Status == quoteentity.SalesQuotationStatusExpired {
		return nil, errorsuc.NewValidationError("orçamento cancelado ou expirado não pode ser convertido")
	}
	if q.Status == quoteentity.SalesQuotationStatusAttended {
		return nil, errorsuc.NewValidationError("orçamento atendido não pode ser convertido novamente")
	}
	// O orçamento pode ser de quando o cliente estava ativo: inativado na
	// VCLI0500, não recebe pedido novo (mesma regra do pedido digitado).
	if q.CustomerCode != nil && uc.Quotes.Customers != nil {
		cli, err := uc.Quotes.Customers.GetCustomerByCode(ctx, *q.CustomerCode)
		if err != nil {
			return nil, err
		}
		if !cli.IsActive {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("o cliente %d está inativo: reative na VCLI0500 antes de converter o orçamento", *q.CustomerCode))
		}
	}
	if q.QuotationType == quoteentity.SalesQuotationTypeConsult {
		return nil, errorsuc.NewValidationError("orçamento de consulta não pode ser convertido em pedido")
	}
	if q.CommercialBlocked || q.ReleaseStatus == quoteentity.SalesQuotationReleaseBlocked {
		return nil, errorsuc.NewValidationError("orçamento bloqueado comercialmente não pode ser convertido")
	}
	items, err := uc.Quotes.Repo.ListItems(ctx, q.Code)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errorsuc.NewValidationError("o orçamento não possui itens para conversão")
	}
	if uc.Alcada != nil {
		for _, qi := range items {
			if !qi.IsActive || qi.Status == quoteentity.SalesQuotationItemStatusCancelled || !qi.RequestedQty.Sub(qi.AttendedQty).Sub(qi.CancelledQty).IsPositive() {
				continue
			}
			if err := uc.Alcada.ConferirDesconto(ctx, qi.DiscountPct); err != nil {
				return nil, err
			}
		}
	}
	if uc.UOW == nil {
		return nil, errorsuc.NewValidationError("a conversão do orçamento não está configurada")
	}
	// ICMS, PIS e COFINS das linhas do pedido pelo cálculo da nota (o orçamento
	// só guarda IPI e ST, que seguem como negociados). Calculado antes da
	// transação: é leitura e não depende do pedido ainda não gravado.
	tributos := map[int64]*ports.TributosSugeridos{}
	if uc.Quotes.Tributos != nil && q.CustomerCode != nil {
		cem := decimal.NewFromInt(100)
		for _, qi := range items {
			if !qi.IsActive || qi.Status == quoteentity.SalesQuotationItemStatusCancelled {
				continue
			}
			saldo := qi.RequestedQty.Sub(qi.AttendedQty).Sub(qi.CancelledQty)
			if !saldo.IsPositive() {
				continue
			}
			liquido := qi.UnitPrice.Mul(cem.Sub(qi.DiscountPct)).Div(cem)
			sug, err := uc.Quotes.Tributos.SugerirTributos(ctx, ports.ConsultaTributosVenda{
				CustomerCode: q.CustomerCode, ItemCode: qi.ItemCode, Quantidade: saldo, ValorUnitario: liquido,
				DataPrevista: primeiraData(qi.DeliveryDate, q.DeliveryDate)})
			if err != nil {
				return nil, err
			}
			tributos[qi.Code] = sug
		}
	}
	status := orderentity.SalesOrderStatusOrder
	if dto.Status != "" {
		status = orderentity.SalesOrderStatus(dto.Status)
	}
	// Converter direto para "pedido" pulava a confirmação inteira: nasce como
	// rascunho e é confirmado logo depois da gravação.
	confirmarDepois := status == orderentity.SalesOrderStatusOrder && uc.Confirmar != nil
	if confirmarDepois {
		status = orderentity.SalesOrderStatusDraft
	}
	origin := orderentity.SalesOrderOriginNormal
	if dto.Origin != "" {
		origin = orderentity.SalesOrderOrigin(dto.Origin)
	}
	created, err := uc.UOW.Execute(ctx, q.Code, func(orders orderrepo.SalesOrderRepository) (*orderentity.SalesOrder, error) {
		orderNumber, err := orders.NextOrderNumber(ctx, q.EnterpriseCode)
		if err != nil {
			return nil, err
		}
		order := &orderentity.SalesOrder{
			OrderNumber:         orderNumber,
			EnterpriseCode:      q.EnterpriseCode,
			Status:              status,
			Origin:              origin,
			EmissionDate:        time.Now(),
			DeliveryDate:        q.DeliveryDate,
			DeliveryDateFirm:    q.DeliveryDateFirm,
			DigitDate:           time.Now(),
			CustomerCode:        q.CustomerCode,
			BillingAddressCode:  q.BillingAddressCode,
			ShippingAddressCode: q.ShippingAddressCode,
			RepresentativeCode:  q.RepresentativeCode,
			SalesDivisionCode:   q.SalesDivisionCode,
			CommissionPct:       q.CommissionPct,
			PriceTableCode:      q.PriceTableCode,
			CurrencyCode:        q.CurrencyCode,
			PaymentTermCode:     q.PaymentTermCode,
			IsNFCe:              q.IsNFCe,
			Street:              q.Street,
			StreetNumber:        q.StreetNumber,
			ForeignDocument:     q.ForeignDocument,
			CarrierCode:         q.CarrierCode,
			// O pedido de compra do cliente segue para o pedido e para a NF-e.
			CustomerPONumber: q.PurchaseOrderNumber,
			FreightType:      q.FreightType,
			FreightValue:     q.FreightValue,
			InsuranceValue:   q.InsuranceValue,
			DiscountValue:    q.DiscountValue,
			SurchargeValue:   q.SurchargeValue,
			// No pedido, total_gross e o valor dos produtos JA com desconto de
			// item (o orcamento guarda o bruto antes do desconto). Mandar o
			// bruto do orcamento inflava o pedido convertido.
			//
			// O valor nasce com o total do orcamento e e corrigido depois dos
			// itens: quando parte do orcamento ja foi atendida ou cancelada, o
			// pedido leva so o saldo, e a capa tem de fechar com a soma das
			// linhas.
			TotalGross:  q.TotalNet,
			TotalNet:    q.TotalNet,
			Notes:       q.Notes,
			ObsCustomer: q.ObsCustomer,
			CreatedBy:   createdBy,
		}
		created, err := orders.Create(ctx, order)
		if err != nil {
			return nil, err
		}
		somaProdutos, somaIPI, somaST := decimal.Zero, decimal.Zero, decimal.Zero
		for _, quoteItem := range items {
			if !quoteItem.IsActive || quoteItem.Status == quoteentity.SalesQuotationItemStatusCancelled {
				continue
			}
			balance := quoteItem.RequestedQty.Sub(quoteItem.AttendedQty).Sub(quoteItem.CancelledQty)
			if !balance.IsPositive() {
				continue
			}
			// O saldo convertido pode ser menor que o pedido original, então os
			// totais são recalculados na proporção do saldo — copiar os totais
			// do orçamento levaria o valor da quantidade inteira.
			cem := decimal.NewFromInt(100)
			precoLiquido := quoteItem.UnitPrice.Mul(cem.Sub(quoteItem.DiscountPct)).Div(cem)
			valorProdutos := precoLiquido.Mul(balance)
			valorIPI := valorProdutos.Mul(quoteItem.IPIPct).Div(cem)
			valorST := valorProdutos.Mul(quoteItem.STPct).Div(cem)
			orderItem := &orderentity.SalesOrderItem{
				SalesOrderCode:   created.Code,
				Sequence:         quoteItem.Sequence,
				ItemCode:         quoteItem.ItemCode,
				Mask:             quoteItem.Mask,
				DigitDate:        time.Now(),
				SalesUOM:         quoteItem.SalesUOM,
				WarehouseCode:    quoteItem.WarehouseCode,
				PriceTableCode:   quoteItem.PriceTableCode,
				RequestedQty:     balance,
				UnitPrice:        quoteItem.UnitPrice,
				DeliveryDate:     quoteItem.DeliveryDate,
				DeliveryDateFirm: quoteItem.DeliveryDateFirm,
				IPIPct:           quoteItem.IPIPct,
				STPct:            quoteItem.STPct,
				ICMSPct:          sugerido(tributos[quoteItem.Code], func(s *ports.TributosSugeridos) decimal.Decimal { return s.ICMSPct }),
				PISPct:           sugerido(tributos[quoteItem.Code], func(s *ports.TributosSugeridos) decimal.Decimal { return s.PISPct }),
				COFINSPct:        sugerido(tributos[quoteItem.Code], func(s *ports.TributosSugeridos) decimal.Decimal { return s.COFINSPct }),
				DiscountPct:      quoteItem.DiscountPct,
				TotalGross:       valorProdutos,
				TotalNet:         valorProdutos,
				TotalIPI:         valorIPI,
				TotalST:          valorST,
				TotalNetWithIPI:  valorProdutos.Add(valorIPI),
				Status:           orderentity.SalesOrderItemStatusOpen,
				Notes:            quoteItem.Notes,
			}
			if _, err := orders.CreateItem(ctx, orderItem); err != nil {
				return nil, err
			}
			somaProdutos = somaProdutos.Add(valorProdutos)
			somaIPI = somaIPI.Add(valorIPI)
			somaST = somaST.Add(valorST)
		}

		// A capa fecha com a soma das linhas convertidas. Antes ela levava o
		// total do orcamento inteiro: convertendo o saldo de um orcamento
		// parcialmente atendido, o pedido nascia valendo mais do que os itens
		// que ele tem, e esse numero ia para comissao, credito e faturamento.
		created.TotalGross = somaProdutos
		created.TotalNet = somaProdutos
		created.TotalNetNoST = somaProdutos.Add(somaIPI)
		created.TotalWithIPIWithST = somaProdutos.Add(somaIPI).Add(somaST)
		atualizado, err := orders.Update(ctx, created)
		if err != nil {
			return nil, err
		}
		return atualizado, nil
	})
	if err != nil {
		return nil, err
	}
	if confirmarDepois {
		if err := uc.Confirmar.Execute(ctx, request.ChangeStatusDTO{Code: created.Code, Status: string(orderentity.SalesOrderStatusOrder)}); err != nil {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("o orçamento virou o pedido %d, mas a confirmação não passou (confira o pedido na VVND0200; recusado fica em rascunho): %s", created.Code, err.Error()))
		}
		created.Status = orderentity.SalesOrderStatusOrder
	}
	if uc.Alcada != nil {
		if err := uc.Alcada.AplicarAlcada(ctx, created.Code); err != nil {
			return nil, err
		}
	}
	return &response.SalesOrderResponse{Code: created.Code, OrderNumber: created.OrderNumber, EnterpriseCode: created.EnterpriseCode, Status: string(created.Status)}, nil
}

// sugerido: o percentual sugerido, ou zero sem sugestão.
func sugerido(s *ports.TributosSugeridos, campo func(*ports.TributosSugeridos) decimal.Decimal) decimal.Decimal {
	if s == nil {
		return decimal.Zero
	}
	return campo(s)
}
