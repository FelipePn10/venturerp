//go:build integration

package purchase_order_uc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	procurementrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O contrato de fornecedor (VCON0200) de ponta a ponta: cadastro conferido
// (fornecedor e itens da empresa, quantidade, preço, item repetido, número
// repetido), situações em ordem, a linha do pedido só aponta para contrato
// ativo, vigente, do mesmo fornecedor e com o item, o preço vem do contrato,
// aprovar o pedido baixa o saldo e não passa dele, o consumo manual conta o
// que está em pedidos, e a empresa B não vê nem usa o contrato da A.
func TestContratoDeFornecedorNoPedidoDeCompra(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM supplier_contracts WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	forn, outro, deB := testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode()
	for _, f := range []struct {
		code int64
		doc  string
		emp  int64
	}{{forn, "12345678000195", a.ID}, {outro, "11222333000181", a.ID}, {deB, "11444777000161", b.ID}} {
		testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F CONTRATO',$2,$3,$4)`, f.code, f.doc, uid, f.emp)
	}
	item, foraDoContrato := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.SeedItem(t, pool, a.Ctx, foraDoContrato, uid)
	for _, i := range []int64{item, foraDoContrato} {
		testutil.FonteDeSuprimento(t, pool, i, forn)
	}
	testutil.FonteDeSuprimento(t, pool, item, outro)
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	almoxB := testutil.NovoAlmoxarifado(t, pool, b.ID)

	auth := authCompras{uid: uid}
	proc := &procurement_uc.UseCase{Repo: procurementrepo.New(pool), Auth: auth}
	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	preco := procurementrepo.New(pool).(purchase_order_uc.PrecoDeContrato)
	criar := &purchase_order_uc.CreatePurchaseOrderUseCase{Repo: repo, Auth: auth, Almoxarifados: repo, Contratos: preco}
	incluir := &purchase_order_uc.AddPurchaseOrderItemUseCase{Repo: repo, Auth: auth, Almoxarifados: repo, Contratos: preco}
	alterar := &purchase_order_uc.UpdatePurchaseOrderUseCase{Repo: repo, Auth: auth}
	aprovar := &purchase_order_uc.ApprovePurchaseOrderUseCase{Repo: repo, Auth: auth}

	// Vigência com folga de dias em volta de hoje (fuso nenhum vira o dia).
	hoje := time.Now()
	de, ate := hoje.AddDate(0, 0, -30).Format("2006-01-02"), hoje.AddDate(0, 0, 30).Format("2006-01-02")
	dez := decimal.NewFromInt
	linha := func(qtd, preco int64) request.SupplierContractItemInputDTO {
		return request.SupplierContractItemInputDTO{ItemCode: item, ContractedQty: dez(qtd), UnitPrice: dez(preco)}
	}
	contrato := func(ctx context.Context, numero string, fornecedor int64, status string, itens ...request.SupplierContractItemInputDTO) (int64, error) {
		out, err := proc.CreateSupplierContract(ctx, request.CreateSupplierContractDTO{SupplierCode: fornecedor, ContractNumber: numero,
			Status: status, ValidFrom: de, ValidTo: &ate, Items: itens})
		if err != nil {
			return 0, err
		}
		return out.ID, nil
	}
	recusa := func(err error, trecho, oque string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), trecho) {
			t.Fatalf("%s: queria erro com %q, veio %v", oque, trecho, err)
		}
	}

	// ── Cadastro do contrato ──
	_, err := contrato(a.Ctx, "C-B", deB, "ACTIVE", linha(10, 5))
	recusa(err, "não existe nesta empresa", "fornecedor de outra empresa")
	_, err = contrato(a.Ctx, "C-0", forn, "ACTIVE", linha(0, 5))
	recusa(err, "quantidade contratada", "quantidade zero")
	_, err = contrato(a.Ctx, "C-P", forn, "ACTIVE", linha(10, 0))
	recusa(err, "preço contratado", "preço zero")
	_, err = contrato(a.Ctx, "C-D", forn, "ACTIVE", linha(10, 5), linha(5, 5))
	recusa(err, "aparece duas vezes", "item repetido")
	_, err = contrato(a.Ctx, "C-S", forn, "SUSPENDED", linha(10, 5))
	recusa(err, "rascunho ou ativo", "nasce suspenso")
	_, err = contrato(a.Ctx, "C-V", forn, "ACTIVE")
	recusa(err, "sem itens", "ativo sem itens")
	_, err = contrato(a.Ctx, "C-I", forn, "ACTIVE", request.SupplierContractItemInputDTO{ItemCode: testutil.UniqueCode(), ContractedQty: dez(1), UnitPrice: dez(1)})
	recusa(err, "não existe nesta empresa", "item inexistente")

	c1, err := contrato(a.Ctx, "C-1", forn, "ACTIVE", linha(100, 5))
	if err != nil {
		t.Fatal(err)
	}
	_, err = contrato(a.Ctx, "C-1", forn, "DRAFT", linha(1, 1))
	recusa(err, "já tem o contrato C-1", "número repetido")

	// ── Situações ──
	c2, err := contrato(a.Ctx, "C-2", forn, "DRAFT", linha(10, 7))
	if err != nil {
		t.Fatal(err)
	}
	for _, passo := range []struct{ para, erro string }{{"SUSPENDED", "não pode passar"}, {"ACTIVE", ""}, {"CLOSED", ""}, {"ACTIVE", "encerrado"}} {
		_, err := proc.UpdateSupplierContractStatus(a.Ctx, c2, request.UpdateSupplierContractStatusDTO{Status: passo.para})
		if (passo.erro == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), passo.erro)) {
			t.Fatalf("contrato C-2 → %s: %v", passo.para, err)
		}
	}

	// ── Pedido com o contrato ──
	pedido := func(ctx context.Context, fornecedor int64) int64 {
		t.Helper()
		out, err := criar.Execute(ctx, request.CreatePurchaseOrderDTO{SupplierCode: &fornecedor})
		if err != nil {
			t.Fatal(err)
		}
		return out.Code
	}
	po1 := pedido(a.Ctx, forn)
	l1, err := incluir.Execute(a.Ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po1, ItemCode: item, RequestedQty: dez(60), WarehouseID: &almox, ContractCode: &c1})
	if err != nil {
		t.Fatal(err)
	}
	if l1.UnitPrice != 5 {
		t.Fatalf("o preço da linha devia vir do contrato (5): %v", l1.UnitPrice)
	}
	_, err = incluir.Execute(a.Ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po1, ItemCode: foraDoContrato, RequestedQty: dez(1), UnitPrice: dez(1), WarehouseID: &almox, ContractCode: &c1})
	recusa(err, "não faz parte do contrato C-1", "item fora do contrato")
	_, err = incluir.Execute(a.Ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po1, ItemCode: item, RequestedQty: dez(1), UnitPrice: dez(1), WarehouseID: &almox, ContractCode: &c2})
	recusa(err, "não está ativo", "contrato encerrado")
	poOutro := pedido(a.Ctx, outro)
	_, err = incluir.Execute(a.Ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: poOutro, ItemCode: item, RequestedQty: dez(1), UnitPrice: dez(1), WarehouseID: &almox, ContractCode: &c1})
	recusa(err, "é do fornecedor", "pedido de outro fornecedor")

	if out, err := aprovar.Execute(a.Ctx, po1); err != nil || !out.Approved {
		t.Fatalf("aprovar dentro do saldo: %+v %v", out, err)
	}
	saldo := func() (comprometido, restante decimal.Decimal) {
		t.Helper()
		c, err := proc.GetSupplierContract(a.Ctx, c1)
		if err != nil {
			t.Fatal(err)
		}
		return c.Items[0].CommittedQty, c.Items[0].RemainingQty
	}
	if com, rest := saldo(); !com.Equal(dez(60)) || !rest.Equal(dez(40)) {
		t.Fatalf("depois do pedido de 60: comprometido %s, saldo %s", com, rest)
	}

	// Segundo pedido de 50 passa do saldo de 40.
	po2 := pedido(a.Ctx, forn)
	if _, err := incluir.Execute(a.Ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po2, ItemCode: item, RequestedQty: dez(50), WarehouseID: &almox, ContractCode: &c1}); err != nil {
		t.Fatal(err)
	}
	_, err = aprovar.Execute(a.Ctx, po2)
	recusa(err, "passa do saldo do contrato C-1", "aprovar além do saldo")
	// Trocar o fornecedor do pedido com linha de contrato.
	_, err = alterar.Execute(a.Ctx, request.UpdatePurchaseOrderDTO{Code: po2, SupplierCode: &outro})
	recusa(err, "tire o contrato das linhas", "trocar o fornecedor")

	// Consumo manual conta o que está em pedidos.
	_, err = proc.ConsumeSupplierContract(a.Ctx, c1, request.ConsumeSupplierContractDTO{ItemCode: item, Quantity: dez(41)})
	recusa(err, "passa do saldo", "consumo além do saldo")
	if _, err := proc.ConsumeSupplierContract(a.Ctx, c1, request.ConsumeSupplierContractDTO{ItemCode: item, Quantity: dez(40)}); err != nil {
		t.Fatal(err)
	}
	if _, rest := saldo(); !rest.IsZero() {
		t.Fatalf("saldo depois do consumo: %s", rest)
	}

	// Suspenso: a linha nova não aponta para ele.
	if _, err := proc.UpdateSupplierContractStatus(a.Ctx, c1, request.UpdateSupplierContractStatusDTO{Status: "SUSPENDED"}); err != nil {
		t.Fatal(err)
	}
	po3 := pedido(a.Ctx, forn)
	_, err = incluir.Execute(a.Ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po3, ItemCode: item, RequestedQty: dez(1), WarehouseID: &almox, ContractCode: &c1})
	recusa(err, "não está ativo (situação: suspenso)", "contrato suspenso")

	// Contrato suspenso (ou vencido) não prende o pedido já aprovado: eliminar
	// o saldo da linha não mexe no contrato nem no item e tem de passar.
	eliminar := &purchase_order_uc.CancelPurchaseOrderItemUseCase{Repo: repo, Auth: auth}
	if _, err := eliminar.Execute(a.Ctx, request.CancelPurchaseOrderItemDTO{PurchaseOrderCode: po1, ItemLineCode: l1.Code, Motivo: "contrato suspenso"}); err != nil {
		t.Fatalf("eliminar o saldo da linha do contrato suspenso: %v", err)
	}

	// ── Empresa B ──
	if _, err := proc.GetSupplierContract(b.Ctx, c1); err == nil {
		t.Fatal("empresa B leu o contrato da A")
	}
	if l, _ := proc.ListSupplierContracts(b.Ctx, 0, ""); len(l) != 0 {
		t.Fatalf("empresa B listou contratos da A: %d", len(l))
	}
	_, err = proc.UpdateSupplierContractStatus(b.Ctx, c1, request.UpdateSupplierContractStatusDTO{Status: "ACTIVE"})
	recusa(err, "não encontrado", "empresa B mudou a situação")
	itemB := testutil.UniqueCode()
	testutil.SeedItem(t, pool, b.Ctx, itemB, uid)
	testutil.FonteDeSuprimento(t, pool, itemB, deB)
	poB := pedido(b.Ctx, deB)
	_, err = incluir.Execute(b.Ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: poB, ItemCode: itemB, RequestedQty: dez(1), UnitPrice: dez(1), WarehouseID: &almoxB, ContractCode: &c1})
	recusa(err, "não existe nesta empresa", "empresa B usou o contrato da A")
}
