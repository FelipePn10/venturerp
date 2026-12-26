package entity

import (
	"testing"
	"time"
)

func TestSituacaoDocumento(t *testing.T) {
	hoje := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	dia := func(d int) *time.Time { v := time.Date(2026, 12, 16+d, 0, 0, 0, 0, time.UTC); return &v }
	casos := []struct {
		nome   string
		valido *time.Time
		quer   string
	}{
		{"sem validade", nil, "SEM_VALIDADE"},
		{"venceu ontem", dia(-1), "VENCIDO"},
		{"vence hoje", dia(0), "A_VENCER"},
		{"vence em 10 dias", dia(10), "A_VENCER"},
		{"vence em 30 dias (limite)", dia(30), "A_VENCER"},
		{"vence em 31 dias", dia(31), "VIGENTE"},
	}
	for _, c := range casos {
		if got := SituacaoDocumento(c.valido, hoje, 30); got != c.quer {
			t.Errorf("%s: %s, quer %s", c.nome, got, c.quer)
		}
	}
	// Aviso zero: só vencido ou vigente.
	if got := SituacaoDocumento(dia(1), hoje, 0); got != "VIGENTE" {
		t.Errorf("aviso 0, vence amanhã: %s", got)
	}
}

func TestNewSupplierDocument(t *testing.T) {
	emitido := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	antes := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if _, err := NewSupplierDocument(SupplierDocumentInput{DocType: "CND_FEDERAL", IssuedAt: &emitido, ValidUntil: &antes}); err == nil {
		t.Error("validade antes da emissão foi aceita")
	}
	if _, err := NewSupplierDocument(SupplierDocumentInput{DocType: "SERASA"}); err == nil {
		t.Error("tipo inexistente foi aceito")
	}
	if _, err := NewSupplierDocument(SupplierDocumentInput{DocType: "OUTRO"}); err == nil {
		t.Error("OUTRO sem descrição foi aceito")
	}
	d, err := NewSupplierDocument(SupplierDocumentInput{DocType: "iso9001", ValidUntil: &emitido})
	if err != nil || d.DocType != "ISO9001" {
		t.Fatalf("ISO 9001: %+v %v", d, err)
	}
}
