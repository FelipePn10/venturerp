package purchase_order_uc

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/enums/types"
	plannedentity "github.com/FelipePn10/panossoerp/internal/domain/planned_order/entity"
	plannedrepo "github.com/FelipePn10/panossoerp/internal/domain/planned_order/repository"
	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	porepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/repository"
)

// A purchase suggestion is a planned order of type PURCHASE that is not yet firm
// (is_firm = false, status PLANNED). The PCP/Compras approves it (→ purchase
// order, origin MRP) or rejects it (→ cancelled).

// isPurchaseSuggestion: ordem planejada de compra ativa, ainda planejada ou
// firmada pelo planejador (VMRP0100 → RELEASED). Firmar no MRP é o planejador
// assumir a necessidade; quem compra é o comprador. Antes só a não firme entrava
// e a firmada sumia: nem pedido, nem fila — e o MRP a contava como suprimento.
func isPurchaseSuggestion(o *plannedentity.PlannedOrder) bool {
	return o.IsActive && o.OrderType == types.OrderPurchase &&
		(o.Status == types.StatusPlanned || o.Status == types.StatusReleased)
}

// comPedido diz que ordens planejadas de compra já viraram pedido: essas saem
// da fila do comprador. Opcional no repositório (dublês de teste não têm).
type comPedido interface {
	OrdensDeCompraComPedido(ctx context.Context) (map[int64]bool, error)
}

func jaPedidas(ctx context.Context, repo plannedrepo.PlannedOrderRepository) (map[int64]bool, error) {
	if r, ok := repo.(comPedido); ok {
		return r.OrdensDeCompraComPedido(ctx)
	}
	return map[int64]bool{}, nil
}

// ─── List suggestions ──────────────────────────────────────────────────────

type ListPurchaseSuggestionsUseCase struct {
	Planned plannedrepo.PlannedOrderRepository
	Auth    ports.AuthService
	// Sugeridos: fornecedor que o MRP escolheu para cada ordem planejada de
	// compra (VSUP0130). Opcional.
	Sugeridos FornecedoresDasSugestoes
}

// FornecedoresDasSugestoes: ordem planejada → fornecedor escolhido pelo MRP.
type FornecedoresDasSugestoes interface {
	FornecedoresSugeridos(ctx context.Context) (map[int64]int64, error)
}

// Fornecedores devolve o fornecedor escolhido pelo MRP para cada sugestão.
func (uc *ListPurchaseSuggestionsUseCase) Fornecedores(ctx context.Context) (map[int64]int64, error) {
	if uc.Sugeridos == nil {
		return nil, nil
	}
	return uc.Sugeridos.FornecedoresSugeridos(ctx)
}

// ComFornecedores preenche o fornecedor sugerido de cada sugestão.
func ComFornecedores(lista []SugestaoResponse, fornecedores map[int64]int64) []SugestaoResponse {
	for i := range lista {
		if f, ok := fornecedores[lista[i].Code]; ok {
			f := f
			lista[i].FornecedorSugerido = &f
		}
	}
	return lista
}

