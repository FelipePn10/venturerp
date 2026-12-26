//go:build integration

package lote_uc_test

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/lote_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/recuperacao_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	lotepg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/lote"
	recpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O material reprovado na inspeção de recebimento pode ser cobrado do
// fornecedor: a decisão com rejeitado ou sucata de um lote que veio de um
// pedido registra a divergência de qualidade (uma por lote, convertida para a
// unidade do pedido) — sem contar de novo no IQF, que já lê a inspeção — e ela
// aparece para reclamar, com origem Inspeção. A empresa B não vê nem reclama.
func TestReprovadoNaInspecaoViraDivergenciaAReclamar(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM recuperacoes_fornecedor WHERE enterprise_id=$1`,
				`DELETE FROM receiving_divergences WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM non_conformances WHERE lot_id IN (SELECT id FROM quality_inspection_lots WHERE enterprise_id=$1)`,
			} {
				pool.Exec(bg, q, e.ID)
			}
			// A decisão é imutável: o gatilho fica desligado só dentro da
			// transação da limpeza (outro pacote no mesmo banco não grava sem ele).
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
				pool.Exec(bg, q, e.ID)
			}
		}
	})
	forn := testutil.UniqueCode() % 1_000_000
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F INSPECAO','12345678000195',$2,$3)`, forn, uid, a.ID)
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, forn)
	var pedido, linha int64
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
		forn, a.Code, forn, uid).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	// Pedido em caixas de 10 (100 un internas = 10 cx), a R$ 50 a caixa.
	if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,internal_qty,received_qty,unit_price,total_price,status)
		VALUES($1,1,$2,10,100,10,50,500,'RECEIVED') RETURNING code`, pedido, item).Scan(&linha); err != nil {
		t.Fatal(err)
	}
	lote := func(origem string, comPedido bool) int64 {
		var id int64
		var po, l *int64
		if comPedido {
			po, l = &pedido, &linha
		}
		if err := pool.QueryRow(bg, `INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,supplier_code,purchase_order_code,purchase_order_item_code,lote)
			VALUES($1,$2,$3,$4,100,$5,$6,$7,'L-9') RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, origem, item, forn, po, l).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	lotes := &lote_uc.UseCase{Repo: lotepg.New(pool), Fontes: lotepg.NewFontes(pool), Auth: &auth.AuthService{}}
	d := decimal.NewFromInt
	motivo := "trinca na rosca"
	decidir := func(id int64, aceita, rejeitada, sucata int64) {
		t.Helper()
		if _, err := lotes.Decidir(a.Ctx, id, lote_uc.DecisaoDTO{Aceita: d(aceita), Rejeitada: d(rejeitada), Sucata: d(sucata), Motivo: &motivo}); err != nil {
			t.Fatal(err)
		}
	}
	divergencias := func(id int64) (n int, tipo, qtd string, iqf bool) {
		t.Helper()
		_ = pool.QueryRow(bg, `SELECT count(*) OVER (), divergence_type, actual_qty::numeric(12,0)::text, affects_supplier_score FROM receiving_divergences
			WHERE quality_lot_id=$1`, id).Scan(&n, &tipo, &qtd, &iqf)
		return
	}

	// 1. Lote do pedido: 20 rejeitadas e 10 sucata de 100 un = 3 caixas reprovadas.
	l1 := lote("RECEBIMENTO", true)
	decidir(l1, 70, 20, 10)
	if n, tipo, qtd, iqf := divergencias(l1); n != 1 || tipo != "QUALITY" || qtd != "3" || iqf {
		t.Fatalf("divergência do lote: %d %s %s iqf=%v (quer 1 QUALITY 3 sem IQF)", n, tipo, qtd, iqf)
	}

	// 2. Lote todo aceito ou sem pedido não gera divergência.
	l2 := lote("RECEBIMENTO", true)
	decidir(l2, 100, 0, 0)
	l3 := lote("MANUAL", false)
	decidir(l3, 0, 100, 0)
	if n, _, _, _ := divergencias(l2); n != 0 {
		t.Fatal("lote aceito gerou divergência")
	}
	if n, _, _, _ := divergencias(l3); n != 0 {
		t.Fatal("lote sem pedido gerou divergência")
	}

	// 3. Aparece para reclamar; a reclamação vem com origem Inspeção e valor 3 × R$ 50.
	rec := &recuperacao_uc.UseCase{Repo: recpg.New(pool), Auth: &auth.AuthService{}}
	livres, err := rec.DivergenciasLivres(a.Ctx, recuperacao_uc.FiltroDivergencias{Pedido: &pedido})
	if err != nil || len(livres) != 1 || livres[0].Tipo != "QUALITY" {
		t.Fatalf("divergências a reclamar: %+v %v", livres, err)
	}
	if outras, _ := rec.DivergenciasLivres(b.Ctx, recuperacao_uc.FiltroDivergencias{Pedido: &pedido}); len(outras) != 0 {
		t.Fatal("a empresa B viu a divergência da A")
	}
	if _, err := rec.AbrirDaDoca(b.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{livres[0].ID}, Exigencia: "DEVOLUCAO_CREDITO"}); err == nil {
		t.Fatal("a empresa B reclamou a divergência da A")
	}
	r, err := rec.AbrirDaDoca(a.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{livres[0].ID}, Exigencia: "DEVOLUCAO_CREDITO"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Origem != "INSPECAO" || !r.ValorReclamado.Equal(d(150)) || !strings.Contains(r.Motivo, "reprovad") {
		t.Fatalf("reclamação da inspeção: origem %s valor %s motivo %q", r.Origem, r.ValorReclamado, r.Motivo)
	}
}
