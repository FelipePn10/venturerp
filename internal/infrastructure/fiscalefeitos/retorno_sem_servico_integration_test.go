//go:build integration

package fiscalefeitos_test

import (
	"context"
	"testing"
	"time"

	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Nota de beneficiamento SEM serviço (só sobra e sucata, 5903): autorizada, não gera
// título nem movimenta o estoque próprio — o material é do cliente.
func TestEfeitosDaNotaSoDeSobraNaoCobramNemBaixamEstoque(t *testing.T) {
	c := novaNotaAutorizada(t)
	var nota int64
	if err := c.pool.QueryRow(context.Background(),
		`INSERT INTO fiscal_exits(numero_nf, data_emissao, cfop, natureza_operacao, valor_total, valor_produtos, status, created_by, enterprise_id, source_type)
		 VALUES (78, $3::date, '5903', 'Retorno de mercadoria nao aplicada na industrializacao', 104.91, 104.91, 'AUTHORIZED', $1, $2, 'BENEFICIAMENTO') RETURNING id`,
		c.ator, c.empresa, time.Now()).Scan(&nota); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, c.pool, `DELETE FROM fiscal_exit_pendencias WHERE fiscal_exit_id = $1`, nota)
		testutil.Exec(t, c.pool, `DELETE FROM contas_receber WHERE fiscal_exit_id = $1`, nota)
		testutil.Exec(t, c.pool, `DELETE FROM fiscal_exit_items WHERE fiscal_exit_id = $1`, nota)
		testutil.Exec(t, c.pool, `DELETE FROM fiscal_exits WHERE id = $1`, nota)
	})
	testutil.Exec(t, c.pool, `INSERT INTO fiscal_exit_items(fiscal_exit_id, sequence, cfop, quantity, unit_price, total_price, cst_icms, cst_pis, cst_cofins, codigo_produto)
		VALUES ($1, 1, '5903', 2, 36.93, 73.86, '50', '49', '49', '11000155'),
		       ($1, 2, '5903', 1, 31.05, 31.05, '50', '49', '49', '10018009')`, nota)

	falhar := false
	ef := c.efeitos(t, &falhar)
	if err := ef.Registrar(c.ctx, nota, fiscalentity.PendenciaAutorizacao, c.ator); err != nil {
		t.Fatal(err)
	}
	if err := ef.Executar(c.ctx, nota, fiscalentity.PendenciaAutorizacao, c.ator); err != nil {
		t.Fatalf("efeitos da nota só de sobra: %v", err)
	}
	contar := func(sql string) int {
		var n int
		if err := c.pool.QueryRow(context.Background(), sql, nota).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := contar(`SELECT count(*) FROM contas_receber WHERE fiscal_exit_id = $1`); n != 0 {
		t.Fatalf("títulos = %d: nota sem serviço não cobra", n)
	}
	if n := contar(`SELECT count(*) FROM stock_movements WHERE reference_type = 'NF_SAIDA' AND reference_code = $1`); n != 0 {
		t.Fatalf("movimentos de estoque = %d: sobra do cliente não é estoque próprio", n)
	}
	pend, err := ef.DaNota(c.ctx, nota)
	if err != nil {
		t.Fatal(err)
	}
	if len(pend) != 1 || pend[0].Situacao != "RESOLVIDA" {
		t.Fatalf("pendência = %+v, quer RESOLVIDA", pend)
	}
}
