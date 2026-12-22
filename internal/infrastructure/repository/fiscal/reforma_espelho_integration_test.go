//go:build integration

package fiscal_test

import (
	"context"
	"testing"
	"time"

	fiscalrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Devolução: cada linha traz o cClassTrib que a linha devolvida levou e o ano
// da nota devolvida — da venda da empresa ou da nota do fornecedor. A linha
// que aponta para nota de outra empresa não espelha nada.
func TestCandidatosDaDevolucaoEspelhamANotaDevolvida(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, id := range []int64{a.ID, b.ID} {
			pool.Exec(ctx, `DELETE FROM fiscal_exit_items WHERE fiscal_exit_id IN (SELECT id FROM fiscal_exits WHERE enterprise_id=$1)`, id)
			pool.Exec(ctx, `DELETE FROM fiscal_exits WHERE enterprise_id=$1 AND nota_ajustada_id IS NOT NULL`, id)
			pool.Exec(ctx, `DELETE FROM fiscal_exits WHERE enterprise_id=$1`, id)
			pool.Exec(ctx, `DELETE FROM fiscal_entries WHERE enterprise_id=$1`, id)
		}
	})
	nota := func(emp int64, em time.Time, finalidade int) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,status,created_by,enterprise_id,finalidade)
			VALUES($1,$2::date,'5101','x','AUTHORIZED',$3,$4,$5) RETURNING id`, testutil.UniqueCode()%1_000_000, em, ator, emp, finalidade).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	linha := func(nota int64, cols string, vals ...any) int64 {
		var id int64
		args := append([]any{nota}, vals...)
		if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exit_items(fiscal_exit_id,sequence,cfop,quantity,unit_price,total_price`+cols+`) VALUES ($1,1,'5101',1,100,100`+placeholders(len(vals))+`) RETURNING id`, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	venda := nota(a.ID, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), 1)
	lVenda := linha(venda, ",ibscbs_cst_enviado,ibscbs_cclass_enviado", "200", "200030")
	var compra, lCompra int64
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_entries(numero_nf,serie,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,valor_produtos,valor_total,status,stock_status,created_by,enterprise_id)
		VALUES(1,'1','2026-11-03','2026-11-04','27785001000145','TUBOS LTDA',100,100,'APPROVED','CONCLUIDO',$1,$2) RETURNING id`, ator, a.ID).Scan(&compra); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_entry_items(fiscal_entry_id,sequence,cfop,quantity,unit_price,total_price,cst_ibscbs,cclass_trib,gera_credito_ibscbs,valor_ibs,valor_cbs) VALUES ($1,1,'1101',4,25,100,'000','000001',TRUE,0.40,41.60) RETURNING id`,
		compra).Scan(&lCompra); err != nil {
		t.Fatal(err)
	}

	jan := time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)
	devA := nota(a.ID, jan, 4)
	dVenda := linha(devA, ",fiscal_exit_item_origem_id", lVenda)
	dCompra := linha(devA, ",fiscal_entry_item_id", lCompra)
	devB := nota(b.ID, jan, 4)
	dB := linha(devB, ",fiscal_exit_item_origem_id", lVenda)
	normal := nota(a.ID, jan, 1)
	dNormal := linha(normal, ",fiscal_exit_item_origem_id", lVenda) // só a devolução espelha

	var credito int64
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,status,created_by,enterprise_id,finalidade,tipo_nota_ajuste,nota_ajustada_id,tipo_documento)
		VALUES(1,$1::date,'1949','x','DRAFT',$2,$3,5,'04',$4,0) RETURNING id`, jan, ator, a.ID, venda).Scan(&credito); err != nil {
		t.Fatal(err)
	}
	dCredito := linha(credito, ",fiscal_exit_item_origem_id", lVenda)

	repo := fiscalrepo.NewReformaPG(pool)
	if cC, err := repo.CandidatosDaNota(a.Ctx, credito); err != nil || cC[dCredito].Espelho != "200030" || cC[dCredito].AnoOrigem != 2026 {
		t.Fatalf("nota de crédito espelha a venda: %+v %v", cC[dCredito], err)
	}
	cA, err := repo.CandidatosDaNota(a.Ctx, devA)
	if err != nil {
		t.Fatal(err)
	}
	if c := cA[dVenda]; c.Espelho != "200030" || c.AnoOrigem != 2026 {
		t.Fatalf("espelho da venda: %+v", c)
	}
	if c := cA[dCompra]; c.Espelho != "000001" || c.AnoOrigem != 2026 {
		t.Fatalf("espelho da compra: %+v", c)
	}
	// Venda de fevereiro de 2027 (antes do início da cobrança, STF) espelha as
	// alíquotas de teste de 2026; de março em diante, as de 2027.
	for _, c := range []struct {
		data string
		ano  int
	}{{"2027-02-26", 2026}, {"2027-03-01", 2027}} {
		testutil.Exec(t, pool, `UPDATE fiscal_exits SET data_emissao = $2::date WHERE id = $1`, venda, c.data)
		if cv, err := repo.CandidatosDaNota(a.Ctx, devA); err != nil || cv[dVenda].AnoOrigem != c.ano {
			t.Fatalf("venda de %s: ano das alíquotas %d, quer %d (%v)", c.data, cv[dVenda].AnoOrigem, c.ano, err)
		}
	}
	testutil.Exec(t, pool, `UPDATE fiscal_exits SET data_emissao = '2026-12-15' WHERE id = $1`, venda)
	// Devolve 1 de 4: o crédito da entrada (42,00) na proporção = 10,50.
	if c := cA[dCompra]; c.CreditoOrigem == nil || c.CreditoOrigem.StringFixed(2) != "10.50" {
		t.Fatalf("crédito proporcional da entrada: %v", c.CreditoOrigem)
	}
	if c := cA[dVenda]; c.CreditoOrigem != nil {
		t.Fatalf("devolução de venda não tem crédito de entrada: %v", c.CreditoOrigem)
	}
	cB, err := repo.CandidatosDaNota(b.Ctx, devB)
	if err != nil {
		t.Fatal(err)
	}
	if c := cB[dB]; c.Espelho != "" || c.AnoOrigem != 0 {
		t.Fatalf("B espelhou a venda da A: %+v", c)
	}
	if cN, _ := repo.CandidatosDaNota(a.Ctx, normal); cN[dNormal].Espelho != "" {
		t.Fatalf("nota normal não espelha: %+v", cN[dNormal])
	}
}

func placeholders(n int) string {
	s := ""
	for i := 0; i < n; i++ {
		s += ",$" + string(rune('2'+i))
	}
	return s
}
