package purchase_quotation_uc

import (
	"context"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"log/slog"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	plannedentity "github.com/FelipePn10/panossoerp/internal/domain/planned_order/entity"
	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	porepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/repository"
	qentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_quotation/entity"
	qrepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_quotation/repository"
	reqrepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_requisition/repository"
)

// GenerateOrdersFromQuotationUseCase turns the selected quotation prices into
// purchase orders (one per supplier), registering attendance back on the source
// requisition items and closing the quotation.
type GenerateOrdersFromQuotationUseCase struct {
	Quotations qrepo.PurchaseQuotationRepository
	Reqs       reqrepo.PurchaseRequisitionRepository
	// Planejadas lê a máscara da ordem planejada que originou a linha.
	Planejadas interface {
		GetByCode(ctx context.Context, code int64) (*plannedentity.PlannedOrder, error)
	}
	POs              porepo.PurchaseOrderRepository
	Auth             ports.AuthService
	SupplierDefaults ports.SupplierPurchasingDefaultsProvider
	// Geracao completa o almoxarifado e passa o pedido pela alçada.
	Geracao *purchase_order_uc.Geracao
}

type GenerateOrdersFromQuotationResult struct {
	// Orders é para o código; a API devolve Pedidos (formato do GET do pedido).
	Orders  []*poentity.PurchaseOrder         `json:"-"`
	Pedidos []*response.PurchaseOrderResponse `json:"orders"`
	Skipped []string                          `json:"skipped,omitempty"`
}

// cotacaoTomavel: o repositório encerra a cotação numa instrução só antes de
// gerar (duplo clique gerava um pedido por clique) e a reabre se nada sair.
// pedidosDaCotacao: os pedidos que já saíram da cotação, por fornecedor.
type pedidosDaCotacao interface {
	PedidosGeradosPorFornecedor(ctx context.Context, code int64) (map[int64]int64, error)
}

type cotacaoTomavel interface {
	TomarParaGerar(ctx context.Context, code int64) (string, bool, error)
	DevolverSituacao(ctx context.Context, code int64, situacao string) error
}

// reservaDeSaldo: o saldo da linha da requisição é levado antes do pedido; a
// linha já comprada por outro caminho (VSUP0300, outra cotação) fica de fora.
type reservaDeSaldo interface {
	ReservarAtendimento(ctx context.Context, itemID int64, qty decimal.Decimal) (bool, error)
	DevolverAtendimento(ctx context.Context, itemID int64, qty decimal.Decimal) error
}

