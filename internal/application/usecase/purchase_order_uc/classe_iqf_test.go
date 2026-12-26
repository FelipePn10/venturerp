package purchase_order_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	"github.com/shopspring/decimal"
)

// A classe do IQF do fornecedor vale na aprovação do pedido: B aprova com
// aviso, C (e D com o bloqueio desligado) vai para a autorização da alçada e
// D com o bloqueio ligado recusa.
func TestClasseDoIQFNaAprovacaoDoPedido(t *testing.T) {
	ctx := context.Background()
	linha := func() *entity.PurchaseOrderItem {
		return &entity.PurchaseOrderItem{Code: 1, Sequence: 1, ItemCode: 5, RequestedQty: decimal.NewFromInt(1), UnitPrice: decimal.NewFromInt(10)}
	}
	fornecedor := func(def ports.SupplierPurchasingDefaults) fornecedorDoRecebimento {
		def.SupplierCode, def.SupplierName, def.IsActive = 77, "AÇOS", true
		return fornecedorDoRecebimento{def: &def}
	}

	repo := pedidoAprovado(30, linha())
	uc := &ApprovePurchaseOrderUseCase{Repo: repo, Auth: authLivre{}, SupplierDefaults: fornecedor(ports.SupplierPurchasingDefaults{ClasseIQF: "C", ExigeAutorizacaoIQF: true})}
	out, err := uc.Execute(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if out.Approved || !out.RequiresAuthorization || repo.pedidos[30].Status != entity.PurchaseOrderStatusREQUESTED || !strings.Contains(out.Message, "classe C") {
		t.Fatalf("classe C deveria pedir autorização: %+v status=%s", out, repo.pedidos[30].Status)
	}
	if out, err := uc.Authorize(ctx, 30); err != nil || !out.Approved {
		t.Fatalf("autorização da classe C: %+v %v", out, err)
	}

	repo = pedidoAprovado(31, linha())
	uc = &ApprovePurchaseOrderUseCase{Repo: repo, Auth: authLivre{}, SupplierDefaults: fornecedor(ports.SupplierPurchasingDefaults{ClasseIQF: "B", AvisoIQF: "fornecedor classe B no IQF"})}
	if out, err := uc.Execute(ctx, 31); err != nil || !out.Approved || !strings.Contains(out.Message, "classe B") {
		t.Fatalf("classe B aprova com aviso: %+v %v", out, err)
	}

	repo = pedidoAprovado(32, linha())
	uc = &ApprovePurchaseOrderUseCase{Repo: repo, Auth: authLivre{}, SupplierDefaults: fornecedor(ports.SupplierPurchasingDefaults{ClasseIQF: "D", BloqueadoPeloIQF: true})}
	if _, err := uc.Execute(ctx, 32); err == nil || !strings.Contains(err.Error(), "classe D") {
		t.Fatalf("classe D com bloqueio deveria recusar: %v", err)
	}
	if repo.pedidos[32].Status != entity.PurchaseOrderStatusDRAFT {
		t.Fatalf("o pedido recusado não muda: %s", repo.pedidos[32].Status)
	}

	// D sem bloqueio (ou liberada por homologação) pede autorização com o nome
	// da classe D, não o da C.
	repo = pedidoAprovado(33, linha())
	uc = &ApprovePurchaseOrderUseCase{Repo: repo, Auth: authLivre{}, SupplierDefaults: fornecedor(ports.SupplierPurchasingDefaults{ClasseIQF: "D", ExigeAutorizacaoIQF: true})}
	outD, err := uc.Execute(ctx, 33)
	if err != nil || !outD.RequiresAuthorization || !strings.Contains(outD.Message, "classe D no IQF (reprovado)") || strings.Contains(outD.Message, "restrito") {
		t.Fatalf("classe D pede autorização como reprovada: %+v %v", outD, err)
	}
}

func TestImpedimentoParaCompraPelaClasseD(t *testing.T) {
	d := &ports.SupplierPurchasingDefaults{SupplierCode: 9, SupplierName: "X", IsActive: true, ClasseIQF: "D", BloqueadoPeloIQF: true}
	if m := d.ImpedimentoParaCompra(); !strings.Contains(m, "classe D") || !strings.Contains(m, "VAVF0300") {
		t.Fatalf("motivo: %q", m)
	}
	d.BloqueadoPeloIQF = false
	if m := d.ImpedimentoParaCompra(); m != "" {
		t.Fatalf("sem bloqueio: %q", m)
	}
}

// A classe D bloqueia NOVOS pedidos: o pedido que já existe continua editável
// com o mesmo fornecedor; trocar para um fornecedor D é recusado.
func TestEdicaoDoPedidoComFornecedorClasseD(t *testing.T) {
	ctx := context.Background()
	repo := pedidoAprovado(40, &entity.PurchaseOrderItem{Code: 1, Sequence: 1, ItemCode: 5, RequestedQty: decimal.NewFromInt(1), UnitPrice: decimal.NewFromInt(10)})
	def := ports.SupplierPurchasingDefaults{SupplierCode: 77, SupplierName: "AÇOS", IsActive: true, ClasseIQF: "D", BloqueadoPeloIQF: true}
	uc := &UpdatePurchaseOrderUseCase{Repo: repo, Auth: authLivre{}, SupplierDefaults: fornecedorDoRecebimento{def: &def}}
	mesmo := int64(77)
	entrega := "2026-11-30"
	if _, err := uc.Execute(ctx, request.UpdatePurchaseOrderDTO{Code: 40, SupplierCode: &mesmo, DeliveryDate: &entrega, CurrencyCode: "BRL"}); err != nil {
		t.Fatalf("editar o pedido existente do fornecedor D: %v", err)
	}
	outro := int64(88)
	if _, err := uc.Execute(ctx, request.UpdatePurchaseOrderDTO{Code: 40, SupplierCode: &outro, CurrencyCode: "BRL"}); err == nil || !strings.Contains(err.Error(), "classe D") {
		t.Fatalf("trocar para fornecedor D deveria ser recusado: %v", err)
	}
	// Bloqueio do cadastro (PEDIDO/TUDO) continua valendo na edição.
	def.BloqueadoPeloIQF, def.BloqueadoParaPedido = false, true
	if _, err := uc.Execute(ctx, request.UpdatePurchaseOrderDTO{Code: 40, SupplierCode: &mesmo, CurrencyCode: "BRL"}); err == nil {
		t.Fatal("fornecedor bloqueado para pedido passou na edição")
	}
}
