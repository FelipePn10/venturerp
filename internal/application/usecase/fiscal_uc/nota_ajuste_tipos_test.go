package fiscal_uc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Crédito 01 (multa e juros pagos ao cliente): sem teto da linha e com a data
// do pagamento como emissão (NT 2025.002: dhEmi = data do pagamento; dispensado
// da regra de prazo B09-20).
func TestNotaDeCreditoDeMultaEJurosNaDataDoPagamento(t *testing.T) {
	f, aj := vendaAutorizada(), &ajustesGravados{anteriores: map[int64]decimal.Decimal{31: decimal.NewFromInt(1000)}}
	uc := &NotaDeAjusteUseCase{Fiscal: f, Ajustes: aj, Auth: authReforma{}, Agora: func() time.Time { return time.Date(2027, 4, 10, 9, 0, 0, 0, time.UTC) }}
	pago := "2027-04-02"
	if _, err := uc.Criar(context.Background(), NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "CREDITO", Codigo: "01", DataFato: &pago,
		Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: decimal.NewFromInt(40)}}}); err != nil {
		t.Fatal(err)
	}
	if n := aj.nota; *n.TipoNotaAjuste != "01" || n.DataEmissao.Format("2006-01-02") != pago || n.Finalidade != 5 {
		t.Fatalf("crédito 01: %+v", n)
	}
	for _, d := range []*string{nil, strp("2027-04-11"), strp("2027-03-19"), strp("02/04/2027")} {
		if _, err := uc.Criar(context.Background(), NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "CREDITO", Codigo: "01", DataFato: d,
			Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: decimal.NewFromInt(40)}}}); err == nil {
			t.Fatalf("data do pagamento %v devia ser recusada (sem, futura, antes da venda ou fora do formato)", d)
		}
	}
}

// Crédito 03 (recusa total): todas as linhas pelo que resta; 06 (recusa
// parcial): as linhas escolhidas, com o teto do crédito.
func TestNotaDeCreditoDeRecusaTotalEParcial(t *testing.T) {
	f, aj := vendaAutorizada(), &ajustesGravados{anteriores: map[int64]decimal.Decimal{31: decimal.NewFromInt(100)}}
	uc := &NotaDeAjusteUseCase{Fiscal: f, Ajustes: aj, Auth: authReforma{}}
	if _, err := uc.Criar(context.Background(), NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "CREDITO", Codigo: "03"}); err != nil {
		t.Fatal(err)
	}
	if len(aj.itens) != len(f.itens) || !aj.itens[0].TotalPrice.Equal(decimal.NewFromInt(900)) || *aj.nota.TipoNotaAjuste != "03" {
		t.Fatalf("recusa total pelo que resta de cada linha: %+v", aj.itens[0])
	}
	if _, err := uc.Criar(context.Background(), NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "CREDITO", Codigo: "06",
		Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: decimal.NewFromInt(901)}}}); err == nil {
		t.Fatal("recusa parcial acima do saldo devia ser recusada")
	}
	aj.anteriores = map[int64]decimal.Decimal{31: decimal.NewFromInt(1000)}
	if _, err := uc.Criar(context.Background(), NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "CREDITO", Codigo: "03"}); err == nil {
		t.Fatal("recusa total de venda já toda creditada devia ser recusada")
	}
}

// Crédito 01 autorizado não abate título (a multa já saiu pelo financeiro);
// recusa (03/06) abate como a redução de valores.
func TestCreditoDeMultaNaoAbateERecusaAbate(t *testing.T) {
	aj := &abatimentoFeito{}
	uc := &NotaDeAjusteUseCase{Ajustes: aj, Auth: authReforma{}}
	multa, _ := notaDeAjuste(5)
	um := "01"
	multa.TipoNotaAjuste = &um
	if av := uc.AoAutorizar(context.Background(), multa, uuid.New()); aj.chamadas != 0 || len(av) != 1 {
		t.Fatalf("crédito 01: %v (%d abatimentos)", av, aj.chamadas)
	}
	recusa, _ := notaDeAjuste(5)
	seis := "06"
	recusa.TipoNotaAjuste = &seis
	uc.AoAutorizar(context.Background(), recusa, uuid.New())
	if aj.chamadas != 1 {
		t.Fatalf("recusa parcial abate o título: %d", aj.chamadas)
	}
}

// Recusa total depois de devolução parcial: o que resta desconta a parte
// devolvida (o mesmo teto do repositório), senão a 03 nunca passa.
func TestRecusaTotalDescontaADevolucao(t *testing.T) {
	f := vendaAutorizada()
	aj := &ajustesGravados{anteriores: map[int64]decimal.Decimal{31: decimal.NewFromInt(100)}, devolvido: map[int64]decimal.Decimal{31: decimal.NewFromInt(100)}}
	uc := &NotaDeAjusteUseCase{Fiscal: f, Ajustes: aj, Auth: authReforma{}}
	if _, err := uc.Criar(context.Background(), NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "CREDITO", Codigo: "03"}); err != nil {
		t.Fatal(err)
	}
	if !aj.itens[0].TotalPrice.Equal(decimal.NewFromInt(800)) {
		t.Fatalf("1.000 − 100 creditados − 100 devolvidos = 800: %s", aj.itens[0].TotalPrice)
	}
	if _, err := uc.Criar(context.Background(), NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "CREDITO", Codigo: "06",
		Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: decimal.NewFromInt(801)}}}); err == nil {
		t.Fatal("recusa parcial acima do que resta depois da devolução")
	}
}

// Venda de fevereiro de 2027 (antes do início da cobrança) não tem IBS/CBS
// cobrado a ajustar.
func TestNotaDeAjusteRecusaVendaAntesDaCobranca(t *testing.T) {
	f, aj := vendaAutorizada(), &ajustesGravados{}
	f.venda.DataEmissao = time.Date(2027, 2, 26, 0, 0, 0, 0, time.UTC)
	uc := &NotaDeAjusteUseCase{Fiscal: f, Ajustes: aj, Auth: authReforma{}}
	_, err := uc.Criar(context.Background(), NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "CREDITO", Codigo: "04",
		Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: decimal.NewFromInt(10)}}})
	if err == nil || !strings.Contains(err.Error(), "01/03/2027") {
		t.Fatalf("venda de fevereiro de 2027: %v", err)
	}
}
