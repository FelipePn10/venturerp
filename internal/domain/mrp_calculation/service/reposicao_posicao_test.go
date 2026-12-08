package service

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/items/valueobject"
	"github.com/FelipePn10/panossoerp/internal/domain/mrp_calculation/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/mrp_calculation/ports"
	mrprepo "github.com/FelipePn10/panossoerp/internal/domain/mrp_calculation/repository"
)

// repoReposicao grava sugestões e perfis em memória.
type repoReposicao struct {
	mrprepo.MRPCalculationRepository
	cartoes   []*entity.KanbanCardInfo
	sugestoes []*entity.PlannedOrderSuggestion
	perfis    []*entity.MRPItemProfile
}

func (r *repoReposicao) CreatePlannedOrderSuggestion(_ context.Context, s *entity.PlannedOrderSuggestion) (*entity.PlannedOrderSuggestion, error) {
	r.sugestoes = append(r.sugestoes, s)
	return s, nil
}
func (r *repoReposicao) CreateProfile(_ context.Context, p *entity.MRPItemProfile) (*entity.MRPItemProfile, error) {
	r.perfis = append(r.perfis, p)
	return p, nil
}
func (r *repoReposicao) ListKanbanCards(context.Context) ([]*entity.KanbanCardInfo, error) {
	return r.cartoes, nil
}

func compraEmAberto(item int64, qtd int64) map[int64][]ports.SupplyEntry {
	return map[int64][]ports.SupplyEntry{item: {{Quantity: decimal.NewFromInt(qtd), ArrivalDate: today().Add(240 * time.Hour), SourceType: ports.SupplySourcePurchaseOrder, SourceCode: 1}}}
}

func pontoDePedido(item int64, suprimento map[int64][]ports.SupplyEntry) *repoReposicao {
	repo := &repoReposicao{}
	s := &MRPServiceImpl{MRPRepo: repo}
	// Ponto de pedido 10 (TR 1 × CM 10 / CR 1); saldo 5.
	cache := map[int64]*cachedItemMRP{item: {engineeringType: 1, reorderPoint: &valueobject.ReorderPoint{TR: 1, CM: dq(10), CR: 1}}}
	s.calculateReorderPoint(context.Background(), 1, entity.DefaultTypedPlanningParams(),
		map[int64]*entity.StockSnapshot{item: {ItemCode: item, Quantity: dq(5)}}, suprimento, nil, nil, cache, nil, nil, nil,
		newExceptionBasis(nil, nil), map[string]interface{}{})
	return repo
}

// Auditoria QA 07/12: o ponto de pedido ignorava a compra em aberto e pedia de
// novo a cada rodada; o estoque projetado subtraía a ordem planejada.
func TestPontoDePedidoContaACompraEmAberto(t *testing.T) {
	if repo := pontoDePedido(7, compraEmAberto(7, 50)); len(repo.sugestoes) != 0 {
		t.Fatalf("saldo 5 + compra de 50 passa do ponto 10: não pede, mas pediu %d", len(repo.sugestoes))
	}
	repo := pontoDePedido(7, compraEmAberto(7, 3))
	if len(repo.sugestoes) != 1 || len(repo.perfis) != 1 {
		t.Fatalf("saldo 5 + 3 em aberto fica abaixo do ponto 10: queria 1 sugestão, veio %d", len(repo.sugestoes))
	}
	p := repo.perfis[0]
	if !p.OrdersFirm.Equal(dq(3)) || !p.StockProjected.Equal(dq(8).Add(repo.sugestoes[0].Quantity)) {
		t.Fatalf("perfil: firme %v, projetado %v (lote %v)", p.OrdersFirm, p.StockProjected, repo.sugestoes[0].Quantity)
	}
}

