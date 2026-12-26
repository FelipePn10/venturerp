package purchase_order_uc

import (
	"context"
	"errors"
	"fmt"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/contrato"
)

// PedidoDoContrato gera o pedido de compra de uma liberação do contrato
// programado (VCON0200) pelo mesmo caminho do pedido digitado: cria, inclui as
// linhas ligadas ao contrato (o preço vem do contrato e a aprovação baixa o
// saldo dele) e aprova — a alçada de valores vale igual.
type PedidoDoContrato struct {
	Criar   *CreatePurchaseOrderUseCase
	Incluir *AddPurchaseOrderItemUseCase
	Aprovar *ApprovePurchaseOrderUseCase
	// Cancelar desfaz o pedido que ficou pela metade. Opcional.
	Cancelar *CancelPurchaseOrderUseCase
}

func (g *PedidoDoContrato) PedidoDoContrato(ctx context.Context, l contrato.Liberacao) (int64, error) {
	data := l.Data.Format("2006-01-02")
	obs := "Gerado pelo " + l.Rotulo() + "."
	po, err := g.Criar.Execute(ctx, request.CreatePurchaseOrderDTO{SupplierCode: &l.Fornecedor, EmissionDate: data, DeliveryDate: &data, Notes: &obs})
	if err != nil {
		return 0, err
	}
	desfazer := func(causa error) (int64, error) {
		if g.Cancelar != nil {
			if errCancel := g.Cancelar.Execute(ctx, po.Code); errCancel != nil {
				return 0, errors.Join(causa, fmt.Errorf("o pedido %d ficou em rascunho: %w", po.Code, errCancel))
			}
		}
		return 0, causa
	}
	for _, it := range l.Itens {
		contratoID := l.ContratoID
		if _, err := g.Incluir.Execute(ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po.Code, ItemCode: it.Item, Mask: it.Mascara,
			RequestedQty: it.Quantidade, WarehouseID: l.Almoxarifado, PromisedDate: &data, ContractCode: &contratoID}); err != nil {
			return desfazer(fmt.Errorf("item %d: %w", it.Item, err))
		}
	}
	ap, err := g.Aprovar.Execute(ctx, po.Code)
	if err != nil {
		return desfazer(fmt.Errorf("aprovando o pedido %d: %w", po.Code, err))
	}
	// Acima do teto absoluto da alçada o pedido não pode ser aprovado por
	// ninguém: não serve. Acima do limite (autorização) ele fica aguardando o
	// aprovador, como o pedido digitado — a liberação está feita.
	if ap != nil && ap.Blocked {
		return desfazer(fmt.Errorf("pedido %d cancelado: %s", po.Code, ap.Message))
	}
	return po.Code, nil
}
