//go:build integration

package procurement_test

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/procurement/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O detalhe do aviso na VAVR0200 lista só as divergências DELE: o filtro por
// aviso era ignorado e o aviso mostrava as divergências da empresa inteira.
func TestDivergenciasDoAviso(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, tabela := range []string{"receiving_divergences", "receiving_notices"} {
			_, _ = pool.Exec(context.Background(), `DELETE FROM `+tabela+` WHERE enterprise_code = ANY($1)`, []int64{a.Code, b.Code})
		}
	})
	repo := procurement.New(pool)
	forn := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F AVISO','12345678000195',$2,$3)`, forn, testutil.Actor(t, pool), a.ID)
	t.Cleanup(func() { testutil.Exec(t, pool, `DELETE FROM suppliers WHERE code=$1`, forn) })
	aviso := func() int64 {
		n, err := repo.CreateReceivingNotice(a.Ctx, &entity.ReceivingNotice{SupplierCode: &forn, Status: "SCHEDULED"})
		if err != nil {
			t.Fatal(err)
		}
		return n.ID
	}
	um, dois := aviso(), aviso()
	for _, n := range []int64{um, um, dois} {
		id := n
		if _, err := repo.CreateReceivingDivergence(a.Ctx, &entity.ReceivingDivergence{NoticeID: &id, SupplierCode: &forn, DivergenceType: "SHORTAGE", Resolution: "PENDING"}); err != nil {
			t.Fatal(err)
		}
	}
	if l, err := repo.ListReceivingDivergences(a.Ctx, nil, &um, ""); err != nil || len(l) != 2 {
		t.Fatalf("aviso %d: %d divergência(s), quer 2 (%v)", um, len(l), err)
	}
	if l, err := repo.ListReceivingDivergences(a.Ctx, nil, &dois, ""); err != nil || len(l) != 1 || l[0].NoticeID == nil || *l[0].NoticeID != dois {
		t.Fatalf("aviso %d: %d divergência(s), quer só a dele (%v)", dois, len(l), err)
	}
	if l, err := repo.ListReceivingDivergences(b.Ctx, nil, &um, ""); err != nil || len(l) != 0 {
		t.Fatalf("empresa B listou %d divergência(s) do aviso da A (%v)", len(l), err)
	}

	// A divergência do aviso dois vai para uma reclamação ao fornecedor: a
	// lista mostra o número e a situação, para a tela não pedir decisão de novo.
	var reclamacao, numero int64
	if err := pool.QueryRow(context.Background(), `INSERT INTO recuperacoes_fornecedor(enterprise_id,numero,supplier_code,motivo,valor_reclamado,situacao,origem,created_by)
		VALUES($1,$2,$3,'falta',5,'RECLAMADA','DOCA',$4) RETURNING id, numero`, a.ID, testutil.UniqueCode()%1_000_000, forn, testutil.Actor(t, pool)).Scan(&reclamacao, &numero); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, pool, `DELETE FROM recuperacoes_fornecedor WHERE id=$1`, reclamacao) })
	testutil.Exec(t, pool, `INSERT INTO recuperacao_divergencias(recuperacao_id,divergence_id) SELECT $1, id FROM receiving_divergences WHERE notice_id=$2`, reclamacao, dois)
	l, err := repo.ListReceivingDivergences(a.Ctx, nil, &dois, "")
	if err != nil || len(l) != 1 || l[0].ComplaintNumber == nil || *l[0].ComplaintNumber != numero || l[0].ComplaintStatus != "RECLAMADA" {
		t.Fatalf("divergência do aviso %d sem a reclamação %d: %+v (%v)", dois, numero, l, err)
	}
	if l, _ := repo.ListReceivingDivergences(a.Ctx, nil, &um, ""); len(l) != 2 || l[0].ComplaintNumber != nil {
		t.Fatalf("divergência sem reclamação veio com reclamação: %+v", l)
	}
}
