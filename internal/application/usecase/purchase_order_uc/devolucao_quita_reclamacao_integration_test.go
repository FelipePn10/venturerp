//go:build integration

package purchase_order_uc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/recuperacao_uc"
	fiscalrepo "github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	recpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/recuperacao"
	stockrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O fornecedor ressarce a avaria uma vez só. A devolução de compra do
// material avariado que a reclamação cobra quita a reclamação (forma
// "devolução de compra") sem abater de novo; o débito ou a nota de crédito só
// abatem o que a devolução ainda não cobriu. Se a reclamação já foi ressarcida
// em dinheiro, a devolução do mesmo material não abate o título outra vez.
// Estornar a devolução desfaz a quitação e o desconto.
func TestDevolucaoQuitaAReclamacaoSemRessarcirEmDobro(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM recuperacao_abatimentos WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM recuperacoes_fornecedor WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM fiscal_return_settlements WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM contas_receber WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM fiscal_exits WHERE enterprise_id=$1`, e.ID)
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
	_ = b
	forn := testutil.UniqueCode() % 1_000_000
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,person_type,document_type,document_number,created_by,enterprise_id,register_date)
		VALUES($1,'F DEVOLVE','JURIDICA','CNPJ','27785001000145',$2,$3,$4::date)`, forn, uid, a.ID, time.Now())
	x, y := testutil.UniqueCode(), testutil.UniqueCode()
	for _, i := range []int64{x, y} {
		testutil.SeedItem(t, pool, a.Ctx, i, uid)
		testutil.FonteDeSuprimento(t, pool, i, forn)
	}
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	var rej int64
	if err := pool.QueryRow(bg, `INSERT INTO warehouse(code,description,created_by,location,type,disposition,reservations_allowed,enterprise_id)
		VALUES($1,'REJEICAO',$2,'REJEICAO','NORMAL',false,false,$3) RETURNING id`, "R-"+uuid.NewString()[:10], uid, a.ID).Scan(&rej); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM warehouse WHERE id=$1`, rej) })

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
		EfetivarDevolucao(context.Context, fiscalrepo.EfetivacaoDevolucao) (*fiscalrepo.ResultadoDevolucao, error)
		EstornarDevolucao(context.Context, int64, time.Time) error
		EstornarEstoqueDaSaida(context.Context, int64, uuid.UUID) (int, error)
	})
	d := decimal.NewFromInt
	// nota aprova a nota da linha (50 a R$ 5) e lança o título dela (R$ 250).
	nota := func(numero, item, linha int64) (int64, int64, int64) {
		var notaID, notaItem, titulo int64
		if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,valor_produtos,valor_total,status,stock_status,created_by,enterprise_id,supplier_code)
			VALUES($1,'1',$2::date,$2::date,'27785001000145','F DEVOLVE',250,250,'PENDING','PENDENTE',$3,$4,$5) RETURNING id`, numero, time.Now(), uid, a.ID, forn).Scan(&notaID); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO fiscal_entry_items(fiscal_entry_id,sequence,item_code,description,quantity,unit_price,total_price,cfop,uom,fator_conversao,quantidade_estoque,movimenta_estoque,warehouse_id,purchase_order_item_code)
			VALUES($1,1,$2,'PECA',50,5,250,'1102','UN',1,50,TRUE,$3,$4) RETURNING id`, notaID, item, almox, linha).Scan(&notaItem); err != nil {
			t.Fatal(err)
		}
		if _, err := fiscal.AprovarEntrada(a.Ctx, fiscalrepo.AprovacaoEntrada{EntryID: notaID, UserID: uid, Movimentos: []fiscalrepo.MovimentoEntrada{{
			ItemID: notaItem, ItemCode: item, WarehouseID: almox, Quantidade: d(50), CustoTotal: d(250),
			MovimentaEstoque: true, PurchaseOrderItemCode: &linha, FatorPedido: d(1)}}}); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO contas_pagar(numero_documento,fornecedor_id,purchase_order_id,fiscal_entry_id,data_emissao,data_vencimento,valor_bruto,status,criado_por,enterprise_id,is_active)
			VALUES($1,$2,$3,$4,$5::date,$6::date,250,'PENDENTE',$7,$8,TRUE) RETURNING id`, "NF-"+uuid.NewString()[:6], forn, pedido, notaID,
			time.Now(), time.Now().AddDate(0, 0, 28), uid, a.ID).Scan(&titulo); err != nil {
			t.Fatal(err)
		}
		return notaID, notaItem, titulo
	}
	saida := func(numero int64) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,created_by,enterprise_id)
			VALUES($1,$2::date,'5202','DEVOLUCAO DE COMPRA',$3,$4) RETURNING id`, numero, time.Now(), uid, a.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	desconto := func(titulo int64) string {
		var s string
		if err := pool.QueryRow(bg, `SELECT COALESCE(desconto,0)::numeric(12,2)::text FROM contas_pagar WHERE id=$1`, titulo).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	authPC := authReceber{authCompleto{authCompras{uid: uid}}}
	receber := &purchase_order_uc.ReceivePurchaseOrderUseCase{Repo: repo, StockRepo: stockrepo.NewStockRepositorySQLC(pool), Auth: authPC, Regras: repo,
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
	// conferencia: chegaram 50, avariados voltam como divergência.
	conferencia := func(l, avariado int64) int64 {
		t.Helper()
		k := uuid.NewString()
		r, err := conferir.Execute(a.Ctx, request.ConferenciaDoRecebimentoDTO{PurchaseOrderCode: pedido, Key: &k, Lines: []request.ConferenciaDaLinhaDTO{
			{PurchaseOrderItemCode: l, ExpectedQty: d(50), ArrivedQty: d(50), DamagedQty: d(avariado), WarehouseID: almox}}})
		if err != nil {
			t.Fatal(err)
		}
		return r.Divergencias[0].ID
	}
	rec := &recuperacao_uc.UseCase{Repo: recpg.New(pool), Auth: &auth.AuthService{}}
	hoje := time.Now().Format("2006-01-02")
	ptr := func(s string) *string { return &s }

	// 1. Reclamação da avaria de 4 (R$ 20), depois a devolução das 4: a
	// devolução abate o título uma vez e quita a reclamação.
	divX := conferencia(lx, 4)
	notaX, itemX, tituloX := nota(7101, x, lx)
	rx, err := rec.AbrirDaDoca(a.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{divX}, Exigencia: "DEVOLUCAO_CREDITO"})
	if err != nil {
		t.Fatal(err)
	}
	if !rx.ValorReclamado.Equal(d(20)) {
		t.Fatalf("reclamado %s (quer 20)", rx.ValorReclamado)
	}
	saidaX := saida(8101)
	if _, err := fiscal.EfetivarDevolucao(a.Ctx, fiscalrepo.EfetivacaoDevolucao{ExitID: saidaX, EntryID: notaX, NumeroNF: 8101, Valor: d(20), FornecedorCode: &forn,
		Data: time.Now(), UserID: uid, Saidas: []fiscalrepo.SaidaDevolucao{{FiscalEntryItemID: itemX, ItemCode: x, WarehouseID: almox, Quantidade: d(4)}}}); err != nil {
		t.Fatal(err)
	}
	if got := desconto(tituloX); got != "20.00" {
		t.Fatalf("a devolução abate o título uma vez: desconto %s (quer 20.00)", got)
	}
	r1, err := rec.Obter(a.Ctx, rx.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Situacao != "RECUPERADA" || r1.Forma == nil || *r1.Forma != "DEVOLUCAO" || !r1.ValorRecuperado.Equal(d(20)) {
		t.Fatalf("a devolução devia quitar a reclamação: %s %v %s", r1.Situacao, r1.Forma, r1.ValorRecuperado)
	}
	if _, err := rec.Obter(b.Ctx, rx.ID); err == nil {
		t.Fatal("a empresa B leu a reclamação da A")
	}

	// 2. Estornar a devolução reabre a reclamação e tira o desconto.
	if err := fiscal.EstornarDevolucao(a.Ctx, saidaX, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := fiscal.EstornarEstoqueDaSaida(a.Ctx, saidaX, uid); err != nil {
		t.Fatal(err)
	}
	if got := desconto(tituloX); got != "0.00" {
		t.Fatalf("estorno da devolução: desconto %s (quer 0.00)", got)
	}
	if r2, err := rec.Obter(a.Ctx, rx.ID); err != nil || r2.Situacao != "RECLAMADA" || !r2.ValorRecuperado.IsZero() {
		t.Fatalf("o estorno devia reabrir a reclamação: %+v %v", r2, err)
	}

	// 3. Débito primeiro (R$ 15 da avaria de 3), devolução depois: o título é
	// abatido só pelo débito.
	divY := conferencia(ly, 3)
	notaY, itemY, tituloY := nota(7102, y, ly)
	ry, err := rec.AbrirDaDoca(a.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{divY}, Exigencia: "ABATIMENTO"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Mudar(a.Ctx, ry.ID, recuperacao_uc.MudancaDTO{Situacao: "RECUPERADA", ValorRecuperado: d(15), Forma: ptr("DEBITO"), Documento: ptr("ND 9"), RecuperadoEm: hoje}); err != nil {
		t.Fatal(err)
	}
	if got := desconto(tituloY); got != "15.00" {
		t.Fatalf("débito: desconto %s (quer 15.00)", got)
	}
	res, err := fiscal.EfetivarDevolucao(a.Ctx, fiscalrepo.EfetivacaoDevolucao{ExitID: saida(8102), EntryID: notaY, NumeroNF: 8102, Valor: d(15), FornecedorCode: &forn,
		Data: time.Now(), UserID: uid, Saidas: []fiscalrepo.SaidaDevolucao{{FiscalEntryItemID: itemY, ItemCode: y, WarehouseID: almox, Quantidade: d(3)}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := desconto(tituloY); got != "15.00" || !res.Abatido.IsZero() || res.ContaReceberID != nil {
		t.Fatalf("a devolução do que o débito já ressarciu abateu de novo: desconto %s, abatido %s, crédito %v", got, res.Abatido, res.ContaReceberID)
	}

	// 4. Devolução de parte (2 das 4) e débito do resto: o débito só cabe no que
	// a devolução não cobriu (R$ 10), e passar disso é recusado.
	if _, err := fiscal.EfetivarDevolucao(a.Ctx, fiscalrepo.EfetivacaoDevolucao{ExitID: saida(8103), EntryID: notaX, NumeroNF: 8103, Valor: d(10), FornecedorCode: &forn,
		Data: time.Now(), UserID: uid, Saidas: []fiscalrepo.SaidaDevolucao{{FiscalEntryItemID: itemX, ItemCode: x, WarehouseID: almox, Quantidade: d(2)}}}); err != nil {
		t.Fatal(err)
	}
	if r3, _ := rec.Obter(a.Ctx, rx.ID); r3 == nil || r3.Situacao != "RECLAMADA" {
		t.Fatalf("devolução de parte não quita a reclamação: %+v", r3)
	}
	if _, err := rec.Mudar(a.Ctx, rx.ID, recuperacao_uc.MudancaDTO{Situacao: "RECUPERADA", ValorRecuperado: d(20), Forma: ptr("DEBITO"), RecuperadoEm: hoje}); err == nil ||
		!strings.Contains(err.Error(), "devolução") {
		t.Fatalf("débito acima do que a devolução não cobriu devia ser recusado: %v", err)
	}
	if _, err := rec.Mudar(a.Ctx, rx.ID, recuperacao_uc.MudancaDTO{Situacao: "RECUPERADA", ValorRecuperado: d(10), Forma: ptr("DEBITO"), RecuperadoEm: hoje}); err != nil {
		t.Fatal(err)
	}
	// O débito abate o título em aberto do pedido (qualquer nota dele): no
	// total, 10 da devolução + 10 do débito + os 15 do débito do passo 3.
	var total string
	if err := pool.QueryRow(bg, `SELECT SUM(COALESCE(desconto,0))::numeric(12,2)::text FROM contas_pagar WHERE id IN ($1,$2)`, tituloX, tituloY).Scan(&total); err != nil || total != "35.00" {
		t.Fatalf("devolução de 10 + débito de 10 (+15 do passo 3): desconto total %s (quer 35.00) %v", total, err)
	}
	if r4, _ := rec.Obter(a.Ctx, rx.ID); r4 == nil || !r4.ValorRecuperado.Equal(d(20)) {
		t.Fatalf("o recuperado soma a devolução e o débito: %+v", r4)
	}
}
