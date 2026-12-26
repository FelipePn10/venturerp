package purchase_requisition_uc

import (
	"context"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/shopspring/decimal"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	porepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/repository"
	reqentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_requisition/entity"
	reqrepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_requisition/repository"
)

// GeneratePurchaseOrdersUseCase turns selected requisition items into purchase
// orders, grouped by supplier (preferred supplier when not given), resolving
// price from the supplier's price table and registering the attended quantity
// back on the requisition.
type GeneratePurchaseOrdersUseCase struct {
	Reqs             reqrepo.PurchaseRequisitionRepository
	POs              porepo.PurchaseOrderRepository
	Auth             ports.AuthService
	Preferred        ports.PreferredSupplierProvider
	SupplierDefaults ports.SupplierPurchasingDefaultsProvider
	PriceProvider    ports.PurchasePriceProvider
	ServiceLinker    ports.ProductionServiceLinker
	// Geracao completa o almoxarifado e passa o pedido pela alçada.
	Geracao *purchase_order_uc.Geracao
	// Aprovacoes: requisição com aprovação do centro de custo pendente ou
	// reprovada não vira pedido (opcional).
	Aprovacoes AprovacoesDoCentro
}

type GeneratePurchaseOrdersResult struct {
	// Orders é para o código; a API devolve Pedidos (formato do GET do pedido).
	Orders  []*poentity.PurchaseOrder         `json:"-"`
	Pedidos []*response.PurchaseOrderResponse `json:"orders"`
	Skipped []string                          `json:"skipped,omitempty"`
}

type genLine struct {
	rotulo    string
	reqItemID int64
	reqCode   int64
	itemCode  int64
	qty       decimal.Decimal
	balance   decimal.Decimal
	uom       *string
	costCtr   *int64
	acct      *string
	utiliz    *string
	delivery  *time.Time
	warehouse *int64
	mask      string
	suggested decimal.Decimal
}

