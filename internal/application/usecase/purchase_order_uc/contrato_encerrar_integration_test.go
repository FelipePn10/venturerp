//go:build integration

package purchase_order_uc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	procurementrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Encerrar ou cancelar o contrato (VCON0200) com algo para entregar ou pagar
// nos próximos 30 dias é recusado, com a lista do que pende: linha de pedido
// do contrato com saldo e entrega até 30 dias, pedido aguardando aprovação,
// liberação programada ou que falhou, título do contrato em aberto vencendo.
// Sem isso, o contrato encerra: o saldo das linhas com entrega depois de 30
// dias é cancelado, o pedido é fechado e o histórico registra o que saiu.
func TestEncerrarContratoComPendenciaNosProximos30Dias(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM supplier_contract_events WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM supplier_contract_releases WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM supplier_contract_terms WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM supplier_contracts WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	must := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	forn := testutil.UniqueCode()
	must(`INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F ENCERRA','12345678000195',$2,$3)`, forn, uid, a.ID)
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, forn)

	proc := &procurement_uc.UseCase{Repo: procurementrepo.New(pool), Auth: authCompras{uid: uid}}
	hoje := time.Now()
	dia := func(d int) string { return hoje.AddDate(0, 0, d).Format("2006-01-02") }
	ate := dia(400)
	c, err := proc.CreateSupplierContract(a.Ctx, request.CreateSupplierContractDTO{SupplierCode: forn, ContractNumber: "C-ENC", Status: "ACTIVE",
		ValidFrom: dia(-30), ValidTo: &ate, Items: []request.SupplierContractItemInputDTO{{ItemCode: item, ContractedQty: decimal.NewFromInt(1000), UnitPrice: decimal.NewFromInt(5)}}})
	if err != nil {
		t.Fatal(err)
	}
	encerrar := func(ctx context.Context, status string) error {
		_, err := proc.UpdateSupplierContractStatus(ctx, c.ID, request.UpdateSupplierContractStatusDTO{Status: status})
		return err
	}
	recusa := func(trecho, oque string) {
		t.Helper()
		err := encerrar(a.Ctx, "CLOSED")
		if err == nil || !strings.Contains(err.Error(), trecho) {
			t.Fatalf("%s: queria recusa com %q, veio %v", oque, trecho, err)
		}
	}
	pedido := func(numero int64, status string) int64 {
		var code int64
		if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,$3,$4,$5) RETURNING code`,
			numero, a.Code, status, forn, uid).Scan(&code); err != nil {
			t.Fatal(err)
		}
		return code
	}
	var l1, l2 int64
	p1 := pedido(9101, "APPROVED")
	if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,received_qty,unit_price,total_price,status,delivery_date,contract_code)
		VALUES($1,1,$2,10,4,5,50,'PARTIAL',$3::date,$4) RETURNING code`, p1, item, dia(10), c.ID).Scan(&l1); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,received_qty,unit_price,total_price,status,delivery_date,contract_code)
		VALUES($1,2,$2,8,0,5,40,'OPEN',$3::date,$4) RETURNING code`, p1, item, dia(60), c.ID).Scan(&l2); err != nil {
		t.Fatal(err)
	}

	// A outra empresa não encerra o contrato da A.
	if err := encerrar(b.Ctx, "CANCELLED"); err == nil {
		t.Fatal("a empresa B encerrou o contrato da A")
	}

	// 1. Entrega com saldo daqui a 10 dias.
	recusa("9101", "linha com entrega em 10 dias")
	must(`UPDATE purchase_order_items SET delivery_date=$2::date WHERE code=$1`, l1, dia(45))

	// 2. Pedido aguardando aprovação com linha do contrato.
	p2 := pedido(9102, "REQUESTED")
	must(`INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,received_qty,unit_price,total_price,status,delivery_date,contract_code)
		VALUES($1,1,$2,3,0,5,15,'OPEN',$3::date,$4)`, p2, item, dia(90), c.ID)
	recusa("aguardando aprovação", "pedido para aprovar")
	must(`UPDATE purchase_orders SET status='CANCELLED' WHERE code=$1`, p2)

	// 3. Liberação programada daqui a 15 dias.
	prox := hoje.AddDate(0, 0, 15)
	comp := time.Date(prox.Year(), prox.Month(), 1, 0, 0, 0, 0, time.UTC)
	must(`INSERT INTO supplier_contract_terms(contract_id,enterprise_code,contract_kind,release_every_months,release_rule,release_day,next_release_competence)
		VALUES($1,$2,'MATERIAL',1,'DIA_DO_MES',$3,$4::date)`, c.ID, a.Code, prox.Day(), comp.Format("2006-01-02"))
	recusa("liberação programada", "liberação em 15 dias")
	longe := hoje.AddDate(0, 3, 0)
	must(`UPDATE supplier_contract_terms SET next_release_competence=$2::date, release_day=1 WHERE contract_id=$1`, c.ID,
		time.Date(longe.Year(), longe.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02"))

	// 4. Liberação que falhou e título do contrato vencendo em 5 dias.
	var titulo int64
	if err := pool.QueryRow(bg, `INSERT INTO contas_pagar(numero_documento,fornecedor_id,data_emissao,data_vencimento,valor_bruto,status,criado_por,enterprise_id,is_active)
		VALUES('CT-ENC-1',$1,$2::date,$3::date,100,'PENDENTE',$4,$5,TRUE) RETURNING id`, forn, dia(0), dia(5), uid, a.ID).Scan(&titulo); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO supplier_contract_releases(enterprise_code,contract_id,competence,release_date,kind,status,error,attempts)
		VALUES($1,$2,$3::date,$4::date,'TITULO','FALHOU','sem conta',1)`, a.Code, c.ID, time.Date(hoje.Year(), hoje.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0).Format("2006-01-02"), dia(-20))
	recusa("falhou", "liberação que falhou")
	must(`UPDATE supplier_contract_releases SET status='GERADA', payable_id=$2, error=NULL WHERE contract_id=$1`, c.ID, titulo)
	recusa("CT-ENC-1", "título vencendo em 5 dias")
	must(`UPDATE contas_pagar SET status='PAGO', data_pagamento=$2::date WHERE id=$1`, titulo, dia(0))

	// 5. Nada nos próximos 30 dias: encerra e cancela o saldo de depois.
	if err := encerrar(a.Ctx, "CLOSED"); err != nil {
		t.Fatalf("sem pendência nos 30 dias o contrato encerra: %v", err)
	}
	var s1, s2, sp string
	var c1, c2 decimal.Decimal
	if err := pool.QueryRow(bg, `SELECT a.status, a.cancelled_qty, b.status, b.cancelled_qty, po.status FROM purchase_order_items a, purchase_order_items b, purchase_orders po
		WHERE a.code=$1 AND b.code=$2 AND po.code=$3`, l1, l2, p1).Scan(&s1, &c1, &s2, &c2, &sp); err != nil {
		t.Fatal(err)
	}
	if !c1.Equal(decimal.NewFromInt(6)) || s1 != "RECEIVED" || !c2.Equal(decimal.NewFromInt(8)) || s2 != "CANCELLED" || sp != "RECEIVED" {
		t.Fatalf("saldo cancelado: linha 1 %s %s, linha 2 %s %s, pedido %s", s1, c1, s2, c2, sp)
	}
	var msg string
	if err := pool.QueryRow(bg, `SELECT message FROM supplier_contract_events WHERE contract_id=$1 AND event='ENCERRADO'`, c.ID).Scan(&msg); err != nil || !strings.Contains(msg, "9101") {
		t.Fatalf("o histórico do contrato devia registrar o encerramento e o saldo cancelado: %q %v", msg, err)
	}
}
