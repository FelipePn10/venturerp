//go:build integration

package fiscal_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	fiscalrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Venda ao governo: o ente vem do cliente DA EMPRESA da nota (o mesmo código
// em outra empresa não vale) e o redutor, do ano da emissão.
func TestCompraGovDaNotaPeloClienteDaEmpresa(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	ator := testutil.Actor(t, pool)
	code := testutil.UniqueCode()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, id := range []int64{a.ID, b.ID} {
			pool.Exec(ctx, `DELETE FROM fiscal_exits WHERE enterprise_id=$1`, id)
			pool.Exec(ctx, `DELETE FROM customers WHERE enterprise_id=$1`, id)
		}
		pool.Exec(ctx, `DELETE FROM ibscbs_redutor_compra_gov WHERE ano = 2098`)
	})
	testutil.Exec(t, pool, `INSERT INTO customers(code,name,document_number,created_by,enterprise_id) VALUES($1,'PREFEITURA','11222333000144',$2,$3)`, code, ator, a.ID)
	testutil.Exec(t, pool, `INSERT INTO customers(code,name,document_number,created_by,enterprise_id) VALUES($1,'EMPRESA COMUM','11444777000161',$2,$3)`, code, ator, b.ID)
	repo := fiscalrepo.NewReformaPG(pool)
	ente := 4
	if err := repo.DefinirEnteDoCliente(a.Ctx, code, &ente); err != nil {
		t.Fatal(err)
	}
	if err := repo.SalvarRedutorCompraGov(a.Ctx, 2098, decimal.RequireFromString("12.5"), nil, ator); err != nil {
		t.Fatal(err)
	}
	nota := func(emp int64) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,status,created_by,enterprise_id,customer_code)
			VALUES($1,$2::date,'5101','x','DRAFT',$3,$4,$5) RETURNING id`, testutil.UniqueCode()%1_000_000, time.Date(2098, 3, 1, 0, 0, 0, 0, time.UTC), ator, emp, code).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	cg, err := repo.CompraGovDaNota(a.Ctx, nota(a.ID))
	if err != nil || cg.Ente != 4 || !cg.Redutor.Equal(decimal.RequireFromString("12.5")) {
		t.Fatalf("empresa A: %+v %v", cg, err)
	}
	if cg, _ := repo.CompraGovDaNota(b.Ctx, nota(b.ID)); cg.Ente != 0 {
		t.Fatalf("o cliente de B com o mesmo código não é ente: %+v", cg)
	}
	// B não marca o cliente da A (não o enxerga).
	if err := repo.DefinirEnteDoCliente(b.Ctx, code+1_000_000, &ente); err == nil {
		t.Fatal("cliente inexistente na empresa devia dar não encontrado")
	}
	lista, err := repo.ClientesEntesGovernamentais(b.Ctx)
	if err != nil || len(lista) != 0 {
		t.Fatalf("B não lista os entes da A: %+v %v", lista, err)
	}
	if lista, _ := repo.ClientesEntesGovernamentais(a.Ctx); len(lista) != 1 || lista[0].Ente != 4 || lista[0].Nome != "PREFEITURA" {
		t.Fatalf("A lista o ente: %+v", lista)
	}
	if err := repo.DefinirEnteDoCliente(a.Ctx, code, nil); err != nil {
		t.Fatal(err)
	}
	if cg, _ := repo.CompraGovDaNota(a.Ctx, nota(a.ID)); cg.Ente != 0 {
		t.Fatalf("ente retirado: %+v", cg)
	}
}
