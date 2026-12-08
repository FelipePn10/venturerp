//go:build integration

package fiscal_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	repository "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-023: título de 1.000 abatido em 400 pela devolução e com os 600 restantes
// pagos depois. Cancelar a devolução tem de reabrir o título devendo 400 — antes
// o desconto saía e o título ficava PAGO, sumindo com a dívida.
func TestEstornoDaDevolucaoReabreTituloPagoDepois(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	ctx := context.Background()
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {})
	var exitID, cpID int64
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,created_by,enterprise_id,status,chave_acesso)
		VALUES ($1,$2::date,'5202','Devolução de compra',$3,$4,'AUTHORIZED','41000000000000000000000000000000000000000000') RETURNING id`,
		testutil.UniqueCode()%1_000_000, time.Now(), ator, a.ID).Scan(&exitID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,desconto,valor_pago,status,data_pagamento,criado_por,enterprise_id)
		VALUES ('NF-1000',$1::date,$1::date,1000,400,600,'PAGO',$1::date,$2,$3) RETURNING id`, time.Now(), ator, a.ID).Scan(&cpID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(ctx, `DELETE FROM fiscal_return_settlements WHERE fiscal_exit_id=$1`, exitID)
		pool.Exec(ctx, `DELETE FROM contas_pagar WHERE id=$1`, cpID)
		pool.Exec(ctx, `DELETE FROM fiscal_exits WHERE id=$1`, exitID)
	})
	testutil.Exec(t, pool, `INSERT INTO fiscal_return_settlements(enterprise_id,fiscal_exit_id,conta_pagar_id,valor,quitou_titulo) VALUES ($1,$2,$3,400,false)`, a.ID, exitID, cpID)

	repo := repository.NewFiscalRepositoryPG(pool).(*repository.FiscalRepositoryPG)
	if err := repo.ChecarEstornoDevolucao(a.Ctx, exitID); err != nil {
		t.Fatalf("a checagem recusou o estorno: %v", err)
	}
	if err := repo.EstornarDevolucao(a.Ctx, exitID, time.Now()); err != nil {
		t.Fatal(err)
	}
	var status string
	var desconto decimal.Decimal
	var pagoEm *time.Time
	if err := pool.QueryRow(ctx, `SELECT status, desconto, data_pagamento FROM contas_pagar WHERE id=$1`, cpID).Scan(&status, &desconto, &pagoEm); err != nil {
		t.Fatal(err)
	}
	if status != "PENDENTE" || !desconto.IsZero() || pagoEm != nil {
		t.Fatalf("título depois do estorno: status %s, desconto %s, pago em %v — quer PENDENTE devendo 400", status, desconto, pagoEm)
	}
}