func (uc *GenerateOrdersFromQuotationUseCase) Execute(ctx context.Context, dto request.GenerateOrdersFromQuotationDTO) (_ *GenerateOrdersFromQuotationResult, erro error) {
	if !uc.Auth.CanCreatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}

	// O autor vem da sessão (o handler não o preenchia: o pedido nascia sem
	// responsável).
	createdBy, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	dto.CreatedBy = createdBy

	q, err := uc.Quotations.GetByCode(ctx, dto.QuotationCode)
	if err != nil {
		return nil, err
	}
	// Cotação encerrada já gerou os pedidos (e os atendimentos da requisição):
	// gerar de novo duplicava a compra (QA-032).
	if q.Status == qentity.QuotationClosed || q.Status == qentity.QuotationCancelled {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a cotação %d está %s: os pedidos dela já foram gerados ou ela foi cancelada", dto.QuotationCode, situacaoDaCotacao(q.Status)))
	}

	gerados := 0 // pedidos gravados: sem nenhum, a cotação tomada volta a abrir
	if tomavel, ok := uc.Quotations.(cotacaoTomavel); ok {
		anterior, tomou, terr := tomavel.TomarParaGerar(ctx, dto.QuotationCode)
		if terr != nil {
			return nil, terr
		}
		if !tomou {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("a cotação %d já está gerando os pedidos ou foi encerrada por outro usuário: atualize a tela", dto.QuotationCode))
		}
		// Nenhum pedido saiu (tudo de fora) ou a geração parou no meio: a cotação
		// volta a ficar aberta, e a geração refeita faz só os fornecedores que
		// ainda não têm pedido dela.
		defer func() {
			if gerados == 0 || erro != nil {
				devolverComPrazo(ctx, func(c context.Context) error { return tomavel.DevolverSituacao(c, dto.QuotationCode, anterior) },
					"a cotação não voltou a abrir depois da geração", "cotacao", dto.QuotationCode)
			}
		}()
	}
	reserva, comReserva := uc.Reqs.(reservaDeSaldo)

	items, err := uc.Quotations.ListItems(ctx, dto.QuotationCode)
	if err != nil {
		return nil, err
	}
	itemByID := make(map[int64]*qentity.PurchaseQuotationItem, len(items))
	for _, it := range items {
		itemByID[it.ID] = it
	}

	selected, err := uc.Quotations.ListSelectedPrices(ctx, dto.QuotationCode)
	if err != nil {
		return nil, err
	}
	if len(selected) == 0 {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("nenhum preço selecionado na cotação %d", dto.QuotationCode))
	}

	result := &GenerateOrdersFromQuotationResult{}
	jaGerados := map[int64]int64{}
	if p, ok := uc.Quotations.(pedidosDaCotacao); ok {
		if jaGerados, err = p.PedidosGeradosPorFornecedor(ctx, dto.QuotationCode); err != nil {
			return nil, err
		}
	}
	jaTinham := 0

	// Group selected prices by supplier (preserving order).
	grouped := map[int64][]*qentity.PurchaseQuotationPrice{}
	var supplierOrder []int64
	for _, p := range selected {
		if _, ok := grouped[p.SupplierCode]; !ok {
			supplierOrder = append(supplierOrder, p.SupplierCode)
		}
		grouped[p.SupplierCode] = append(grouped[p.SupplierCode], p)
	}

	for _, supplierCode := range supplierOrder {
		if pedido, ok := jaGerados[supplierCode]; ok {
			// Geração anterior parou no meio: este fornecedor já tem o pedido.
			aviso := fmt.Sprintf("fornecedor %d: o pedido %d desta cotação já tinha sido gerado", supplierCode, pedido)
			// A aprovação pode ter falhado da outra vez: o pedido ficou em
			// rascunho e não vai sozinho para a alçada.
			if po, perr := uc.POs.GetByCode(ctx, pedido); perr == nil && po != nil && po.Status == poentity.PurchaseOrderStatusDRAFT {
				aviso += " e está em rascunho: envie-o para a aprovação na VPDC0200"
			}
			result.Skipped = append(result.Skipped, aviso)
			jaTinham++
			continue
		}
		prices := grouped[supplierCode]
		sc := supplierCode

		var priceTable, paymentTerm, invoiceType *int64
		var financialAccount *string
		freightType := "SEM_FRETE"
		if uc.SupplierDefaults != nil {
			// Também é aqui que se confere que o fornecedor é desta empresa,
			// está ativo e não está bloqueado para pedido. Um fornecedor imprestável não derruba a geração
			// inteira: só os itens dele ficam de fora, com o motivo.
			def, derr := uc.SupplierDefaults.GetPurchasingDefaults(ctx, supplierCode, q.EnterpriseCode)
			if derr != nil || def == nil {
				result.Skipped = append(result.Skipped, fmt.Sprintf("fornecedor %d: não encontrado no cadastro desta empresa", supplierCode))
				continue
			}
			// Inativo ou bloqueado para pedido (VSUP0500): fica de fora, com o motivo.
			if motivo := def.ImpedimentoParaCompra(); motivo != "" {
				result.Skipped = append(result.Skipped, motivo)
				continue
			}
			priceTable = def.PurchasePriceTableCode
			paymentTerm = def.PaymentConditionCode
			invoiceType = def.DefaultInvoiceTypeID
			financialAccount = def.FinancialAccount
			if def.FreightType != "" {
				freightType = def.FreightType
			}
		}

		// A condição que o fornecedor cotou vale mais que a do cadastro dele.
		for _, p := range prices {
			if p.PaymentTermCode != nil && *p.PaymentTermCode > 0 {
				paymentTerm = p.PaymentTermCode
				break
			}
		}

		po := &poentity.PurchaseOrder{
			EnterpriseCode:   q.EnterpriseCode,
			Origin:           poentity.PurchaseOrderOriginNORMAL,
			EmissionDate:     time.Now(),
			SupplierCode:     &sc,
			PaymentTermCode:  paymentTerm,
			PriceTableCode:   priceTable,
			InvoiceTypeCode:  invoiceType,
			FinancialAccount: financialAccount,
			FreightType:      freightType,
			CurrencyCode:     "BRL",
			IsFirm:           true,
			CreatedBy:        dto.CreatedBy,
		}
		uc.Geracao.NovaCapa(po)

		poItems := make([]*poentity.PurchaseOrderItem, 0, len(prices))
		var reservadas []*qentity.PurchaseQuotationItem
		soltar := func() {
			for _, qi := range reservadas {
				devolverComPrazo(ctx, func(c context.Context) error { return reserva.DevolverAtendimento(c, *qi.SourceItemID, qi.Quantity) },
					"saldo da linha da requisição ficou reservado sem pedido", "linha_requisicao", *qi.SourceItemID)
			}
		}
		seq := 0
		for _, p := range prices {
			qi := itemByID[p.QuotationItemID]
			if qi == nil {
				continue
			}
			if comReserva && qi.SourceType == qentity.SourceRequisition && qi.SourceItemID != nil {
				ok, rerr := reserva.ReservarAtendimento(ctx, *qi.SourceItemID, qi.Quantity)
				if rerr != nil {
					soltar()
					return nil, rerr
				}
				if !ok {
					result.Skipped = append(result.Skipped, fmt.Sprintf("%s: o saldo já foi comprado por outro pedido", uc.rotuloDaLinhaCotada(ctx, qi)))
					continue
				}
				reservadas = append(reservadas, qi)
			}
			seq++
			cotacao := dto.QuotationCode
			entrega := qi.DeliveryDate
			if entrega == nil && p.LeadTimeDays > 0 {
				d := time.Now().AddDate(0, 0, int(p.LeadTimeDays))
				entrega = &d
			}
			linha := &poentity.PurchaseOrderItem{
				QuotationCode: &cotacao,
				Sequence:      seq,
				ItemCode:      qi.ItemCode,
				RequestedQty:  qi.Quantity,
				UnitPrice:     p.UnitPrice,
				Status:        poentity.PurchaseOrderItemStatusOPEN,
				PurchaseUOM:   qi.UOM,
				DeliveryDate:  entrega,
				IsActive:      true,
			}
			if qi.SourceType == qentity.SourceRequisition && qi.SourceItemID != nil {
				reqItem := *qi.SourceItemID
				linha.PurchaseRequisitionItemID = &reqItem
				// A geração já levou o saldo (reserva ou atendimento logo abaixo).
				linha.ReservadoDaRequisicao = qi.Quantity
				// A cotação guarda só o item: o resto do que foi pedido vem da requisição.
				// Sem a máscara e o almoxarifado, a compra chegava como outra variante e
				// em outro lugar, e a reposição seguia pedindo.
				origem, gerr := uc.Reqs.GetItem(ctx, reqItem)
				if gerr != nil {
					soltar()
					return nil, fmt.Errorf("lendo a linha %d da requisição: %w", reqItem, gerr)
				}
				linha.Mask = origem.Mask
				linha.WarehouseID = origem.WarehouseID
				linha.AccountingAccount = origem.AccountingAccount
				linha.CostCenterCode = origem.CostCenterCode
				linha.UtilizationType = origem.UtilizationType
			}
			if qi.SourceType == qentity.SourcePlannedOrder && qi.SourceCode != nil && uc.Planejadas != nil {
				planejada, gerr := uc.Planejadas.GetByCode(ctx, *qi.SourceCode)
				if gerr != nil {
					soltar()
					return nil, fmt.Errorf("lendo a ordem planejada %d: %w", *qi.SourceCode, gerr)
				}
				if planejada.Mask != nil {
					linha.Mask = *planejada.Mask
				}
			}
			poItems = append(poItems, linha)
		}

		if len(poItems) == 0 {
			continue
		}
		avisos, aerr := uc.Geracao.CompletarLinhas(ctx, poItems)
		if aerr != nil {
			soltar()
			return nil, aerr
		}
		result.Skipped = append(result.Skipped, avisos...)
		created, cerr := uc.POs.CreateWithItems(ctx, po, poItems)
		if cerr != nil {
			soltar()
			return nil, fmt.Errorf("creating purchase order for supplier %d: %w", supplierCode, cerr)
		}
		gerados++
		created, aviso, cerr := uc.Geracao.Aprovar(ctx, created)
		if cerr != nil {
			return nil, cerr
		}
		if aviso != "" {
			result.Skipped = append(result.Skipped, aviso)
		}
		result.Orders = append(result.Orders, created)

		// Register attendance for requisition-sourced items (com a reserva, já
		// gravado antes do pedido).
		for _, p := range prices {
			if comReserva {
				break
			}
			qi := itemByID[p.QuotationItemID]
			if qi != nil && qi.SourceType == qentity.SourceRequisition && qi.SourceItemID != nil {
				if _, rerr := uc.Reqs.RegisterAttendance(ctx, *qi.SourceItemID, qi.Quantity); rerr != nil {
					result.Skipped = append(result.Skipped, fmt.Sprintf("pedido %d gerado, mas o atendimento da %s não foi registrado: %v", created.Code, uc.rotuloDaLinhaCotada(ctx, qi), rerr))
				}
			}
		}
	}

	gerados += jaTinham
	if len(result.Orders) == 0 && jaTinham == 0 {
		// Nenhum pedido saiu: a cotação continua aberta para corrigir e gerar de novo.
		result.Pedidos = purchase_order_uc.ToPurchaseOrderResponses(result.Orders)
		return result, nil
	}
	if err := uc.Quotations.UpdateStatus(ctx, dto.QuotationCode, string(qentity.QuotationClosed)); err != nil {
		result.Skipped = append(result.Skipped, fmt.Sprintf("pedidos gerados, mas a cotação %d não foi encerrada: %v", dto.QuotationCode, err))
	}
	result.Pedidos = purchase_order_uc.ToPurchaseOrderResponses(result.Orders)
	return result, nil
}

