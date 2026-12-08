//go:build integration

package supplier_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-024: o fornecedor da empresa B não aponta para a condição de pagamento da A
// — nem ao gravar, nem ao alterar (FK composta da 000523).
func TestCondicaoDoFornecedorEhDaEmpresa(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, ids)
		_, _ = pool.Exec(bg, `DELETE FROM payment_conditions WHERE enterprise_id = ANY($1)`, ids)
	})
	condicao := func(e testutil.Empresa) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO payment_conditions(code,description,enterprise_id) VALUES ($1,'30 dias',$2) RETURNING id`, testutil.UniqueCode()%1_000_000, e.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	daA, daB := condicao(a), condicao(b)
	ehFK := func(err error) bool {
		var pg *pgconn.PgError
		return errors.As(err, &pg) && pg.Code == "23503"
	}
	_, err := pool.Exec(bg, `INSERT INTO suppliers(code,name,document_number,enterprise_id,created_by,payment_condition_id) VALUES ($1,'F','X1',$2,$3,$4)`,
		testutil.UniqueCode(), b.ID, ator, daA)
	if !ehFK(err) {
		t.Fatalf("fornecedor da B gravado com a condição da A: %v", err)
	}
	var id int64
	if err := pool.QueryRow(bg, `INSERT INTO suppliers(code,name,document_number,enterprise_id,created_by,payment_condition_id) VALUES ($1,'F','X2',$2,$3,$4) RETURNING id`,
		testutil.UniqueCode(), b.ID, ator, daB).Scan(&id); err != nil {
		t.Fatalf("a condição da própria empresa foi recusada: %v", err)
	}
	if _, err := pool.Exec(bg, `UPDATE suppliers SET payment_condition_id=$1 WHERE id=$2`, daA, id); !ehFK(err) {
		t.Fatalf("alteração apontou para a condição da A: %v", err)
	}

	// QA-027: o pedido de compra guarda o CÓDIGO da condição; o fornecedor, o id.
	repo := supplierrepo.New(sqlc.New(pool), pool).(*supplierrepo.SupplierRepositorySQLC)
	var codigoB int64
	if err := pool.QueryRow(bg, `SELECT code FROM payment_conditions WHERE id=$1`, daB).Scan(&codigoB); err != nil {
		t.Fatal(err)
	}
	if code, achou, err := repo.CodigoDaCondicao(b.Ctx, daB); err != nil || !achou || code != codigoB || code == daB {
		t.Fatalf("código da condição da B: %d achou=%v (%v), quer %d (id %d)", code, achou, err, codigoB, daB)
	}
	if _, achou, err := repo.CodigoDaCondicao(b.Ctx, daA); err != nil || achou {
		t.Fatalf("a B traduziu a condição da A: achou=%v (%v)", achou, err)
	}
}
