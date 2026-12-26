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
	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	stockrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A nota de entrada foi aprovada antes de a doca conferir: o estoque já recebeu
// o que a nota diz. A conferência depois da nota confirma o que chegou bom
// (sem lançar de novo) e tira do estoque o que a nota lançou e não chegou bom;
// o pedido continua aparecendo para conferir enquanto houver lançado pela nota
// sem conferência. Com o parâmetro da empresa ligado, a nota só é aprovada
// depois da conferência. A mesma conferência (mesma chave) não grava duas
// vezes, e a empresa B não confere o pedido da A.
func TestConferenciaDepoisDaNota(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM procurement_parameters WHERE enterprise_code=$1 AND domain='NF_ENTRY'`, e.Code)
			pool.Exec(bg, `DELETE FROM conferencia_arquivos WHERE enterprise_id=$1`, e.ID)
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
		VALUES($1,'F NOTA','JURIDICA','CNPJ','27785001000145',$2,$3,$4::date)`, forn, uid, a.ID, time.Now())
	x, y := testutil.UniqueCode(), testutil.UniqueCode()
	for _, i := range []int64{x, y} {
		testutil.SeedItem(t, pool, a.Ctx, i, uid)
		testutil.FonteDeSuprimento(t, pool, i, forn)
	}
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	almoxB := testutil.NovoAlmoxarifado(t, pool, b.ID)
	var rejeicao int64
	if err := pool.QueryRow(bg, `INSERT INTO warehouse(code,description,created_by,location,type,disposition,reservations_allowed,enterprise_id)
		VALUES($1,'REJEICAO',$2,'REJEICAO','NORMAL',false,false,$3) RETURNING id`, "R-"+uuid.NewString()[:10], uid, a.ID).Scan(&rejeicao); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM warehouse WHERE id=$1`, rejeicao) })
	arquivo := func(e testutil.Empresa, nome string) string {
		var id string
		if err := pool.QueryRow(bg, `INSERT INTO arquivos(enterprise_id,nome,tipo_conteudo,formato,tamanho,sha256,created_by)
			VALUES($1,$2,'image/jpeg','IMAGEM',10,$3,$4) RETURNING id::text`, e.ID, nome, strings.Repeat("cd", 32), uid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	foto, laudo, fotoB := arquivo(a, "avaria.jpg"), arquivo(a, "laudo.pdf"), arquivo(b, "outra.jpg")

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
			VALUES($1,$2,$3,100,0,5,500,'OPEN',$4) RETURNING code`, pedido, i+1, l.item, almox).Scan(l.out); err != nil {
			t.Fatal(err)
		}
	}
	fiscal := fiscalpg.NewFiscalRepositoryPG(pool).(interface {
		AprovarEntrada(context.Context, fiscalrepo.AprovacaoEntrada) (*fiscalrepo.ResultadoAprovacao, error)
		CancelarEntrada(context.Context, fiscalrepo.CancelamentoEntrada) (*fiscalrepo.ResultadoCancelamento, error)
	})
	var ultimaNota int64
	nota := func(numero, item, linha int64, qtd int64) error {
		var id, idLinha int64
		if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,valor_produtos,valor_total,status,stock_status,created_by,enterprise_id)
			VALUES($1,'1',$2::date,$2::date,'27785001000145','F NOTA',$3,$3,'PENDING','PENDENTE',$4,$5) RETURNING id`, numero, time.Now(), qtd*5, uid, a.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO fiscal_entry_items(fiscal_entry_id,sequence,item_code,description,quantity,unit_price,total_price,cfop,uom,fator_conversao,quantidade_estoque,movimenta_estoque,warehouse_id,purchase_order_item_code)
			VALUES($1,1,$2,'PECA',$3,5,$4,'1102','UN',1,$3,TRUE,$5,$6) RETURNING id`, id, item, qtd, qtd*5, almox, linha).Scan(&idLinha); err != nil {
			t.Fatal(err)
		}
		ultimaNota = id
		_, err := fiscal.AprovarEntrada(a.Ctx, fiscalrepo.AprovacaoEntrada{EntryID: id, UserID: uid, Movimentos: []fiscalrepo.MovimentoEntrada{{
			ItemID: idLinha, ItemCode: item, WarehouseID: almox, Quantidade: decimal.NewFromInt(qtd), CustoTotal: decimal.NewFromInt(qtd * 5),
			MovimentaEstoque: true, PurchaseOrderItemCode: &linha, FatorPedido: decimal.NewFromInt(1)}}})
		return err
	}
	estoque := func(item int64) string {
		var s string
		if err := pool.QueryRow(bg, `SELECT COALESCE(SUM(CASE WHEN movement_type='IN' THEN quantity ELSE -quantity END),0)::numeric(12,0)::text
			FROM stock_movements WHERE enterprise_id=$1 AND item_code=$2 AND warehouse_id=$3`, a.ID, item, almox).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	linha := func(code int64) string {
		var s string
		if err := pool.QueryRow(bg, `SELECT received_qty::numeric(12,0)::text||'/'||conferred_qty::numeric(12,0)::text||'/'||status FROM purchase_order_items WHERE code=$1`, code).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	// 1. A nota de 100 do item X é aprovada antes da doca.
	if err := nota(7001, x, lx, 100); err != nil {
		t.Fatal(err)
	}
	nota7001 := ultimaNota
	// A nota que fatura a linha inteira não é "acima do saldo": a aprovação
	// soma a própria nota no faturado e não pode acusá-la como excesso.
	var divergencias, alertas int
	if err := pool.QueryRow(bg, `SELECT (SELECT count(*) FROM fiscal_entry_divergences WHERE fiscal_entry_id=$1 AND divergence_type='QUANTIDADE' AND state='ABERTO'),
		(SELECT count(*) FROM notification_outbox o JOIN fiscal_entry_items i ON o.aggregate_internal_id = i.id::text
		  WHERE i.fiscal_entry_id=$1 AND o.event_key='FISCAL_NFE_ENTRADA_DIVERGENCIA_QUANTIDADE')`, nota7001).Scan(&divergencias, &alertas); err != nil {
		t.Fatal(err)
	}
	if divergencias != 0 || alertas != 0 {
		t.Fatalf("a nota que fatura o saldo exato ficou com %d divergência(s) de quantidade e %d alerta(s)", divergencias, alertas)
	}
	if got := linha(lx); got != "100/0/RECEIVED" || estoque(x) != "100" {
		t.Fatalf("depois da nota: linha %s, estoque %s (quer 100/0/RECEIVED e 100)", got, estoque(x))
	}
	// O pedido continua na lista para conferir.
	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	sit, err := repo.SituacaoParaConferir(a.Ctx, pedido)
	if err != nil {
		t.Fatal(err)
	}
	if s := sit[lx]; !s.PelaNota.Equal(decimal.NewFromInt(100)) || !s.Saldo.IsZero() {
		t.Fatalf("situação da linha X: %+v (quer 100 pela nota, saldo 0)", s)
	}
	abertos, err := repo.PedidosParaConferir(a.Ctx, &forn)
	if err != nil {
		t.Fatal(err)
	}
	if len(abertos) != 1 || abertos[0].Code != pedido || abertos[0].SupplierCode != forn {
		t.Fatalf("pedidos para conferir: %v (quer só %d)", abertos, pedido)
	}

	auth := authReceber{authCompleto{authCompras{uid: uid}}}
	// As linhas que a VAVR0200 mostra: a empresa B não vê as linhas do pedido da A.
	paraConferir := &purchase_order_uc.PedidosParaConferirUseCase{Repo: repo, Auth: auth}
	if ls, err := paraConferir.Linhas(a.Ctx, pedido); err != nil || len(ls) == 0 {
		t.Fatalf("linhas para conferir: %v %v", ls, err)
	}
	if ls, _ := paraConferir.Linhas(b.Ctx, pedido); len(ls) != 0 {
		t.Fatalf("a empresa B viu %d linhas do pedido da A", len(ls))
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
	dez := decimal.NewFromInt
	chave := uuid.NewString()
	dto := func(wh int64) request.ConferenciaDoRecebimentoDTO {
		return request.ConferenciaDoRecebimentoDTO{PurchaseOrderCode: pedido, Key: &chave, Lines: []request.ConferenciaDaLinhaDTO{
			{PurchaseOrderItemCode: lx, ExpectedQty: dez(100), ArrivedQty: dez(90), DamagedQty: dez(5), WarehouseID: wh,
				Files: []request.ArquivoDaConferenciaDTO{{ArquivoID: foto, Tipo: "FOTO"}, {ArquivoID: laudo, Tipo: "LAUDO"}}}}}
	}

	// A empresa B não confere o pedido da A.
	if _, err := conferir.Execute(b.Ctx, dto(almoxB)); err == nil {
		t.Fatal("a empresa B conferiu o pedido da A")
	}
	// "Esperado" acima do que a nota lançou é recusado (inventaria falta).
	errado := dto(almox)
	errado.Lines[0].ExpectedQty = dez(101)
	if _, err := conferir.Execute(a.Ctx, errado); err == nil || !strings.Contains(err.Error(), "falta chegar") {
		t.Fatalf("esperado acima do lançado: %v", err)
	}

	// A foto de outra empresa é recusada e nada fica gravado.
	alheia := dto(almox)
	alheia.Lines[0].Files = []request.ArquivoDaConferenciaDTO{{ArquivoID: fotoB, Tipo: "FOTO"}}
	if _, err := conferir.Execute(a.Ctx, alheia); err == nil || !strings.Contains(err.Error(), "arquivo") {
		t.Fatalf("usou a foto da empresa B: %v", err)
	}
	if got := linha(lx); got != "100/0/RECEIVED" || estoque(x) != "100" {
		t.Fatalf("a conferência recusada gravou: linha %s, estoque %s", got, estoque(x))
	}

	// 2. Chegaram 90, 5 avariados: confirma 85, saem 15 do estoque.
	r, err := conferir.Execute(a.Ctx, dto(almox))
	if err != nil {
		t.Fatal(err)
	}
	if got := linha(lx); got != "85/85/PARTIAL" || estoque(x) != "85" {
		t.Fatalf("depois da conferência: linha %s, estoque %s (quer 85/85/PARTIAL e 85)", got, estoque(x))
	}
	if r.ConferenciaID == 0 || len(r.Divergencias) != 2 || r.Divergencias[0].ID == 0 {
		t.Fatalf("resposta da conferência: %+v", r)
	}
	var tipos string
	if err := pool.QueryRow(bg, `SELECT string_agg(divergence_type, ',' ORDER BY divergence_type) FROM receiving_divergences WHERE conferencia_id=$1`, r.ConferenciaID).Scan(&tipos); err != nil {
		t.Fatal(err)
	}
	if tipos != "DAMAGE,SHORTAGE" {
		t.Fatalf("divergências da conferência: %s", tipos)
	}
	var saida string
	if err := pool.QueryRow(bg, `SELECT quantity::numeric(12,0)::text||'/'||warehouse_id FROM stock_movements WHERE enterprise_id=$1 AND reference_type='DIVERGENCIA_DOCA' AND reference_code=$2`,
		a.ID, r.ConferenciaID).Scan(&saida); err != nil {
		t.Fatal(err)
	}
	if saida != fmt.Sprintf("15/%d", almox) {
		t.Fatalf("saída do estoque pela divergência: %s", saida)
	}
	// As 5 avariadas que a nota faturou vão para a rejeição (as 10 que faltaram só saem).
	var naRejeicao string
	if err := pool.QueryRow(bg, `SELECT COALESCE(SUM(quantity),0)::numeric(12,0)::text FROM stock_movements
		WHERE enterprise_id=$1 AND warehouse_id=$2 AND movement_type='IN' AND reference_type='DIVERGENCIA_DOCA' AND reference_code=$3`,
		a.ID, rejeicao, r.ConferenciaID).Scan(&naRejeicao); err != nil || naRejeicao != "5" {
		t.Fatalf("avariado na rejeição: %s %v (quer 5)", naRejeicao, err)
	}
	if s := mustSituacao(t, repo, a.Ctx, pedido)[lx]; !s.PelaNota.IsZero() || !s.Saldo.Equal(dez(15)) {
		t.Fatalf("depois da conferência a linha X deve ter 0 pela nota e 15 de saldo: %+v", s)
	}

	var fotos, laudos int
	if err := pool.QueryRow(bg, `SELECT (SELECT count(*) FROM conferencia_arquivos WHERE conferencia_id=$1),
		(SELECT count(*) FROM item_supplier_quality_reports WHERE conferencia_id=$1 AND origem='RECEBIMENTO' AND status='PENDENTE'
		    AND item_code=$2 AND supplier_code=$3 AND purchase_order_code=$4 AND arquivo_id::text=$5)`,
		r.ConferenciaID, x, forn, pedido, laudo).Scan(&fotos, &laudos); err != nil {
		t.Fatal(err)
	}
	if fotos != 2 || laudos != 1 {
		t.Fatalf("arquivos da conferência: %d (quer 2), laudos da entrega: %d (quer 1)", fotos, laudos)
	}
	// O arquivo preso à conferência não é apagado.
	var emUso bool
	if err := pool.QueryRow(bg, `SELECT arquivo_em_uso($1::uuid)`, foto).Scan(&emUso); err != nil || !emUso {
		t.Fatalf("a foto da conferência devia contar como em uso: %v %v", emUso, err)
	}

	// A nota já conferida pela doca não é cancelada (tiraria do estoque o conferido).
	if _, err := fiscal.CancelarEntrada(a.Ctx, fiscalrepo.CancelamentoEntrada{EntryID: nota7001, UserID: uid, Motivo: "teste"}); err == nil || !strings.Contains(err.Error(), "recebimento já conferiu") {
		t.Fatalf("cancelou a nota já conferida: %v", err)
	}

	// 3. O mesmo envio (mesma chave) não grava de novo.
	if _, err := conferir.Execute(a.Ctx, dto(almox)); err == nil || !strings.Contains(err.Error(), "já foi gravada") {
		t.Fatalf("envio repetido: %v", err)
	}
	if got := linha(lx); got != "85/85/PARTIAL" {
		t.Fatalf("envio repetido mudou a linha: %s", got)
	}

	// 4. Com o parâmetro da empresa ligado, a nota antes da doca é barrada...
	testutil.Exec(t, pool, `INSERT INTO procurement_parameters(enterprise_code,domain,param_key,param_value,value_type) VALUES($1,'NF_ENTRY','EXIGE_CONFERENCIA_ANTES_DA_NOTA','true','BOOL')`, a.Code)
	if err := nota(7002, y, ly, 40); err == nil || !strings.Contains(err.Error(), "VAVR0200") {
		t.Fatalf("a nota antes da conferência devia ser barrada: %v", err)
	}
	if got := linha(ly); got != "0/0/OPEN" || estoque(y) != "0" {
		t.Fatalf("a nota barrada mexeu na linha Y: %s, estoque %s", got, estoque(y))
	}
	// ...e passa depois da conferência, sem lançar de novo.
	k2 := uuid.NewString()
	if _, err := conferir.Execute(a.Ctx, request.ConferenciaDoRecebimentoDTO{PurchaseOrderCode: pedido, Key: &k2, Lines: []request.ConferenciaDaLinhaDTO{
		{PurchaseOrderItemCode: ly, ExpectedQty: dez(40), ArrivedQty: dez(40), WarehouseID: almox}}}); err != nil {
		t.Fatal(err)
	}
	if err := nota(7003, y, ly, 40); err != nil {
		t.Fatalf("a nota depois da conferência: %v", err)
	}
	if got := linha(ly); got != "40/40/PARTIAL" || estoque(y) != "40" {
		t.Fatalf("conferência e depois a nota: linha %s, estoque %s (quer 40/40/PARTIAL e 40)", got, estoque(y))
	}
}

func mustSituacao(t *testing.T, repo *purchase_order.PurchaseOrderRepositorySQLC, ctx context.Context, pedido int64) map[int64]poentity.SituacaoDaLinha {
	t.Helper()
	s, err := repo.SituacaoParaConferir(ctx, pedido)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
