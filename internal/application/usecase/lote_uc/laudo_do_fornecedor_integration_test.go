//go:build integration

package lote_uc_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/lote_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	itemsupplierpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_supplier"
	lotepg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/lote"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O laudo do fornecedor nasce na entrega (conferência da doca) ou na inspeção
// e guarda o próprio item e fornecedor: a VSUP0130 só consulta, mostrando
// todos os laudos do item com aquele fornecedor, de qualquer origem; o lote de
// inspeção liga laudo sem depender do vínculo da VSUP0130. A empresa B não
// grava laudo no lote da A, não usa o arquivo da A nem lê os laudos dela.
func TestLaudoDoFornecedorDaEntregaEDaInspecao(t *testing.T) {
	queries, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM quality_lot_supplier_reports WHERE enterprise_id=$1`,
				`DELETE FROM item_supplier_quality_reports WHERE enterprise_id=$1`,
				`DELETE FROM quality_inspection_lots WHERE enterprise_id=$1`,
				`DELETE FROM item_preferred_suppliers WHERE enterprise_id=$1`,
				`DELETE FROM arquivos WHERE enterprise_id=$1`,
				`DELETE FROM suppliers WHERE enterprise_id=$1`,
			} {
				pool.Exec(bg, q, e.ID)
			}
		}
	})
	forn := testutil.UniqueCode() % 1_000_000
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F LAUDO','12345678000195',$2,$3)`, forn, uid, a.ID)
	item, itemB := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.SeedItem(t, pool, b.Ctx, itemB, uid)
	var lote int64
	if err := pool.QueryRow(bg, `INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,supplier_code,lote)
		VALUES($1,$2,'MANUAL',$3,10,$4,'L-77') RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, item, forn).Scan(&lote); err != nil {
		t.Fatal(err)
	}
	arquivoDe := func(e testutil.Empresa) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(bg, `INSERT INTO arquivos(enterprise_id,nome,tipo_conteudo,formato,tamanho,sha256,created_by)
			VALUES($1,'laudo.pdf','application/pdf','PDF',10,$2,$3) RETURNING id`, e.ID, strings.Repeat("ab", 32), uid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	arq, arqB := arquivoDe(a), arquivoDe(b)

	lotes := &lote_uc.UseCase{Repo: lotepg.New(pool), Fontes: lotepg.NewFontes(pool), Auth: &auth.AuthService{}}
	if err := lotes.NovoLaudo(b.Ctx, lote, arqB, nil); err == nil {
		t.Fatal("a empresa B gravou laudo no lote da A")
	}
	if err := lotes.NovoLaudo(a.Ctx, lote, arqB, nil); err == nil {
		t.Fatal("o laudo usou o arquivo da empresa B")
	}
	obs := "certificado de corrida 4471"
	if err := lotes.NovoLaudo(a.Ctx, lote, arq, &obs); err != nil {
		t.Fatal(err)
	}
	var laudoInsp int64
	var origem, lot string
	if err := pool.QueryRow(bg, `SELECT q.id, q.origem, q.lot FROM item_supplier_quality_reports q
		JOIN quality_lot_supplier_reports l ON l.quality_report_id=q.id AND l.lot_id=$1
		WHERE q.item_code=$2 AND q.supplier_code=$3 AND q.item_supplier_id IS NULL AND q.status='PENDENTE'`, lote, item, forn).Scan(&laudoInsp, &origem, &lot); err != nil {
		t.Fatalf("laudo da inspeção: %v", err)
	}
	if origem != "INSPECAO" || lot != "L-77" {
		t.Fatalf("laudo da inspeção: origem %s lote %s", origem, lot)
	}
	// O laudo que veio na entrega (sem vínculo na VSUP0130) liga no lote.
	var laudoEntrega int64
	if err := pool.QueryRow(bg, `INSERT INTO item_supplier_quality_reports(enterprise_id,registered_on,status,created_by,supplier_code,item_code,origem,arquivo_id)
		VALUES($1,$2::date,'PENDENTE',$3,$4,$5,'RECEBIMENTO',$6) RETURNING id`, a.ID, "2026-12-18", uid, forn, item, arq).Scan(&laudoEntrega); err != nil {
		t.Fatal(err)
	}
	if err := lotes.VincularRelatorio(a.Ctx, lote, laudoEntrega); err != nil {
		t.Fatalf("ligar o laudo da entrega ao lote: %v", err)
	}
	// O banco recusa laudo com item de outra empresa.
	if _, err := pool.Exec(bg, `INSERT INTO item_supplier_quality_reports(enterprise_id,registered_on,status,created_by,supplier_code,item_code)
		VALUES($1,$2::date,'PENDENTE',$3,$4,$5)`, a.ID, "2026-12-18", uid, forn, itemB); err == nil {
		t.Fatal("gravou laudo com o item da empresa B")
	}

	// A VSUP0130 lista os dois (entrega e inspeção) pelo vínculo do item e fornecedor.
	testutil.FonteDeSuprimento(t, pool, item, forn)
	var vinculo int64
	if err := pool.QueryRow(bg, `SELECT id FROM item_preferred_suppliers WHERE enterprise_id=$1 AND item_code=$2 AND supplier_code=$3`, a.ID, item, forn).Scan(&vinculo); err != nil {
		t.Fatal(err)
	}
	vsup := item_supplier_uc.NewItemSupplierUseCase(itemsupplierpg.New(queries, pool), &auth.AuthService{})
	ls, err := vsup.ListQualityReports(a.Ctx, vinculo)
	if err != nil || len(ls) != 2 {
		t.Fatalf("laudos na VSUP0130: %d %v", len(ls), err)
	}
	origens := map[string]bool{}
	for _, l := range ls {
		origens[l.Origin] = true
		if !l.HasAttachment || l.FileName == nil || *l.FileName != "laudo.pdf" {
			t.Fatalf("laudo sem o arquivo: %+v", l)
		}
	}
	if !origens["INSPECAO"] || !origens["RECEBIMENTO"] {
		t.Fatalf("origens: %v", origens)
	}
	if lb, _ := vsup.ListQualityReports(b.Ctx, vinculo); len(lb) != 0 {
		t.Fatalf("a empresa B leu %d laudos da A", len(lb))
	}
	if _, _, err := vsup.AbrirArquivoDoLaudo(b.Ctx, laudoEntrega); err == nil {
		t.Fatal("a empresa B abriu o laudo da A")
	}
	// Lote encerrado não recebe laudo novo.
	testutil.Exec(t, pool, `UPDATE quality_inspection_lots SET status = 'CANCELADO', motivo_cancelamento = 'teste' WHERE id = $1`, lote)
	if err := lotes.NovoLaudo(a.Ctx, lote, arq, nil); err == nil || !strings.Contains(err.Error(), "aberto") {
		t.Fatalf("laudo novo em lote cancelado: %v", err)
	}
}
