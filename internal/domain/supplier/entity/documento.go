package entity

import (
	"strings"
	"unicode"
)

// NormalizarDocumento devolve o documento como ele é gravado e comparado:
// CPF só com os dígitos e CNPJ com dígitos e letras maiúsculas — o CNPJ
// alfanumérico (IN RFB 2.229/2024) — sem a máscara (com ou sem ela é o mesmo
// fornecedor); estrangeiro e isento sem espaços nas pontas e em maiúsculas.
// É a mesma regra da coluna suppliers.document_digits (migração 000561).
func NormalizarDocumento(tipo DocumentType, doc string) string {
	switch tipo {
	case DocumentCNPJ:
		return strings.Map(func(r rune) rune {
			switch {
			case r >= '0' && r <= '9', r >= 'A' && r <= 'Z':
				return r
			case r >= 'a' && r <= 'z':
				return r - 'a' + 'A'
			}
			return -1
		}, doc)
	case DocumentCPF:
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
