//go:build integration

package procurement_test

import (
	"context"
	"errors"
	"testing"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O fornecedor do aviso e da divergência da doca é o do pedido (ou do aviso):
// sem ele, a divergência não entra no IQF; com outro, conta para o fornecedor
// errado; de outra empresa, mistura cadastros.
func TestIntegration_Aviso_FornecedorDoPedidoEDoAviso(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			testutil.Exec(t, pool, `DELETE FROM receiving_divergences WHERE enterprise_code=$1`, e.Code)
			testutil.Exec(t, pool, `DELETE FROM receiving_notices WHERE enterprise_code=$1`, e.Code)
			testutil.Exec(t, pool, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
			testutil.Exec(t, pool, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	ator := testutil.Actor(t, pool)
	forn, outro, deB := testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F AVISO','12345678000195',$2,$3)`, forn, ator, a.ID)
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'OUTRO AVISO','11222333000181',$2,$3)`, outro, ator, a.ID)
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F DE B','11444777000161',$2,$3)`, deB, ator, b.ID)
	var pedido, pedidoB int64
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES(1,$1,'APPROVED',$2,$3) RETURNING code`, a.Code, forn, ator).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES(1,$1,'APPROVED',$2,$3) RETURNING code`, b.Code, deB, ator).Scan(&pedidoB); err != nil {
		t.Fatal(err)
	}
	repo := procurement.New(pool)
	validacao := func(err error, oque string) {
		t.Helper()
		var v *errorsuc.ValidationError
		if !errors.As(err, &v) {
			t.Fatalf("%s: queria erro de validação, veio %v", oque, err)
		}
	}

	// Só o pedido: herda o fornecedor dele.
	n, err := repo.CreateReceivingNotice(a.Ctx, &entity.ReceivingNotice{PurchaseOrderCode: &pedido, Status: "SCHEDULED", CreatedBy: &ator})
	if err != nil {
		t.Fatal(err)
	}
	if n.SupplierCode == nil || *n.SupplierCode != forn {
		t.Fatalf("aviso só com o pedido: fornecedor %v, quer %d", n.SupplierCode, forn)
	}
	_, err = repo.CreateReceivingNotice(a.Ctx, &entity.ReceivingNotice{SupplierCode: &outro, PurchaseOrderCode: &pedido, Status: "SCHEDULED", CreatedBy: &ator})
	validacao(err, "fornecedor diferente do pedido")
	_, err = repo.CreateReceivingNotice(a.Ctx, &entity.ReceivingNotice{SupplierCode: &deB, Status: "SCHEDULED", CreatedBy: &ator})
	validacao(err, "fornecedor de outra empresa")
	_, err = repo.CreateReceivingNotice(a.Ctx, &entity.ReceivingNotice{PurchaseOrderCode: &pedidoB, Status: "SCHEDULED", CreatedBy: &ator})
	validacao(err, "pedido de outra empresa")
	_, err = repo.CreateReceivingNotice(a.Ctx, &entity.ReceivingNotice{Status: "SCHEDULED", CreatedBy: &ator})
	validacao(err, "aviso sem fornecedor e sem pedido")

	// Divergência no aviso: herda o fornecedor dele; outro fornecedor é recusado.
	d, err := repo.CreateReceivingDivergence(a.Ctx, &entity.ReceivingDivergence{NoticeID: &n.ID, DivergenceType: "SHORTAGE", Resolution: "PENDING", AffectsSupplierScore: true, CreatedBy: &ator})
	if err != nil {
		t.Fatal(err)
	}
	if d.SupplierCode == nil || *d.SupplierCode != forn || d.PurchaseOrderCode == nil || *d.PurchaseOrderCode != pedido {
		t.Fatalf("divergência no aviso: fornecedor %v pedido %v", d.SupplierCode, d.PurchaseOrderCode)
	}
	_, err = repo.CreateReceivingDivergence(a.Ctx, &entity.ReceivingDivergence{NoticeID: &n.ID, SupplierCode: &outro, DivergenceType: "SHORTAGE", Resolution: "PENDING", CreatedBy: &ator})
	validacao(err, "divergência com fornecedor diferente do aviso")
	d, err = repo.CreateReceivingDivergence(a.Ctx, &entity.ReceivingDivergence{PurchaseOrderCode: &pedido, DivergenceType: "DAMAGE", Resolution: "PENDING", AffectsSupplierScore: true, CreatedBy: &ator})
	if err != nil || d.SupplierCode == nil || *d.SupplierCode != forn {
		t.Fatalf("divergência só com o pedido: %v %v", d, err)
	}
	_, err = repo.CreateReceivingDivergence(a.Ctx, &entity.ReceivingDivergence{SupplierCode: &deB, DivergenceType: "DAMAGE", Resolution: "PENDING", CreatedBy: &ator})
	validacao(err, "divergência com fornecedor de outra empresa")
	_, err = repo.CreateReceivingDivergence(a.Ctx, &entity.ReceivingDivergence{PurchaseOrderCode: &pedidoB, DivergenceType: "DAMAGE", Resolution: "PENDING", CreatedBy: &ator})
	validacao(err, "divergência com pedido de outra empresa")
	_, err = repo.CreateReceivingDivergence(a.Ctx, &entity.ReceivingDivergence{DivergenceType: "DAMAGE", Resolution: "PENDING", AffectsSupplierScore: true, CreatedBy: &ator})
	validacao(err, "divergência que afeta o IQF sem fornecedor")
}
