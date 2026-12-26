//go:build integration

package notification_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	notificationrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/notification"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	"github.com/jackc/pgx/v5/pgxpool"
)

var eventosDoRecebimento = []string{
	"COMPRAS_PEDIDO_ATRASADO",
	"COMPRAS_RECEBIMENTO_DIVERGENCIA",
	"QUALIDADE_INSPECAO_RECEBIMENTO_PENDENTE",
	"QUALIDADE_LOTE_BLOQUEADO_REPROVADO",
}

func limparRecebimento(pool *pgxpool.Pool, e testutil.Empresa) {
	bg := context.Background()
	for _, q := range []string{
		`DELETE FROM notification_alerts WHERE enterprise_id=$1`,
		`DELETE FROM notification_outbox WHERE enterprise_id=$1`,
		`DELETE FROM enterprise_notification_subscriptions WHERE enterprise_id=$1`,
		`DELETE FROM recuperacoes_fornecedor WHERE enterprise_id=$1`,
		`DELETE FROM receiving_divergences WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
		`DELETE FROM production_order_materials WHERE enterprise_id=$1`,
		`DELETE FROM production_orders WHERE enterprise_id=$1`,
	} {
		_, _ = pool.Exec(bg, q, e.ID)
	}
	// A decisão é imutável: o gatilho fica desligado só dentro da transação.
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

// O comprador fica sabendo do pedido atrasado e da divergência; a qualidade, da
// inspeção parada e do lote reprovado. Cada pendência gera um aviso só, por mais
// que o agendador rode, e se resolve sozinha quando o motivo some. A empresa B
// não recebe nada do que é da A.
func TestAlertasDoRecebimentoParaCompradorEQualidade(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		limparRecebimento(pool, a)
		limparRecebimento(pool, b)
	})
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	hoje := time.Now()
	forn := testutil.UniqueCode() % 1_000_000
	must(`INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F ALERTA','12345678000195',$2,$3)`, forn, uid, a.ID)
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, forn)
	var pedido, atrasada, emDia int64
	if err := pool.QueryRow(ctx, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
		forn, a.Code, forn, uid).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	// Uma linha venceu há 5 dias com saldo; a outra vence daqui a 10.
	if err := pool.QueryRow(ctx, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,internal_qty,received_qty,unit_price,total_price,status,delivery_date)
		VALUES($1,1,$2,10,10,4,5,50,'PARTIAL',$3::date - 5) RETURNING code`, pedido, item, hoje).Scan(&atrasada); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,internal_qty,received_qty,unit_price,total_price,status,delivery_date)
		VALUES($1,2,$2,10,10,0,5,50,'OPEN',$3::date + 10) RETURNING code`, pedido, item, hoje).Scan(&emDia); err != nil {
		t.Fatal(err)
	}
	// A produção precisa do item numa OF liberada: o aviso diz quem espera.
	var of int64
	if err := pool.QueryRow(ctx, `INSERT INTO production_orders(enterprise_id,order_number,item_code,planned_qty,status,created_by)
		VALUES($1,$2,$3,1,'RELEASED',$4) RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, item, uid).Scan(&of); err != nil {
		t.Fatal(err)
	}
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	must(`INSERT INTO production_order_materials(enterprise_id,production_order_id,item_code,quantity,attended_quantity,material_kind,warehouse_id,created_by)
		VALUES($1,$2,$3,8,0,'DEMAND',$4,$5)`, a.ID, of, item, almox, uid)

	var div int64
	if err := pool.QueryRow(ctx, `INSERT INTO receiving_divergences(enterprise_code,purchase_order_code,purchase_order_item_code,supplier_code,item_code,divergence_type,expected_qty,actual_qty,created_by)
		VALUES($1,$2,$3,$4,$5,'SHORTAGE',10,4,$6) RETURNING id`, a.Code, pedido, atrasada, forn, item, uid).Scan(&div); err != nil {
		t.Fatal(err)
	}
	lote := func(criadoHaHoras int) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,supplier_code,purchase_order_code,purchase_order_item_code,created_at)
			VALUES($1,$2,'RECEBIMENTO',$3,6,$4,$5,$6,NOW() - make_interval(hours=>$7)) RETURNING id`,
			a.ID, testutil.UniqueCode()%1_000_000, item, forn, pedido, atrasada, criadoHaHoras).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	parado, recente, reprovado := lote(48), lote(1), lote(30)
	must(`UPDATE quality_inspection_lots SET status='DECIDIDO' WHERE id=$1`, reprovado)
	must(`INSERT INTO quality_lot_decisions(lot_id,enterprise_id,decisao,qtd_rejeitada,tratamento,motivo,decided_by)
		VALUES($1,$2,'REJEITADO',6,'DEVOLVER','trinca',$3)`, reprovado, a.ID, uid)
	var divLote int64
	if err := pool.QueryRow(ctx, `INSERT INTO receiving_divergences(enterprise_code,purchase_order_code,purchase_order_item_code,supplier_code,item_code,divergence_type,expected_qty,actual_qty,quality_lot_id,created_by)
		VALUES($1,$2,$3,$4,$5,'QUALITY',6,0,$6,$7) RETURNING id`, a.Code, pedido, atrasada, forn, item, reprovado, uid).Scan(&divLote); err != nil {
		t.Fatal(err)
	}
	_ = recente
	// Divergência levada a uma reclamação ao fornecedor já está tratada: o
	// comprador não é cobrado de novo. Se o fornecedor recusa a reclamação, a
	// divergência volta a ser pendência do comprador.
	divergenciaReclamada := func(situacao string) int64 {
		t.Helper()
		var d, r int64
		if err := pool.QueryRow(ctx, `INSERT INTO receiving_divergences(enterprise_code,purchase_order_code,purchase_order_item_code,supplier_code,item_code,divergence_type,expected_qty,actual_qty,created_by)
			VALUES($1,$2,$3,$4,$5,'DAMAGE',10,2,$6) RETURNING id`, a.Code, pedido, atrasada, forn, item, uid).Scan(&d); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO recuperacoes_fornecedor(enterprise_id,numero,supplier_code,motivo,valor_reclamado,situacao,resposta,origem,purchase_order_code,created_by)
			VALUES($1,$2,$3,'avaria',10,$4::varchar,CASE WHEN $4::varchar='RECUSADA' THEN 'não reconhece' END,'DOCA',$5,$6) RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, forn, situacao, pedido, uid).Scan(&r); err != nil {
			t.Fatal(err)
		}
		must(`INSERT INTO recuperacao_divergencias(recuperacao_id,divergence_id) VALUES($1,$2)`, r, d)
		return d
	}
	_ = divergenciaReclamada("RECLAMADA")
	divRecusada := divergenciaReclamada("RECUSADA")

	for _, e := range []testutil.Empresa{a, b} {
		for _, ev := range eventosDoRecebimento {
			must(`INSERT INTO enterprise_notification_subscriptions(id,enterprise_id,event_key,event_version,enabled,cadence,thresholds,created_by,created_at,updated_at)
				VALUES(gen_random_uuid(),$1,$2,1,TRUE,'IMEDIATO','{}',$3,NOW(),NOW())`, e.ID, ev, uid)
		}
	}
	repo := notificationrepo.New(pool)
	rodar := func() {
		t.Helper()
		if err := repo.ScheduleOperationalAlerts(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rodar()
	rodar()

	chaves := func(empresa int64, evento string) []string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT deduplication_key FROM notification_outbox WHERE enterprise_id=$1 AND event_key=$2 ORDER BY deduplication_key`, empresa, evento)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var k string
			_ = rows.Scan(&k)
			out = append(out, k)
		}
		return out
	}
	var prazo string
	if err := pool.QueryRow(ctx, `SELECT delivery_date::text FROM purchase_order_items WHERE code=$1`, atrasada).Scan(&prazo); err != nil {
		t.Fatal(err)
	}
	esperado := map[string][]string{
		"COMPRAS_PEDIDO_ATRASADO":                 {fmt.Sprintf("pedido:%d:%s", atrasada, prazo)},
		"COMPRAS_RECEBIMENTO_DIVERGENCIA":         {fmt.Sprintf("divergencia:%d", div), fmt.Sprintf("divergencia:%d", divLote), fmt.Sprintf("divergencia:%d", divRecusada)},
		"QUALIDADE_INSPECAO_RECEBIMENTO_PENDENTE": {fmt.Sprintf("inspecao:%d", parado)},
		"QUALIDADE_LOTE_BLOQUEADO_REPROVADO":      {fmt.Sprintf("lote:%d:reprovado", reprovado)},
	}
	for ev, quer := range esperado {
		got := chaves(a.ID, ev)
		if fmt.Sprint(got) != fmt.Sprint(ordenar(quer)) {
			t.Errorf("%s: avisos %v, quer %v", ev, got, ordenar(quer))
		}
		if k := chaves(b.ID, ev); len(k) != 0 {
			t.Errorf("%s: a empresa B recebeu %v, que é da A", ev, k)
		}
	}
	// O aviso do pedido atrasado diz quem espera o material e quanto falta.
	var ofs, saldo string
	if err := pool.QueryRow(ctx, `SELECT payload->'ordens_esperando'->0->>'of', (payload->>'saldo')::numeric::int::text FROM notification_outbox
		WHERE enterprise_id=$1 AND event_key='COMPRAS_PEDIDO_ATRASADO'`, a.ID).Scan(&ofs, &saldo); err != nil {
		t.Fatal(err)
	}
	if ofs != fmt.Sprint(of) || saldo != "6" {
		t.Errorf("pedido atrasado: OF esperando %q (quer %d), saldo %q (quer 6)", ofs, of, saldo)
	}

	// Os avisos abertos se resolvem quando o motivo some.
	for ev, quer := range esperado {
		for _, k := range quer {
			must(`INSERT INTO notification_alerts(enterprise_id,event_key,aggregate_type,aggregate_internal_id,deduplication_key,severity,summary)
				VALUES($1,$2,'X','0',$3,'ATENCAO','aberto')`, a.ID, ev, k)
		}
	}
	must(`UPDATE purchase_order_items SET received_qty=10,status='RECEIVED' WHERE code=$1`, atrasada)
	must(`UPDATE receiving_divergences SET resolution='SUPPLIER_DEBIT',resolved_at=NOW() WHERE id=$1`, div)
	// A reprovação da inspeção vai para a reclamação ao fornecedor: a
	// divergência e o lote reprovado deixam de cobrar alguém.
	{
		var r int64
		if err := pool.QueryRow(ctx, `INSERT INTO recuperacoes_fornecedor(enterprise_id,numero,supplier_code,motivo,valor_reclamado,situacao,origem,purchase_order_code,created_by)
			VALUES($1,$2,$3,'trinca',6,'RECLAMADA','INSPECAO',$4,$5) RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, forn, pedido, uid).Scan(&r); err != nil {
			t.Fatal(err)
		}
		must(`INSERT INTO recuperacao_divergencias(recuperacao_id,divergence_id) VALUES($1,$2)`, r, divLote)
	}
	// A recusada volta ao comprador, que decide (aqui: dispensa a perda).
	must(`UPDATE receiving_divergences SET resolution='WAIVED',resolved_at=NOW() WHERE id=$1`, divRecusada)
	must(`UPDATE quality_inspection_lots SET status='CANCELADO',motivo_cancelamento='teste' WHERE id=$1`, parado)
	rodar()
	rows, err := pool.Query(ctx, `SELECT event_key, deduplication_key, state FROM notification_alerts WHERE enterprise_id=$1 AND state<>'RESOLVIDO'`, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var ev, k, st string
		_ = rows.Scan(&ev, &k, &st)
		t.Errorf("%s %s continua %s depois de resolvido", ev, k, st)
	}
}

func ordenar(s []string) []string {
	out := append([]string(nil), s...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
