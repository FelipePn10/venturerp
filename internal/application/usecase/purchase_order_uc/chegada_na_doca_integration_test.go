//go:build integration

package purchase_order_uc_test

import (
	"context"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A doca (VAVR0200) mostra primeiro o que chegou de fato: o pedido com aviso
// marcado como "chegou" na portaria, depois o que a nota já lançou sem
// conferência, depois o que o fornecedor já faturou (NF-e dele na SEFAZ ainda
// não lançada), os atrasados e, por fim, os previstos. Cada linha traz o
// almoxarifado sugerido: o da linha do pedido; sem ele, o de recebimento do
// cadastro do item; sem ele, o de estoque do item — sempre um almoxarifado
// desta empresa. A empresa B não vê os sinais da A.
func TestOQueChegouNaDocaEOAlmoxarifadoSugerido(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM fiscal_received_documents WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM receiving_notices WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	hoje := time.Now()
	dia := func(d int) time.Time { return hoje.AddDate(0, 0, d) }
	forn := func(e testutil.Empresa, cnpj string) int64 {
		c := testutil.UniqueCode() % 1_000_000
		testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,person_type,document_type,document_number,created_by,enterprise_id,register_date)
			VALUES($1,'F DOCA','JURIDICA','CNPJ',$2,$3,$4,$5::date)`, c, cnpj, uid, e.ID, hoje)
		return c
	}
	fPortaria, fNota, fNFe, fAtraso, fPrevisto := forn(a, "11222333000181"), forn(a, "27785001000145"), forn(a, "06990590000123"), forn(a, "45997418000153"), forn(a, "33000167000101")
	item, itemSemAlmox := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.SeedItem(t, pool, a.Ctx, itemSemAlmox, uid)
	for _, f := range []int64{fPortaria, fNota, fNFe, fAtraso, fPrevisto} {
		testutil.FonteDeSuprimento(t, pool, item, f)
	}
	testutil.FonteDeSuprimento(t, pool, itemSemAlmox, fPrevisto)
	almoxPedido := testutil.NovoAlmoxarifado(t, pool, a.ID)
	almoxReceb := testutil.NovoAlmoxarifado(t, pool, a.ID)
	almoxEstoque := testutil.NovoAlmoxarifado(t, pool, a.ID)
	almoxDeB := testutil.NovoAlmoxarifado(t, pool, b.ID)
	// SeedItem grava warehouse_code = código do item: não é almoxarifado de verdade.
	testutil.Exec(t, pool, `UPDATE items SET supplies_warehouse_code=$2, warehouse_code=$3 WHERE code=$1`, item, almoxReceb, almoxEstoque)
	testutil.Exec(t, pool, `UPDATE items SET supplies_warehouse_code=$2 WHERE code=$1`, itemSemAlmox, almoxDeB)

	pedido := func(f int64, entrega time.Time, recebido int64) (int64, int64) {
		var p, l int64
		if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by,emission_date,delivery_date)
			VALUES($1,$2,'APPROVED',$1,$3,$4::date,$5::date) RETURNING code`, f, a.Code, uid, dia(-20), entrega).Scan(&p); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,received_qty,unit_price,total_price,status)
			VALUES($1,1,$2,100,$3,5,500,'OPEN') RETURNING code`, p, item, recebido).Scan(&l); err != nil {
			t.Fatal(err)
		}
		return p, l
	}
	pPrevisto, lPrevisto := pedido(fPrevisto, dia(10), 0)
	pAtraso, lAtraso := pedido(fAtraso, dia(-10), 0)
	// Pedido gerado pela cotação: a data de entrega fica só na linha (o
	// cabeçalho vem vazio). O atraso e a entrega prevista saem da linha.
	testutil.Exec(t, pool, `UPDATE purchase_orders SET delivery_date=NULL WHERE code=$1`, pAtraso)
	testutil.Exec(t, pool, `UPDATE purchase_order_items SET delivery_date=$2::date WHERE code=$1`, lAtraso, dia(-10))
	// Linha vencida, mas o follow-up reprogramou a promessa: não está atrasada.
	testutil.Exec(t, pool, `UPDATE purchase_order_items SET delivery_date=$2::date, promised_date=$3::date WHERE code=$1`, lPrevisto, dia(-3), dia(8))
	pNFe, _ := pedido(fNFe, dia(5), 0)
	pNota, _ := pedido(fNota, dia(5), 100) // a nota lançou 100 e ninguém conferiu
	pPortaria, lPortaria := pedido(fPortaria, dia(5), 0)

	// A portaria marcou a chegada no aviso do pedido.
	testutil.Exec(t, pool, `INSERT INTO receiving_notices(enterprise_code,supplier_code,purchase_order_code,status,arrived_at,created_by)
		VALUES($1,$2,$3,'ARRIVED',now(),$4)`, a.Code, fPortaria, pPortaria, uid)
	// Aviso ainda só agendado não conta como chegada.
	testutil.Exec(t, pool, `INSERT INTO receiving_notices(enterprise_code,supplier_code,purchase_order_code,status,created_by)
		VALUES($1,$2,$3,'SCHEDULED',$4)`, a.Code, fPrevisto, pPrevisto, uid)
	// A NF-e do fornecedor chegou pela SEFAZ e ainda não foi lançada.
	testutil.Exec(t, pool, `INSERT INTO fiscal_received_documents(enterprise_id,chave_acesso,cnpj_emitente,nome_emitente,numero_nf,data_emissao,valor_total,situacao)
		VALUES($1,$2,'06990590000123','F DOCA',8812,$3::date,500,'autorizada')`, a.ID, "4126120699059000012355001000008812100000001"+"0", dia(-1))
	// NF-e cancelada e NF-e anterior ao pedido não são sinal de chegada.
	testutil.Exec(t, pool, `INSERT INTO fiscal_received_documents(enterprise_id,chave_acesso,cnpj_emitente,numero_nf,data_emissao,valor_total,situacao)
		VALUES($1,$2,'45997418000153',9001,$3::date,500,'cancelada'), ($1,$4,'33000167000101',9002,$5::date,500,'autorizada')`,
		a.ID, "4126124599741800015355001000009001100000001"+"0", dia(-1), "4126123300016700010155001000009002100000001"+"0", dia(-40))
	// A empresa B tem uma NF-e do mesmo CNPJ do fornecedor da A: não vale para a A.
	testutil.Exec(t, pool, `INSERT INTO fiscal_received_documents(enterprise_id,chave_acesso,cnpj_emitente,numero_nf,data_emissao,valor_total,situacao)
		VALUES($1,$2,'33000167000101',9003,$3::date,500,'autorizada')`, b.ID, "4126123300016700010155001000009003100000001"+"0", dia(-1))

	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	uc := &purchase_order_uc.PedidosParaConferirUseCase{Repo: repo, Auth: authReceber{authCompleto{authCompras{uid: uid}}}}
	lista, err := uc.Execute(a.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	quer := []struct {
		pedido  int64
		chegada string
	}{{pPortaria, "PORTARIA"}, {pNota, "NOTA_LANCADA"}, {pNFe, "NFE_EMITIDA"}, {pAtraso, "ATRASADO"}, {pPrevisto, "PREVISTO"}}
	if len(lista) != len(quer) {
		t.Fatalf("pedidos para conferir: %+v (quer %d)", lista, len(quer))
	}
	for i, q := range quer {
		if lista[i].Code != q.pedido || lista[i].Chegada != q.chegada {
			t.Fatalf("posição %d: pedido %d %s (quer %d %s) — lista %+v", i, lista[i].Code, lista[i].Chegada, q.pedido, q.chegada, lista)
		}
	}
	if lista[0].ChegouEm == nil {
		t.Fatal("o pedido na portaria devia trazer a hora da chegada")
	}
	if d := lista[3].DeliveryDate; d == nil || d.Format("2006-01-02") != dia(-10).Format("2006-01-02") {
		t.Fatalf("a entrega prevista do pedido sem data no cabeçalho vem da linha: %+v", lista[3])
	}
	if d := lista[4].DeliveryDate; d == nil || d.Format("2006-01-02") != dia(8).Format("2006-01-02") {
		t.Fatalf("a entrega prevista é a promessa reprogramada: %+v", lista[4])
	}
	if lista[2].NFeNumero == nil || *lista[2].NFeNumero != 8812 {
		t.Fatalf("o pedido com NF-e emitida devia trazer o número dela: %+v", lista[2])
	}
	if lb, err := uc.Execute(b.Ctx, nil); err != nil || len(lb) != 0 {
		t.Fatalf("a empresa B viu os pedidos da A: %v %v", lb, err)
	}

	// Almoxarifado sugerido.
	linhas := func(p int64) []purchase_order_uc.LinhaParaConferir {
		ls, err := uc.Linhas(a.Ctx, p)
		if err != nil || len(ls) != 1 {
			t.Fatalf("linhas do pedido %d: %v %v", p, ls, err)
		}
		return ls
	}
	if s := linhas(pPortaria)[0]; s.AlmoxarifadoSugerido == nil || *s.AlmoxarifadoSugerido != almoxReceb || s.OrigemDoAlmoxarifado != "ITEM_RECEBIMENTO" {
		t.Fatalf("sem almoxarifado na linha, vale o de recebimento do item: %+v", s)
	}
	testutil.Exec(t, pool, `UPDATE purchase_order_items SET warehouse_id=$2 WHERE code=$1`, lPortaria, almoxPedido)
	if s := linhas(pPortaria)[0]; s.AlmoxarifadoSugerido == nil || *s.AlmoxarifadoSugerido != almoxPedido || s.OrigemDoAlmoxarifado != "PEDIDO" {
		t.Fatalf("com almoxarifado na linha, vale o do pedido: %+v", s)
	}
	testutil.Exec(t, pool, `UPDATE purchase_order_items SET warehouse_id=NULL WHERE code=$1`, lPortaria)
	testutil.Exec(t, pool, `UPDATE items SET supplies_warehouse_code=NULL WHERE code=$1`, item)
	if s := linhas(pPortaria)[0]; s.AlmoxarifadoSugerido == nil || *s.AlmoxarifadoSugerido != almoxEstoque || s.OrigemDoAlmoxarifado != "ITEM_ESTOQUE" {
		t.Fatalf("sem o de recebimento, vale o de estoque do item: %+v", s)
	}
	// O item com almoxarifado de outra empresa não sugere nada.
	pB, _ := pedido(fPrevisto, dia(10), 0)
	testutil.Exec(t, pool, `UPDATE purchase_order_items SET item_code=$2 WHERE purchase_order_code=$1`, pB, itemSemAlmox)
	if s := linhas(pB)[0]; s.AlmoxarifadoSugerido != nil {
		t.Fatalf("sugeriu o almoxarifado de outra empresa (ou o código do item): %+v", s)
	}

	// NF-e que fatura dois pedidos abre um aviso só, sem pedido no cabeçalho:
	// a chegada na portaria vale para os pedidos das linhas do aviso.
	p1, l1 := pedido(fNFe, dia(12), 0)
	p2, l2 := pedido(fNFe, dia(12), 0)
	var aviso int64
	if err := pool.QueryRow(bg, `INSERT INTO receiving_notices(enterprise_code,supplier_code,status,arrived_at,origem,created_by)
		VALUES($1,$2,'ARRIVED',now(),'NFE',$3) RETURNING id`, a.Code, fNFe, uid).Scan(&aviso); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO receiving_notice_items(notice_id,purchase_order_item_code,item_code,expected_qty,received_qty)
		VALUES($1,$2,$4,10,0), ($1,$3,$4,10,0)`, aviso, l1, l2, item)
	// O mesmo aviso visto pela empresa B não faz o pedido da A chegar.
	lista, err = uc.Execute(a.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	chegou := map[int64]string{}
	for _, p := range lista {
		chegou[p.Code] = p.Chegada
	}
	if chegou[p1] != "PORTARIA" || chegou[p2] != "PORTARIA" {
		t.Fatalf("aviso da NF-e de dois pedidos chegou na portaria: %d=%s %d=%s", p1, chegou[p1], p2, chegou[p2])
	}
	if lb, err := uc.Execute(b.Ctx, nil); err != nil || len(lb) != 0 {
		t.Fatalf("a empresa B não vê a fila da A: %+v %v", lb, err)
	}
}
