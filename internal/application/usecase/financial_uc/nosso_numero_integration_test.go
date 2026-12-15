//go:build integration

package financial_uc_test

import (
	"context"
	"testing"
	"time"

	financialpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-076: a remessa grava o nosso número e o retorno acha o título por ele.
// A outra empresa não grava nada no título desta.
func TestRemessaGravaNossoNumeroParaORetorno(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []int64{a.ID, b.ID} {
			_, _ = pool.Exec(bg, `DELETE FROM contas_receber WHERE enterprise_id=$1`, e)
			_, _ = pool.Exec(bg, `DELETE FROM contas_bancarias WHERE enterprise_id=$1`, e)
		}
	})
	conta := func(e int64) (id int64) {
		_ = pool.QueryRow(bg, `INSERT INTO contas_bancarias(banco,agencia,conta,descricao,saldo_inicial,is_active,created_by,enterprise_id)
			VALUES('341','1','1','Itaú',0,TRUE,$1,$2) RETURNING id`, ator, e).Scan(&id)
		return id
	}
	contaA, contaB := conta(a.ID), conta(b.ID)
	var cr int64
	if err := pool.QueryRow(bg, `INSERT INTO contas_receber(numero_documento,data_emissao,data_vencimento,valor_bruto,status,criado_por,enterprise_id,is_active)
		VALUES('NF 1',$1::date,$1::date+30,500,'PENDENTE',$2,$3,TRUE) RETURNING id`, time.Now(), ator, a.ID).Scan(&cr); err != nil {
		t.Fatal(err)
	}
	fin := financialpg.NewFinancialRepositoryPG(pool).(*financialpg.FinancialRepositoryPG)
	if err := fin.RegistrarNossoNumero(b.Ctx, contaB, map[int64]string{cr: "777"}); err == nil {
		t.Fatal("empresa B gravou nosso número no título da A")
	}
	if err := fin.RegistrarNossoNumero(a.Ctx, contaB, map[int64]string{cr: "777"}); err == nil {
		t.Fatal("aceitou a conta bancária da empresa B")
	}
	if err := fin.RegistrarNossoNumero(a.Ctx, contaA, map[int64]string{cr: "777"}); err != nil {
		t.Fatal(err)
	}
	id, _, _, err := fin.ContaReceberPorNossoNumero(a.Ctx, "000777", contaA)
	if err != nil || id != cr {
		t.Fatalf("retorno não achou o título pelo nosso número: %d %v", id, err)
	}
}
