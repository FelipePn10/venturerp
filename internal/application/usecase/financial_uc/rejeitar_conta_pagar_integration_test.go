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

// QA-065: "Rejeitar" chamava a aprovação e liberava o título para pagamento.
// Agora fica REJEITADO com o motivo, nenhuma baixa o paga e a outra empresa
// não rejeita o título desta.
func TestRejeitarContaPagar(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []int64{a.ID, b.ID} {
			_, _ = pool.Exec(bg, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, e)
			_, _ = pool.Exec(bg, `DELETE FROM contas_bancarias WHERE enterprise_id=$1`, e)
		}
	})
	var cp, conta int64
	if err := pool.QueryRow(bg, `INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,status,status_aprovacao,criado_por,enterprise_id,is_active)
		VALUES('NF DUPLICADA',$1::date,$1::date+5,100,'PENDENTE','PENDENTE',$2,$3,TRUE) RETURNING id`, time.Now(), ator, a.ID).Scan(&cp); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO contas_bancarias(banco,agencia,conta,descricao,saldo_inicial,is_active,created_by,enterprise_id)
		VALUES('341','1','1','Itaú',0,TRUE,$1,$2) RETURNING id`, ator, a.ID).Scan(&conta); err != nil {
		t.Fatal(err)
	}
	fin := financialpg.NewFinancialRepositoryPG(pool)
	uc := &financial_uc.ApproveContaPagarUseCase{Repo: fin, Auth: &auth.AuthService{}}

	if err := uc.Reject(a.Ctx, cp, "  "); err == nil {
		t.Fatal("rejeição sem motivo aceita")
	}
	if err := uc.Reject(b.Ctx, cp, "cobrança duplicada"); err == nil {
		t.Fatal("empresa B rejeitou título da A")
	}
	if err := uc.Reject(a.Ctx, cp, "cobrança duplicada"); err != nil {
		t.Fatal(err)
	}
	var ap, motivo, st string
	_ = pool.QueryRow(bg, `SELECT status_aprovacao, COALESCE(motivo_rejeicao,''), status FROM contas_pagar WHERE id=$1`, cp).Scan(&ap, &motivo, &st)
	if ap != "REJEITADO" || motivo != "cobrança duplicada" || st != "PENDENTE" {
		t.Fatalf("depois de rejeitar: aprovação %s, motivo %q, situação %s", ap, motivo, st)
	}

	baixa := &financial_uc.BaixarContaPagarUseCase{Repo: fin, Auth: &auth.AuthService{}, FiscalRepo: fiscalpg.NewFiscalRepositoryPG(pool)}
	err := baixa.Execute(a.Ctx, cp, request.BaixarContaPagarDTO{DataPagamento: time.Now().Format("2006-01-02"), ValorPago: decimal.NewFromInt(100), ContaBancariaID: conta})
	if err == nil {
		t.Fatal("título rejeitado foi pago")
	}

	// O aprovador muda de ideia: aprova, e o motivo da rejeição sai.
	if err := uc.Execute(a.Ctx, cp); err != nil {
		t.Fatal(err)
	}
	_ = pool.QueryRow(bg, `SELECT status_aprovacao, COALESCE(motivo_rejeicao,'') FROM contas_pagar WHERE id=$1`, cp).Scan(&ap, &motivo)
	if ap != "APROVADO" || motivo != "" {
		t.Fatalf("aprovado depois: %s %q", ap, motivo)
	}
}
