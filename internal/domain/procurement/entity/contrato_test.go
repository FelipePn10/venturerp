package entity

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func dia(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }

// Situações: rascunho vira ativo ou cancelado; ativo suspende, encerra ou
// cancela; suspenso volta a ativo, encerra ou cancela; encerrado e cancelado
// não mudam mais.
func TestTransicoesDoContrato(t *testing.T) {
	pode := map[string][]string{
		"DRAFT":     {"ACTIVE", "CANCELLED"},
		"ACTIVE":    {"SUSPENDED", "CLOSED", "CANCELLED"},
		"SUSPENDED": {"ACTIVE", "CLOSED", "CANCELLED"},
	}
	todas := []string{"DRAFT", "ACTIVE", "SUSPENDED", "CLOSED", "CANCELLED"}
	for _, de := range todas {
		for _, para := range todas {
			quer := false
			for _, p := range pode[de] {
				quer = quer || p == para
			}
			if got := TransicaoDeContratoPermitida(de, para); got != quer {
				t.Errorf("%s → %s: %v, quer %v", de, para, got, quer)
			}
		}
	}
}

// Ativar exige item com quantidade e vigência que não acabou.
func TestConferirAtivacaoDoContrato(t *testing.T) {
	fim := dia("2026-12-31")
	vencido := dia("2026-11-30")
	item := &SupplierContractItem{ItemCode: 1, ContractedQty: decimal.NewFromInt(10)}
	hoje := dia("2026-12-18")
	for _, c := range []struct {
		nome string
		c    SupplierContract
		erro string
	}{
		{"ok", SupplierContract{ValidFrom: dia("2026-01-01"), ValidTo: &fim, Items: []*SupplierContractItem{item}}, ""},
		{"começa no futuro pode ativar", SupplierContract{ValidFrom: dia("2027-01-01"), Items: []*SupplierContractItem{item}}, ""},
		{"sem itens", SupplierContract{ValidFrom: dia("2026-01-01")}, "sem itens"},
		{"vencido", SupplierContract{ValidFrom: dia("2026-01-01"), ValidTo: &vencido, Items: []*SupplierContractItem{item}}, "venceu em 30/11/2026"},
	} {
		err := c.c.ConferirAtivacao(hoje)
		if (err == nil) != (c.erro == "") || (err != nil && !strings.Contains(err.Error(), c.erro)) {
			t.Errorf("%s: %v, quer %q", c.nome, err, c.erro)
		}
	}
}

// Vigência: de valid_from até valid_to (sem fim quando vazio), dias inteiros.
func TestVigenciaDoContrato(t *testing.T) {
	fim := dia("2026-12-31")
	c := SupplierContract{ValidFrom: dia("2026-01-01"), ValidTo: &fim}
	for d, quer := range map[string]bool{"2025-12-31": false, "2026-01-01": true, "2026-12-31": true, "2027-01-01": false} {
		if got := c.Vigente(dia(d)); got != quer {
			t.Errorf("%s: %v, quer %v", d, got, quer)
		}
	}
	if !(&SupplierContract{ValidFrom: dia("2026-01-01")}).Vigente(dia("2099-01-01")) {
		t.Error("sem fim de vigência vale para sempre")
	}
}

// Saldo = contratado − consumido à mão − comprometido em pedidos, nunca negativo.
func TestSaldoDoItemDeContrato(t *testing.T) {
	i := &SupplierContractItem{ContractedQty: decimal.NewFromInt(100), ConsumedQty: decimal.NewFromInt(10), CommittedQty: decimal.NewFromInt(30)}
	if !i.RemainingQty().Equal(decimal.NewFromInt(60)) {
		t.Fatalf("saldo: %s", i.RemainingQty())
	}
	i.CommittedQty = decimal.NewFromInt(200)
	if !i.RemainingQty().IsZero() {
		t.Fatalf("saldo negativo: %s", i.RemainingQty())
	}
}
