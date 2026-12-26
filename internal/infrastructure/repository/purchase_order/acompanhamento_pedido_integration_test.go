//go:build integration

package purchase_order

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O comprador vê, no próprio pedido, tudo o que aconteceu depois do envio: a
// chegada (aviso), o que divergiu e o que se decidiu, a inspeção e a reclamação
// ao fornecedor. Só o do pedido, e só da empresa.
func TestAcompanhamentoDoPedido(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM recuperacoes_fornecedor WHERE enterprise_id=$1`,
				`DELETE FROM receiving_divergences WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM receiving_notices WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
			} {
				_, _ = pool.Exec(bg, q, e.ID)
			}
			if tx, err := pool.Begin(bg); err == nil {
				_, _ = tx.Exec(bg, `ALTER TABLE quality_lot_decisions DISABLE TRIGGER trg_quality_lot_decisions_imutaveis`)
				_, _ = tx.Exec(bg, `DELETE FROM quality_inspection_lots WHERE enterprise_id=$1`, e.ID)
				_, _ = tx.Exec(bg, `ALTER TABLE quality_lot_decisions ENABLE TRIGGER trg_quality_lot_decisions_imutaveis`)
				_ = tx.Commit(bg)
			}
			for _, q := range []string{
				`DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1))`,
				`DELETE FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM suppliers WHERE enterprise_id=$1`,
			} {
				_, _ = pool.Exec(bg, q, e.ID)
			}
		}
	})
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	forn := testutil.UniqueCode() % 1_000_000
	must(`INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F ACOMP','12345678000195',$2,$3)`, forn, uid, a.ID)
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, forn)
	pedido := func() (int64, int64) {
		var po, linha int64
		if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
			testutil.UniqueCode()%1_000_000, a.Code, forn, uid).Scan(&po); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,internal_qty,received_qty,unit_price,total_price,status)
			VALUES($1,1,$2,10,10,10,5,50,'RECEIVED') RETURNING code`, po, item).Scan(&linha); err != nil {
			t.Fatal(err)
		}
		return po, linha
	}
	po, linha := pedido()
	outro, _ := pedido()

	var aviso int64
	if err := pool.QueryRow(bg, `INSERT INTO receiving_notices(enterprise_code,supplier_code,purchase_order_code,status,dock,invoice_number,origem,arrived_at,created_by)
		VALUES($1,$2,$3,'RELEASED','Pátio 1','1234','NFE',NOW(),$4) RETURNING id`, a.Code, forn, po, uid).Scan(&aviso); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO receiving_notices(enterprise_code,supplier_code,purchase_order_code,status,created_by) VALUES($1,$2,$3,'SCHEDULED',$4)`,
		a.Code, forn, outro, uid)
	must(`INSERT INTO receiving_divergences(enterprise_code,notice_id,purchase_order_code,purchase_order_item_code,supplier_code,item_code,divergence_type,expected_qty,actual_qty,resolution,created_by)
		VALUES($1,$2,$3,$4,$5,$6,'SHORTAGE',10,8,'SUPPLIER_DEBIT',$7)`, a.Code, aviso, po, linha, forn, item, uid)
	must(`INSERT INTO receiving_divergences(enterprise_code,purchase_order_code,supplier_code,item_code,divergence_type,expected_qty,actual_qty,created_by)
		VALUES($1,$2,$3,$4,'DAMAGE',1,1,$5)`, a.Code, outro, forn, item, uid)
	var lote int64
	if err := pool.QueryRow(bg, `INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,supplier_code,purchase_order_code,purchase_order_item_code,status)
		VALUES($1,$2,'RECEBIMENTO',$3,8,$4,$5,$6,'DECIDIDO') RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, item, forn, po, linha).Scan(&lote); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO quality_lot_decisions(lot_id,enterprise_id,decisao,qtd_aceita,qtd_rejeitada,tratamento,decided_by) VALUES($1,$2,'PARCIAL',6,2,'DEVOLVER',$3)`, lote, a.ID, uid)
	var reclamacao, numeroReclamacao int64
	if err := pool.QueryRow(bg, `INSERT INTO recuperacoes_fornecedor(enterprise_id,numero,supplier_code,motivo,valor_reclamado,situacao,origem,purchase_order_code,created_by)
		VALUES($1,$2,$3,'falta de 2',10,'RECLAMADA','DOCA',$4,$5) RETURNING id, numero`, a.ID, testutil.UniqueCode()%1_000_000, forn, po, uid).Scan(&reclamacao, &numeroReclamacao); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO recuperacao_divergencias(recuperacao_id,divergence_id) SELECT $1, id FROM receiving_divergences WHERE purchase_order_code=$2`, reclamacao, po)

	c := NewConsultasPG(pool, nil)
	h, err := c.AcompanhamentoDoPedido(a.Ctx, po)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Avisos) != 1 || h.Avisos[0].ID != aviso || h.Avisos[0].Situacao != "RELEASED" || h.Avisos[0].Origem != "NFE" || h.Avisos[0].ChegouEm == nil {
		t.Errorf("avisos = %+v, quer só o aviso %d conferido, pela NF-e, com a chegada", h.Avisos, aviso)
	}
	if len(h.Divergencias) != 1 || h.Divergencias[0].Tipo != "SHORTAGE" || h.Divergencias[0].Resolucao != "SUPPLIER_DEBIT" || h.Divergencias[0].LineCode == nil || *h.Divergencias[0].LineCode != linha {
		t.Errorf("divergências = %+v, quer só a falta debitada da linha %d", h.Divergencias, linha)
	}
	// A divergência levada à reclamação mostra o número e a situação dela.
	if len(h.Divergencias) == 1 && (h.Divergencias[0].Reclamacao == nil || *h.Divergencias[0].Reclamacao != numeroReclamacao || h.Divergencias[0].SituacaoReclamacao != "RECLAMADA") {
		t.Errorf("divergência sem a reclamação %d: %+v", numeroReclamacao, h.Divergencias[0])
	}
	if len(h.Lotes) != 1 || h.Lotes[0].ID != lote || h.Lotes[0].Decisao != "PARCIAL" || !h.Lotes[0].Rejeitada.Equal(h.Lotes[0].Quantidade.Sub(h.Lotes[0].Aceita)) {
		t.Errorf("lotes = %+v, quer o lote %d decidido em parte (6 aceitas, 2 rejeitadas)", h.Lotes, lote)
	}
	if len(h.Reclamacoes) != 1 || h.Reclamacoes[0].Situacao != "RECLAMADA" || !h.Reclamacoes[0].ValorReclamado.Equal(h.Reclamacoes[0].ValorReclamado.Round(2)) {
		t.Errorf("reclamações = %+v", h.Reclamacoes)
	}
	// A outra empresa não lê o acompanhamento do pedido da A.
	if hb, err := c.AcompanhamentoDoPedido(b.Ctx, po); err == nil && (len(hb.Avisos)+len(hb.Divergencias)+len(hb.Lotes)+len(hb.Reclamacoes)) > 0 {
		t.Errorf("empresa B leu o acompanhamento do pedido da A: %+v", hb)
	}
}
