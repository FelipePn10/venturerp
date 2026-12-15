//go:build integration

package lote_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	lotepg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/lote"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-080: item sem roteiro próprio usa o roteiro da classificação mais
// específica; o do item, quando existe, vence; a empresa B não vê nada.
func TestRoteiroDeRecebimentoPelaClassificacao(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	u := testutil.UniqueCode()
	item := 97_000_000 + u%1_000_000
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{
			`DELETE FROM receiving_inspection_routes WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
			`DELETE FROM item_classification_assignments WHERE enterprise_id=$1`,
			`DELETE FROM item_classifications WHERE mask_id IN (SELECT id FROM item_classification_masks WHERE enterprise_id=$1)`,
			`DELETE FROM item_classification_masks WHERE enterprise_id=$1`,
			`DELETE FROM items WHERE enterprise_id=$1`, `DELETE FROM warehouse WHERE enterprise_id=$1`,
		} {
			_, _ = pool.Exec(bg, q, a.ID)
		}
	})
	var wh, mascara, pai, filha int64
	if err := pool.QueryRow(bg, `INSERT INTO warehouse(code,description,created_by,location,type,disposition,reservations_allowed,enterprise_id)
		VALUES($1,$1,$2,'INSPECAO','NORMAL',FALSE,FALSE,$3) RETURNING id`, fmt.Sprintf("INSP-%d", u), ator, a.ID).Scan(&wh); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,name) VALUES($1,($1::bigint)::text,$2,$3,$4,'CHAPA')`, item, wh, ator, a.ID)
	if err := pool.QueryRow(bg, `INSERT INTO item_classification_masks(code,mask,description,is_active,enterprise_id) VALUES($1,'99.99','Suprimentos',TRUE,$2) RETURNING id`, u, a.ID).Scan(&mascara); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO item_classifications(code,mask_id,level,description,is_active) VALUES('77',$1,1,'Aço',TRUE) RETURNING id`, mascara).Scan(&pai); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO item_classifications(code,mask_id,parent_id,level,description,is_active) VALUES('77.01',$1,$2,2,'Chapa',TRUE) RETURNING id`, mascara, pai).Scan(&filha); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO item_classification_assignments(enterprise_id,item_code,classification_id) VALUES($1,$2,$3)`, a.ID, item, filha)
	rota := func(base, item, classe any) (id int64) {
		if err := pool.QueryRow(bg, `INSERT INTO receiving_inspection_routes(enterprise_code,basis,item_code,classification_code,inspection_warehouse_id,valid_from,is_active,created_by)
			VALUES($1,$2,$3,$4,$5,$6::date,TRUE,$7) RETURNING id`, a.Code, base, item, classe, wh, time.Now().AddDate(0, 0, -5), ator).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	geral := rota("CLASSIFICATION", nil, "77")
	especifica := rota("CLASSIFICATION", nil, "77.01")
	f := lotepg.NewFontes(pool)
	quer := func(ctx context.Context, id int64) {
		t.Helper()
		fonte, err := f.RoteiroDeRecebimento(ctx, item, "")
		if err != nil {
			t.Fatal(err)
		}
		var got int64
		if fonte != nil {
			got = *fonte.RouteID
		}
		if got != id {
			t.Fatalf("roteiro %d, quer %d (geral %d)", got, id, geral)
		}
	}
	quer(a.Ctx, especifica)
	quer(b.Ctx, 0)
	proprio := rota("ITEM", item, nil)
	quer(a.Ctx, proprio)
}
