package recuperacao

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestQuantidadeEValorReclamados(t *testing.T) {
	d := decimal.NewFromInt
	casos := []struct {
		tipo          string
		esp, enc, qtd int64
		preco, valor  string
	}{
		{"DAMAGE", 90, 5, 5, "2.5", "12.5"},
		{"SHORTAGE", 100, 90, 10, "2.5", "25"},
		{"WRONG_ITEM", 10, 10, 10, "3", "30"},
		{"EXCESS", 10, 12, 2, "3", "0"},
		{"SHORTAGE", 5, 9, 0, "3", "0"},
	}
	for _, c := range casos {
		q := QuantidadeReclamada(c.tipo, d(c.esp), d(c.enc))
		if !q.Equal(d(c.qtd)) {
			t.Errorf("%s %d/%d: quantidade %s, quer %d", c.tipo, c.esp, c.enc, q, c.qtd)
		}
		v := ValorReclamado(c.tipo, q, decimal.RequireFromString(c.preco))
		if !v.Equal(decimal.RequireFromString(c.valor)) {
			t.Errorf("%s: valor %s, quer %s", c.tipo, v, c.valor)
		}
	}
}

func TestAberturaDaReclamacaoDaDoca(t *testing.T) {
	troca := "TROCA"
	base := Reclamacao{SupplierCode: 1, Motivo: "avaria", Origem: OrigemDoca, Exigencia: &troca,
		Divergencias: []DivergenciaReclamada{{ID: 1, Tipo: "EXCESS"}}}
	if err := base.ConferirAbertura(); err != nil {
		t.Fatalf("a reclamação da doca sem valor (excesso) deve abrir: %v", err)
	}
	sem := base
	sem.Exigencia = nil
	if sem.ConferirAbertura() == nil {
		t.Fatal("sem exigência abriu")
	}
	vazia := base
	vazia.Divergencias = nil
	if vazia.ConferirAbertura() == nil {
		t.Fatal("sem divergência abriu")
	}
	garantia := Reclamacao{SupplierCode: 1, Motivo: "falha", Origem: OrigemGarantia}
	if garantia.ConferirAbertura() == nil {
		t.Fatal("a garantia sem valor abriu")
	}
}

func TestTrocaResolveSemValor(t *testing.T) {
	hoje := time.Now()
	rep, credito := "REPOSICAO", "NOTA_CREDITO"
	if err := (Mudanca{Para: Recuperada, Forma: &rep, RecuperadoEm: &hoje}).Conferir(Reclamada, decimal.Zero); err != nil {
		t.Fatalf("a troca sem valor devia resolver: %v", err)
	}
	if (Mudanca{Para: Recuperada, Forma: &credito, RecuperadoEm: &hoje}).Conferir(Reclamada, decimal.NewFromInt(10)) == nil {
		t.Fatal("a nota de crédito sem valor resolveu")
	}
}
