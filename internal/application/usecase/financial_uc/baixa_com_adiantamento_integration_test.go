//go:build integration

package financial_uc_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/financial_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	financialpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-073: título de R$ 1.000 com R$ 400 de adiantamento abatido; a baixa dos
// R$ 600 fechava o título com valor_recebido = 600 (sobrescrevia o abatido).
// QA-075: cancelar crédito de devolução (sem conta bancária) dava erro 500.
func TestBaixaDoSaldoDepoisDoAdiantamento(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []int64{a.ID, b.ID} {
			for _, q := range []string{`DELETE FROM fluxo_caixa WHERE enterprise_id=$1`, `DELETE FROM contas_receber WHERE enterprise_id=$1`,
				`DELETE FROM adiantamentos WHERE enterprise_id=$1`, `DELETE FROM contas_bancarias WHERE enterprise_id=$1`} {
				_, _ = pool.Exec(bg, q, e)
			}
		}
	})
	var cr, conta int64
	if err := pool.QueryRow(bg, `INSERT INTO contas_bancarias(banco,agencia,conta,descricao,saldo_inicial,is_active,created_by,enterprise_id)
		VALUES('341','1','1','Itaú',0,TRUE,$1,$2) RETURNING id`, ator, a.ID).Scan(&conta); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO contas_receber(numero_documento,data_emissao,data_vencimento,valor_bruto,valor_recebido,status,criado_por,enterprise_id,is_active)
		VALUES('NF 10',$1::date,$1::date+30,1000,400,'PENDENTE',$2,$3,TRUE) RETURNING id`, time.Now(), ator, a.ID).Scan(&cr); err != nil {
		t.Fatal(err)
	}
	fin := financialpg.NewFinancialRepositoryPG(pool)
	uc := &financial_uc.BaixarContaReceberUseCase{Repo: fin, Auth: &auth.AuthService{}, FiscalRepo: fiscalpg.NewFiscalRepositoryPG(pool)}
	hoje := time.Now().Format("2006-01-02")
	if err := uc.Execute(a.Ctx, cr, request.BaixarContaReceberDTO{ContaBancariaID: conta, ValorRecebido: decimal.NewFromInt(700), DataRecebimento: hoje}); err == nil {
		t.Fatal("baixou 700 num saldo de 600")
	}
	if err := uc.Execute(a.Ctx, cr, request.BaixarContaReceberDTO{ContaBancariaID: conta, ValorRecebido: decimal.NewFromInt(600), DataRecebimento: hoje}); err != nil {
		t.Fatal(err)
	}
	var recebido decimal.Decimal
	var status string
	_ = pool.QueryRow(bg, `SELECT valor_recebido, status FROM contas_receber WHERE id=$1`, cr).Scan(&recebido, &status)
	if !recebido.Equal(decimal.NewFromInt(1000)) || status != "RECEBIDO" {
		t.Fatalf("depois da baixa: recebido %s situação %s, quer 1000 RECEBIDO", recebido, status)
	}

	var credito int64
	if err := pool.QueryRow(bg, `INSERT INTO adiantamentos(tipo,data_adiantamento,valor_original,enterprise_id,status,is_active)
		VALUES('RECEBER',$1::date,50,$2,'ABERTO',TRUE) RETURNING id`, time.Now(), a.ID).Scan(&credito); err != nil {
		t.Fatal(err)
	}
	if _, err := fin.CancelarAdiantamentoAtomico(a.Ctx, credito, "teste", ator); err == nil {
		t.Fatal("cancelou crédito de devolução pelo caminho do banco")
	}
}