func (uc *ListPurchaseSuggestionsUseCase) Execute(ctx context.Context) ([]*plannedentity.PlannedOrder, error) {
	if !uc.Auth.CanListPurchaseOrders(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	all, err := uc.Planned.ListByType(ctx, string(types.OrderPurchase))
	if err != nil {
		return nil, err
	}
	pedidas, err := jaPedidas(ctx, uc.Planned)
	if err != nil {
		return nil, err
	}
	out := make([]*plannedentity.PlannedOrder, 0, len(all))
	for _, o := range all {
		if isPurchaseSuggestion(o) && !pedidas[o.Code] {
			out = append(out, o)
		}
	}
	return out, nil
}

// ─── Approve suggestion ─────────────────────────────────────────────────────

type ApprovePurchaseSuggestionUseCase struct {
	Planned          plannedrepo.PlannedOrderRepository
	Repo             porepo.PurchaseOrderRepository
	Auth             ports.AuthService
	SupplierDefaults ports.SupplierPurchasingDefaultsProvider
	Almoxarifados    AlmoxarifadoPadrao
	// Aprovacao passa o pedido gerado pela alçada de valores. Sem ela o pedido
	// fica em rascunho para ser aprovado em VPDC0200.
	Aprovacao *ApprovePurchaseOrderUseCase
	// Unidade: a quantidade da sugestão está na unidade de estoque.
	Unidade *UnidadeInterna
	// Sugeridos: o fornecedor que o MRP escolheu para a sugestão (VSUP0130:
	// preferencial, ranking ou cota). Vale quando o comprador não informa outro.
	Sugeridos FornecedorDaSugestao
	// Condicoes: unidade de compra e preço da tabela do fornecedor. Opcional.
	Condicoes LeitorDeCondicaoDeCompra
}

// FornecedorDaSugestao lê o fornecedor escolhido pelo MRP para a ordem planejada.
type FornecedorDaSugestao interface {
	FornecedorSugerido(ctx context.Context, plannedCode int64) (int64, bool, error)
}

func (uc *ApprovePurchaseSuggestionUseCase) Execute(ctx context.Context, dto request.ApprovePurchaseSuggestionDTO) (*poentity.PurchaseOrder, error) {
	if !uc.Auth.CanCreatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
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

	if (dto.SupplierCode == nil || *dto.SupplierCode <= 0) && uc.Sugeridos != nil {
		fornecedor, achou, errSug := uc.Sugeridos.FornecedorSugerido(ctx, dto.PlannedOrderCode)
		if errSug != nil {
			return nil, fmt.Errorf("lendo o fornecedor sugerido pelo MRP: %w", errSug)
		}
		if achou {
			dto.SupplierCode = &fornecedor
		}
	}
	if dto.SupplierCode == nil || *dto.SupplierCode <= 0 {
		return nil, errorsuc.NewValidationError("escolha o fornecedor da compra")
	}
	if dto.UnitPrice.IsNegative() {
		return nil, errorsuc.NewValidationError("preço unitário inválido")
	}
	planned, err := uc.Planned.GetByCode(ctx, dto.PlannedOrderCode)
	if err != nil {
		return nil, err
	}
	if !isPurchaseSuggestion(planned) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("ordem %d não é uma sugestão de compra aprovável (tipo/status/firme inválidos)", dto.PlannedOrderCode))
	}
	if pedidas, err := jaPedidas(ctx, uc.Planned); err != nil {
		return nil, err
	} else if pedidas[planned.Code] {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a sugestão %d já virou pedido de compra", planned.Code))
	}

	// Condição de pagamento do cadastro do fornecedor — que, de passagem, é
	// onde se confere que ele é desta empresa e está ativo.
	var paymentTerm *int64
	if uc.SupplierDefaults != nil {
		def, derr := resolverFornecedorDoTenant(ctx, uc.SupplierDefaults, *dto.SupplierCode, dto.EnterpriseCode)
		if derr != nil {
			return nil, derr
		}
		paymentTerm = def.PaymentConditionCode
	}

	// A ordem planejada ainda é float (etapa 4): converte na fronteira.
	qty := planned.QuantityCorrected
	if !qty.IsPositive() {
		qty = planned.Quantity
	}

	po := &poentity.PurchaseOrder{
		EnterpriseCode: dto.EnterpriseCode,
		// Nasce em rascunho e vai pela aprovação normal (alçada) logo abaixo:
		// criar já aprovado deixava a sugestão do MRP passar por cima do limite.
		Status:          poentity.PurchaseOrderStatusDRAFT,
		Origin:          poentity.PurchaseOrderOriginMRP,
		EmissionDate:    time.Now(),
		DeliveryDate:    &planned.NeedDate,
		SupplierCode:    dto.SupplierCode,
		PaymentTermCode: paymentTerm,
		CurrencyCode:    "BRL",
		Notes:           dto.Notes,
		IsFirm:          true,
		CreatedBy:       dto.CreatedBy,
	}

	mask := ""
	if planned.Mask != nil {
		mask = *planned.Mask
	}
	item := &poentity.PurchaseOrderItem{
		Sequence:         1,
		ItemCode:         planned.ItemCode,
		Mask:             mask,
		RequestedQty:     qty,
		UnitPrice:        dto.UnitPrice,
		TotalPrice:       poentity.TotalDaLinha(qty, dto.UnitPrice, decimal.Zero),
		Status:           poentity.PurchaseOrderItemStatusOPEN,
		DeliveryDate:     &planned.NeedDate,
		IsActive:         true,
		WarehouseID:      planned.WarehouseCode,
		PlannedOrderCode: &planned.Code,
		DemandCode:       planned.DemandCode,
		SalesOrderCode:   planned.SalesOrderCode,
	}
	if item.WarehouseID, err = completarAlmoxarifado(ctx, uc.Almoxarifados, planned.ItemCode, planned.WarehouseCode, "da sugestão"); err != nil {
		return nil, err
	}
	demandType := string(planned.DemandType)
	item.DemandType = &demandType
	if err := uc.aplicarCondicaoDeCompra(ctx, item, *dto.SupplierCode, dto.UnitPrice); err != nil {
		return nil, err
	}
	if err := uc.Unidade.Preencher(ctx, item); err != nil {
		return nil, err
	}

	// Atomic: order + item are created in one transaction. Com o repositório
	// que trava a sugestão, a conferência "já virou pedido" é refeita sob a
	// trava (o duplo clique gravava um pedido por clique).
	var created *poentity.PurchaseOrder
	if travado, ok := uc.Repo.(criadorDaSugestao); ok {
		created, err = travado.CriarDaSugestao(ctx, planned.Code, po, []*poentity.PurchaseOrderItem{item})
	} else {
		created, err = uc.Repo.CreateWithItems(ctx, po, []*poentity.PurchaseOrderItem{item})
	}
	if err != nil {
		return nil, fmt.Errorf("creating purchase order from suggestion: %w", err)
	}

	// Firm the planned order (sets is_firm = TRUE, status = RELEASED).
	if _, ferr := uc.Planned.FirmOrder(ctx, planned.Code); ferr != nil {
		return nil, fmt.Errorf("firming planned order: %w", ferr)
	}

	if uc.Aprovacao != nil {
		if _, aerr := uc.Aprovacao.Execute(ctx, created.Code); aerr != nil {
			return nil, aerr
		}
		atual, gerr := uc.Repo.GetByCode(ctx, created.Code)
		if gerr != nil {
			return nil, fmt.Errorf("relendo o pedido aprovado: %w", gerr)
		}
		atual.Items = created.Items
		created = atual
	}
	return created, nil
}

