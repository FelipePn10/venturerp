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

// QA-102: a baixa pelo retorno do banco usa o valor que o banco debitou — sem
// juros e multa estimados por cima, e aceitando o boleto pago com encargos.
func TestBaixaPeloRetornoUsaOValorDoBanco(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{`DELETE FROM fluxo_caixa WHERE enterprise_id=$1`, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, `DELETE FROM contas_bancarias WHERE enterprise_id=$1`} {
			_, _ = pool.Exec(bg, q, a.ID)
		}
	})
	var conta int64
	if err := pool.QueryRow(bg, `INSERT INTO contas_bancarias(banco,agencia,conta,descricao,saldo_inicial,is_active,created_by,enterprise_id) VALUES('341','1','1','Itaú',0,TRUE,$1,$2) RETURNING id`, ator, a.ID).Scan(&conta); err != nil {
		t.Fatal(err)
	}
	vencido := func() int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,status,status_aprovacao,criado_por,enterprise_id,is_active)
			VALUES('NF 1',$1::date - 40,$1::date - 10,1000,'PENDENTE','APROVADO',$2,$3,TRUE) RETURNING id`, time.Now(), ator, a.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	uc := &financial_uc.BaixarContaPagarUseCase{Repo: financialpg.NewFinancialRepositoryPG(pool), Auth: &auth.AuthService{}, FiscalRepo: fiscalpg.NewFiscalRepositoryPG(pool)}
	hoje := time.Now().Format("2006-01-02")
	conferir := func(cp int64, pago, juros, saida string) {
		t.Helper()
		var vp, j, f decimal.Decimal
		if err := pool.QueryRow(bg, `SELECT valor_pago, COALESCE(juros,0)+COALESCE(multa,0), (SELECT SUM(valor) FROM fluxo_caixa WHERE contas_pagar_id=$1) FROM contas_pagar WHERE id=$1`, cp).Scan(&vp, &j, &f); err != nil {
			t.Fatal(err)
		}
		if !vp.Equal(decimal.RequireFromString(pago)) || !j.Equal(decimal.RequireFromString(juros)) || !f.Equal(decimal.RequireFromString(saida)) {
			t.Fatalf("pago %s encargos %s saída do caixa %s; esperado %s %s %s", vp, j, f, pago, juros, saida)
		}
	}
	// Atrasado, o banco pagou só o valor: sai do caixa exatamente isso.
	semEncargo := vencido()
	if err := uc.Execute(a.Ctx, semEncargo, request.BaixarContaPagarDTO{ContaBancariaID: conta, ValorPago: decimal.NewFromInt(1000), DataPagamento: hoje, ValorTotalDoBanco: true}); err != nil {
		t.Fatal(err)
	}
	conferir(semEncargo, "1000", "0", "1000")
	// Boleto pago com encargos: o principal quita o título e o resto é juros.
	comEncargo := vencido()
	if err := uc.Execute(a.Ctx, comEncargo, request.BaixarContaPagarDTO{ContaBancariaID: conta, ValorPago: decimal.RequireFromString("1023.40"), DataPagamento: hoje, ValorTotalDoBanco: true}); err != nil {
		t.Fatalf("boleto atrasado pago com encargos: %v", err)
	}
	conferir(comEncargo, "1000", "23.40", "1023.40")
}
