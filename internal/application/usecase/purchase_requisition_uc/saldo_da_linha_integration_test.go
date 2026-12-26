//go:build integration

package purchase_requisition_uc_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_requisition_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	porepository "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/repository"
	reqrepository "github.com/FelipePn10/panossoerp/internal/domain/purchase_requisition/repository"
	supplierentity "github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	itemsupplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_supplier"
	porepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	reqrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_requisition"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

type cenarioSaldo struct {
	ctx      context.Context
	pool     *pgxpool.Pool
	reqs     reqrepository.PurchaseRequisitionRepository
	pos      porepository.PurchaseOrderRepository
	gen      *purchase_requisition_uc.GeneratePurchaseOrdersUseCase
	linha    int64
	supplier int64
	item     int64
}

// montaSaldo cria fornecedor, item com fonte de suprimento e uma requisição
// de uma linha com a quantidade pedida.
func montaSaldo(t *testing.T, qtd int64) cenarioSaldo {
	t.Helper()
	q, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	actor := testutil.Actor(t, pool)
	suppRepo := supplierrepo.New(q, pool)
	reqRepository := reqrepo.New(q, pool)
	itemSupplierUC := item_supplier_uc.NewItemSupplierUseCase(itemsupplierrepo.New(q, pool), allowAuth{})
	supplierCode := testutil.UniqueCode()
	ie := "1234567890"
	s, err := supplierentity.NewSupplier(supplierCode, supplierentity.SupplierInput{
		Name: "Fornecedor saldo da linha", PersonType: supplierentity.PersonJuridica,
		DocumentType: supplierentity.DocumentEstrangeiro, DocumentNumber: fmt.Sprintf("EXT%d", supplierCode),
		StateRegistration: &ie,
	}, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := suppRepo.CreateSupplier(ctx, s); err != nil {
		t.Fatal(err)
	}
	itemCode := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, itemCode, actor)
	if _, err := itemSupplierUC.Upsert(ctx, request.UpsertItemPreferredSupplierDTO{ItemCode: itemCode, SupplierCode: supplierCode, Ranking: 1, CreatedBy: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	req, err := purchase_requisition_uc.NewPurchaseRequisitionUseCase(reqRepository).Create(ctx, request.CreatePurchaseRequisitionDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Items: []request.RequisitionItemInput{{ItemCode: itemCode, Quantity: decimal.NewFromInt(qtd), SuggestedPrice: decimal.NewFromInt(5)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	linha := req.Items[0].ID
	t.Cleanup(func() {
		testutil.Exec(t, pool, `DELETE FROM purchase_order_items WHERE purchase_requisition_item_id=$1`, linha)
		testutil.Exec(t, pool, `DELETE FROM purchase_orders po WHERE po.supplier_code=$1
			AND NOT EXISTS (SELECT 1 FROM purchase_order_items i WHERE i.purchase_order_code=po.code)`, supplierCode)
		testutil.Exec(t, pool, "DELETE FROM purchase_requisitions WHERE code=$1", req.Code)
		testutil.Exec(t, pool, "DELETE FROM item_preferred_suppliers WHERE item_code=$1", itemCode)
		testutil.Exec(t, pool, "DELETE FROM suppliers WHERE code=$1", supplierCode)
		testutil.Exec(t, pool, "DELETE FROM items WHERE code=$1", itemCode)
	})
	pos := porepo.NewPurchaseOrderRepositorySQLC(pool)
	return cenarioSaldo{
		ctx: ctx, pool: pool, reqs: reqRepository, pos: pos, linha: linha, supplier: supplierCode, item: itemCode,
		gen: &purchase_requisition_uc.GeneratePurchaseOrdersUseCase{
			Reqs: reqRepository, POs: pos, Auth: allowAuth{},
			Preferred: itemSupplierUC, SupplierDefaults: supplier_uc.NewSupplierUseCase(suppRepo, allowAuth{}),
		},
	}
}

func (c cenarioSaldo) atendido(t *testing.T) decimal.Decimal {
	t.Helper()
	it, err := c.reqs.GetItem(c.ctx, c.linha)
	if err != nil {
		t.Fatal(err)
	}
	return it.AttendedQty
}

func (c cenarioSaldo) gerar(t *testing.T, qtd int64) int64 {
	t.Helper()
	res, err := c.gen.Execute(c.ctx, request.GeneratePurchaseOrdersDTO{Selections: []request.GenerationSelection{
		{RequisitionItemID: c.linha, QtyToAttend: decimal.NewFromInt(qtd)},
	}})
	if err != nil || len(res.Orders) != 1 {
		t.Fatalf("geração de %d: %v %+v", qtd, err, res)
	}
	return res.Orders[0].Code
}

// Pedido digitado à mão com a linha ligada à requisição: antes não consumia o
// saldo (a VSUP0300 comprava de novo) e, cancelado, devolvia o que nunca levou
// — a requisição voltava a pedir o que outro pedido ainda comprava.
func TestIntegration_PedidoManualLigadoARequisicaoLevaOSaldo(t *testing.T) {
	c := montaSaldo(t, 10)
	criar := &purchase_order_uc.CreatePurchaseOrderUseCase{Repo: c.pos, Auth: allowAuth{}}
	almox := testutil.NovoAlmoxarifado(t, c.pool, 1)
	manual := func(qtd int64) (int64, error) {
		po, err := criar.Execute(c.ctx, request.CreatePurchaseOrderDTO{
			SupplierCode: &c.supplier, CurrencyCode: "BRL", EmissionDate: "2026-12-01",
			Items: []request.CreatePurchaseOrderItemDTO{{
				ItemCode: c.item, RequestedQty: decimal.NewFromInt(qtd), UnitPrice: decimal.NewFromInt(5),
				PurchaseRequisitionItemID: &c.linha, WarehouseID: &almox,
			}},
		})
		if err != nil {
			return 0, err
		}
		return po.Code, nil
	}
	m1, err := manual(6)
	if err != nil {
		t.Fatalf("pedido manual de 6 sobre a requisição de 10: %v", err)
	}
	if !c.atendido(t).Equal(decimal.NewFromInt(6)) {
		t.Fatalf("o pedido manual não levou o saldo: atendido=%s; queria 6", c.atendido(t))
	}
	if _, err := manual(6); err == nil {
		t.Fatal("o segundo pedido manual de 6 passou da requisição de 10")
	}
	if !c.atendido(t).Equal(decimal.NewFromInt(6)) {
		t.Fatalf("o pedido recusado mexeu no saldo: atendido=%s", c.atendido(t))
	}

	// Alterar a quantidade da linha acompanha a requisição.
	itens, err := c.pos.ListItems(c.ctx, m1)
	if err != nil || len(itens) != 1 {
		t.Fatalf("linhas do pedido manual: %v %d", err, len(itens))
	}
	alterar := &purchase_order_uc.UpdatePurchaseOrderItemUseCase{Repo: c.pos, Auth: allowAuth{}}
	mudar := func(qtd int64) error {
		v := decimal.NewFromInt(qtd)
		_, err := alterar.Execute(c.ctx, request.UpdatePurchaseOrderItemDTO{PurchaseOrderCode: m1, ItemLineCode: itens[0].Code, RequestedQty: &v})
		return err
	}
	if err := mudar(12); err == nil {
		t.Fatal("aumentar a linha para 12 passou da requisição de 10")
	}
	if !c.atendido(t).Equal(decimal.NewFromInt(6)) {
		t.Fatalf("o aumento recusado mexeu no saldo: atendido=%s", c.atendido(t))
	}
	for _, alvo := range []int64{9, 5} {
		if err := mudar(alvo); err != nil {
			t.Fatalf("alterar a linha para %d: %v", alvo, err)
		}
		if !c.atendido(t).Equal(decimal.NewFromInt(alvo)) {
			t.Fatalf("linha com %d: atendido=%s", alvo, c.atendido(t))
		}
	}

	// Cancelado, devolve só o que levou.
	cancelar := &purchase_order_uc.CancelPurchaseOrderUseCase{Repo: c.pos, Auth: allowAuth{}}
	if err := cancelar.Execute(c.ctx, m1); err != nil {
		t.Fatal(err)
	}
	if !c.atendido(t).IsZero() {
		t.Fatalf("depois de cancelar: atendido=%s; queria 0", c.atendido(t))
	}
}

// Duplo clique em "Cancelar o pedido": os dois cancelamentos passavam e cada
// um devolvia o saldo — a requisição voltava a pedir o que outro pedido
// ainda comprava.
func TestIntegration_CancelamentoSimultaneoDevolveUmaVez(t *testing.T) {
	c := montaSaldo(t, 10)
	a := c.gerar(t, 6)
	c.gerar(t, 4)
	if !c.atendido(t).Equal(decimal.NewFromInt(10)) {
		t.Fatalf("depois das duas gerações: atendido=%s", c.atendido(t))
	}
	cancelar := &purchase_order_uc.CancelPurchaseOrderUseCase{Repo: c.pos, Auth: allowAuth{}}
	const cliques = 4
	var fila sync.WaitGroup
	aceitos := make([]bool, cliques)
	for i := range cliques {
		fila.Add(1)
		go func() {
			defer fila.Done()
			aceitos[i] = cancelar.Execute(c.ctx, a) == nil
		}()
	}
	fila.Wait()
	n := 0
	for _, ok := range aceitos {
		if ok {
			n++
		}
	}
	if n != 1 || !c.atendido(t).Equal(decimal.NewFromInt(4)) {
		t.Fatalf("%d cliques: %d cancelamentos aceitos, atendido=%s; queria 1 e 4", cliques, n, c.atendido(t))
	}

	// Outra empresa não cancela nem devolve nada do pedido desta.
	_, b := testutil.DuasEmpresas(t, c.pool, func(a, b testutil.Empresa) {})
	outro := c.gerar(t, 6)
	if err := cancelar.Execute(b.Ctx, outro); err == nil {
		t.Fatal("a empresa B cancelou o pedido da A")
	}
	if !c.atendido(t).Equal(decimal.NewFromInt(10)) {
		t.Fatalf("a empresa B mexeu no saldo da A: atendido=%s", c.atendido(t))
	}
}

// O preenchimento da migração 586 não reserva além do atendido: o pedido
// manual antigo ligava a linha sem tirar saldo, e reservar a linha inteira
// faria o cancelamento dele devolver o que o pedido gerado ainda compra.
func TestIntegration_Migracao586NaoReservaAlemDoAtendido(t *testing.T) {
	c := montaSaldo(t, 10)
	res, err := c.gen.Execute(c.ctx, request.GeneratePurchaseOrdersDTO{
		Selections: []request.GenerationSelection{{RequisitionItemID: c.linha, QtyToAttend: decimal.NewFromInt(10), SupplierCode: &c.supplier}},
	})
	if err != nil || len(res.Orders) != 1 {
		t.Fatalf("geração: %v", err)
	}
	gerado := res.Orders[0].Code
	almox := testutil.NovoAlmoxarifado(t, c.pool, 1)
	criar := &purchase_order_uc.CreatePurchaseOrderUseCase{Repo: c.pos, Auth: allowAuth{}}
	antigo, err := criar.Execute(c.ctx, request.CreatePurchaseOrderDTO{
		SupplierCode: &c.supplier, CurrencyCode: "BRL", EmissionDate: "2026-12-01",
		Items: []request.CreatePurchaseOrderItemDTO{{ItemCode: c.item, RequestedQty: decimal.NewFromInt(5), UnitPrice: decimal.NewFromInt(5), WarehouseID: &almox}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Como ficava antes da versão: o manual ligado à linha, sem reserva nenhuma.
	testutil.Exec(t, c.pool, `UPDATE purchase_order_items SET purchase_requisition_item_id=$1 WHERE purchase_order_code=$2`, c.linha, antigo.Code)

	sqlMig, err := os.ReadFile("../../../../migrations/000586_reserva_da_requisicao_na_linha.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(sqlMig), "WITH linhas")
	if i < 0 {
		t.Fatal("trecho de preenchimento não encontrado na migração")
	}
	tx, err := c.pool.Begin(c.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(c.ctx)
	if _, err := tx.Exec(c.ctx, `UPDATE purchase_order_items SET requisition_reserved_qty=0 WHERE purchase_requisition_item_id=$1`, c.linha); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(c.ctx, string(sqlMig[i:])); err != nil {
		t.Fatal(err)
	}
	reserva := func(pedido int64) (v decimal.Decimal) {
		if err := tx.QueryRow(c.ctx, `SELECT COALESCE(SUM(requisition_reserved_qty),0) FROM purchase_order_items WHERE purchase_order_code=$1`, pedido).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if g, m := reserva(gerado), reserva(antigo.Code); !g.Equal(decimal.NewFromInt(10)) || !m.IsZero() {
		t.Fatalf("depois do preenchimento: gerado reserva %s, manual antigo %s; queria 10 e 0", g, m)
	}
}

// devolucaoQueFalha derruba a devolução avulsa da linha: se tirar a linha e
// devolver o saldo forem duas transações, a linha sai e a reserva fica presa.
type devolucaoQueFalha struct {
	porepository.PurchaseOrderRepository
}

func (devolucaoQueFalha) DevolverReservaDaLinha(context.Context, int64, int64) error {
	return errors.New("conexão caiu")
}

// Tirar a linha do pedido em digitação devolve o saldo na mesma transação.
func TestIntegration_TirarALinhaDevolveNaMesmaTransacao(t *testing.T) {
	c := montaSaldo(t, 10)
	res, err := c.gen.Execute(c.ctx, request.GeneratePurchaseOrdersDTO{
		Selections: []request.GenerationSelection{{RequisitionItemID: c.linha, QtyToAttend: decimal.NewFromInt(10), SupplierCode: &c.supplier}},
	})
	if err != nil || len(res.Orders) != 1 {
		t.Fatalf("geração: %v", err)
	}
	itens, err := c.pos.ListItems(c.ctx, res.Orders[0].Code)
	if err != nil || len(itens) != 1 {
		t.Fatalf("linhas: %v", err)
	}
	tirar := &purchase_order_uc.CancelPurchaseOrderItemUseCase{Repo: devolucaoQueFalha{c.pos}, Auth: allowAuth{}}
	_, _ = tirar.Execute(c.ctx, request.CancelPurchaseOrderItemDTO{PurchaseOrderCode: res.Orders[0].Code, ItemLineCode: itens[0].Code})
	var ativa bool
	var reservado decimal.Decimal
	if err := c.pool.QueryRow(c.ctx, `SELECT is_active, requisition_reserved_qty FROM purchase_order_items WHERE code=$1`, itens[0].Code).Scan(&ativa, &reservado); err != nil {
		t.Fatal(err)
	}
	if !ativa && (!reservado.IsZero() || !c.atendido(t).IsZero()) {
		t.Fatalf("a linha saiu do pedido com reserva %s e a solicitação atendida %s: saldo preso", reservado, c.atendido(t))
	}
	if ativa {
		t.Fatal("a linha não saiu do pedido")
	}
}

// A alteração que chega depois do cancelamento (tela aberta antes) não
// ressuscita a linha nem tira saldo da requisição para um pedido cancelado.
func TestIntegration_AlteracaoDepoisDoCancelamentoNaoRessuscita(t *testing.T) {
	c := montaSaldo(t, 10)
	res, err := c.gen.Execute(c.ctx, request.GeneratePurchaseOrdersDTO{
		Selections: []request.GenerationSelection{{RequisitionItemID: c.linha, QtyToAttend: decimal.NewFromInt(6), SupplierCode: &c.supplier}},
	})
	if err != nil || len(res.Orders) != 1 {
		t.Fatalf("geração: %v", err)
	}
	pedido := res.Orders[0].Code
	itens, err := c.pos.ListItems(c.ctx, pedido)
	if err != nil || len(itens) != 1 {
		t.Fatalf("linhas: %v", err)
	}
	velha := *itens[0]
	if err := c.pos.Cancel(c.ctx, pedido); err != nil {
		t.Fatal(err)
	}
	velha.RequestedQty = decimal.NewFromInt(8)
	_, err = c.pos.UpdateItem(c.ctx, &velha)
	var st string
	var reservado decimal.Decimal
	if qerr := c.pool.QueryRow(c.ctx, `SELECT status, requisition_reserved_qty FROM purchase_order_items WHERE code=$1`, velha.Code).Scan(&st, &reservado); qerr != nil {
		t.Fatal(qerr)
	}
	if err == nil || st != "CANCELLED" || !reservado.IsZero() || !c.atendido(t).IsZero() {
		t.Fatalf("alteração depois do cancelamento: err=%v situação=%s reserva=%s atendido=%s", err, st, reservado, c.atendido(t))
	}
}

// O pedido digitado à mão só se liga à linha da solicitação do mesmo item e
// na mesma unidade: senão a reserva tirava da solicitação uma quantidade de
// outro item, ou em outra unidade (10 caixas contadas como 10 peças).
func TestIntegration_VinculoManualConfereItemEUnidade(t *testing.T) {
	c := montaSaldo(t, 10)
	actor := testutil.Actor(t, c.pool)
	outroItem := testutil.UniqueCode()
	testutil.SeedItem(t, c.pool, c.ctx, outroItem, actor)
	testutil.FonteDeSuprimento(t, c.pool, outroItem, c.supplier)
	t.Cleanup(func() {
		testutil.Exec(t, c.pool, "DELETE FROM purchase_order_items WHERE item_code=$1", outroItem)
		testutil.Exec(t, c.pool, "DELETE FROM item_preferred_suppliers WHERE item_code=$1", outroItem)
		testutil.Exec(t, c.pool, "DELETE FROM items WHERE code=$1", outroItem)
	})
	testutil.Exec(t, c.pool, `UPDATE purchase_requisition_items SET uom='PC' WHERE id=$1`, c.linha)
	criar := &purchase_order_uc.CreatePurchaseOrderUseCase{Repo: c.pos, Auth: allowAuth{}}
	almox := testutil.NovoAlmoxarifado(t, c.pool, 1)
	manual := func(item int64, un string) error {
		_, err := criar.Execute(c.ctx, request.CreatePurchaseOrderDTO{
			SupplierCode: &c.supplier, CurrencyCode: "BRL", EmissionDate: "2026-12-01",
			Items: []request.CreatePurchaseOrderItemDTO{{
				ItemCode: item, RequestedQty: decimal.NewFromInt(4), UnitPrice: decimal.NewFromInt(5),
				PurchaseRequisitionItemID: &c.linha, WarehouseID: &almox, PurchaseUOM: &un,
			}},
		})
		return err
	}
	if err := manual(outroItem, "PC"); err == nil || !strings.Contains(err.Error(), "outro item") {
		t.Fatalf("linha de outro item ligada à solicitação: %v", err)
	}
	if err := manual(c.item, "CX"); err == nil || !strings.Contains(err.Error(), "unidade") {
		t.Fatalf("linha em outra unidade ligada à solicitação: %v", err)
	}
	if !c.atendido(t).IsZero() {
		t.Fatalf("as recusas tiraram saldo: atendido=%s", c.atendido(t))
	}
	if err := manual(c.item, "pc"); err != nil {
		t.Fatalf("mesmo item e mesma unidade recusado: %v", err)
	}
	if !c.atendido(t).Equal(decimal.NewFromInt(4)) {
		t.Fatalf("atendido=%s; queria 4", c.atendido(t))
	}
}