// criadorDaSugestao: grava o pedido da sugestão com a ordem planejada travada.
type criadorDaSugestao interface {
	CriarDaSugestao(ctx context.Context, plannedCode int64, o *poentity.PurchaseOrder, items []*poentity.PurchaseOrderItem) (*poentity.PurchaseOrder, error)
}

// ─── Reject suggestion ──────────────────────────────────────────────────────

type RejectPurchaseSuggestionUseCase struct {
	Planned plannedrepo.PlannedOrderRepository
	Auth    ports.AuthService
}

func (uc *RejectPurchaseSuggestionUseCase) Execute(ctx context.Context, code int64) (*plannedentity.PlannedOrder, error) {
	if !uc.Auth.CanReleaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	planned, err := uc.Planned.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if !isPurchaseSuggestion(planned) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("ordem %d não é uma sugestão de compra rejeitável", code))
	}
	if pedidas, err := jaPedidas(ctx, uc.Planned); err != nil {
		return nil, err
	} else if pedidas[planned.Code] {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a sugestão %d já virou pedido: cancele o pedido em vez de rejeitar", planned.Code))
	}
	updated, err := uc.Planned.UpdateStatus(ctx, code, string(types.StatusCancelled))
	if err != nil {
		return nil, err
	}
	// Mark inactive so it no longer shows up as a suggestion.
	if derr := uc.Planned.Delete(ctx, code); derr != nil {
		return nil, derr
	}
	updated.IsActive = false
	return updated, nil
}

