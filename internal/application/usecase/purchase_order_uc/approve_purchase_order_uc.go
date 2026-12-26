package purchase_order_uc

import (
	"context"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	procuremententity "github.com/FelipePn10/panossoerp/internal/domain/procurement/entity"
	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	porepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/repository"
)

// Alçada status codes stored on the purchase order.
const (
	alcadaApproved = "A" // liberado
	alcadaBlocked  = "B" // aguardando autorização de alçada
	alcadaRejected = "R" // acima do teto absoluto; não pode ser autorizado
)

// ApprovalPolicy resolves whether a purchase amount can be auto-approved or needs
// hierarchical authorization. Implemented by the procurement use case; kept as a
// port so the purchase order package does not depend on the procurement use case.
type ApprovalPolicy interface {
	EvaluatePurchaseApproval(ctx context.Context, enterpriseCode int64, supplierCode *int64, amount decimal.Decimal) (*procuremententity.ApprovalDecision, error)
}

// ApprovePurchaseOrderUseCase evaluates the approval limit (alçada de valores) and
// either approves the order, blocks it pending authorization, or hard-rejects it.
type ApprovePurchaseOrderUseCase struct {
	Repo   porepo.PurchaseOrderRepository
	Auth   ports.AuthService
	Policy ApprovalPolicy // optional; nil disables alçada control (auto-approve)
	// SupplierDefaults confere, na aprovação, que o fornecedor não foi
	// inativado nem bloqueado para pedido depois de o pedido ser digitado.
	// Opcional: nil não confere.
	SupplierDefaults ports.SupplierPurchasingDefaultsProvider
	// Autorizacao: quem autoriza a alçada — o administrador ou quem tem
	// "autorizar" em Suprimentos num perfil (o usuário sem perfil não). Nil
	// mantém só a trava da rota.
	Autorizacao AutorizacaoExplicita
}

// AutorizacaoExplicita: o usuário pode a ação por ser administrador ou por um
// perfil que a dê (o "sem perfil vale o papel" não vale aqui).
type AutorizacaoExplicita interface {
	PodeExplicitamente(ctx context.Context, m acesso.Modulo, a acesso.Acao) (bool, error)
}

func (uc *ApprovePurchaseOrderUseCase) Execute(ctx context.Context, code int64) (*response.ApprovePurchaseOrderResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	order, err := uc.Repo.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	switch order.Status {
	case poentity.PurchaseOrderStatusDRAFT, poentity.PurchaseOrderStatusREQUESTED:
		// approvable
	default:
		return nil, errorsuc.NewValidationError(fmt.Sprintf("pedido de compra %d não pode ser aprovado no status %s", code, order.Status))
	}

	// O valor avaliado sai das linhas AGORA. Antes vinha da capa, cujos totais
	// nunca eram somados: todo pedido chegava com 0 e passava pela alçada.
	items, err := uc.Repo.ListItems(ctx, code)
	if err != nil {
		return nil, err
	}
	validas := 0
	for _, it := range items {
		if !it.ConsideradaNosTotais() {
			continue
		}
		validas++
		if it.WarehouseID == nil || *it.WarehouseID <= 0 {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("a linha %d não tem almoxarifado de entrada", it.Sequence))
		}
	}
	if validas == 0 {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o pedido %d não tem itens", code))
	}
	order.AplicarTotais(poentity.CalcularTotais(order, items))
	amount := order.TotalNet

	out := &response.ApprovePurchaseOrderResponse{AppliedAmount: amount.InexactFloat64()}
	// A classe do IQF do fornecedor: D com o bloqueio ligado recusa (já na
	// conferência do fornecedor), C pede a autorização da alçada e B avisa.
	var iqfAviso string
	var iqfAutorizacao bool
	if uc.SupplierDefaults != nil && order.SupplierCode != nil {
		def, err := resolverFornecedorDoTenant(ctx, uc.SupplierDefaults, *order.SupplierCode, order.EnterpriseCode)
		if err != nil {
			return nil, err
		}
		iqfAviso, iqfAutorizacao = def.AvisoIQF, def.ExigeAutorizacaoIQF
		if iqfAutorizacao {
			nome := "restrito"
			if def.ClasseIQF == "D" {
				nome = "reprovado"
			}
			iqfAviso = fmt.Sprintf("fornecedor classe %s no IQF (%s)", def.ClasseIQF, nome)
		}
	}
	if iqfAutorizacao {
		order.Status = poentity.PurchaseOrderStatusREQUESTED
		order.AlcadaStatus = alcadaBlocked
		out.RequiresAuthorization = true
		out.AlcadaStatus = alcadaBlocked
		out.Message = iqfAviso + ": o pedido precisa de autorização"
		return uc.persist(ctx, order, out)
	}
	if iqfAviso != "" {
		out.Message = "pedido aprovado — atenção: " + iqfAviso
	}
	if uc.Policy == nil {
		return uc.finishApproval(ctx, order, out)
	}
	decision, err := uc.Policy.EvaluatePurchaseApproval(ctx, order.EnterpriseCode, order.SupplierCode, amount)
	if err != nil {
		return nil, err
	}
	if decision.LimitID != nil {
		out.AppliedCeiling = decision.Ceiling.InexactFloat64()
	}
	switch {
	case decision.Blocked:
		order.Status = poentity.PurchaseOrderStatusREQUESTED
		order.AlcadaStatus = alcadaRejected
		out.Blocked = true
		out.AlcadaStatus = alcadaRejected
		out.Message = fmt.Sprintf("valor %s acima do teto absoluto de alçada; pedido não pode ser aprovado", amount.StringFixed(2))
		return uc.persist(ctx, order, out)
	case !decision.AutoApprove:
		order.Status = poentity.PurchaseOrderStatusREQUESTED
		order.AlcadaStatus = alcadaBlocked
		out.RequiresAuthorization = true
		out.AlcadaStatus = alcadaBlocked
		out.Message = fmt.Sprintf("valor %s acima do limite de alçada (%s); requer autorização", amount.StringFixed(2), decision.Ceiling.StringFixed(2))
		return uc.persist(ctx, order, out)
	default:
		return uc.finishApproval(ctx, order, out)
	}
}

