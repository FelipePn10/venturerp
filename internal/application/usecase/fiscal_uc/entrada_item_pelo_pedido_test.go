package fiscal_uc

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
)

type docsPedido struct {
	sugestaoDocs
	refs []string
}

func (d *docsPedido) PurchaseOrderLines(_ context.Context, _ int64, refs []string, _ []int64) ([]repository.PurchaseOrderLine, error) {
	d.refs = append(d.refs, refs...)
	return d.linhas, nil
}

// O fornecedor citou o pedido e a linha (xPed/nItemPed) e o código dele não
// tem vínculo no cadastro: o item vem da linha do pedido. Pedido sem a linha
// citada, de outro número ou de item cancelado não inventa item.
func TestConciliacao_ItemPeloPedidoCitadoNoXML(t *testing.T) {
	forn := int64(1)
	docs := &docsPedido{sugestaoDocs: sugestaoDocs{linhas: []repository.PurchaseOrderLine{
		{Code: 11, PurchaseOrderCode: 700, OrderNumber: 726, Sequence: 1, ItemCode: 10002, Status: "OPEN"},
		{Code: 12, PurchaseOrderCode: 700, OrderNumber: 726, Sequence: 2, ItemCode: 10003, Status: "CANCELLED"},
	}}}
	s := func(v string) *string { return &v }
	certo := &entity.FiscalEntryItem{PedidoCompraXML: s("726"), ItemPedidoXML: s("0001")}
	cancelado := &entity.FiscalEntryItem{PedidoCompraXML: s("726"), ItemPedidoXML: s("2")}
	outro := &entity.FiscalEntryItem{PedidoCompraXML: s("999"), ItemPedidoXML: s("1")}
	semLinha := &entity.FiscalEntryItem{PedidoCompraXML: s("726")}
	if err := conciliacaoAutomatica(context.Background(), docs, &forn, []*entity.FiscalEntryItem{certo, cancelado, outro, semLinha}); err != nil {
		t.Fatal(err)
	}
	if certo.ItemCode == nil || *certo.ItemCode != 10002 || certo.ResolutionStrategy == nil || *certo.ResolutionStrategy != "PEDIDO" {
		t.Fatalf("item pela linha do pedido citada: %+v", certo)
	}
	for nome, it := range map[string]*entity.FiscalEntryItem{"cancelada": cancelado, "outro pedido": outro, "sem linha": semLinha} {
		if it.ItemCode != nil {
			t.Fatalf("%s inventou o item %d", nome, *it.ItemCode)
		}
	}
}

// O item que a NF-e resolveu pela linha do pedido ensina o código do
// fornecedor: a próxima nota dele, mesmo sem citar o pedido, já chega no item
// (e a VSUP0130 mostra o código e a descrição aprendidos). Sem código do
// fornecedor na nota não há o que aprender.
func TestConciliacao_ItemPeloPedidoAprendeOCodigoDoFornecedor(t *testing.T) {
	forn := int64(1)
	docs := &docsPedido{sugestaoDocs: sugestaoDocs{linhas: []repository.PurchaseOrderLine{
		{Code: 11, PurchaseOrderCode: 700, OrderNumber: 726, Sequence: 1, ItemCode: 10002, Status: "OPEN"},
		{Code: 13, PurchaseOrderCode: 700, OrderNumber: 726, Sequence: 3, ItemCode: 10004, Status: "OPEN"},
	}}}
	s := func(v string) *string { return &v }
	comCodigo := &entity.FiscalEntryItem{PedidoCompraXML: s("726"), ItemPedidoXML: s("1"), SupplierItemCode: s("FX-10")}
	semCodigo := &entity.FiscalEntryItem{PedidoCompraXML: s("726"), ItemPedidoXML: s("3"), SupplierItemCode: s("  ")}
	if err := conciliacaoAutomatica(context.Background(), docs, &forn, []*entity.FiscalEntryItem{comCodigo, semCodigo}); err != nil {
		t.Fatal(err)
	}
	if !comCodigo.LembrarVinculo || !comCodigo.VinculoAprendido {
		t.Errorf("item resolvido pelo pedido com código do fornecedor não ficou para memorizar: %+v", comCodigo)
	}
	if semCodigo.LembrarVinculo {
		t.Errorf("item sem código do fornecedor marcado para memorizar: %+v", semCodigo)
	}
}
