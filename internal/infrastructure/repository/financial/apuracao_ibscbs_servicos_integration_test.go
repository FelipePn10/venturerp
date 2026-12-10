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
