//go:build integration

package purchase_order_uc_test

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/iqf"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	stockrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A conferência da doca (VAVR0200): o conferente escolhe o pedido, anota por
// linha o que chegou e confirma. O que está bom entra no estoque pelo pedido;
// falta, excesso, avaria e item errado viram divergências do IQF; o aviso de
// recebimento guarda o que chegou e fica liberado. Tudo numa transação: se
// uma parte falha, nada fica gravado. A empresa B não confere o pedido da A
// nem usa o aviso de outra empresa.
func TestConferenciaDoRecebimentoNaDoca(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM receiving_divergences WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM receiving_notice_items WHERE notice_id IN (SELECT id FROM receiving_notices WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM receiving_notices WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_receipt_lines WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM stock_movements WHERE reference_type='PURCHASE_ORDER' AND reference_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	forn, fornB := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F DOCA','12345678000195',$2,$3)`, forn, uid, a.ID)
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F DOCA B','11222333000181',$2,$3)`, fornB, uid, b.ID)
	x, y := testutil.UniqueCode(), testutil.UniqueCode()
	for _, i := range []int64{x, y} {
		testutil.SeedItem(t, pool, a.Ctx, i, uid)
		testutil.FonteDeSuprimento(t, pool, i, forn)
	}
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	almoxB := testutil.NovoAlmoxarifado(t, pool, b.ID)

	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	auth := authReceber{authCompleto{authCompras{uid: uid}}}
	po, err := (&purchase_order_uc.CreatePurchaseOrderUseCase{Repo: repo, Auth: auth, Almoxarifados: repo}).Execute(a.Ctx, request.CreatePurchaseOrderDTO{SupplierCode: &forn})
	if err != nil {
		t.Fatal(err)
	}
	incluir := &purchase_order_uc.AddPurchaseOrderItemUseCase{Repo: repo, Auth: auth, Almoxarifados: repo}
	linha := func(item, qtd int64) int64 {
		l, err := incluir.Execute(a.Ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po.Code, ItemCode: item, RequestedQty: decimal.NewFromInt(qtd), UnitPrice: decimal.NewFromInt(2), WarehouseID: &almox})
		if err != nil {
			t.Fatal(err)
		}
		return l.Code
	}
	l1, l2, l3 := linha(x, 10), linha(y, 5), linha(x, 8)
	if _, err := (&purchase_order_uc.ApprovePurchaseOrderUseCase{Repo: repo, Auth: auth}).Execute(a.Ctx, po.Code); err != nil {
		t.Fatal(err)
	}

	proc := &procurement_uc.UseCase{Repo: procurement.New(pool), Auth: auth}
	dez := decimal.NewFromInt
	aviso, err := proc.CreateReceivingNotice(a.Ctx, request.CreateReceivingNoticeDTO{PurchaseOrderCode: &po.Code, Items: []request.ReceivingNoticeItemDTO{
		{PurchaseOrderItemCode: &l1, ItemCode: x, ExpectedQty: dez(10)}, {PurchaseOrderItemCode: &l3, ItemCode: x, ExpectedQty: dez(8)}}})
	if err != nil {
		t.Fatal(err)
	}
	avisoB, err := proc.CreateReceivingNotice(b.Ctx, request.CreateReceivingNoticeDTO{SupplierCode: &fornB})
	if err != nil {
		t.Fatal(err)
	}

	receber := &purchase_order_uc.ReceivePurchaseOrderUseCase{Repo: repo, StockRepo: stockrepo.NewStockRepositorySQLC(pool), Auth: auth, Regras: repo,
		Transacao: func(ctx context.Context, fn func(purchase_order_uc.RecebimentoRepos) error) error {
			tx, err := pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx)
			if err := fn(purchase_order_uc.RecebimentoRepos{Pedidos: purchase_order.NewPurchaseOrderRepositoryTx(tx), Estoque: stockrepo.NewStockRepositoryTx(tx)}); err != nil {
				return err
			}
			return tx.Commit(ctx)
		}}
	conferir := &purchase_order_uc.ConferirRecebimentoUseCase{Receber: receber}
	conferencia := func(avisoID *int64, wh int64) request.ConferenciaDoRecebimentoDTO {
		return request.ConferenciaDoRecebimentoDTO{PurchaseOrderCode: po.Code, NoticeID: avisoID, Lines: []request.ConferenciaDaLinhaDTO{
			{PurchaseOrderItemCode: l1, ExpectedQty: dez(10), ArrivedQty: dez(12), DamagedQty: dez(1), WarehouseID: wh},
			{PurchaseOrderItemCode: l2, ExpectedQty: dez(5), ArrivedQty: dez(5), WrongItem: true, WarehouseID: wh},
			{PurchaseOrderItemCode: l3, ExpectedQty: dez(8), ArrivedQty: dez(6), WarehouseID: wh},
		}}
	}
	contar := func(sql string, args ...any) int {
		var n int
		if err := pool.QueryRow(bg, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	nadaGravado := func(quando string) {
		t.Helper()
		if n := contar(`SELECT count(*) FROM stock_movements WHERE reference_type='PURCHASE_ORDER' AND reference_code=$1`, po.Code); n != 0 {
			t.Fatalf("%s: ficaram %d entradas no estoque", quando, n)
		}
		if n := contar(`SELECT count(*) FROM receiving_divergences WHERE purchase_order_code=$1`, po.Code); n != 0 {
			t.Fatalf("%s: ficaram %d divergências", quando, n)
		}
	}

	// A empresa B não confere o pedido da A.
	if _, err := conferir.Execute(b.Ctx, conferencia(nil, almoxB)); err == nil {
		t.Fatal("a empresa B conferiu o pedido da A")
	}
	nadaGravado("conferência da empresa B")
	// O aviso de outra empresa é recusado DENTRO da transação: a entrada que
	// já tinha sido gravada é desfeita.
	if _, err := conferir.Execute(a.Ctx, conferencia(&avisoB.ID, almox)); err == nil || !strings.Contains(err.Error(), "aviso") {
		t.Fatalf("usou o aviso da empresa B: %v", err)
	}
	nadaGravado("aviso de outra empresa")

	r, err := conferir.Execute(a.Ctx, conferencia(&aviso.ID, almox))
	if err != nil {
		t.Fatal(err)
	}
	if r.Recebimento == nil || len(r.Recebimento.Movements) != 2 {
		t.Fatalf("deviam entrar as linhas 1 e 3: %+v", r.Recebimento)
	}
	recebido := map[int64]string{}
	rows, err := pool.Query(bg, `SELECT code, received_qty::float8::text FROM purchase_order_items WHERE purchase_order_code=$1`, po.Code)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c int64
		var q string
		if err := rows.Scan(&c, &q); err != nil {
			t.Fatal(err)
		}
		recebido[c] = q
	}
	if recebido[l1] != "10" || recebido[l2] != "0" || recebido[l3] != "6" {
		t.Fatalf("recebido por linha: l1=%s l2=%s l3=%s", recebido[l1], recebido[l2], recebido[l3])
	}

	type div struct {
		tipo      string
		linha     int64
		item      int64
		esp, enc  string
		aviso     int64
		afetaIQF  bool
		empresaOK bool
	}
	var divs []div
	rows, err = pool.Query(bg, `SELECT divergence_type, purchase_order_item_code, item_code, expected_qty::float8::text, actual_qty::float8::text,
		COALESCE(notice_id,0), affects_supplier_score, enterprise_code=$2 AND supplier_code=$3 AND created_by=$4
		FROM receiving_divergences WHERE purchase_order_code=$1`, po.Code, a.Code, forn, uid)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var v div
		if err := rows.Scan(&v.tipo, &v.linha, &v.item, &v.esp, &v.enc, &v.aviso, &v.afetaIQF, &v.empresaOK); err != nil {
			t.Fatal(err)
		}
		divs = append(divs, v)
	}
	sort.Slice(divs, func(i, j int) bool { return divs[i].tipo < divs[j].tipo })
	quer := []div{
		{"DAMAGE", l1, x, "12", "1", aviso.ID, true, true},
		{"EXCESS", l1, x, "10", "11", aviso.ID, true, true},
		{"SHORTAGE", l3, x, "8", "6", aviso.ID, true, true},
		{"WRONG_ITEM", l2, y, "5", "5", aviso.ID, true, true},
	}
	if len(divs) != len(quer) {
		t.Fatalf("divergências: %+v", divs)
	}
	for i := range quer {
		if divs[i] != quer[i] {
			t.Fatalf("divergência %d: %+v, queria %+v", i, divs[i], quer[i])
		}
	}

	var situacao string
	if err := pool.QueryRow(bg, `SELECT status FROM receiving_notices WHERE id=$1`, aviso.ID).Scan(&situacao); err != nil || situacao != "RELEASED" {
		t.Fatalf("o aviso devia ficar liberado: %s (%v)", situacao, err)
	}
	if n := contar(`SELECT count(*) FROM receiving_notice_items WHERE notice_id=$1 AND (
		(purchase_order_item_code=$2 AND received_qty=12) OR (purchase_order_item_code=$3 AND received_qty=6))`, aviso.ID, l1, l3); n != 2 {
		t.Fatalf("o aviso devia guardar o que chegou em cada linha (%d)", n)
	}

	// O IQF vê o recebimento e as quatro divergências.
	hoje := time.Now()
	fatos, err := procurement.NewIQF(pool).Recebimentos(a.Ctx, []int64{forn}, hoje.AddDate(0, 0, -2), hoje.AddDate(0, 0, 2))
	if err != nil {
		t.Fatal(err)
	}
	tipos := map[iqf.Tipo]int{}
	for _, f := range fatos {
		tipos[f.Tipo]++
	}
	if tipos[iqf.TipoRecebimento] != 1 || tipos[iqf.TipoDivergencia] != 4 {
		t.Fatalf("o IQF devia ver 1 recebimento e 4 divergências: %v", tipos)
	}

	// Só divergência, sem nada para entrar: grava a divergência e nenhuma entrada.
	r, err = conferir.Execute(a.Ctx, request.ConferenciaDoRecebimentoDTO{PurchaseOrderCode: po.Code, Lines: []request.ConferenciaDaLinhaDTO{
		{PurchaseOrderItemCode: l2, ExpectedQty: dez(5), ArrivedQty: dez(5), WrongItem: true, WarehouseID: almox}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Recebimento != nil || len(r.Divergencias) != 1 {
		t.Fatalf("só a divergência devia ser gravada: %+v", r)
	}
	if n := contar(`SELECT count(*) FROM stock_movements WHERE reference_type='PURCHASE_ORDER' AND reference_code=$1`, po.Code); n != 2 {
		t.Fatalf("a conferência só de divergência não pode lançar estoque (%d entradas)", n)
	}
}
