package customer_material_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/customer_material/entity"
	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
)

// segundaNF: a outra matéria-prima do mesmo produto, vinda noutra NF-e do cliente.
func segundaNF() *entity.Remessa {
	pedido := int64(4321)
	return &entity.Remessa{
		ID: 2, NFeNumber: 17250, CustomerCode: 100, Status: entity.StatusAberta, SalesOrderCode: &pedido,
		Itens: []*entity.ItemRemessa{{
			ID: 20, RemittanceID: 2, LineNumber: 1, CustomerItemCode: "10014670",
			Description: "ALUMINIO CHAPA 3MM", NCM: "76061190", UOM: "KG",
			QtyReceived: dec("8"), BalanceQty: dec("8"), UnitValue: dec("40.00"),
		}},
	}
}

// Caso Usimac: produto feito de duas matérias-primas de duas NF-e. Uma nota só,
// com o serviço uma vez, o retorno das duas e as duas NF citadas.
func TestFaturarJuntaMaterialDeDuasNotas(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	repo.outras = map[int64]*entity.Remessa{2: segundaNF()}
	pedido := pedidoPadrao()
	pedido.RemessasAdicionais = []int64{2, 2, 1} // repetidas e a principal são ignoradas
	pedido.Devolucoes = append(pedido.Devolucoes, DevolucaoDeMaterial{RemittanceItemID: 20, Quantidade: "2", Tipo: entity.MovimentoRetorno})

	res, err := uc.Faturar(context.Background(), pedido, autorValido)
	if err != nil {
		t.Fatalf("Faturar() = %v", err)
	}
	// O fake não baixa saldo: o que fica é 10 + 5 da principal + 8 da segunda.
	if !res.SaldoRestante.Equal(dec("23")) {
		t.Fatalf("saldo restante = %s, esperado 23 (as duas remessas)", res.SaldoRestante)
	}
	if len(notas.itens) != 4 || notas.itens[0].Cfop != "5124" || notas.itens[3].Cfop != "5902" {
		t.Fatalf("linhas: esperava serviço + 3 retornos, veio %d", len(notas.itens))
	}
	if len(repo.baixas) != 3 || repo.baixas[2].RemittanceItemID != 20 {
		t.Fatalf("baixas: %+v", repo.baixas)
	}
	obs := *notas.saida.InformacoesComplementares
	if !strings.HasSuffix(obs, "RETORNO REF NF 16906, 17250") {
		t.Fatalf("a observação não cita as duas NF: %q", obs)
	}
}

func TestFaturarRecusaRemessaAdicionalIncompativel(t *testing.T) {
	casos := map[string]func(r *entity.Remessa){
		"outro cliente":        func(r *entity.Remessa) { r.CustomerCode = 999 },
		"outro pedido":         func(r *entity.Remessa) { p := int64(9); r.SalesOrderCode = &p },
		"está bloqueada":       func(r *entity.Remessa) { r.Blocked = true },
		"está encerrada":       func(r *entity.Remessa) { r.Status = entity.StatusEncerrada },
		"ainda não autorizada": func(r *entity.Remessa) { r.NotaPendente = &entity.NotaPendente{Numero: 5, Serie: "1"} },
	}
	for motivo, estragar := range casos {
		uc, repo, notas := montarFaturamento()
		outra := segundaNF()
		estragar(outra)
		repo.outras = map[int64]*entity.Remessa{2: outra}
		pedido := pedidoPadrao()
		pedido.RemessasAdicionais = []int64{2}
		pedido.Devolucoes = append(pedido.Devolucoes, DevolucaoDeMaterial{RemittanceItemID: 20, Quantidade: "2", Tipo: entity.MovimentoRetorno})
		_, err := uc.Faturar(context.Background(), pedido, autorValido)
		if err == nil || !strings.Contains(err.Error(), motivo) || !strings.Contains(err.Error(), "17250") {
			t.Errorf("%s: esperava recusa citando a NF 17250, veio %v", motivo, err)
		}
		if notas.saida != nil {
			t.Errorf("%s: gravou a nota mesmo recusando", motivo)
		}
	}
	// Item de remessa que não foi incluída continua recusado.
	uc, repo, _ := montarFaturamento()
	repo.outras = map[int64]*entity.Remessa{2: segundaNF()}
	pedido := pedidoPadrao()
	pedido.Devolucoes = append(pedido.Devolucoes, DevolucaoDeMaterial{RemittanceItemID: 20, Quantidade: "2", Tipo: entity.MovimentoRetorno})
	if _, err := uc.Faturar(context.Background(), pedido, autorValido); err == nil {
		t.Error("item de remessa não incluída deveria ser recusado")
	}
}

