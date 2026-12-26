package validation

import (
	"regexp"
	"strconv"
	"strings"
)

var nonDigit = regexp.MustCompile(`\D`)

func stripNonDigits(s string) string {
	return nonDigit.ReplaceAllString(s, "")
}

var naoDocumento = regexp.MustCompile(`[^0-9A-Z]`)

// LimparDocumento tira a máscara de um CNPJ/CPF: guarda números e letras em
// maiúscula. O CNPJ alfanumérico (IN RFB 2.229/2024, emitido desde 07/2026) tem
// letras nas 12 primeiras posições — apagar tudo que não é número destrói a
// inscrição. Use esta função (e não "só dígitos") em todo CNPJ.
func LimparDocumento(s string) string {
	return naoDocumento.ReplaceAllString(strings.ToUpper(s), "")
}

// CNPJAlfanumerico diz se o CNPJ (com ou sem máscara) tem letra.
func CNPJAlfanumerico(cnpj string) bool {
	return strings.IndexFunc(LimparDocumento(cnpj), func(r rune) bool { return r >= 'A' && r <= 'Z' }) >= 0
}

// valorDV é o valor de um caractere no módulo 11 da Receita: código ASCII - 48
// ('0'..'9' valem 0..9, 'A' vale 17 ... 'Z' vale 42).
func valorDV(c byte) int { return int(c) - '0' }

// ValidateCNPJ validates a Brazilian CNPJ, numeric or alphanumeric: 12
// characters [0-9A-Z] plus two numeric check digits (módulo 11, pesos 2..9).
func ValidateCNPJ(cnpj string) bool {
	s := LimparDocumento(cnpj)
	if len(s) != 14 || s[12] < '0' || s[12] > '9' || s[13] < '0' || s[13] > '9' {
		return false
	}
	// Reject all-same-character CNPJs (e.g., 00000000000000)
	if strings.Count(s, string(s[0])) == 14 {
		return false
	}

	weights1 := []int{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	weights2 := []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}

	digit := func(chars string, weights []int) int {
		sum := 0
		for i, w := range weights {
			sum += valorDV(chars[i]) * w
		}
		r := sum % 11
		if r < 2 {
			return 0
		}
		return 11 - r
	}

	d1 := digit(s[:12], weights1)
	d2 := digit(s[:13], weights2)

	return strconv.Itoa(d1) == string(s[12]) && strconv.Itoa(d2) == string(s[13])
}

// ValidateCPF validates a Brazilian CPF number.
func ValidateCPF(cpf string) bool {
	if LimparDocumento(cpf) != stripNonDigits(cpf) {
		return false // CPF não tem letra
	}
	s := stripNonDigits(cpf)
	if len(s) != 11 {
		return false
	}
	if strings.Count(s, string(s[0])) == 11 {
		return false
	}

	digit := func(digits string, n int) int {
		sum := 0
		for i := 0; i < n; i++ {
			d, _ := strconv.Atoi(string(digits[i]))
			sum += d * (n + 1 - i)
		}
		r := (sum * 10) % 11
		if r == 10 || r == 11 {
			return 0
		}
		return r
	}

	d1 := digit(s, 9)
	d2 := digit(s, 10)
	return strconv.Itoa(d1) == string(s[9]) && strconv.Itoa(d2) == string(s[10])
}

// ValidateCNPJOrCPF validates either CNPJ or CPF.
func ValidateCNPJOrCPF(doc string) bool {
	s := LimparDocumento(doc)
	switch len(s) {
	case 11:
		return ValidateCPF(s) && s == stripNonDigits(s)
	case 14:
		return ValidateCNPJ(s)
	default:
		return false
	}
}

// FormatarDocumento põe a máscara de exibição: CNPJ (numérico ou alfanumérico)
// como 12.ABC.345/01DE-35 e CPF como 000.000.000-00. O que não é uma coisa nem
// outra volta como veio (sem os espaços das pontas).
func FormatarDocumento(s string) string {
	d := LimparDocumento(s)
	switch {
	case len(d) == 14 && stripNonDigits(d[12:]) == d[12:]:
		return d[0:2] + "." + d[2:5] + "." + d[5:8] + "/" + d[8:12] + "-" + d[12:14]
	case len(d) == 11 && stripNonDigits(d) == d:
		return d[0:3] + "." + d[3:6] + "." + d[6:9] + "-" + d[9:11]
	}
	return strings.TrimSpace(s)
}
