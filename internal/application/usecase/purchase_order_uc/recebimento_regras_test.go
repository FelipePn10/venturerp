package purchase_order_uc

import (
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
)

func TestConferirVidaUtil(t *testing.T) {
	hoje := time.Date(2026, 11, 6, 15, 0, 0, 0, time.UTC)
	minimo := 30
	validade := func(d int) *time.Time { v := time.Date(2026, 11, 6+d, 0, 0, 0, 0, time.UTC); return &v }
	regra := RegraDoItem{VidaMinimaDias: &minimo}
	if err := conferirVidaUtil(regra, validade(29), hoje, "linha 1 (item 1)"); err == nil {
		t.Fatal("lote com 29 dias não entra quando o mínimo é 30")
	}
	if err := conferirVidaUtil(regra, validade(30), hoje, "linha 1 (item 1)"); err != nil {
		t.Fatal(err)
	}
	if err := conferirVidaUtil(regra, nil, hoje, "linha 1 (item 1)"); err != nil {
		t.Fatal("sem data não há o que conferir")
	}
	if err := conferirVidaUtil(RegraDoItem{}, validade(1), hoje, "linha 1 (item 1)"); err != nil {
		t.Fatal("sem mínimo no cadastro não há regra")
	}
}

func TestDocumentosDoRecebimento(t *testing.T) {
	texto := func(s string) *string { return &s }
	item := request.ReceivePurchaseOrderItemDTO{PurchaseOrderItemCode: 1}
	if err := conferirDocumentosDoRecebimento(RegraDoItem{}, item, "linha 1 (item 1)"); err != nil {
		t.Fatal("sem exigência não há o que cobrar")
	}
	if err := conferirDocumentosDoRecebimento(RegraDoItem{ExigeChecklist: true}, item, "linha 1 (item 1)"); err == nil {
		t.Fatal("check list exigido e não confirmado")
	}
	item.ChecklistConfirmed = true
	if err := conferirDocumentosDoRecebimento(RegraDoItem{ExigeChecklist: true}, item, "linha 1 (item 1)"); err != nil {
		t.Fatal(err)
	}
	item.Lot, item.HeatNumber = texto("L1"), texto("  ")
	if err := conferirDocumentosDoRecebimento(RegraDoItem{ExigeCertificado: true}, item, "linha 1 (item 1)"); err == nil {
		t.Fatal("corrida em branco não vale")
	}
	item.HeatNumber, item.Certificate = texto("C-77"), texto("CERT-9")
	if err := conferirDocumentosDoRecebimento(RegraDoItem{ExigeCertificado: true}, item, "linha 1 (item 1)"); err != nil {
		t.Fatal(err)
	}
}

// Na Tecnofer o código interno do item (23) não é o que o usuário conhece
// (TP-0120): a recusa do recebimento citava "item 7" — o número interno da
// linha. Agora cita a linha e o código do item como aparecem na tela.
func TestRecusaDoRecebimentoCitaLinhaECodigoDoItem(t *testing.T) {
	linha := &entity.PurchaseOrderItem{Code: 7, Sequence: 3, ItemCode: 23}
	regra := RegraDoItem{Codigo: "TP-0120", ExigeChecklist: true}
	rotulo := rotuloDaLinha(linha, regra)
	if rotulo != "linha 3 (item TP-0120)" {
		t.Fatalf("rótulo = %q", rotulo)
	}
	err := conferirDocumentosDoRecebimento(regra, request.ReceivePurchaseOrderItemDTO{PurchaseOrderItemCode: 7}, rotulo)
	if err == nil || !strings.Contains(err.Error(), "linha 3 (item TP-0120)") || strings.Contains(err.Error(), "item 7") {
		t.Fatalf("mensagem = %v", err)
	}
	if r := rotuloDaLinha(linha, RegraDoItem{}); r != "linha 3 (item 23)" {
		t.Fatalf("sem código no cadastro, rótulo = %q", r)
	}
}