func (uc *GeneratePurchaseOrdersUseCase) Execute(ctx context.Context, dto request.GeneratePurchaseOrdersDTO) (*GeneratePurchaseOrdersResult, error) {
	if !uc.Auth.CanCreatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	// Empresa e autor vêm da sessão. O handler não os preenchia, e o pedido
	// era recusado com "empresa do pedido diverge do tenant autenticado".
	var err error
	if dto.EnterpriseCode, err = uc.Auth.EnterpriseCode(ctx); err != nil {
		return nil, err
	}
	if dto.CreatedBy, err = uc.Auth.UserID(ctx); err != nil {
		return nil, err
	}

	result := &GeneratePurchaseOrdersResult{}

	// Group selections by resolved supplier, preserving supplier order.
	grouped := map[int64][]genLine{}
	var supplierOrder []int64

	for _, sel := range dto.Selections {
		if !sel.QtyToAttend.IsPositive() {
			continue
		}
		reqItem, err := uc.Reqs.GetItem(ctx, sel.RequisitionItemID)
		if err != nil {
			result.Skipped = append(result.Skipped, "uma linha escolhida não está mais na solicitação — atualize a tela")
			continue
		}
		rotulo := uc.rotuloDaLinha(ctx, reqItem)
		if uc.Aprovacoes != nil {
			bloq, err := uc.Aprovacoes.RequisicoesBloqueadas(ctx, []int64{reqItem.RequisitionCode})
			if err != nil {
				return nil, err
			}
			if motivo := bloq[reqItem.RequisitionCode]; motivo != "" {
				result.Skipped = append(result.Skipped, fmt.Sprintf("%s: a solicitação está %s", rotulo, motivo))
				continue
			}
		}

		// O pedido não compra além do saldo da requisição: antes o pedido saía com a
		// quantidade pedida e só o atendimento era limitado — compra sem requisição (QA-032).
		if saldo := reqItem.Balance(); sel.QtyToAttend.GreaterThan(saldo) {
			result.Skipped = append(result.Skipped, fmt.Sprintf("%s: a quantidade %s passa do saldo de %s da solicitação",
				rotulo, qtdBR(sel.QtyToAttend), qtdBR(saldo)))
			continue
		}

		var supplierCode int64
		if fs, ok := uc.Preferred.(fonteDoItem); ok {
			// Fonte de suprimento (VSUP0130), na máscara da linha: o informado
			// tem de ser fonte; sem informado, o preferencial. Conferir aqui
			// deixa só a linha de fora — a trava do banco derrubaria a geração
			// no meio, com pedidos de outros fornecedores já gravados.
			code, found, errFonte := fs.FonteDoItem(ctx, reqItem.ItemCode, reqItem.Mask, sel.SupplierCode)
			if errFonte != nil {
				return nil, fmt.Errorf("lendo a fonte de suprimento do item: %w", errFonte)
			}
			if !found {
				motivo := "sem fornecedor ativo, vigente e desbloqueado em VSUP0130"
				if sel.SupplierCode != nil {
					motivo = fmt.Sprintf("o fornecedor %d não é fonte vigente do item em VSUP0130", *sel.SupplierCode)
				}
				result.Skipped = append(result.Skipped, fmt.Sprintf("%s: %s", rotulo, motivo))
				continue
			}
			supplierCode = code
		} else if sel.SupplierCode != nil {
			supplierCode = *sel.SupplierCode
		} else if uc.Preferred != nil {
			code, found, errPref := uc.Preferred.GetPreferredSupplier(ctx, reqItem.ItemCode)
			if errPref != nil {
				return nil, fmt.Errorf("lendo o fornecedor preferido do item: %w", errPref)
			}
			if found {
				supplierCode = code
			}
		}
		if supplierCode == 0 {
			result.Skipped = append(result.Skipped, fmt.Sprintf("%s: sem fornecedor (informe ou cadastre preferencial)", rotulo))
			continue
		}

		if _, ok := grouped[supplierCode]; !ok {
			supplierOrder = append(supplierOrder, supplierCode)
		}
		grouped[supplierCode] = append(grouped[supplierCode], genLine{
			rotulo:    rotulo,
			reqItemID: reqItem.ID,
			reqCode:   reqItem.RequisitionCode,
			itemCode:  reqItem.ItemCode,
			qty:       sel.QtyToAttend,
			balance:   reqItem.Balance(),
			uom:       reqItem.UOM,
			costCtr:   reqItem.CostCenterCode,
			acct:      reqItem.AccountingAccount,
			utiliz:    reqItem.UtilizationType,
			delivery:  reqItem.DeliveryDate,
			warehouse: reqItem.WarehouseID,
			mask:      reqItem.Mask,
			suggested: reqItem.SuggestedPrice,
		})
	}

	for _, supplierCode := range supplierOrder {
		lines := grouped[supplierCode]
		sc := supplierCode

		var priceTable, paymentTerm, invoiceType *int64
		var financialAccount *string
		freightType := ""
		if uc.SupplierDefaults != nil {
			// Também é aqui que se confere que o fornecedor é desta empresa,
			// está ativo e não está bloqueado para pedido. Um fornecedor imprestável não derruba a geração
			// inteira: só as linhas dele ficam de fora, com o motivo.
			def, derr := uc.SupplierDefaults.GetPurchasingDefaults(ctx, supplierCode, dto.EnterpriseCode)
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
			freightType = def.FreightType
		}
		if freightType == "" {
			freightType = "SEM_FRETE"
		}

		// O saldo é reservado no banco antes do pedido: duas gerações juntas
		// (duplo clique, dois compradores) conferiam o mesmo saldo e as duas
		// compravam. A reserva é uma instrução só; quem chega depois fica de fora.
		reserva, comReserva := uc.Reqs.(reservaDeSaldo)
		soltar := func() {}
		if comReserva {
			reservadas := make([]genLine, 0, len(lines))
			soltar = func() {
				for _, ln := range reservadas {
					// Contexto da requisição: sem ele, a reserva ficaria presa.
					devolverComPrazo(ctx, func(c context.Context) error { return reserva.DevolverAtendimento(c, ln.reqItemID, ln.qty) },
						"saldo da linha da requisição ficou reservado sem pedido", "linha_requisicao", ln.reqItemID)
				}
			}
			for _, ln := range lines {
				ok, rerr := reserva.ReservarAtendimento(ctx, ln.reqItemID, ln.qty)
				if rerr != nil {
					soltar()
					return nil, rerr
				}
				if !ok {
					result.Skipped = append(result.Skipped, fmt.Sprintf("%s: o saldo da solicitação já foi atendido por outro pedido — atualize a tela",
						ln.rotulo))
					continue
				}
				reservadas = append(reservadas, ln)
			}
			lines = reservadas
			if len(lines) == 0 {
				continue
			}
		}

		po := &poentity.PurchaseOrder{
			EnterpriseCode:   dto.EnterpriseCode,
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

		items := make([]*poentity.PurchaseOrderItem, 0, len(lines))
		for i, ln := range lines {
			unitPrice := ln.suggested
			if unitPrice.IsZero() && priceTable != nil && uc.PriceProvider != nil {
				p, _, found, errPreco := uc.PriceProvider.GetItemPrice(ctx, *priceTable, ln.itemCode, &sc)
				if errPreco != nil {
					soltar()
					return nil, fmt.Errorf("lendo o preço do item na tabela: %w", errPreco)
				}
				if found {
					unitPrice = p
				}
			}
			reqItemID, reqCode := ln.reqItemID, ln.reqCode
			items = append(items, &poentity.PurchaseOrderItem{
				PurchaseRequisitionItemID: &reqItemID,
				PurchaseRequisitionCode:   &reqCode,
				Sequence:                  i + 1,
				ItemCode:                  ln.itemCode,
				Mask:                      ln.mask,
				RequestedQty:              ln.qty,
				// A geração já levou o saldo (reserva ou atendimento logo abaixo).
				ReservadoDaRequisicao: ln.qty,
				UnitPrice:             unitPrice,
				Status:                poentity.PurchaseOrderItemStatusOPEN,
				PurchaseUOM:           ln.uom,
				DeliveryDate:          ln.delivery,
				WarehouseID:           ln.warehouse,
				AccountingAccount:     ln.acct,
				CostCenterCode:        ln.costCtr,
				UtilizationType:       ln.utiliz,
				IsActive:              true,
			})
		}

		// Entrega do pedido = a mais cedo das linhas (o cabeçalho ia vazio e o
		// fornecedor via o pedido sem data; o serviço externo já vem datado
		// pela operação da OF).
		for _, it := range items {
			if it.DeliveryDate != nil && (po.DeliveryDate == nil || it.DeliveryDate.Before(*po.DeliveryDate)) {
				d := *it.DeliveryDate
				po.DeliveryDate = &d
			}
		}

		avisos, err := uc.Geracao.CompletarLinhas(ctx, items)
		if err != nil {
			soltar()
			return nil, err
		}
		result.Skipped = append(result.Skipped, avisos...)
		created, err := uc.POs.CreateWithItems(ctx, po, items)
		if err != nil {
			soltar()
			return nil, fmt.Errorf("creating purchase order for supplier %d: %w", supplierCode, err)
		}
		created, aviso, err := uc.Geracao.Aprovar(ctx, created)
		if err != nil {
			return nil, err
		}
		if aviso != "" {
			result.Skipped = append(result.Skipped, aviso)
		}
		result.Orders = append(result.Orders, created)
		if uc.ServiceLinker != nil {
			for _, ln := range lines {
				if err := uc.ServiceLinker.LinkServicePurchaseOrder(ctx, ln.reqItemID, created.Code); err != nil {
					return nil, fmt.Errorf("linking service purchase order %d: %w", created.Code, err)
				}
			}
		}

		// Register attendance back on the requisition items (capped at balance).
		// Com a reserva, o atendimento já foi gravado antes do pedido.
		for _, ln := range lines {
			if comReserva {
				break
			}
			attend := ln.qty
			if attend.GreaterThan(ln.balance) {
				attend = ln.balance
			}
			if attend.IsPositive() {
				if _, aerr := uc.Reqs.RegisterAttendance(ctx, ln.reqItemID, attend); aerr != nil {
					result.Skipped = append(result.Skipped, fmt.Sprintf("pedido %d gerado, mas o atendimento da %s não foi registrado: %v", created.Code, ln.rotulo, aerr))
				}
			}
		}
	}

	// Nada gerado: é recusa, não sucesso. Antes vinha 201 com "orders: []" e o
	// motivo escondido em "skipped" — a tela dizia "gerado" e não havia pedido.
	if len(result.Orders) == 0 {
		if len(result.Skipped) == 0 {
			return nil, errorsuc.NewValidationError("nenhum pedido gerado: selecione ao menos um item com quantidade a atender")
		}
		return nil, errorsuc.NewValidationError("nenhum pedido gerado — " + strings.Join(result.Skipped, "; "))
	}
	result.Pedidos = purchase_order_uc.ToPurchaseOrderResponses(result.Orders)
	return result, nil
}

// reservaDeSaldo: o repositório da requisição leva o saldo numa instrução só
// e o devolve se o pedido não chegar a ser gravado. Opcional em Reqs.
type reservaDeSaldo interface {
	ReservarAtendimento(ctx context.Context, itemID int64, qty decimal.Decimal) (bool, error)
	DevolverAtendimento(ctx context.Context, itemID int64, qty decimal.Decimal) error
}

// fonteDoItem: o fornecedor de quem comprar o item na máscara (VSUP0130).
// Opcional em Preferred.
type fonteDoItem interface {
	FonteDoItem(ctx context.Context, item int64, mask string, informado *int64) (int64, bool, error)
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

// rotuloDaLinha nomeia a linha como o usuário a vê: "solicitação 53, linha 1
// (item TP-0120)". Sem o código de negócio, cai no código do item.
func (uc *GeneratePurchaseOrdersUseCase) rotuloDaLinha(ctx context.Context, it *reqentity.PurchaseRequisitionItem) string {
	codigo := strconv.FormatInt(it.ItemCode, 10)
	if c, ok := uc.Reqs.(codigoDoItem); ok {
		if v, err := c.CodigoDoItem(ctx, it.ItemCode); err == nil && v != "" {
			codigo = v
		}
	}
	return fmt.Sprintf("solicitação %d, linha %d (item %s)", it.RequisitionCode, it.Sequence, codigo)
}

// qtdBR escreve a quantidade como a tela: vírgula decimal.
func qtdBR(v decimal.Decimal) string {
	return strings.Replace(v.String(), ".", ",", 1)
}
