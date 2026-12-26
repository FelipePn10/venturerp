//go:build integration

package purchase_quotation_uc_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_quotation_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_requisition_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	porepository "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/repository"
	qentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_quotation/entity"
	supplierentity "github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	itemsupplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_supplier"
	porepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	quotationrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_quotation"
	reqrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_requisition"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

type liberado struct{ ports.AuthService }

func (liberado) CanCreatePurchaseOrder(context.Context) bool { return true }
func (liberado) EnterpriseCode(ctx context.Context) (int64, error) {
	return ctx.Value(contextkey.UserKey).(*security.AuthUser).EnterpriseCode, nil
}
func (liberado) EnterpriseID(ctx context.Context) (int64, error) {
	return ctx.Value(contextkey.UserKey).(*security.AuthUser).EnterpriseID, nil
}
func (liberado) UserID(context.Context) (uuid.UUID, error) { return uuid.New(), nil }

type cenarioCotacao struct {
	ctx                context.Context
	reqItemID, cotacao int64
	fornecedor         int64
	gerarCotacao       *purchase_quotation_uc.GenerateOrdersFromQuotationUseCase
	gerarDireto        *purchase_requisition_uc.GeneratePurchaseOrdersUseCase
	atendido           func() decimal.Decimal
	linhas             func() int
}

