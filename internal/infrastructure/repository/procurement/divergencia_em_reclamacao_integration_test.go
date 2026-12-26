//go:build integration

package procurement_test

import (
	"context"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A divergência que está numa reclamação ao fornecedor é decidida pela
// reclamação (VATC0320): decidi-la por fora, na VAVR0200, desmanchava a
// reclamação aberta ou o desfecho da recusa tratada. Solta, segue decidível.
func TestDivergenciaEmReclamacaoNaoEDecididaPorFora(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{
			`DELETE FROM recuperacao_divergencias WHERE recuperacao_id IN (SELECT id FROM recuperacoes_fornecedor WHERE enterprise_id = ANY($1))`,
			`DELETE FROM recuperacoes_fornecedor WHERE enterprise_id = ANY($1)`,
		} {
			testutil.Exec(t, pool, q, []int64{a.ID, b.ID})
		}
		testutil.Exec(t, pool, `DELETE FROM receiving_divergences WHERE enterprise_code = ANY($1)`, []int64{a.Code, b.Code})
		testutil.Exec(t, pool, `DELETE FROM suppliers WHERE enterprise_id = ANY($1) AND name = 'F DECISAO'`, []int64{a.ID, b.ID})
	})
	uid := testutil.Actor(t, pool)
	forn := testutil.UniqueCode() % 1_000_000
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F DECISAO','12345678000195',$2,$3)`, forn, uid, a.ID)
	divergencia := func() int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO receiving_divergences(enterprise_code,supplier_code,divergence_type,expected_qty,actual_qty,affects_supplier_score,resolution,created_by)
			VALUES($1,$2,'DAMAGE',10,5,TRUE,'PENDING',$3) RETURNING id`, a.Code, forn, uid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	reclamacao := func(situacao string, div int64, ativa bool) {
		t.Helper()
		var rec int64
		if err := pool.QueryRow(bg, `INSERT INTO recuperacoes_fornecedor(enterprise_id,numero,supplier_code,motivo,valor_reclamado,situacao,resposta,origem,exigencia,created_by)
			VALUES($1,$2,$3,'avaria',50,$4::varchar,CASE WHEN $4::varchar='RECUSADA' THEN 'não' END,'DOCA','TROCA',$5) RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, forn, situacao, uid).Scan(&rec); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, pool, `INSERT INTO recuperacao_divergencias(recuperacao_id,divergence_id,ativa) VALUES($1,$2,$3)`, rec, div, ativa)
	}
	repo := procurement.New(pool)

	emAberto := divergencia()
	reclamacao("RECLAMADA", emAberto, true)
	if _, err := repo.ResolveReceivingDivergence(a.Ctx, emAberto, "WAIVED"); err == nil || !strings.Contains(err.Error(), "reclamação") {
		t.Fatalf("divergência em reclamação aberta decidida por fora: %v", err)
	}
	recusada := divergencia()
	reclamacao("RECUSADA", recusada, true)
	if _, err := repo.ResolveReceivingDivergence(a.Ctx, recusada, "SUPPLIER_DEBIT"); err == nil || !strings.Contains(err.Error(), "VATC0320") {
		t.Fatalf("divergência de reclamação recusada decidida por fora (a recusa se trata na VATC0320): %v", err)
	}
	var res string
	_ = pool.QueryRow(bg, `SELECT resolution FROM receiving_divergences WHERE id=$1`, recusada).Scan(&res)
	if res != "PENDING" {
		t.Fatalf("a decisão recusada gravou %q", res)
	}
	// Vínculo antigo (passou para outra reclamação e foi desligado) não prende;
	// divergência solta continua decidível pelo comprador.
	solta := divergencia()
	reclamacao("RECUSADA", solta, false)
	if d, err := repo.ResolveReceivingDivergence(a.Ctx, solta, "SUPPLIER_DEBIT"); err != nil || d.Resolution != "SUPPLIER_DEBIT" {
		t.Fatalf("divergência solta deveria ser decidida: %+v %v", d, err)
	}
	if _, err := repo.ResolveReceivingDivergence(b.Ctx, solta, "WAIVED"); err == nil {
		t.Fatal("a empresa B decidiu a divergência da A")
	}
}