// Authorize releases a purchase order that is blocked pending alçada authorization.
// It is meant to be gated to a higher authority at the route level.
func (uc *ApprovePurchaseOrderUseCase) Authorize(ctx context.Context, code int64) (*response.ApprovePurchaseOrderResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	order, err := uc.Repo.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if order.AlcadaStatus != alcadaBlocked {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o pedido %d não está aguardando autorização de alçada", code))
	}
	if uc.Autorizacao != nil {
		ok, err := uc.Autorizacao.PodeExplicitamente(ctx, acesso.Suprimentos, acesso.Autorizar)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errorsuc.NewForbiddenError("autorizar o pedido acima da alçada exige ser administrador ou ter a permissão de autorizar em Suprimentos num perfil de acesso")
		}
	}
	out := &response.ApprovePurchaseOrderResponse{Message: "pedido autorizado e aprovado"}
	return uc.finishApproval(ctx, order, out)
}

func (uc *ApprovePurchaseOrderUseCase) finishApproval(ctx context.Context, order *poentity.PurchaseOrder, out *response.ApprovePurchaseOrderResponse) (*response.ApprovePurchaseOrderResponse, error) {
	// Aprovar é o compromisso com o fornecedor: bloqueado para pedido depois
	// da digitação, o pedido fica como está até desbloquear ou trocar.
	if uc.SupplierDefaults != nil && order.SupplierCode != nil {
		if _, err := resolverFornecedorDoTenant(ctx, uc.SupplierDefaults, *order.SupplierCode, order.EnterpriseCode); err != nil {
			return nil, err
		}
	}
	order.Status = poentity.PurchaseOrderStatusAPPROVED
	order.AlcadaStatus = alcadaApproved
	out.Approved = true
	out.AlcadaStatus = alcadaApproved
	if out.Message == "" {
		out.Message = "pedido aprovado"
	}
	return uc.persist(ctx, order, out)
}

func (uc *ApprovePurchaseOrderUseCase) persist(ctx context.Context, order *poentity.PurchaseOrder, out *response.ApprovePurchaseOrderResponse) (*response.ApprovePurchaseOrderResponse, error) {
	updated, err := uc.Repo.Update(ctx, order)
	if err != nil {
		return nil, err
	}
	updated.Items, err = uc.Repo.ListItems(ctx, updated.Code)
	if err != nil {
		return nil, err
	}
	out.PurchaseOrder = toPurchaseOrderResponse(updated)
	return out, nil
}
