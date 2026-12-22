//go:build integration

package fiscal_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/shopspring/decimal"

	fiscalrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Compra de resíduos sólidos de coletor incentivado (cClassTrib 410016, art.
// 170 da LC 214/2025): CBS 7% de crédito presumido a partir de 2027, IBS só de
// 2029. Sucata de cobre (NCM 7404) fica de fora (§ 3º). Por empresa.
func TestCreditoPresumidoDeResiduosPorCompetencia(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, id := range []int64{a.ID, b.ID} {
			pool.Exec(ctx, `DELETE FROM fiscal_exit_items WHERE fiscal_exit_id IN (SELECT id FROM fiscal_exits WHERE enterprise_id=$1)`, id)
			pool.Exec(ctx, `DELETE FROM fiscal_exits WHERE enterprise_id=$1`, id)
			pool.Exec(ctx, `DELETE FROM fiscal_entry_items WHERE fiscal_entry_id IN (SELECT id FROM fiscal_entries WHERE enterprise_id=$1)`, id)
			pool.Exec(ctx, `DELETE FROM fiscal_entries WHERE enterprise_id=$1`, id)
		}
	})
	propria := func(emp int64, data string, ncm string, total string, status string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,status,created_by,enterprise_id,tipo_documento,finalidade)
			VALUES($1,$2::date,'1102','compra de sucata',$3,$4,$5,0,1) RETURNING id`, testutil.UniqueCode()%1_000_000, data, status, ator, emp).Scan(&id); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, pool, `INSERT INTO fiscal_exit_items(fiscal_exit_id,sequence,cfop,quantity,unit_price,total_price,ncm,description,ibscbs_cclass_enviado)
			VALUES($1,1,'1102',1,$2,$2,$3,'SUCATA','410016')`, id, total, ncm)
		return id
	}
	compra := propria(a.ID, "2027-03-10", "72044900", "1000.00", "AUTHORIZED") // sucata de ferro: 70,00
	// Entradas próprias que não são compra: devolução de venda (4), nota de
	// crédito (5) sobre venda de sucata e nota inativa — fora.
	testutil.Exec(t, pool, `UPDATE fiscal_exits SET finalidade = 4 WHERE id = $1`, propria(a.ID, "2027-03-13", "72044900", "300.00", "AUTHORIZED"))
	testutil.Exec(t, pool, `UPDATE fiscal_exits SET finalidade = 5, tipo_nota_ajuste = '04', nota_ajustada_id = $2 WHERE id = $1`,
		propria(a.ID, "2027-03-14", "72044900", "400.00", "AUTHORIZED"), compra)
	testutil.Exec(t, pool, `UPDATE fiscal_exits SET is_active = FALSE WHERE id = $1`, propria(a.ID, "2027-03-15", "72044900", "600.00", "AUTHORIZED"))
	propria(a.ID, "2027-03-11", "74040000", "500.00", "AUTHORIZED")  // cobre: fora
	propria(a.ID, "2027-03-12", "72044900", "800.00", "CANCELLED")   // cancelada: fora
	propria(a.ID, "2027-04-01", "72044900", "900.00", "AUTHORIZED")  // outra competência
	propria(b.ID, "2027-03-10", "72044900", "9999.00", "AUTHORIZED") // outra empresa
	// NF-e recebida de cooperativa de catadores com o 410016.
	var ent int64
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_entries(numero_nf,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,status,is_active,created_by,enterprise_id)
		VALUES($1,'2027-03-05','2027-03-06','11444777000161','COOPERATIVA DE CATADORES','APPROVED',TRUE,$2,$3) RETURNING id`, testutil.UniqueCode()%1_000_000, ator, a.ID).Scan(&ent); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO fiscal_entry_items(fiscal_entry_id,sequence,cfop,quantity,unit_price,total_price,ncm,cclass_trib) VALUES($1,1,'1102',1,200,200,'72044900','410016')`, ent)
	// Devolução de venda de sucata emitida pelo cliente (CFOP 1202): fora.
	testutil.Exec(t, pool, `INSERT INTO fiscal_entry_items(fiscal_entry_id,sequence,cfop,quantity,unit_price,total_price,ncm,cclass_trib) VALUES($1,2,'1202',1,50,50,'72044900','410016')`, ent)

	// A própria NF-e de compra lançada também como recebida (mesma chave): conta uma vez.
	chave := fmt.Sprintf("4127030000000000000055001%019d", testutil.UniqueCode())
	testutil.Exec(t, pool, `UPDATE fiscal_exits SET chave_acesso = $2 WHERE id = $1`, compra, chave)
	var dup int64
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_entries(numero_nf,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,status,is_active,created_by,enterprise_id,chave_acesso)
		VALUES($1,'2027-03-10','2027-03-10','11444777000161','A MESMA','APPROVED',TRUE,$2,$3,$4) RETURNING id`, testutil.UniqueCode()%1_000_000, ator, a.ID, chave).Scan(&dup); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO fiscal_entry_items(fiscal_entry_id,sequence,cfop,quantity,unit_price,total_price,ncm,cclass_trib) VALUES($1,1,'1102',1,1000,1000,'72044900','410016')`, dup)

	repo := fiscalrepo.NewReformaPG(pool)
	linhas, err := repo.CreditoPresumidoResiduos(a.Ctx, 2027, 3)
	if err != nil {
		t.Fatal(err)
	}
	soma := map[string]decimal.Decimal{}
	for _, l := range linhas {
		soma[l.Origem] = soma[l.Origem].Add(l.CreditoCBS)
		if !l.CreditoIBS.IsZero() {
			t.Fatalf("IBS só a partir de 2029: %+v", l)
		}
	}
	if len(linhas) != 3 || soma["PROPRIA"].StringFixed(2) != "70.00" || soma["RECEBIDA"].StringFixed(2) != "14.00" {
		t.Fatalf("A em 03/2027: %+v", linhas)
	}
	for _, l := range linhas {
		if l.NCM == "74040000" && !l.CreditoCBS.IsZero() || l.NCM == "74040000" && l.Excluida == "" {
			t.Fatalf("cobre sem crédito e com o motivo: %+v", l)
		}
	}
	if lb, _ := repo.CreditoPresumidoResiduos(b.Ctx, 2027, 3); len(lb) != 1 || lb[0].CreditoCBS.StringFixed(2) != "699.93" {
		t.Fatalf("B só vê a própria: %+v", lb)
	}
}
