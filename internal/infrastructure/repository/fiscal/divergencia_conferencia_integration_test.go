//go:build integration

package fiscal_test

import (
	"context"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// As divergências e os alertas da conferência da nota de entrada seguem a
// regra da conferência (entrada.Divergencias): quantidade acima do SALDO da
// linha do pedido mais a tolerância, e preço ACIMA do pedido mais a
// tolerância. Antes o gatilho comparava a nota com o total da linha e com o
// preço exato — toda entrega parcial e todo desconto viravam alerta — e só
// achava a linha pelo pedido da capa.
func TestIntegration_DivergenciaDaConferenciaPelaRegraDoSaldo(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, nil)

	fornecedor, item := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'Fornecedor conferência',$2,$3,$4)`,
		fornecedor, "CONF"+time.Now().Format("150405.000"), uid, a.ID)
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, fornecedor)

	var pedido, linha int64
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,created_by,supplier_code)
		VALUES($1,$2,$3,$4) RETURNING code`, testutil.UniqueCode(), a.Code, uid, fornecedor).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,item_code,requested_qty,unit_price,tolerance_pct)
		VALUES($1,$2,100,10,5) RETURNING code`, pedido, item).Scan(&linha); err != nil {
		t.Fatal(err)
	}
	var nota int64
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,modelo,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,
		created_by,enterprise_id,supplier_code) VALUES(901,'1','55','2026-11-12','2026-11-13','11222333000181','Fornecedor conferência',$1,$2,$3)
		RETURNING id`, uid, a.ID, fornecedor).Scan(&nota); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(bg, `DELETE FROM notification_outbox WHERE enterprise_id=$1`, a.ID)
		pool.Exec(bg, `DELETE FROM fiscal_entries WHERE id=$1`, nota)
		pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code=$1`, pedido)
		pool.Exec(bg, `DELETE FROM purchase_orders WHERE code=$1`, pedido)
		pool.Exec(bg, `DELETE FROM items WHERE code=$1`, item)
		pool.Exec(bg, `DELETE FROM suppliers WHERE code=$1`, fornecedor)
	})

	inserir := func(qtd, preco string) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO fiscal_entry_items(fiscal_entry_id,cfop,item_code,ncm,quantity,unit_price,total_price,purchase_order_item_code)
			VALUES($1,'5101',$2,'73089010',$3::numeric,$4::numeric,$3::numeric*$4::numeric,$5) RETURNING id`, nota, item, qtd, preco, linha).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	divergencias := func(itemNota int64) map[string]string {
		out := map[string]string{}
		rows, err := pool.Query(bg, `SELECT divergence_type, state FROM fiscal_entry_divergences WHERE fiscal_entry_item_id=$1`, itemNota)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var tipo, estado string
			if err := rows.Scan(&tipo, &estado); err != nil {
				t.Fatal(err)
			}
			out[tipo] = estado
		}
		return out
	}

	// Entrega parcial (40 de 100) com desconto (9,50 contra 10): nada a apontar.
	parcial := inserir("40", "9.5")
	if d := divergencias(parcial); len(d) != 0 {
		t.Fatalf("entrega parcial com preço menor virou divergência: %v", d)
	}
	// Dentro da tolerância de 5%: 105 de 100 a 10,40 — também nada.
	dentro := inserir("105", "10.4")
	if d := divergencias(dentro); len(d) != 0 {
		t.Fatalf("dentro da tolerância virou divergência: %v", d)
	}
	// Acima: 120 de 100 a 11 — quantidade e preço.
	acima := inserir("120", "11")
	if d := divergencias(acima); d["QUANTIDADE"] != "ABERTO" || d["FISCAL"] != "ABERTO" {
		t.Fatalf("acima do saldo e do preço sem divergência: %v", d)
	}
	// Corrigida a linha da nota, a divergência aberta é resolvida.
	testutil.Exec(t, pool, `UPDATE fiscal_entry_items SET quantity=50, unit_price=10, total_price=500 WHERE id=$1`, acima)
	if d := divergencias(acima); d["QUANTIDADE"] != "RESOLVIDO" || d["FISCAL"] != "RESOLVIDO" {
		t.Fatalf("divergência corrigida continuou aberta: %v", d)
	}
}
