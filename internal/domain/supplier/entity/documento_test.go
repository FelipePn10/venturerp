package entity

import (
	"testing"

	"github.com/google/uuid"
)

func TestNormalizarDocumento(t *testing.T) {
	casos := []struct {
		tipo     DocumentType
		in, quer string
	}{
		{DocumentCNPJ, "52.454.668/0001-02", "52454668000102"},
		{DocumentCNPJ, " 52454668000102 ", "52454668000102"},
		// CNPJ alfanumérico (IN RFB 2.229/2024): letras ficam, em maiúsculas.
		{DocumentCNPJ, "12.abc.345/01de-35", "12ABC34501DE35"},
		{DocumentCPF, "123.456.789-0x", "1234567890"},
		{DocumentCPF, "123.456.789-09", "12345678909"},
		{DocumentEstrangeiro, " ext-99 ", "EXT-99"},
		{DocumentIsento, "isento", "ISENTO"},
	}
	for _, c := range casos {
		if got := NormalizarDocumento(c.tipo, c.in); got != c.quer {
			t.Errorf("NormalizarDocumento(%s, %q) = %q, quer %q", c.tipo, c.in, got, c.quer)
		}
	}
}

// O cadastro grava o CNPJ sem máscara: digitado com ou sem pontuação é o mesmo
// fornecedor (foi assim que a Tecnofer ficou com dois cadastros de um CNPJ).
func TestNewSupplierGravaDocumentoSemMascara(t *testing.T) {
	ie := "1234567890"
	s, err := NewSupplier(1, SupplierInput{
		Name: "X", DocumentType: DocumentCNPJ, DocumentNumber: "52.454.668/0001-02", StateRegistration: &ie,
	}, uuid.New())
	if err != nil {
		t.Fatalf("NewSupplier: %v", err)
	}
	if s.DocumentNumber != "52454668000102" {
		t.Fatalf("documento gravado %q, quer só dígitos", s.DocumentNumber)
	}
}
