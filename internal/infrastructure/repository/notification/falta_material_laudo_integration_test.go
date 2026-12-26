//go:build integration

package notification_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	notificationrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/notification"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A produção fica sabendo da OF liberada sem material (estoque livre não cobre
// o que falta) — com o que está a caminho e em inspeção —, e o comprador, do
// lote recebido de item que exige laudo sem o laudo do fornecedor. Cada aviso
// nasce uma vez e se resolve quando o material chega ou o laudo é juntado.
// A empresa B não recebe nada da A.
func TestAlertasDeFaltaDeMaterialELaudoAusente(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			_, _ = pool.Exec(ctx, `DELETE FROM stock_balances WHERE enterprise_id=$1`, e.ID)
			_, _ = pool.Exec(ctx, `DELETE FROM quality_lot_supplier_reports WHERE enterprise_id=$1`, e.ID)
			_, _ = pool.Exec(ctx, `DELETE FROM item_supplier_quality_reports WHERE enterprise_id=$1`, e.ID)
			limparRecebimento(pool, e)
		}
	})
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	id := func(q string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(ctx, q, args...).Scan(&v); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return v
	}
	forn := testutil.UniqueCode() % 1_000_000
	must(`INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F LAUDO','12345678000195',$2,$3)`, forn, uid, a.ID)
	falta, coberto, aberta, produto, comLaudo, semExigencia := testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode()
	for _, it := range []int64{falta, coberto, aberta, produto, comLaudo, semExigencia} {
		testutil.SeedItem(t, pool, a.Ctx, it, uid)
	}
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	must(`UPDATE warehouse SET disposition=TRUE WHERE id=$1`, almox)
	must(`INSERT INTO stock_balances(item_code,mask,warehouse_id,quantity,reserved_qty,enterprise_id) VALUES($1,'',$2,50,0,$3)`, coberto, almox, a.ID)
	of := func(status string, item int64, qtd int64) int64 {
		o := id(`INSERT INTO production_orders(order_number,item_code,planned_qty,status,created_by,enterprise_id,start_date) VALUES($1,$2,1,$3,$4,$5,CURRENT_DATE - 1) RETURNING id`,
			testutil.UniqueCode()%1_000_000, produto, status, uid, a.ID)
		return id(`INSERT INTO production_order_materials(production_order_id,enterprise_id,material_kind,item_code,quantity,attended_quantity,warehouse_id,created_by)
			VALUES($1,$2,'DEMAND',$3,$4,0,$5,$6) RETURNING id`, o, a.ID, item, qtd, almox, uid)
	}
	semMaterial := of("RELEASED", falta, 40)
	// Item sem nome curto (só a descrição técnica do PDM) e falta fracionada: o
	// aviso mostra a descrição técnica e o número no formato brasileiro.
	must(`UPDATE production_order_materials SET quantity=40.5 WHERE id=$1`, semMaterial)
	must(`UPDATE items SET name='', pdm_description_technique='CHAPA TECNICA PDM' WHERE code=$1`, falta)
	of("RELEASED", coberto, 30) // estoque livre de 50 cobre
	of("OPEN", aberta, 40)      // OF ainda não liberada

	// Lotes do recebimento: item que exige laudo sem laudo, com laudo e sem exigência.
	must(`UPDATE items SET supplies_requires_certificate=TRUE WHERE code = ANY($1)`, []int64{falta, comLaudo})
	lote := func(item int64) int64 {
		return id(`INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,supplier_code,lote) VALUES($1,$2,'RECEBIMENTO',$3,10,$4,'L-7') RETURNING id`,
			a.ID, testutil.UniqueCode()%1_000_000, item, forn)
	}
	semLaudo := lote(falta)
	jaTem := lote(comLaudo)
	lote(semExigencia)
	testutil.FonteDeSuprimento(t, pool, comLaudo, forn)
	vinculo := id(`SELECT id FROM item_preferred_suppliers WHERE item_code=$1 AND supplier_code=$2`, comLaudo, forn)
	laudo := id(`INSERT INTO item_supplier_quality_reports(enterprise_id,item_supplier_id,registered_on,status,created_by,supplier_code,item_code,origem)
		VALUES($1,$2,CURRENT_DATE,'PENDENTE',$3,$4,$5,'RECEBIMENTO') RETURNING id`, a.ID, vinculo, uid, forn, comLaudo)
	must(`INSERT INTO quality_lot_supplier_reports(lot_id,enterprise_id,quality_report_id,linked_by) VALUES($1,$2,$3,$4)`, jaTem, a.ID, laudo, uid)

	eventos := []string{"PRODUCAO_FALTA_MATERIAL_OF_LIBERADA", "COMPRAS_LAUDO_AUSENTE_RECEBIMENTO"}
	for _, e := range []testutil.Empresa{a, b} {
		for _, ev := range eventos {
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
	chaves := func(empresa int64, evento string) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(string_agg(deduplication_key, ',' ORDER BY deduplication_key), '') FROM notification_outbox WHERE enterprise_id=$1 AND event_key=$2`, empresa, evento).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	esperado := map[string]string{
		"PRODUCAO_FALTA_MATERIAL_OF_LIBERADA": fmt.Sprintf("falta:%d", semMaterial),
		"COMPRAS_LAUDO_AUSENTE_RECEBIMENTO":   fmt.Sprintf("laudo:%d", semLaudo),
	}
	for ev, quer := range esperado {
		if got := chaves(a.ID, ev); got != quer {
			t.Errorf("%s: avisos %q, quer %q", ev, got, quer)
		}
		if got := chaves(b.ID, ev); got != "" {
			t.Errorf("%s: a empresa B recebeu %q, que é da A", ev, got)
		}
	}
	var faltando string
	var texto, nomeDoItem string
	if err := pool.QueryRow(ctx, `SELECT trim_scale((payload->>'falta')::numeric)::text, payload->>'descricao', payload->'item'->>'descricao' FROM notification_outbox WHERE enterprise_id=$1 AND event_key='PRODUCAO_FALTA_MATERIAL_OF_LIBERADA'`, a.ID).Scan(&faltando, &texto, &nomeDoItem); err != nil || faltando != "40.5" {
		t.Errorf("falta no aviso da OF: %q %v (quer 40.5)", faltando, err)
	}
	if !strings.Contains(texto, "falta 40,5 ") || !strings.Contains(texto, "CHAPA TECNICA PDM") || nomeDoItem != "CHAPA TECNICA PDM" {
		t.Errorf("aviso da OF: texto %q, item %q (quer 40,5 e a descrição técnica)", texto, nomeDoItem)
	}

	// Resolvem quando o material chega e o laudo é juntado.
	for ev, k := range esperado {
		must(`INSERT INTO notification_alerts(enterprise_id,event_key,aggregate_type,aggregate_internal_id,deduplication_key,severity,summary)
			VALUES($1,$2,'X','0',$3,'ATENCAO','aberto')`, a.ID, ev, k)
	}
	must(`INSERT INTO stock_balances(item_code,mask,warehouse_id,quantity,reserved_qty,enterprise_id) VALUES($1,'',$2,41,0,$3)`, falta, almox, a.ID)
	vinculoFalta := func() int64 {
		testutil.FonteDeSuprimento(t, pool, falta, forn)
		return id(`SELECT id FROM item_preferred_suppliers WHERE item_code=$1 AND supplier_code=$2`, falta, forn)
	}()
	laudo2 := id(`INSERT INTO item_supplier_quality_reports(enterprise_id,item_supplier_id,registered_on,status,created_by,supplier_code,item_code,origem)
		VALUES($1,$2,CURRENT_DATE,'PENDENTE',$3,$4,$5,'INSPECAO') RETURNING id`, a.ID, vinculoFalta, uid, forn, falta)
	must(`INSERT INTO quality_lot_supplier_reports(lot_id,enterprise_id,quality_report_id,linked_by) VALUES($1,$2,$3,$4)`, semLaudo, a.ID, laudo2, uid)
	rodar()
	var abertos string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(string_agg(event_key||' '||deduplication_key, '; '), '') FROM notification_alerts WHERE enterprise_id=$1 AND state<>'RESOLVIDO'`, a.ID).Scan(&abertos); err != nil || abertos != "" {
		t.Errorf("continuam abertos depois de resolvidos: %q %v", abertos, err)
	}
}
