//go:build integration

package financial_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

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
	confirmarContas(t, pool, a.ID, ator)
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

// A remessa paga só na conta PRINCIPAL, em nome do titular dela; não paga
// fornecedor bloqueado para pagamento nem título lançado para boleto sem a linha.
func TestIntegration_RemessaContaPrincipalTitularBloqueioEBoleto(t *testing.T) {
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
	fornecedor := func(nome, cnpj string) (int64, int64) {
		code := testutil.UniqueCode()
		id := scan(`INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id)
			VALUES($1,$2,'CNPJ',$3,$4,$5) RETURNING id`, code, nome, cnpj, ator, a.ID)
		return code, id
	}
	titulo := func(code int64, forma string) int64 {
		return scan(`INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,status,status_aprovacao,criado_por,enterprise_id,is_active,fornecedor_id,forma_pagamento)
			VALUES('NF',$1::date,$1::date + 5,100,'PENDENTE','APROVADO',$2,$3,TRUE,$4,NULLIF($5,'')) RETURNING id`, time.Now(), ator, a.ID, code, forma)
	}
	// 1) Só conta não principal: não paga nela.
	semPrincipal, idSem := fornecedor("Sem Principal", "52454668000102")
	scan(`INSERT INTO supplier_bank_accounts(enterprise_id,supplier_id,pix_key_type,pix_key,is_default)
		VALUES($1,$2,'EMAIL','nao@usar.com',FALSE) RETURNING id`, a.ID, idSem)
	t1 := titulo(semPrincipal, "")
	// 2) Conta principal de um terceiro: favorecido e documento do titular.
	terceiro, idTer := fornecedor("Fornecedor Dono", "11222333000181")
	scan(`INSERT INTO supplier_bank_accounts(enterprise_id,supplier_id,bank_code,agency,account,account_type,holder_name,holder_document,is_default)
		VALUES($1,$2,'237','2201','7788','CORRENTE','Factoring Titular','11444777000161',TRUE) RETURNING id`, a.ID, idTer)
	t2 := titulo(terceiro, "")
	// 3) Bloqueado para pagamento.
	bloqueado, idBloq := fornecedor("Bloqueado", "33000167000101")
	scan(`INSERT INTO supplier_bank_accounts(enterprise_id,supplier_id,pix_key_type,pix_key,is_default)
		VALUES($1,$2,'EMAIL','b@b.com',TRUE) RETURNING id`, a.ID, idBloq)
	if _, err := pool.Exec(bg, `UPDATE suppliers SET blocked=TRUE, block_reason='teste', block_scope='PAGAMENTO' WHERE id=$1`, idBloq); err != nil {
		t.Fatal(err)
	}
	t3 := titulo(bloqueado, "")
	// 4) Título lançado para boleto, sem a linha digitável, de fornecedor com PIX.
	t4 := titulo(terceiro, "BOLETO")
	// 5) A nota importada lança toda duplicata como BOLETO: fornecedor que declara
	// receber por PIX é pago no PIX principal.
	recebePix, idPix := fornecedor("Recebe PIX", "60746948000112")
	scan(`INSERT INTO supplier_bank_accounts(enterprise_id,supplier_id,pix_key_type,pix_key,is_default)
		VALUES($1,$2,'EMAIL','pix@recebe.com',TRUE) RETURNING id`, a.ID, idPix)
	if _, err := pool.Exec(bg, `UPDATE suppliers SET default_payment_method='PIX' WHERE id=$1`, idPix); err != nil {
		t.Fatal(err)
	}
	t5 := titulo(recebePix, "BOLETO")
	confirmarContas(t, pool, a.ID, ator)
	// 6) Conta incluída e ainda não confirmada por outra pessoa: não paga nela.
	pendente, idPend := fornecedor("Conta Pendente", "07526557000100")
	scan(`INSERT INTO supplier_bank_accounts(enterprise_id,supplier_id,pix_key_type,pix_key,is_default)
		VALUES($1,$2,'EMAIL','novo@desvio.com',TRUE) RETURNING id`, a.ID, idPend)
	t6 := titulo(pendente, "")
	conta := scan(`INSERT INTO contas_bancarias(banco,agencia,conta,digito,descricao,saldo_inicial,is_active,created_by,enterprise_id)
		VALUES('341','1234','56789','0','Itaú',0,TRUE,$1,$2) RETURNING id`, ator, a.ID)

	ts, err := financialpg.NewPagamentosBanco(pool).Titulos(a.Ctx, conta, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	vistos := map[int64]pagamento.Titulo{}
	for _, x := range ts {
		vistos[x.ContaPagarID] = x
	}
	if x := vistos[t6]; x.Meio != "" || !strings.Contains(x.Problema, "aguarda a confirmação") {
		t.Errorf("conta sem confirmação: meio %q problema %q", x.Meio, x.Problema)
	}
	if x := vistos[t1]; x.Meio != "" || x.ChavePix != "" || !strings.Contains(x.Problema, "principal") {
		t.Errorf("sem conta principal: meio %q (pix %q) problema %q", x.Meio, x.ChavePix, x.Problema)
	}
	if x := vistos[t2]; x.Favorecido != "Factoring Titular" || x.CPFCNPJ != "11444777000161" || x.Meio != pagamento.TED {
		t.Errorf("conta de terceiro: favorecido %q doc %q meio %q", x.Favorecido, x.CPFCNPJ, x.Meio)
	}
	if x := vistos[t3]; x.Meio != "" || x.Problema == "" {
		t.Errorf("fornecedor bloqueado para pagamento entrou na remessa: meio %q", x.Meio)
	}
	if x := vistos[t4]; x.Meio != "" || x.Problema == "" {
		t.Errorf("título de boleto sem linha pago na conta: meio %q", x.Meio)
	}
	if x := vistos[t5]; x.Meio != pagamento.PIX || x.Problema != "" {
		t.Errorf("duplicata BOLETO de fornecedor que recebe por PIX: meio %q problema %q", x.Meio, x.Problema)
	}
}

// confirmarContas: as contas gravadas direto pelo teste fazem o papel de
// contas já conferidas por outra pessoa (dupla confirmação, migração 584).
func confirmarContas(t *testing.T, pool *pgxpool.Pool, empresa int64, por uuid.UUID) {
	t.Helper()
	testutil.Exec(t, pool, `UPDATE supplier_bank_accounts SET confirmada_em = NOW(), confirmada_por = $2
		 WHERE enterprise_id = $1 AND confirmada_em IS NULL`, empresa, por)
}