func kanban(item int64, saldo int64, suprimento map[int64][]ports.SupplyEntry) *repoReposicao {
	repo := &repoReposicao{cartoes: []*entity.KanbanCardInfo{
		{CardCode: 1, ItemCode: item, ReorderPoint: dq(10), QuantityPerCard: dq(20), CardCount: 1, IsActive: true},
		{CardCode: 2, ItemCode: item, ReorderPoint: dq(10), QuantityPerCard: dq(20), CardCount: 1, IsActive: true},
	}}
	s := &MRPServiceImpl{MRPRepo: repo}
	cache := map[int64]*cachedItemMRP{item: {engineeringType: 1}}
	s.calculateKanban(context.Background(), 1, entity.DefaultTypedPlanningParams(),
		map[int64]*entity.StockSnapshot{item: {ItemCode: item, Quantity: decimal.NewFromInt(saldo)}}, suprimento, nil, cache, nil, nil, nil,
		newExceptionBasis(nil, nil), map[string]interface{}{})
	return repo
}

// O primeiro cartão disparado repõe a posição: o segundo cartão não dispara em
// cascata (antes o saldo ficava negativo e disparava todos).
func TestKanbanNaoDisparaEmCascataEContaACompra(t *testing.T) {
	repo := kanban(8, 5, nil)
	if len(repo.sugestoes) != 1 {
		t.Fatalf("saldo 5, cartões de 20 com ponto 10: dispara 1, disparou %d", len(repo.sugestoes))
	}
	if p := repo.perfis[0]; !p.StockProjected.Equal(dq(25)) {
		t.Fatalf("projetado %v, quer 25 (5 + 20)", p.StockProjected)
	}
	if repo := kanban(8, 5, compraEmAberto(8, 50)); len(repo.sugestoes) != 0 {
		t.Fatalf("com 50 em aberto nenhum cartão dispara, disparou %d", len(repo.sugestoes))
	}
}

// A segurança vence no prazo do item: a compra que chega dentro dele a cobre
// (antes vencia amanhã e a compra a caminho era ignorada).
func TestSegurancaVenceNoPrazoDoItemEAceitaACompraACaminho(t *testing.T) {
	s := &MRPServiceImpl{}
	params := entity.DefaultTypedPlanningParams()
	estoque := map[int64]*entity.StockSnapshot{9: {ItemCode: 9, SafetyStock: dq(100)}}
	regras := map[int64][]*entity.ConfiguredItemRule{9: {{ItemCode: 9, FieldName: "lead_time", RuleValue: "15", IsActive: true}}}
	cache := map[int64]*cachedItemMRP{9: {engineeringType: 1}}
	entradas, err := s.generateSafetyStockDemands(context.Background(), params, estoque, nil, regras, nil, cache, nil, nil)
	if err != nil || len(entradas) != 1 {
		t.Fatalf("demanda de segurança: %v %v", entradas, err)
	}
	if !entradas[0].NeedDate.Equal(today().AddDate(0, 0, 16)) {
		t.Fatalf("vence em %v, quer hoje + prazo 15 + 1", entradas[0].NeedDate)
	}
	out, err := s.calcNetReqFast(context.Background(), entradas[0], estoque, regras, compraEmAberto(9, 100), cache, params)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.PlannedOrders) != 0 {
		t.Fatalf("a compra de 100 chegando em 10 dias cobre a segurança, mas sugeriu %v", out.PlannedOrders[0].Quantity)
	}
}

// O netting de um modo não apaga a segurança e o mínimo para o modo seguinte.
func TestNettingPreservaSegurancaEMinimo(t *testing.T) {
	estoque := map[int64]*entity.StockSnapshot{9: {ItemCode: 9, Quantity: dq(5), SafetyStock: dq(100), MinimumStock: dq(30)}}
	advanceNettingState(&entity.MRPInput{ItemCode: 9, NeedDate: today()}, &entity.MRPOutput{StockProjected: dq(2)}, estoque, map[int64][]ports.SupplyEntry{})
	if s := estoque[9]; !s.SafetyStock.Equal(dq(100)) || !s.MinimumStock.Equal(dq(30)) || !s.Quantity.Equal(dq(2)) {
		t.Fatalf("depois do netting: %+v", s)
	}
}
