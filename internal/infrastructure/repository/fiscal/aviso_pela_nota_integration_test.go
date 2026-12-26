//go:build integration

package fiscal_test

import (
	"context"
	"testing"
	"time"

	fiscalrepo "github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A NF-e do fornecedor é a fonte concreta do aviso de recebimento: a nota
// importada com linhas de pedido abre o aviso previsto (quantidades da nota,
// na unidade do pedido, pela linha citada); importar de novo não duplica; um
// aviso aberto à mão para o mesmo pedido, ainda sem nota, é reaproveitado; a
// nota cancelada antes de chegar cancela o aviso. A empresa B não abre aviso
// com a nota da A.
func TestAvisoDeRecebimentoPelaNotaDoFornecedor(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM receiving_notice_items WHERE notice_id IN (SELECT id FROM receiving_notices WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM receiving_notices WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM fiscal_entries WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	forn := testutil.UniqueCode() % 1_000_000
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F AVISO','27785001000145',$2,$3)`, forn, uid, a.ID)
	x, y := testutil.UniqueCode(), testutil.UniqueCode()
	for _, i := range []int64{x, y} {
		testutil.SeedItem(t, pool, a.Ctx, i, uid)
		testutil.FonteDeSuprimento(t, pool, i, forn)
	}
	pedido := func() (int64, int64, int64) {
		var po, lx, ly int64
		if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
			testutil.UniqueCode()%1_000_000, a.Code, forn, uid).Scan(&po); err != nil {
			t.Fatal(err)
		}
		// X em caixas de 10 (100 un internas = 10 cx); Y na mesma unidade.
		if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,internal_qty,received_qty,unit_price,total_price,status)
			VALUES($1,1,$2,10,100,0,50,500,'OPEN') RETURNING code`, po, x).Scan(&lx); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,received_qty,unit_price,total_price,status)
			VALUES($1,2,$2,30,0,2,60,'OPEN') RETURNING code`, po, y).Scan(&ly); err != nil {
			t.Fatal(err)
		}
		return po, lx, ly
	}
	nota := func(chave string, linhas map[int64]int64) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,valor_produtos,valor_total,status,stock_status,created_by,enterprise_id,supplier_code,chave_acesso)
			VALUES(4471,'1',$1::date,$1::date,'27785001000145','F AVISO',100,100,'PENDING','PENDENTE',$2,$3,$4,$5) RETURNING id`, time.Now(), uid, a.ID, forn, chave).Scan(&id); err != nil {
			t.Fatal(err)
		}
		seq := 1
		for linha, qtdEstoque := range linhas {
			testutil.Exec(t, pool, `INSERT INTO fiscal_entry_items(fiscal_entry_id,sequence,item_code,description,quantity,unit_price,total_price,cfop,uom,fator_conversao,quantidade_estoque,movimenta_estoque,purchase_order_item_code)
				SELECT $1,$2,item_code,'PECA',$3,1,$3,'1102','UN',1,$3,TRUE,code FROM purchase_order_items WHERE code=$4`, id, seq, qtdEstoque, linha)
			seq++
		}
		return id
	}
	repo := fiscalpg.NewFiscalRepositoryPG(pool).(interface {
		AbrirAvisoDaNota(context.Context, int64) (*fiscalrepo.AvisoDaNota, error)
		CancelarEntrada(context.Context, fiscalrepo.CancelamentoEntrada) (*fiscalrepo.ResultadoCancelamento, error)
	})
	esperado := func(aviso, linha int64) string {
		var s string
		_ = pool.QueryRow(bg, `SELECT expected_qty::numeric(12,0)::text FROM receiving_notice_items WHERE notice_id=$1 AND purchase_order_item_code=$2`, aviso, linha).Scan(&s)
		return s
	}
	situacao := func(aviso int64) string {
		var s string
		_ = pool.QueryRow(bg, `SELECT status||'/'||origem||'/'||COALESCE(invoice_number,'') FROM receiving_notices WHERE id=$1`, aviso).Scan(&s)
		return s
	}

	// 1. A nota de 50 un de X (5 cx) e 12 de Y abre o aviso previsto do pedido.
	po1, lx1, ly1 := pedido()
	n1 := nota("35261227785001000145550010000044711000044711", map[int64]int64{lx1: 50, ly1: 12})
	if _, err := repo.AbrirAvisoDaNota(b.Ctx, n1); err == nil {
		t.Fatal("a empresa B abriu aviso com a nota da A")
	}
	av, err := repo.AbrirAvisoDaNota(a.Ctx, n1)
	if err != nil || av == nil {
		t.Fatalf("aviso pela nota: %+v %v", av, err)
	}
	if !av.Novo || situacao(av.ID) != "SCHEDULED/NFE/4471" || esperado(av.ID, lx1) != "5" || esperado(av.ID, ly1) != "12" {
		t.Fatalf("aviso aberto: %+v %s, X %s (quer 5), Y %s (quer 12)", av, situacao(av.ID), esperado(av.ID, lx1), esperado(av.ID, ly1))
	}
	var poDoAviso int64
	if err := pool.QueryRow(bg, `SELECT purchase_order_code FROM receiving_notices WHERE id=$1`, av.ID).Scan(&poDoAviso); err != nil || poDoAviso != po1 {
		t.Fatalf("pedido do aviso: %d %v", poDoAviso, err)
	}

	// 2. De novo: o mesmo aviso, sem duplicar.
	av2, err := repo.AbrirAvisoDaNota(a.Ctx, n1)
	if err != nil || av2 == nil || av2.ID != av.ID || av2.Novo {
		t.Fatalf("reabrir: %+v %v", av2, err)
	}

	// 3. Aviso aberto à mão para o pedido, sem nota: a nota se junta a ele.
	po2, lx2, _ := pedido()
	var manual int64
	if err := pool.QueryRow(bg, `INSERT INTO receiving_notices(enterprise_code,supplier_code,purchase_order_code,status,blocked,created_by)
		VALUES($1,$2,$3,'SCHEDULED',FALSE,$4) RETURNING id`, a.Code, forn, po2, uid).Scan(&manual); err != nil {
		t.Fatal(err)
	}
	n2 := nota("35261227785001000145550010000044721000044721", map[int64]int64{lx2: 100})
	av3, err := repo.AbrirAvisoDaNota(a.Ctx, n2)
	if err != nil || av3 == nil || av3.ID != manual || esperado(manual, lx2) != "10" {
		t.Fatalf("juntar ao aviso manual: %+v %v, X %s", av3, err, esperado(manual, lx2))
	}

	// 4. Nota sem linha de pedido não abre aviso.
	var semPedido int64
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,valor_produtos,valor_total,status,stock_status,created_by,enterprise_id,supplier_code)
		VALUES(9,'1',$1::date,$1::date,'27785001000145','F AVISO',1,1,'PENDING','PENDENTE',$2,$3,$4) RETURNING id`, time.Now(), uid, a.ID, forn).Scan(&semPedido); err != nil {
		t.Fatal(err)
	}
	if av4, err := repo.AbrirAvisoDaNota(a.Ctx, semPedido); err != nil || av4 != nil {
		t.Fatalf("nota sem pedido: %+v %v", av4, err)
	}

	// 5. A nota cancelada antes de a mercadoria chegar cancela o aviso dela.
	if _, err := repo.CancelarEntrada(a.Ctx, fiscalrepo.CancelamentoEntrada{EntryID: n1, UserID: uid, Motivo: "teste"}); err != nil {
		t.Fatal(err)
	}
	if s := situacao(av.ID); s != "CANCELLED/NFE/4471" {
		t.Fatalf("aviso da nota cancelada: %s", s)
	}
}