// alertasDoMRP: a exceção não tratada de cada ordem planejada (opcional).
type alertasDoMRP interface {
	AlertasDoMRP(ctx context.Context) (map[int64]plannedentity.AlertaDoMRP, error)
}

// Alertas devolve, por ordem planejada, o que o MRP recomenda (cancelar,
// adiantar, adiar). O comprador vê na fila antes de comprar o que o
// planejamento já não precisa.
func (uc *ListPurchaseSuggestionsUseCase) Alertas(ctx context.Context) (map[int64]plannedentity.AlertaDoMRP, error) {
	if r, ok := uc.Planned.(alertasDoMRP); ok {
		return r.AlertasDoMRP(ctx)
	}
	return nil, nil
}

// SugestaoResponse é a sugestão como a tela lê. O código do item sai com a
// chave item_code para o tradutor devolvê-lo como código comercial — a
// entidade crua saía como "ItemCode" e a tela mostrava a chave interna.
type SugestaoResponse struct {
	Code          int64     `json:"code"`
	ItemCode      int64     `json:"item_code"`
	Mask          *string   `json:"mask,omitempty"`
	Quantity      float64   `json:"quantity"`
	NeedDate      time.Time `json:"need_date"`
	Status        string    `json:"status"`
	OrderType     string    `json:"order_type"`
	WarehouseCode *int64    `json:"warehouse_code,omitempty"`
	// O que o MRP recomenda para esta compra (CANCEL, RESCHEDULE_IN/OUT…).
	AlertaMRP     string     `json:"mrp_alert,omitempty"`
	AlertaMRPText string     `json:"mrp_alert_text,omitempty"`
	AlertaMRPData *time.Time `json:"mrp_alert_date,omitempty"`
	// Fornecedor que o MRP escolheu (preferencial, ranking ou cota em VSUP0130).
	FornecedorSugerido *int64 `json:"suggested_supplier_code,omitempty"`
}

// ComAlertas junta à fila o que o MRP recomenda para cada compra.
func ComAlertas(lista []SugestaoResponse, alertas map[int64]plannedentity.AlertaDoMRP) []SugestaoResponse {
	for i := range lista {
		if a, ok := alertas[lista[i].Code]; ok {
			lista[i].AlertaMRP, lista[i].AlertaMRPText, lista[i].AlertaMRPData = a.Tipo, a.Descricao, a.DataSugerida
		}
	}
	return lista
}

// ParaSugestoes converte as ordens planejadas de compra para a resposta.
func ParaSugestoes(lista []*plannedentity.PlannedOrder) []SugestaoResponse {
	out := make([]SugestaoResponse, 0, len(lista))
	for _, o := range lista {
		q := o.QuantityCorrected
		if !q.IsPositive() {
			q = o.Quantity
		}
		out = append(out, SugestaoResponse{Code: o.Code, ItemCode: o.ItemCode, Mask: o.Mask, Quantity: q.InexactFloat64(), NeedDate: o.NeedDate,
			Status: string(o.Status), OrderType: string(o.OrderType), WarehouseCode: o.WarehouseCode})
	}
	return out
}

// ParaPedidoResponse expõe o mapeamento do pedido para o handler da sugestão.
func ParaPedidoResponse(o *poentity.PurchaseOrder) *response.PurchaseOrderResponse {
	return toPurchaseOrderResponse(o)
}

// OrdemPlanejadaJSON é a ordem planejada como a rejeição sempre respondeu (a
// entidade inteira, chaves com o nome dos campos), com as quantidades em
// número: o campo de fora sombreia o da entidade, que é decimal e sairia texto.
type OrdemPlanejadaJSON struct {
	*plannedentity.PlannedOrder
	Quantity          float64
	QuantityLoss      float64
	QuantityCorrected float64
}

func ParaOrdemPlanejada(o *plannedentity.PlannedOrder) *OrdemPlanejadaJSON {
	if o == nil {
		return nil
	}
	return &OrdemPlanejadaJSON{PlannedOrder: o, Quantity: o.Quantity.InexactFloat64(),
		QuantityLoss: o.QuantityLoss.InexactFloat64(), QuantityCorrected: o.QuantityCorrected.InexactFloat64()}
}