func situacaoDaCotacao(s qentity.QuotationStatus) string {
	if s == qentity.QuotationCancelled {
		return "cancelada"
	}
	return "encerrada"
}

// devolverComPrazo desfaz uma reserva mesmo com a requisição HTTP já
// encerrada, com prazo para não prender a conexão; a falha fica no log.
func devolverComPrazo(ctx context.Context, devolver func(context.Context) error, msg, chave string, id int64) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := devolver(c); err != nil {
		slog.ErrorContext(c, msg, chave, id, "erro", err)
	}
}

// codigoDoItem traz o código do item como a tela mostra (o de negócio).
type codigoDoItem interface {
	CodigoDoItem(ctx context.Context, item int64) (string, error)
}

// rotuloDaLinhaCotada nomeia a linha da cotação vinda de solicitação como o
// usuário a vê: "solicitação 53, linha 1 (item TP-0120)".
func (uc *GenerateOrdersFromQuotationUseCase) rotuloDaLinhaCotada(ctx context.Context, qi *qentity.PurchaseQuotationItem) string {
	codigo := strconv.FormatInt(qi.ItemCode, 10)
	if c, ok := uc.Reqs.(codigoDoItem); ok {
		if v, err := c.CodigoDoItem(ctx, qi.ItemCode); err == nil && v != "" {
			codigo = v
		}
	}
	if qi.SourceItemID != nil {
		if it, err := uc.Reqs.GetItem(ctx, *qi.SourceItemID); err == nil && it != nil {
			return fmt.Sprintf("solicitação %d, linha %d (item %s)", it.RequisitionCode, it.Sequence, codigo)
		}
	}
	return "item " + codigo
}
