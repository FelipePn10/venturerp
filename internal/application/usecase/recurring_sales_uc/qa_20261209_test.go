package recurring_sales_uc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/domain/recurring_sales/entity"
)

func recorrenciaDeTeste(st entity.LifecycleStatus) *fakeRSRepo {
	next := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	return &fakeRSRepo{
		params: &entity.Parameters{CurrentMonthBillingLimitDay: 10, IndefiniteDeliveryDay: 31, FixedTermDeliveryDay: 15, GroupOrderItemTotal: true},
		rows: []*entity.RecurringSale{{
			Code: 7, EnterpriseCode: 1, CustomerCode: 2, ItemCode: 3, MovementType: entity.MovementSale,
			TermType: entity.TermIndefinite, SaleDate: time.Date(2026, 7, 5, 0, 0, 0, 0, time.UTC),
			NextAdjustmentDate: &next, Quantity: decimal.NewFromInt(2), UnitValue: decimal.NewFromInt(50), CreatedBy: uuid.Nil,
			IsActive: true, LifecycleStatus: st,
			Representatives: []*entity.Representative{{RepresentativeCode: 9, IsPrimary: true, CommissionPercent: decimal.NewFromInt(5)}},
		}},
	}
}

// QA-054: contrato cancelado não gera pedido.
func TestGeracaoRecusaRecorrenciaCancelada(t *testing.T) {
	ordens := &fakeOrderCreator{}
	uc := &UseCase{Repo: recorrenciaDeTeste(entity.LifecycleCancelled), Auth: rsAllowAuth{}, SalesOrders: ordens,
		SalesOrderItems: &fakeOrderItemCreator{}, Representatives: activeRepresentativeRepo{}}
	if _, err := uc.GenerateSalesOrder(context.Background(), 7, request.MarkRecurringSaleOrderDTO{IdempotencyKey: "k", Competence: "2026-07"}); err == nil {
		t.Fatal("gerou pedido de contrato cancelado")
	}
	if ordens.dto.CustomerCode != nil {
		t.Fatal("o pedido chegou a ser criado")
	}
}

type itemQueFalha struct{}

func (itemQueFalha) Execute(context.Context, request.CreateSalesOrderItemDTO) (*response.SalesOrderItemResponse, error) {
	return nil, errors.New("item recusado")
}

type cancelador struct{ cancelado int64 }

func (c *cancelador) Cancel(_ context.Context, code int64, _ string, _ *string) error {
	c.cancelado = code
	return nil
}

// QA-054: falha no meio da geração cancela o pedido criado (sem órfão).
func TestGeracaoQueFalhaCancelaOPedido(t *testing.T) {
	canc := &cancelador{}
	uc := &UseCase{Repo: recorrenciaDeTeste(entity.LifecycleActive), Auth: rsAllowAuth{}, SalesOrders: &fakeOrderCreator{},
		SalesOrderItems: itemQueFalha{}, Representatives: activeRepresentativeRepo{}, PedidosGerados: canc}
	if _, err := uc.GenerateSalesOrder(context.Background(), 7, request.MarkRecurringSaleOrderDTO{IdempotencyKey: "k", Competence: "2026-07"}); err == nil {
		t.Fatal("a falha do item sumiu")
	}
	if canc.cancelado != 88 {
		t.Fatalf("o pedido 88 criado pela geração não foi cancelado (cancelado=%d)", canc.cancelado)
	}
}

// QA-054: -100% no recálculo dividia por zero (panic).
func TestRecalculoRecusaMenos100PorCento(t *testing.T) {
	menos100 := decimal.NewFromInt(-100)
	repo := recorrenciaDeTeste(entity.LifecycleActive)
	repo.rows[0].MovementType = entity.MovementAdjustment
	repo.rows[0].AdjustmentPercent = &menos100
	uc := &UseCase{Repo: repo, Auth: rsAllowAuth{}}
	if _, err := uc.RecalculateAdjustment(context.Background(), 7, request.RecalculateRecurringSalesAdjustmentDTO{AdjustmentPercent: decimal.NewFromInt(-100), Reason: "x"}); err == nil {
		t.Fatal("aceitou -100%")
	}
	if _, err := uc.RecalculateAdjustment(context.Background(), 7, request.RecalculateRecurringSalesAdjustmentDTO{AdjustmentPercent: decimal.NewFromInt(5), Reason: "x"}); err != nil {
		t.Fatalf("o recálculo sobre um reajuste antigo de -100%% não pode entrar em pânico: %v", err)
	}
}

// QA-044: o reajuste confirmado não preenchia o que o banco exige.
func TestReajusteHerdaAsCondicoesDoContrato(t *testing.T) {
	origem := recorrenciaDeTeste(entity.LifecycleActive).rows[0]
	origem.Frequency, origem.CurrencyCode, origem.RenewalPolicy = "TRIMESTRAL", "USD", "MANUAL"
	adj := buildAdjustment([]*entity.RecurringSale{origem}, time.Date(2027, 7, 1, 0, 0, 0, 0, time.UTC), decimal.NewFromInt(4), "IPCA", uuid.Nil)
	if adj.LifecycleStatus != entity.LifecycleActive || adj.EffectiveFrom == nil || adj.Frequency != "TRIMESTRAL" ||
		adj.CurrencyCode != "USD" || adj.RenewalPolicy != "MANUAL" || string(adj.BillingPolicy) != "{}" || string(adj.TaxPolicy) != "{}" {
		t.Fatalf("reajuste sem as condições obrigatórias: %+v", adj)
	}
}
