//go:build integration

package financial_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	financialrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Em 2027 o IBS/CBS do CT-e emitido e da NFS-e autorizada é débito da
// apuração, como o da NF-e. CT-e recebido (sem focus_ref), NFS-e não
// autorizada e documento de outra empresa ficam fora.
func TestIntegration_ApuracaoSomaIBSCBSDeCTeENFSe(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	limpar := func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `DELETE FROM nfse WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM fiscal_cte WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
	}
	a, b := testutil.DuasEmpresas(t, pool, limpar)
	repo := financialrepo.NewFinancialRepositoryPG(pool)
	dia := time.Date(2027, 3, 15, 0, 0, 0, 0, time.UTC)

	cte := func(emp int64, status string, ref any, ibs, cbs string) {
		testutil.Exec(t, pool, `INSERT INTO fiscal_cte(enterprise_id,numero_cte,data_emissao,cnpj_emitente,razao_social_emitente,status,focus_ref,valor_ibs,valor_cbs,created_by)
			VALUES($1,1,$2::date,'11222333000181','Emitente',$3,$4,$5,$6,$7)`, emp, dia, status, ref, ibs, cbs, actor)
	}
	nfse := func(emp int64, status, ibs, cbs string) {
		testutil.Exec(t, pool, `INSERT INTO nfse(enterprise_id,data_emissao,status,item_lista_servico,discriminacao,codigo_municipio,valor_servicos,valor_ibs,valor_cbs)
			VALUES($1,$2::date,$3,'14.01','servico','4114203',100,$4,$5)`, emp, dia, status, ibs, cbs)
	}
	cte(a.ID, "AUTORIZADO", "cte1", "0.88", "91.52")
	cte(a.ID, "AUTORIZADO", nil, "5", "50") // recebido de transportadora
	nfse(a.ID, "AUTORIZADA", "0.10", "10.09")
	nfse(a.ID, "RASCUNHO", "1", "10")
	nfse(b.ID, "AUTORIZADA", "7", "70")

	deb, err := repo.GetFiscalDebits(a.Ctx, "03/2027")
	if err != nil {
		t.Fatal(err)
	}
	if !deb["IBS"].Equal(decimal.RequireFromString("0.98")) || !deb["CBS"].Equal(decimal.RequireFromString("101.61")) {
		t.Fatalf("empresa A: IBS %s CBS %s", deb["IBS"], deb["CBS"])
	}
	debB, err := repo.GetFiscalDebits(b.Ctx, "03/2027")
	if err != nil {
		t.Fatal(err)
	}
	if !debB["IBS"].Equal(decimal.NewFromInt(7)) || !debB["CBS"].Equal(decimal.NewFromInt(70)) {
		t.Fatalf("empresa B: IBS %s CBS %s", debB["IBS"], debB["CBS"])
	}
}

// NF-e de entrada própria devolve o IBS/CBS de uma venda: reduz o débito só
// quando a venda de origem é de 2027 em diante (nota de crédito, devolução de
// venda de 2027). Devolução de venda de 2026 (CBS só informativa, nunca
// debitada) e entrada própria sem venda de origem não mexem no débito. A
// devolução de compra (saída) soma como a venda.
func TestIntegration_ApuracaoIBSCBSComNotaDeCreditoEDebito(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `DELETE FROM devolucoes_venda WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
		testutil.Exec(t, pool, `UPDATE fiscal_exits SET devolucao_venda_id = NULL WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM fiscal_exits WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
		testutil.Exec(t, pool, `DELETE FROM fiscal_entries WHERE enterprise_id IN ($1,$2)`, a.ID, b.ID)
	})
	repo := financialrepo.NewFinancialRepositoryPG(pool)
	dia := time.Date(2027, 4, 15, 0, 0, 0, 0, time.UTC)
	nota := func(emp int64, em time.Time, tipo, finalidade int, ibs, cbs string) int64 {
		var id int64
		if err := pool.QueryRow(t.Context(), `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,valor_total,status,created_by,enterprise_id,tipo_documento,finalidade,valor_ibs,valor_cbs)
			VALUES($1,$2::date,'5101','teste',100,'AUTHORIZED',$3,$4,$5,$6,$7,$8) RETURNING id`, testutil.UniqueCode()%1_000_000, em, actor, emp, tipo, finalidade, ibs, cbs).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	devolucao := func(venda, nf int64) {
		var dv int64
		if err := pool.QueryRow(t.Context(), `INSERT INTO devolucoes_venda(enterprise_id,numero,fiscal_exit_id,modo,situacao,motivo,warehouse_id,created_by)
			VALUES($1,$2,$3,'EMISSAO_PROPRIA','EFETIVADA','DEFEITO',$4,$5) RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, venda, almox, actor).Scan(&dv); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, pool, `UPDATE fiscal_exits SET devolucao_venda_id=$1 WHERE id=$2`, dv, nf)
	}
	venda2027 := nota(a.ID, dia, 1, 1, "1.00", "104.00")
	nota(a.ID, dia, 1, 4, "0.20", "20.80") // devolução de compra: estorna o crédito, é débito
	devolucao(venda2027, nota(a.ID, dia, 0, 4, "0.30", "31.20"))
	venda2026 := nota(a.ID, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), 1, 1, "0.10", "9.00")
	devolucao(venda2026, nota(a.ID, dia, 0, 4, "0.40", "41.60")) // venda de 2026: fora
	nota(a.ID, dia, 0, 1, "0.50", "52.00")                       // entrada própria sem venda de origem: fora
	// Devolução em 2027 de compra de 2026: a compra não creditou, a devolução não debita.
	var compra2026 int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO fiscal_entries(numero_nf,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,status,is_active,created_by,enterprise_id)
		VALUES($1,'2026-11-10','2026-11-12','11444777000161','FORNECEDOR','AUTHORIZED',TRUE,$2,$3) RETURNING id`, testutil.UniqueCode()%1_000_000, actor, a.ID).Scan(&compra2026); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `UPDATE fiscal_exits SET fiscal_entry_id=$1 WHERE id=$2`, compra2026, nota(a.ID, dia, 1, 4, "0.06", "5.40"))
	nota(b.ID, dia, 1, 1, "9", "90")
	deb, err := repo.GetFiscalDebits(a.Ctx, "04/2027")
	if err != nil {
		t.Fatal(err)
	}
	if !deb["IBS"].Equal(decimal.RequireFromString("0.9")) || !deb["CBS"].Equal(decimal.RequireFromString("93.6")) {
		t.Fatalf("empresa A: IBS %s CBS %s (quer 1,00+0,20−0,30 e 104+20,80−31,20)", deb["IBS"], deb["CBS"])
	}
	if debB, _ := repo.GetFiscalDebits(b.Ctx, "04/2027"); !debB["CBS"].Equal(decimal.NewFromInt(90)) {
		t.Fatalf("empresa B: CBS %s", debB["CBS"])
	}
}
