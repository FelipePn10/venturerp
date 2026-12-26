//go:build integration

package financial_test

import (
	"context"
	"testing"
	"time"

	financialpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O código de barras diz para quem o banco paga o boleto. Trocado depois da
// aprovação, o título aprovado pagava um boleto que o aprovador nunca viu:
// a troca devolve o título para aprovação. Regravar o mesmo código não devolve,
// e a empresa B não mexe no título da A.
func TestIntegration_CodigoDeBarrasTrocadoVoltaParaAprovacao(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, a.ID)
	})
	var titulo int64
	if err := pool.QueryRow(bg, `INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,status,status_aprovacao,aprovado_por,data_aprovacao,criado_por,enterprise_id,is_active,forma_pagamento)
		VALUES('NF 77',$1::date,$1::date + 20,100,'APROVADO','APROVADO',$2,NOW(),$2,$3,TRUE,'BOLETO') RETURNING id`, time.Now(), ator, a.ID).Scan(&titulo); err != nil {
		t.Fatal(err)
	}
	situacao := func() (status, aprovacao string, aprovador bool) {
		t.Helper()
		if err := pool.QueryRow(bg, `SELECT status, status_aprovacao, aprovado_por IS NOT NULL FROM contas_pagar WHERE id=$1`, titulo).Scan(&status, &aprovacao, &aprovador); err != nil {
			t.Fatal(err)
		}
		return
	}
	repo := financialpg.NewPagamentosBanco(pool)
	codigo := "34191000000000100001090000000000012345670000"
	if err := repo.SalvarCodigoBarras(b.Ctx, titulo, codigo); err == nil {
		t.Fatal("a empresa B gravou o código de barras no título da A")
	}
	if s, ap, _ := situacao(); s != "APROVADO" || ap != "APROVADO" {
		t.Fatalf("a tentativa da empresa B mexeu no título: %s/%s", s, ap)
	}
	if err := repo.SalvarCodigoBarras(a.Ctx, titulo, codigo); err != nil {
		t.Fatal(err)
	}
	if s, ap, aprovador := situacao(); s != "PENDENTE" || ap != "PENDENTE" || aprovador {
		t.Fatalf("código de barras incluído depois da aprovação: ficou %s/%s (aprovador ainda gravado: %v)", s, ap, aprovador)
	}
	// Aprovado de novo, regravar o mesmo código não mexe na aprovação.
	if _, err := pool.Exec(bg, `UPDATE contas_pagar SET status='APROVADO', status_aprovacao='APROVADO', aprovado_por=$2, data_aprovacao=NOW() WHERE id=$1`, titulo, ator); err != nil {
		t.Fatal(err)
	}
	if err := repo.SalvarCodigoBarras(a.Ctx, titulo, codigo); err != nil {
		t.Fatal(err)
	}
	if s, ap, _ := situacao(); s != "APROVADO" || ap != "APROVADO" {
		t.Fatalf("regravar o mesmo código desfez a aprovação: %s/%s", s, ap)
	}
	if err := repo.SalvarCodigoBarras(a.Ctx, titulo, "23790000000000100001090000000000099999990000"); err != nil {
		t.Fatal(err)
	}
	if s, ap, _ := situacao(); s != "PENDENTE" || ap != "PENDENTE" {
		t.Fatalf("trocar o código de barras do título aprovado não devolveu à aprovação: %s/%s", s, ap)
	}
}
