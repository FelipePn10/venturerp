//go:build integration

package supplier_test

import (
	"context"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Inativar o fornecedor não pode deixar compra andando sem cadastro: o
// contrato ativo ou suspenso e o pedido aguardando aprovação ou com saldo a
// receber impedem, e a mensagem diz quais. Título a pagar e reclamação em
// aberto não impedem (o financeiro e a qualidade seguem): viram aviso.
// A pendência de outra empresa não conta.
func TestIntegration_InativarFornecedor_ConfereOQueGeraCompra(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			_, _ = pool.Exec(bg, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, e.ID)
			_, _ = pool.Exec(bg, `DELETE FROM supplier_contracts WHERE enterprise_code=$1`, e.Code)
			_, _ = pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			_, _ = pool.Exec(bg, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
		}
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := supplierrepo.New(sqlc.New(pool), pool).(*supplierrepo.SupplierRepositorySQLC)
	uc := supplier_uc.NewSupplierUseCase(repo)
	uc.PendenciasParaInativar = repo.PendenciasParaInativar
	f, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste))
	if err != nil {
		t.Fatal(err)
	}
	inativo := false
	inativar := func() (*string, error) {
		ie := "1234567890"
		r, err := uc.UpdateSupplier(a.Ctx, request.UpdateSupplierDTO{Code: f.Code, IsActive: &inativo, Name: f.Name, PersonType: "JURIDICA",
			DocumentType: "CNPJ", DocumentNumber: cnpjTeste, StateRegistration: &ie})
		if err != nil {
			return nil, err
		}
		s := strings.Join(r.Avisos, " | ")
		return &s, nil
	}
	must := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, f.Code)

	// Contrato ativo e pedido com saldo: bloqueiam, os dois na mensagem.
	var contrato, pedido int64
	if err := pool.QueryRow(bg, `INSERT INTO supplier_contracts(enterprise_code,supplier_code,contract_number,status) VALUES($1,$2,'CT-INAT','ACTIVE') RETURNING id`,
		a.Code, f.Code).Scan(&contrato); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
		testutil.UniqueCode()%1_000_000, a.Code, f.Code, uid).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,received_qty,unit_price,total_price,status)
		VALUES($1,1,$2,10,4,5,50,'OPEN')`, pedido, item)
	_, err = inativar()
	if err == nil || !strings.Contains(err.Error(), "CT-INAT") || !strings.Contains(err.Error(), "pedido") {
		t.Fatalf("contrato ativo e pedido com saldo deviam impedir a inativação, listados: %v", err)
	}

	// Na outra empresa, a mesma pendência não pesa num fornecedor que nada tem.
	if p, av, err := repo.PendenciasParaInativar(b.Ctx, f.Code); err != nil || len(p) != 0 || len(av) != 0 {
		t.Fatalf("a empresa B viu as pendências da A: %v %v %v", p, av, err)
	}

	// Contrato encerrado e saldo cancelado: não impedem mais; o título em
	// aberto vira aviso.
	must(`UPDATE supplier_contracts SET status='CLOSED' WHERE id=$1`, contrato)
	must(`UPDATE purchase_order_items SET cancelled_qty=6 WHERE purchase_order_code=$1`, pedido)
	must(`INSERT INTO contas_pagar(numero_documento,fornecedor_id,data_emissao,data_vencimento,valor_bruto,status,criado_por,enterprise_id,is_active)
		VALUES('NF-INAT',$1,now()::date,now()::date,100,'PENDENTE',$2,$3,TRUE)`, f.Code, uid, a.ID)
	avisos, err := inativar()
	if err != nil {
		t.Fatalf("sem contrato ativo nem saldo a receber, o fornecedor inativa: %v", err)
	}
	if !strings.Contains(*avisos, "título") {
		t.Fatalf("o título em aberto devia voltar como aviso: %q", *avisos)
	}
}