// montaCotacao: requisição de 10, cotada com um fornecedor, preço escolhido.
func montaCotacao(t *testing.T) cenarioCotacao {
	var c cenarioCotacao
	q, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	c.ctx = ctx
	suppRepo := supplierrepo.New(q, pool)
	reqs := reqrepo.New(q, pool)
	cotacoes := quotationrepo.New(q, pool)
	pos := porepo.NewPurchaseOrderRepositorySQLC(pool)

	fornecedor := testutil.UniqueCode()
	ie := "1234567890"
	s, err := supplierentity.NewSupplier(fornecedor, supplierentity.SupplierInput{
		Name: "Fornecedor cotação corrida", PersonType: supplierentity.PersonJuridica,
		DocumentType: supplierentity.DocumentEstrangeiro, DocumentNumber: fmt.Sprintf("EXT%d", fornecedor),
		StateRegistration: &ie,
	}, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := suppRepo.CreateSupplier(ctx, s); err != nil {
		t.Fatal(err)
	}
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, item, testutil.Actor(t, pool))
	if _, err := item_supplier_uc.NewItemSupplierUseCase(itemsupplierrepo.New(q, pool), liberado{}).Upsert(ctx, request.UpsertItemPreferredSupplierDTO{
		ItemCode: item, SupplierCode: fornecedor, Ranking: 1, CreatedBy: uuid.New(),
	}); err != nil {
		t.Fatal(err)
	}
	req, err := purchase_requisition_uc.NewPurchaseRequisitionUseCase(reqs).Create(ctx, request.CreatePurchaseRequisitionDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Items: []request.RequisitionItemInput{{ItemCode: item, Quantity: decimal.NewFromInt(10), SuggestedPrice: decimal.NewFromInt(5)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reqItemID := req.Items[0].ID
	c.reqItemID = reqItemID
	quc := purchase_quotation_uc.NewPurchaseQuotationUseCase(cotacoes, reqs, nil, liberado{})
	cot, err := quc.Create(ctx, request.CreatePurchaseQuotationDTO{RequisitionItemIDs: []int64{reqItemID}, SupplierCodes: []int64{fornecedor}})
	if err != nil {
		t.Fatal(err)
	}
	cotacao := cot.Code
	c.cotacao, c.fornecedor = cotacao, fornecedor
	t.Cleanup(func() {
		testutil.Exec(t, pool, `DELETE FROM purchase_order_items WHERE purchase_requisition_item_id=$1`, reqItemID)
		testutil.Exec(t, pool, `DELETE FROM purchase_orders po WHERE po.supplier_code=$1
			AND NOT EXISTS (SELECT 1 FROM purchase_order_items i WHERE i.purchase_order_code=po.code)`, fornecedor)
		testutil.Exec(t, pool, "DELETE FROM purchase_quotations WHERE code=$1", cotacao)
		testutil.Exec(t, pool, "DELETE FROM purchase_requisitions WHERE code=$1", req.Code)
		testutil.Exec(t, pool, "DELETE FROM item_preferred_suppliers WHERE item_code=$1", item)
		testutil.Exec(t, pool, "DELETE FROM suppliers WHERE code=$1", fornecedor)
		testutil.Exec(t, pool, "DELETE FROM items WHERE code=$1", item)
	})
	itens, err := cotacoes.ListItems(ctx, cotacao)
	if err != nil || len(itens) != 1 {
		t.Fatalf("itens da cotação: %v %v", itens, err)
	}
	preco, err := quc.RecordPrice(ctx, request.RecordQuotationPriceDTO{QuotationItemID: itens[0].ID, SupplierCode: fornecedor, UnitPrice: decimal.NewFromInt(5)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := quc.SelectPrice(ctx, preco.ID); err != nil {
		t.Fatal(err)
	}
	defaults := supplier_uc.NewSupplierUseCase(suppRepo, liberado{})
	c.gerarCotacao = &purchase_quotation_uc.GenerateOrdersFromQuotationUseCase{Quotations: cotacoes, Reqs: reqs, POs: pos, Auth: liberado{}, SupplierDefaults: defaults}
	c.gerarDireto = &purchase_requisition_uc.GeneratePurchaseOrdersUseCase{Reqs: reqs, POs: pos, Auth: liberado{}, SupplierDefaults: defaults}
	c.atendido = func() decimal.Decimal {
		it, err := reqs.GetItem(ctx, reqItemID)
		if err != nil {
			t.Fatal(err)
		}
		return it.AttendedQty
	}
	c.linhas = func() int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM purchase_order_items WHERE purchase_requisition_item_id=$1`, reqItemID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	return c
}

// Duplo clique em "Gerar pedidos" da cotação: cada geração lia a cotação
// aberta e gravava o seu pedido; só no fim a cotação era encerrada.
func TestIntegration_CotacaoGeraUmaVezSo(t *testing.T) {
	c := montaCotacao(t)
	ctx, cotacao, gerar, atendido, linhas := c.ctx, c.cotacao, c.gerarCotacao, c.atendido, c.linhas
	const cliques = 5
	var fila sync.WaitGroup
	aceitos := make([]bool, cliques)
	for i := range cliques {
		fila.Add(1)
		go func() {
			defer fila.Done()
			res, err := gerar.Execute(ctx, request.GenerateOrdersFromQuotationDTO{QuotationCode: cotacao})
			aceitos[i] = err == nil && res != nil && len(res.Orders) == 1
		}()
	}
	fila.Wait()
	n := 0
	for _, a := range aceitos {
		if a {
			n++
		}
	}
	if n != 1 || linhas() != 1 || !atendido().Equal(decimal.NewFromInt(10)) {
		t.Fatalf("%d cliques: %d gerações aceitas, %d linhas de pedido, %s atendido; queria 1, 1, 10", cliques, n, linhas(), atendido())
	}
}

// A linha da requisição já comprada direto (VSUP0300) não é comprada de novo
// pela cotação, e a cotação que não gerou nada continua aberta.
func TestIntegration_CotacaoNaoCompraOQueJaFoiCompradoDireto(t *testing.T) {
	c := montaCotacao(t)
	ctx, cotacao, gerarCotacao, atendido, linhas := c.ctx, c.cotacao, c.gerarCotacao, c.atendido, c.linhas
	if _, err := c.gerarDireto.Execute(ctx, request.GeneratePurchaseOrdersDTO{
		Selections: []request.GenerationSelection{{RequisitionItemID: c.reqItemID, QtyToAttend: decimal.NewFromInt(10), SupplierCode: &c.fornecedor}},
	}); err != nil {
		t.Fatalf("compra direta: %v", err)
	}
	res, err := gerarCotacao.Execute(ctx, request.GenerateOrdersFromQuotationDTO{QuotationCode: cotacao})
	if err == nil && res != nil && len(res.Orders) > 0 {
		t.Fatalf("a cotação comprou de novo a linha já comprada: %d pedidos", len(res.Orders))
	}
	aviso := fmt.Sprint(err)
	if res != nil {
		aviso += strings.Join(res.Skipped, "; ")
	}
	if !strings.Contains(aviso, "solicitação") || !strings.Contains(aviso, "linha 1 (item ") || strings.Contains(aviso, fmt.Sprintf("linha %d ", c.reqItemID)) {
		t.Fatalf("o aviso não cita a linha como a tela mostra: %q", aviso)
	}
	if linhas() != 1 || !atendido().Equal(decimal.NewFromInt(10)) {
		t.Fatalf("%d linhas de pedido, %s atendido; queria 1 e 10", linhas(), atendido())
	}
	cot, err := gerarCotacao.Quotations.GetByCode(ctx, cotacao)
	if err != nil {
		t.Fatal(err)
	}
	if cot.Status == "CLOSED" {
		t.Fatalf("a cotação sem pedido ficou encerrada")
	}
}

// falhaUmaVez derruba a gravação do segundo pedido, uma vez.
type falhaUmaVez struct {
	porepository.PurchaseOrderRepository
	chamadas int
}

func (f *falhaUmaVez) CreateWithItems(ctx context.Context, o *poentity.PurchaseOrder, items []*poentity.PurchaseOrderItem) (*poentity.PurchaseOrder, error) {
	f.chamadas++
	if f.chamadas == 2 {
		return nil, errors.New("queda simulada na gravação")
	}
	return f.PurchaseOrderRepository.CreateWithItems(ctx, o, items)
}

// Cotação com dois fornecedores em que o pedido do segundo falha: o primeiro
// já estava gravado e a cotação ficava ENCERRADA — o pedido do segundo nunca
// mais saía por esta tela. Agora ela volta a abrir e a nova geração faz só o
// que falta.
func TestIntegration_CotacaoQueFalhaNoMeioGeraSoOQueFalta(t *testing.T) {
	q, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	suppRepo := supplierrepo.New(q, pool)
	reqs := reqrepo.New(q, pool)
	cotacoes := quotationrepo.New(q, pool)
	itemSupp := item_supplier_uc.NewItemSupplierUseCase(itemsupplierrepo.New(q, pool), liberado{})
	ie := "1234567890"
	var fornecedores, itens []int64
	for range 2 {
		f := testutil.UniqueCode()
		s, err := supplierentity.NewSupplier(f, supplierentity.SupplierInput{
			Name: "Fornecedor cotação em partes", PersonType: supplierentity.PersonJuridica,
			DocumentType: supplierentity.DocumentEstrangeiro, DocumentNumber: fmt.Sprintf("EXT%d", f), StateRegistration: &ie,
		}, uuid.New())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := suppRepo.CreateSupplier(ctx, s); err != nil {
			t.Fatal(err)
		}
		it := testutil.UniqueCode()
		testutil.SeedItem(t, pool, ctx, it, testutil.Actor(t, pool))
		if _, err := itemSupp.Upsert(ctx, request.UpsertItemPreferredSupplierDTO{ItemCode: it, SupplierCode: f, Ranking: 1, CreatedBy: uuid.New()}); err != nil {
			t.Fatal(err)
		}
		fornecedores, itens = append(fornecedores, f), append(itens, it)
	}
	req, err := purchase_requisition_uc.NewPurchaseRequisitionUseCase(reqs).Create(ctx, request.CreatePurchaseRequisitionDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Items: []request.RequisitionItemInput{
			{ItemCode: itens[0], Quantity: decimal.NewFromInt(10), SuggestedPrice: decimal.NewFromInt(5)},
			{ItemCode: itens[1], Quantity: decimal.NewFromInt(7), SuggestedPrice: decimal.NewFromInt(5)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	quc := purchase_quotation_uc.NewPurchaseQuotationUseCase(cotacoes, reqs, nil, liberado{})
	cot, err := quc.Create(ctx, request.CreatePurchaseQuotationDTO{RequisitionItemIDs: []int64{req.Items[0].ID, req.Items[1].ID}, SupplierCodes: fornecedores})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, pool, `DELETE FROM purchase_order_items WHERE purchase_requisition_item_id IN ($1,$2)`, req.Items[0].ID, req.Items[1].ID)
		for i := range 2 {
			testutil.Exec(t, pool, `DELETE FROM purchase_orders po WHERE po.supplier_code=$1
				AND NOT EXISTS (SELECT 1 FROM purchase_order_items i WHERE i.purchase_order_code=po.code)`, fornecedores[i])
		}
		testutil.Exec(t, pool, "DELETE FROM purchase_quotations WHERE code=$1", cot.Code)
		testutil.Exec(t, pool, "DELETE FROM purchase_requisitions WHERE code=$1", req.Code)
		for i := range 2 {
			testutil.Exec(t, pool, "DELETE FROM item_preferred_suppliers WHERE item_code=$1", itens[i])
			testutil.Exec(t, pool, "DELETE FROM suppliers WHERE code=$1", fornecedores[i])
			testutil.Exec(t, pool, "DELETE FROM items WHERE code=$1", itens[i])
		}
	})
	linhasCot, err := cotacoes.ListItems(ctx, cot.Code)
	if err != nil || len(linhasCot) != 2 {
		t.Fatalf("itens da cotação: %v %v", linhasCot, err)
	}
	for _, li := range linhasCot {
		f := fornecedores[0]
		if li.ItemCode == itens[1] {
			f = fornecedores[1]
		}
		p, err := quc.RecordPrice(ctx, request.RecordQuotationPriceDTO{QuotationItemID: li.ID, SupplierCode: f, UnitPrice: decimal.NewFromInt(5)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := quc.SelectPrice(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	pos := &falhaUmaVez{PurchaseOrderRepository: porepo.NewPurchaseOrderRepositorySQLC(pool)}
	gerar := &purchase_quotation_uc.GenerateOrdersFromQuotationUseCase{Quotations: cotacoes, Reqs: reqs, POs: pos, Auth: liberado{},
		SupplierDefaults: supplier_uc.NewSupplierUseCase(suppRepo, liberado{})}
	if _, err := gerar.Execute(ctx, request.GenerateOrdersFromQuotationDTO{QuotationCode: cot.Code}); err == nil {
		t.Fatal("a queda simulada no segundo fornecedor não chegou ao usuário")
	}
	res, err := gerar.Execute(ctx, request.GenerateOrdersFromQuotationDTO{QuotationCode: cot.Code})
	if err != nil {
		t.Fatalf("gerar de novo depois da falha: %v", err)
	}
	pedidosDe := func(f int64) int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(DISTINCT po.code) FROM purchase_orders po JOIN purchase_order_items i ON i.purchase_order_code=po.code
			WHERE po.supplier_code=$1 AND i.quotation_code=$2 AND po.is_active`, f, cot.Code).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if pedidosDe(fornecedores[0]) != 1 || pedidosDe(fornecedores[1]) != 1 || len(res.Orders) != 1 {
		t.Fatalf("depois de gerar de novo: %d pedido(s) do 1º, %d do 2º, %d novos; queria 1, 1 e 1",
			pedidosDe(fornecedores[0]), pedidosDe(fornecedores[1]), len(res.Orders))
	}
	if depois, _ := cotacoes.GetByCode(ctx, cot.Code); depois.Status != qentity.QuotationClosed {
		t.Fatalf("a cotação ficou %s; queria encerrada", depois.Status)
	}
}

// Outra empresa não toma, não reabre e não gera a cotação desta, nem pelo código.
func TestIntegration_CotacaoDeOutraEmpresaNaoSeToma(t *testing.T) {
	c := montaCotacao(t)
	_, pool := testutil.Queries(t)
	_, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {})
	tomavel := c.gerarCotacao.Quotations.(interface {
		TomarParaGerar(context.Context, int64) (string, bool, error)
		DevolverSituacao(context.Context, int64, string) error
		PedidosGeradosPorFornecedor(context.Context, int64) (map[int64]int64, error)
	})
	if _, ok, err := tomavel.TomarParaGerar(b.Ctx, c.cotacao); err != nil || ok {
		t.Fatalf("a empresa B tomou a cotação da A: ok=%v err=%v", ok, err)
	}
	if _, err := c.gerarCotacao.Execute(b.Ctx, request.GenerateOrdersFromQuotationDTO{QuotationCode: c.cotacao}); err == nil {
		t.Fatal("a empresa B gerou pedidos da cotação da A")
	}
	if _, err := c.gerarCotacao.Execute(c.ctx, request.GenerateOrdersFromQuotationDTO{QuotationCode: c.cotacao}); err != nil {
		t.Fatal(err)
	}
	if err := tomavel.DevolverSituacao(b.Ctx, c.cotacao, "OPEN"); err != nil {
		t.Fatal(err)
	}
	if depois, _ := c.gerarCotacao.Quotations.GetByCode(c.ctx, c.cotacao); depois.Status != qentity.QuotationClosed {
		t.Fatalf("a empresa B reabriu a cotação da A: %s", depois.Status)
	}
	if pedidos, err := tomavel.PedidosGeradosPorFornecedor(b.Ctx, c.cotacao); err != nil || len(pedidos) != 0 {
		t.Fatalf("a empresa B viu os pedidos da cotação da A: %v %v", pedidos, err)
	}
}

// A geração refeita que pula o fornecedor com pedido já gerado avisa quando
// esse pedido ficou em rascunho (a aprovação falhou da outra vez): senão o
// comprador lê "já tinha sido gerado" e o pedido nunca vai para a aprovação.
func TestIntegration_CotacaoRefeitaAvisaPedidoEmRascunho(t *testing.T) {
	c := montaCotacao(t)
	res, err := c.gerarCotacao.Execute(c.ctx, request.GenerateOrdersFromQuotationDTO{QuotationCode: c.cotacao})
	if err != nil || len(res.Orders) != 1 {
		t.Fatalf("primeira geração: %v", err)
	}
	pool := testutil.Pool(t)
	testutil.Exec(t, pool, `UPDATE purchase_orders SET status='DRAFT' WHERE code=$1`, res.Orders[0].Code)
	testutil.Exec(t, pool, `UPDATE purchase_quotations SET status='QUOTED' WHERE code=$1`, c.cotacao)
	res2, err := c.gerarCotacao.Execute(c.ctx, request.GenerateOrdersFromQuotationDTO{QuotationCode: c.cotacao})
	aviso := fmt.Sprint(err)
	if res2 != nil {
		aviso += strings.Join(res2.Skipped, "; ")
	}
	if !strings.Contains(aviso, "rascunho") {
		t.Fatalf("o aviso não diz que o pedido ficou em rascunho: %q", aviso)
	}
}
