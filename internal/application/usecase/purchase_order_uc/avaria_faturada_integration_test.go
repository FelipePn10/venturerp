//go:build integration

package purchase_order_uc_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	fiscalrepo "github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	stockrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A doca recusou o avariado e o fornecedor faturou a entrega inteira: o
// avariado faturado é da empresa, mas não é estoque utilizável. Na aprovação
// da nota ele entra no almoxarifado de rejeição da empresa (nunca no de outra),
// não conta como recebido (o pedido fica com o saldo para a reposição) nem
// volta para a fila da doca. Sem almoxarifado de rejeição a nota é barrada.
// O cancelamento da nota tira o avariado da rejeição; a devolução ao
// fornecedor sai da rejeição, não do estoque bom. Na nota que veio antes da
// doca, o avariado que a conferência retira vai para a rejeição.
func TestAvariaFaturadaVaiParaARejeicao(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM receiving_divergences WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM conferencias_da_doca WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM notification_outbox WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM purchase_receipt_lines WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM fiscal_entries WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM stock_movements WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM stock_balances WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	forn := testutil.UniqueCode() % 1_000_000
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,person_type,document_type,document_number,created_by,enterprise_id,register_date)
		VALUES($1,'F AVARIA','JURIDICA','CNPJ','27785001000145',$2,$3,$4::date)`, forn, uid, a.ID, time.Now())
	x, y := testutil.UniqueCode(), testutil.UniqueCode()
	for _, i := range []int64{x, y} {
		testutil.SeedItem(t, pool, a.Ctx, i, uid)
		testutil.FonteDeSuprimento(t, pool, i, forn)
	}
	testutil.Exec(t, pool, `UPDATE items SET business_code=$1 WHERE code=$2`, fmt.Sprintf("AV-%d", x%100000), x)
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	rejeicao := func(e testutil.Empresa) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO warehouse(code,description,created_by,location,type,disposition,reservations_allowed,enterprise_id)
			VALUES($1,'REJEICAO',$2,'REJEICAO','NORMAL',false,false,$3) RETURNING id`, "R-"+uuid.NewString()[:10], uid, e.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM warehouse WHERE id=$1`, id) })
		return id
	}
	rejB := rejeicao(b) // a da empresa B nunca serve para a A

	var pedido, lx, ly int64
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
		forn, a.Code, forn, uid).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	for i, l := range []struct {
		item int64
		out  *int64
	}{{x, &lx}, {y, &ly}} {
		if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,received_qty,unit_price,total_price,status,warehouse_id)
			VALUES($1,$2,$3,50,0,5,250,'OPEN',$4) RETURNING code`, pedido, i+1, l.item, almox).Scan(l.out); err != nil {
			t.Fatal(err)
		}
	}
	fiscal := fiscalpg.NewFiscalRepositoryPG(pool).(interface {
		AprovarEntrada(context.Context, fiscalrepo.AprovacaoEntrada) (*fiscalrepo.ResultadoAprovacao, error)
		CancelarEntrada(context.Context, fiscalrepo.CancelamentoEntrada) (*fiscalrepo.ResultadoCancelamento, error)
		EfetivarDevolucao(context.Context, fiscalrepo.EfetivacaoDevolucao) (*fiscalrepo.ResultadoDevolucao, error)
	})
	var notaID, notaItem int64
	nota := func(numero, item, linha, qtd int64) error {
		if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,valor_produtos,valor_total,status,stock_status,created_by,enterprise_id)
			VALUES($1,'1',$2::date,$2::date,'27785001000145','F AVARIA',$3,$3,'PENDING','PENDENTE',$4,$5) RETURNING id`, numero, time.Now(), qtd*5, uid, a.ID).Scan(&notaID); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO fiscal_entry_items(fiscal_entry_id,sequence,item_code,description,quantity,unit_price,total_price,cfop,uom,fator_conversao,quantidade_estoque,movimenta_estoque,warehouse_id,purchase_order_item_code)
			VALUES($1,1,$2,'PECA',$3,5,$4,'1102','UN',1,$3,TRUE,$5,$6) RETURNING id`, notaID, item, qtd, qtd*5, almox, linha).Scan(&notaItem); err != nil {
			t.Fatal(err)
		}
		_, err := fiscal.AprovarEntrada(a.Ctx, fiscalrepo.AprovacaoEntrada{EntryID: notaID, UserID: uid, Movimentos: []fiscalrepo.MovimentoEntrada{{
			ItemID: notaItem, ItemCode: item, WarehouseID: almox, Quantidade: decimal.NewFromInt(qtd), CustoTotal: decimal.NewFromInt(qtd * 5),
			MovimentaEstoque: true, PurchaseOrderItemCode: &linha, FatorPedido: decimal.NewFromInt(1)}}})
		return err
	}
	estoque := func(item, wh int64) string {
		var s string
		if err := pool.QueryRow(bg, `SELECT COALESCE(SUM(CASE WHEN movement_type='IN' THEN quantity ELSE -quantity END),0)::numeric(12,0)::text
			FROM stock_movements WHERE enterprise_id=$1 AND item_code=$2 AND warehouse_id=$3`, a.ID, item, wh).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	linha := func(code int64) string {
		var s string
		if err := pool.QueryRow(bg, `SELECT received_qty::numeric(12,0)::text||'/'||conferred_qty::numeric(12,0)::text||'/'||invoiced_qty::numeric(12,0)::text
			FROM purchase_order_items WHERE code=$1`, code).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	auth := authReceber{authCompleto{authCompras{uid: uid}}}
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
	d := decimal.NewFromInt
	conferencia := func(l, esperado, chegou, avariado int64) {
		t.Helper()
		k := uuid.NewString()
		if _, err := conferir.Execute(a.Ctx, request.ConferenciaDoRecebimentoDTO{PurchaseOrderCode: pedido, Key: &k, Lines: []request.ConferenciaDaLinhaDTO{
			{PurchaseOrderItemCode: l, ExpectedQty: d(esperado), ArrivedQty: d(chegou), DamagedQty: d(avariado), WarehouseID: almox}}}); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Chegaram 50, 4 avariados: entram 46.
	conferencia(lx, 50, 50, 4)
	if got := linha(lx); got != "46/46/0" || estoque(x, almox) != "46" {
		t.Fatalf("depois da doca: linha %s, estoque %s", got, estoque(x, almox))
	}

	// 2. A nota das 50 sem almoxarifado de rejeição na empresa A é barrada (o da B não serve).
	if err := nota(9101, x, lx, 50); err == nil || !strings.Contains(err.Error(), "rejeição") || !strings.Contains(err.Error(), fmt.Sprintf("item AV-%d", x%100000)) {
		t.Fatalf("sem almoxarifado de rejeição a nota devia ser barrada: %v", err)
	}
	if got := linha(lx); got != "46/46/0" || estoque(x, almox) != "46" || estoque(x, rejB) != "0" {
		t.Fatalf("a nota barrada mexeu: linha %s, estoque %s, rejeição B %s", got, estoque(x, almox), estoque(x, rejB))
	}

	// 3. Com a rejeição da A, as 4 avariadas entram nela; o estoque bom fica em 46.
	rejA := rejeicao(a)
	if err := nota(9102, x, lx, 50); err != nil {
		t.Fatal(err)
	}
	if got := linha(lx); got != "46/46/50" || estoque(x, almox) != "46" || estoque(x, rejA) != "4" {
		t.Fatalf("depois da nota: linha %s, estoque %s, rejeição %s (quer 46/46/50, 46, 4)", got, estoque(x, almox), estoque(x, rejA))
	}
	if s := mustSituacao(t, repo, a.Ctx, pedido)[lx]; !s.PelaNota.IsZero() || !s.Saldo.Equal(d(4)) {
		t.Fatalf("o avariado faturado voltou para a doca: %+v (quer 0 pela nota, 4 de saldo para a reposição)", s)
	}

	// 4. Cancelar a nota tira as 4 da rejeição e devolve a linha como estava.
	if _, err := fiscal.CancelarEntrada(a.Ctx, fiscalrepo.CancelamentoEntrada{EntryID: notaID, UserID: uid, Motivo: "teste"}); err != nil {
		t.Fatal(err)
	}
	if got := linha(lx); got != "46/46/0" || estoque(x, almox) != "46" || estoque(x, rejA) != "0" {
		t.Fatalf("depois do cancelamento: linha %s, estoque %s, rejeição %s", got, estoque(x, almox), estoque(x, rejA))
	}

	// 5. A nota de novo: rejeição outra vez (o avariado não conta duas vezes).
	if err := nota(9103, x, lx, 50); err != nil {
		t.Fatal(err)
	}
	if estoque(x, rejA) != "4" || estoque(x, almox) != "46" {
		t.Fatalf("a nota reaprovada: estoque %s, rejeição %s", estoque(x, almox), estoque(x, rejA))
	}

	// 6. A devolução das 4 sai da rejeição, não do estoque bom.
	if _, err := fiscal.EfetivarDevolucao(a.Ctx, fiscalrepo.EfetivacaoDevolucao{ExitID: testutil.UniqueCode(), EntryID: notaID, NumeroNF: 1, Data: time.Now(), UserID: uid,
		Saidas: []fiscalrepo.SaidaDevolucao{{FiscalEntryItemID: notaItem, ItemCode: x, WarehouseID: almox, Quantidade: d(4)}}}); err != nil {
		t.Fatal(err)
	}
	if estoque(x, rejA) != "0" || estoque(x, almox) != "46" {
		t.Fatalf("a devolução: estoque %s (quer 46), rejeição %s (quer 0)", estoque(x, almox), estoque(x, rejA))
	}

	// 7. Nota antes da doca (40) e 3 avariadas na conferência: as 3 vão para a rejeição.
	if err := nota(9104, y, ly, 40); err != nil {
		t.Fatal(err)
	}
	conferencia(ly, 40, 40, 3)
	if got := linha(ly); got != "37/37/40" || estoque(y, almox) != "37" || estoque(y, rejA) != "3" {
		t.Fatalf("nota antes da doca: linha %s, estoque %s, rejeição %s (quer 37/37/40, 37, 3)", got, estoque(y, almox), estoque(y, rejA))
	}
	var rejeitada string
	if err := pool.QueryRow(bg, `SELECT qtd_rejeitada::numeric(12,0)::text FROM fiscal_entry_items WHERE id=$1`, notaItem).Scan(&rejeitada); err != nil || rejeitada != "3" {
		t.Fatalf("a linha da nota devia registrar 3 rejeitadas: %s %v", rejeitada, err)
	}
}