// Repetir o faturamento (retomada) não pode recusar a remessa adicional por
// causa da pendência que é o próprio rascunho da principal — mesmo quando a
// principal exibe outra nota como pendente.
func TestRetomadaAceitaAPendenciaDaPropriaNota(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	notas.rascunhoPendente = &fiscalentity.FiscalExit{ID: 777}
	repo.remessa.NotaPendente = &entity.NotaPendente{ID: 900, Numero: 6000, Serie: "1"}
	outra := segundaNF()
	outra.NotaPendente = &entity.NotaPendente{ID: 777, Numero: 5912, Serie: "1"}
	repo.outras = map[int64]*entity.Remessa{2: outra}
	got, err := uc.remessasDaNota(context.Background(), repo.remessa, []int64{2})
	if err != nil || len(got) != 2 {
		t.Fatalf("retomada recusada: %v", err)
	}
	outra.NotaPendente.ID = 999
	if _, err := uc.remessasDaNota(context.Background(), repo.remessa, []int64{2}); err == nil {
		t.Fatal("pendência de OUTRA nota deveria recusar")
	}
	notas.rascunhoPendente = nil
	if _, err := uc.remessasDaNota(context.Background(), repo.remessa, []int64{2}); err == nil {
		t.Fatal("sem rascunho da principal, a pendência deveria recusar")
	}
}

func TestFaturarLimitaRemessasAdicionais(t *testing.T) {
	uc, _, _ := montarFaturamento()
	pedido := pedidoPadrao()
	for i := int64(0); i <= maxRemessasAdicionais; i++ {
		pedido.RemessasAdicionais = append(pedido.RemessasAdicionais, 100+i)
	}
	if _, err := uc.Faturar(context.Background(), pedido, autorValido); err == nil || !strings.Contains(err.Error(), "no máximo") {
		t.Fatalf("esperava recusa pelo limite, veio %v", err)
	}
}

// A remessa que já está na nota aberta de OUTRA remessa (entrou como adicional)
// não abre nota própria: o material ficaria em duas notas abertas. A pendência
// que é a nota dela mesma continua no caminho de sempre (retomada).
func TestFaturarRecusaPrincipalQueEstaEmNotaDeOutraRemessa(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	repo.remessa.NotaPendente = &entity.NotaPendente{ID: 900, Numero: 6001, Serie: "1", DeOutraRemessa: true}
	_, err := uc.Faturar(context.Background(), pedidoPadrao(), autorValido)
	if err == nil || !strings.Contains(err.Error(), "6001/1") || !strings.Contains(err.Error(), "16906") {
		t.Fatalf("esperava recusa citando a nota 6001/1 e a NF 16906, veio %v", err)
	}
	if notas.saida != nil {
		t.Fatal("gravou a nota mesmo recusando")
	}
}

// QA-116: a principal sem pedido não libera misturar adicionais de pedidos
// diferentes; e remessa marcada sem nada devolvido não é citada na nota.
func TestFaturarVariasRemessasPedidoUnicoESemDevolucaoVazia(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	repo.remessa.SalesOrderCode = nil
	terceira := segundaNF()
	terceira.ID, terceira.NFeNumber, terceira.Itens[0].ID, terceira.Itens[0].RemittanceID = 3, 17300, 30, 3
	outroPedido := int64(9)
	terceira.SalesOrderCode = &outroPedido
	repo.outras = map[int64]*entity.Remessa{2: segundaNF(), 3: terceira}
	pedido := pedidoPadrao()
	pedido.RemessasAdicionais = []int64{2, 3}
	pedido.Devolucoes = append(pedido.Devolucoes,
		DevolucaoDeMaterial{RemittanceItemID: 20, Quantidade: "2", Tipo: entity.MovimentoRetorno},
		DevolucaoDeMaterial{RemittanceItemID: 30, Quantidade: "2", Tipo: entity.MovimentoRetorno})
	if _, err := uc.Faturar(context.Background(), pedido, autorValido); err == nil || !strings.Contains(err.Error(), "outro pedido") || !strings.Contains(err.Error(), "17300") {
		t.Fatalf("adicionais de pedidos diferentes com a principal sem pedido: %v", err)
	}
	if notas.saida != nil {
		t.Fatal("gravou a nota mesmo recusando")
	}

	uc, repo, notas = montarFaturamento()
	repo.outras = map[int64]*entity.Remessa{2: segundaNF()}
	pedido = pedidoPadrao()
	pedido.RemessasAdicionais = []int64{2} // marcada, mas sem nenhuma linha devolvida
	if _, err := uc.Faturar(context.Background(), pedido, autorValido); err == nil || !strings.Contains(err.Error(), "17250") || !strings.Contains(err.Error(), "nada") {
		t.Fatalf("remessa sem devolução citada na nota: %v", err)
	}
	if notas.saida != nil {
		t.Fatal("gravou a nota citando remessa sem devolução")
	}
}
