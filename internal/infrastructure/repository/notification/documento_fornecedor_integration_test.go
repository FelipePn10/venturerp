//go:build integration

package notification_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	notificationrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/notification"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Documento do fornecedor a vencer gera um aviso só, por mais que o agendador
// rode; vencido gera outro e resolve o aviso de "a vencer".
func TestAlertaDeDocumentoDoFornecedor(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{
			`DELETE FROM notification_alerts WHERE enterprise_id=$1`,
			`DELETE FROM notification_outbox WHERE enterprise_id=$1`,
			`DELETE FROM enterprise_notification_subscriptions WHERE enterprise_id=$1`,
			`DELETE FROM supplier_documents WHERE enterprise_id=$1`,
			`DELETE FROM suppliers WHERE enterprise_id=$1`,
		} {
			testutil.Exec(t, pool, q, a.ID)
		}
	})
	var fornecedor, doc int64
	code := testutil.UniqueCode()
	if err := pool.QueryRow(ctx, `INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id)
		VALUES($1,'Aço','CNPJ','52454668000102',$2,$3) RETURNING id`, code, ator, a.ID).Scan(&fornecedor); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO supplier_documents(enterprise_id,supplier_id,doc_type,valid_until)
		VALUES($1,$2,'CND_FEDERAL',$3::date + 10) RETURNING id`, a.ID, fornecedor, time.Now()).Scan(&doc); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO enterprise_notification_subscriptions(id,enterprise_id,event_key,event_version,enabled,cadence,thresholds,created_by,created_at,updated_at)
		VALUES(gen_random_uuid(),$1,'COMPRAS_DOCUMENTO_FORNECEDOR_VENCIMENTO',1,TRUE,'RESUMO_DIARIO','{}',$2,NOW(),NOW())`, a.ID, ator)
	repo := notificationrepo.New(pool)
	chaves := func() []string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT deduplication_key FROM notification_outbox
			WHERE enterprise_id=$1 AND event_key='COMPRAS_DOCUMENTO_FORNECEDOR_VENCIMENTO' ORDER BY created_at`, a.ID)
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
	for i := 0; i < 2; i++ {
		if err := repo.ScheduleOperationalAlerts(ctx); err != nil {
			t.Fatal(err)
		}
	}
	validade := func() string {
		t.Helper()
		var v string
		if err := pool.QueryRow(ctx, `SELECT valid_until::text FROM supplier_documents WHERE id=$1`, doc).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	aVencer := fmt.Sprintf("fornecedor:%d:%d:%s:A_VENCER", code, doc, validade())
	if k := chaves(); len(k) != 1 || k[0] != aVencer {
		t.Fatalf("avisos depois de duas rodadas: %v, quer só %s", k, aVencer)
	}
	// O aviso aberto de "a vencer" resolve quando o documento vence.
	testutil.Exec(t, pool, `INSERT INTO notification_alerts(enterprise_id,event_key,aggregate_type,aggregate_internal_id,deduplication_key,severity,summary)
		VALUES($1,'COMPRAS_DOCUMENTO_FORNECEDOR_VENCIMENTO','FORNECEDOR',$2,$3,'ATENCAO','a vencer')`, a.ID, fmt.Sprint(doc), aVencer)
	testutil.Exec(t, pool, `UPDATE supplier_documents SET valid_until = $2::date - 5 WHERE id=$1`, doc, time.Now())
	if err := repo.ScheduleOperationalAlerts(ctx); err != nil {
		t.Fatal(err)
	}
	if k := chaves(); len(k) != 2 || k[1] != fmt.Sprintf("fornecedor:%d:%d:%s:VENCIDO", code, doc, validade()) {
		t.Fatalf("depois de vencer: %v", k)
	}
	var estado string
	if err := pool.QueryRow(ctx, `SELECT state FROM notification_alerts WHERE enterprise_id=$1 AND deduplication_key=$2`, a.ID, aVencer).Scan(&estado); err != nil || estado != "RESOLVIDO" {
		t.Fatalf("aviso de a vencer ficou %q (%v)", estado, err)
	}
	// Renovado no MESMO registro (nova validade): o ciclo de avisos recomeça.
	testutil.Exec(t, pool, `UPDATE supplier_documents SET valid_until = $2::date + 12 WHERE id=$1`, doc, time.Now())
	if err := repo.ScheduleOperationalAlerts(ctx); err != nil {
		t.Fatal(err)
	}
	if k := chaves(); len(k) != 3 || k[2] != fmt.Sprintf("fornecedor:%d:%d:%s:A_VENCER", code, doc, validade()) {
		t.Fatalf("depois de renovar a validade no mesmo documento: %v", k)
	}
}
