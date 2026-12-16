package entity

import (
	"strings"
	"unicode"
)

// NormalizarDocumento devolve o documento como ele é gravado e comparado:
// CNPJ e CPF só com os dígitos (com ou sem máscara é o mesmo fornecedor);
// estrangeiro e isento sem espaços nas pontas e em maiúsculas.
func NormalizarDocumento(tipo DocumentType, doc string) string {
	switch tipo {
	case DocumentCNPJ, DocumentCPF:
		return strings.Map(func(r rune) rune {
			if unicode.IsDigit(r) {
				return r
			}
			return -1
		}, doc)
	default:
		return strings.ToUpper(strings.TrimSpace(doc))
	}
}
