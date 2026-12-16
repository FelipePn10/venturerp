//go:build integration

package financial_test

import (
	"context"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/financial/pagamento"
	financialpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// contas_pagar.fornecedor_id é o CÓDIGO do fornecedor. Com o código de um
// fornecedor igual ao id de outro, a remessa tem de pagar o certo — com o
// nome, o CNPJ e a chave PIX da conta padrão dele.
func TestIntegration_RemessaPegaFornecedorPeloCodigo(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{`DELETE FROM contas_pagar WHERE enterprise_id=$1`, `DELETE FROM contas_bancarias WHERE enterprise_id=$1`,
			`DELETE FROM suppliers WHERE enterprise_id=$1`} {
			_, _ = pool.Exec(bg, q, a.ID)
		}
	})
	scan := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(bg, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	codigoCerto := testutil.UniqueCode()
	certo := scan(`INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id)
		VALUES($1,'Fornecedor Certo','CNPJ','52454668000102',$2,$3) RETURNING id`, codigoCerto, ator, a.ID)
	// O outro fornecedor tem id = código do certo: o JOIN por id pegaria este.
	scan(`INSERT INTO suppliers(id,code,name,document_type,document_number,created_by,enterprise_id)
		VALUES($1,$2,'Fornecedor Errado','CNPJ','11222333000181',$3,$4) RETURNING id`, codigoCerto, testutil.UniqueCode(), ator, a.ID)
	scan(`INSERT INTO supplier_bank_accounts(enterprise_id,supplier_id,pix_key_type,pix_key,is_default)
		VALUES($1,$2,'EMAIL','pagar@certo.com',TRUE) RETURNING id`, a.ID, certo)
	conta := scan(`INSERT INTO contas_bancarias(banco,agencia,conta,digito,descricao,saldo_inicial,is_active,created_by,enterprise_id)
		VALUES('341','1234','56789','0','Itaú',0,TRUE,$1,$2) RETURNING id`, ator, a.ID)
	titulo := scan(`INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,status,status_aprovacao,criado_por,enterprise_id,is_active,fornecedor_id)
		VALUES('NF 1',$1::date,$1::date + 5,100,'PENDENTE','APROVADO',$2,$3,TRUE,$4) RETURNING id`, time.Now(), ator, a.ID, codigoCerto)

	ts, err := financialpg.NewPagamentosBanco(pool).Titulos(a.Ctx, conta, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range ts {
		if tt.ContaPagarID != titulo {
			continue
		}
		if tt.Favorecido != "Fornecedor Certo" || tt.CPFCNPJ != "52454668000102" || tt.ChavePix != "pagar@certo.com" {
			t.Fatalf("título lido com o favorecido errado: %q %q pix %q", tt.Favorecido, tt.CPFCNPJ, tt.ChavePix)
		}
		if tt.Meio != pagamento.PIX || tt.Problema != "" {
			t.Fatalf("título de fornecedor com PIX: meio %q problema %q", tt.Meio, tt.Problema)
		}
		return
	}
	t.Fatal("título não apareceu na lista da remessa")
}
