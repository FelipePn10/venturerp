package recuperacao

import (
	"strings"
	"testing"
	"time"
)

// A recusa do fornecedor pede um desfecho: ele tinha razão (com a causa),
// a empresa assume a perda, cobra a transportadora (só avaria do recebimento)
// ou contesta (até 2 vezes, com novo prazo). Só a reclamação recusada e ainda
// sem desfecho aceita tratamento.
func TestTratamentoDaRecusa(t *testing.T) {
	hoje := time.Date(2026, 12, 24, 0, 0, 0, 0, time.Local)
	amanha := hoje.AddDate(0, 0, 1)
	ontem := hoje.AddDate(0, 0, -1)
	carrier := int64(3)
	recusada := Reclamacao{Situacao: Recusada, Origem: OrigemDoca, SupplierCode: 10,
		Divergencias: []DivergenciaReclamada{{Tipo: "DAMAGE"}, {Tipo: "SHORTAGE"}}}
	emDoisMeses := hoje.AddDate(0, 0, 61)
	com := func(f func(*Reclamacao)) Reclamacao { r := recusada; f(&r); return r }
	casos := []struct {
		nome string
		r    Reclamacao
		t    Tratamento
		erro string
	}{
		{"razão com causa", recusada, Tratamento{Tipo: FornecedorComRazao, Causa: "CONFERENCIA", Texto: "contamos errado"}, ""},
		{"razão sem causa", recusada, Tratamento{Tipo: FornecedorComRazao, Texto: "x"}, "causa"},
		{"causa inválida", recusada, Tratamento{Tipo: FornecedorComRazao, Causa: "SORTE", Texto: "x"}, "causa"},
		{"sem justificativa", recusada, Tratamento{Tipo: PerdaAssumida, Texto: "  "}, "justificativa"},
		{"perda", recusada, Tratamento{Tipo: PerdaAssumida, Texto: "fica conosco"}, ""},
		{"contestar com prazo", recusada, Tratamento{Tipo: Contestacao, Texto: "as fotos mostram", Prazo: &amanha}, ""},
		{"contestar sem prazo", recusada, Tratamento{Tipo: Contestacao, Texto: "x"}, "prazo"},
		{"contestar prazo vencido", recusada, Tratamento{Tipo: Contestacao, Texto: "x", Prazo: &ontem}, "prazo"},
		{"terceira contestação", com(func(r *Reclamacao) { r.Contestacoes = 2 }), Tratamento{Tipo: Contestacao, Texto: "x", Prazo: &amanha}, "2 vezes"},
		{"transportadora", recusada, Tratamento{Tipo: Transportadora, Texto: "amassou no caminhão", TransportadoraID: &carrier}, ""},
		{"transportadora sem qual", recusada, Tratamento{Tipo: Transportadora, Texto: "x"}, "transportadora"},
		{"transportadora na garantia", com(func(r *Reclamacao) { r.Origem = OrigemGarantia }), Tratamento{Tipo: Transportadora, Texto: "x", TransportadoraID: &carrier}, "recebimento"},
		{"transportadora da transportadora", com(func(r *Reclamacao) { r.Origem = OrigemTransporte }), Tratamento{Tipo: Transportadora, Texto: "x", TransportadoraID: &carrier}, "recebimento"},
		{"contestar prazo longe demais", recusada, Tratamento{Tipo: Contestacao, Texto: "x", Prazo: &emDoisMeses}, "60 dias"},
		{"transportadora por item errado", com(func(r *Reclamacao) {
			r.Divergencias = []DivergenciaReclamada{{Tipo: "DAMAGE"}, {Tipo: "WRONG_ITEM"}}
		}), Tratamento{Tipo: Transportadora, Texto: "x", TransportadoraID: &carrier}, "avaria e falta"},
		{"transportadora sem divergência", com(func(r *Reclamacao) { r.Divergencias = nil }), Tratamento{Tipo: Transportadora, Texto: "x", TransportadoraID: &carrier}, "avaria e falta"},
		{"não recusada", com(func(r *Reclamacao) { r.Situacao = Reclamada }), Tratamento{Tipo: PerdaAssumida, Texto: "x"}, "recusada"},
		{"já tratada", com(func(r *Reclamacao) { d := PerdaAssumida; r.Desfecho = &d }), Tratamento{Tipo: PerdaAssumida, Texto: "x"}, "já foi tratada"},
		{"tipo inválido", recusada, Tratamento{Tipo: "SUMIR", Texto: "x"}, "tratamento"},
	}
	for _, c := range casos {
		err := c.t.Conferir(c.r, hoje)
		switch {
		case c.erro == "" && err != nil:
			t.Errorf("%s: erro inesperado %v", c.nome, err)
		case c.erro != "" && (err == nil || !strings.Contains(err.Error(), c.erro)):
			t.Errorf("%s: quer erro com %q, veio %v", c.nome, c.erro, err)
		}
	}
	if !(Tratamento{Tipo: FornecedorComRazao}).TiraDoIQF() || !(Tratamento{Tipo: Transportadora}).TiraDoIQF() || (Tratamento{Tipo: PerdaAssumida}).TiraDoIQF() {
		t.Error("só a razão do fornecedor e a transportadora tiram a divergência do IQF do fornecedor")
	}
}

// O fornecedor que entrega com frota própria não vira "transportadora": cobrar
// dele de novo é contestar.
func TestTransportadoraNaoEOProprioFornecedor(t *testing.T) {
	r := Reclamacao{SupplierCode: 10}
	if err := ConferirTransportadora(r, 10); err == nil || !strings.Contains(err.Error(), "contestar") {
		t.Fatalf("a transportadora é o próprio fornecedor: quer erro, veio %v", err)
	}
	if err := ConferirTransportadora(r, 11); err != nil {
		t.Fatalf("transportadora de outra empresa: %v", err)
	}
}
