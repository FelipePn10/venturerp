package validation_test

import (
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/pkg/validation"
)

func TestValidateCNPJ(t *testing.T) {
	cases := []struct {
		name  string
		cnpj  string
		valid bool
	}{
		{"valid CNPJ formatted", "11.222.333/0001-81", true},
		{"valid CNPJ digits only", "11222333000181", true},
		{"all zeros", "00000000000000", false},
		{"all same digit", "11111111111111", false},
		{"wrong check digit", "11222333000182", false},
		{"too short", "1122233300018", false},
		{"empty", "", false},
		{"valid CNPJ 2", "45.997.418/0001-53", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validation.ValidateCNPJ(tc.cnpj); got != tc.valid {
				t.Errorf("ValidateCNPJ(%q) = %v, want %v", tc.cnpj, got, tc.valid)
			}
		})
	}
}

func TestValidateCPF(t *testing.T) {
	cases := []struct {
		name  string
		cpf   string
		valid bool
	}{
		{"valid CPF formatted", "529.982.247-25", true},
		{"valid CPF digits", "52998224725", true},
		{"all zeros", "00000000000", false},
		{"all same digit", "11111111111", false},
		{"wrong check digit", "52998224726", false},
		{"too short", "5299822472", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validation.ValidateCPF(tc.cpf); got != tc.valid {
				t.Errorf("ValidateCPF(%q) = %v, want %v", tc.cpf, got, tc.valid)
			}
		})
	}
}

func TestValidateCNPJOrCPF(t *testing.T) {
	if !validation.ValidateCNPJOrCPF("529.982.247-25") {
		t.Error("expected valid CPF")
	}
	if !validation.ValidateCNPJOrCPF("11.222.333/0001-81") {
		t.Error("expected valid CNPJ")
	}
	if validation.ValidateCNPJOrCPF("123") {
		t.Error("expected invalid")
	}
}

// CNPJ alfanumérico (IN RFB 2.229/2024): 12 posições [0-9A-Z] + 2 dígitos,
// cada caractere vale ASCII-48. Exemplo oficial da Receita: 12.ABC.345/01DE-35.
func TestValidateCNPJ_Alfanumerico(t *testing.T) {
	cases := []struct {
		cnpj  string
		valid bool
	}{
		{"12.ABC.345/01DE-35", true},
		{"12ABC34501DE35", true},
		{"12abc34501de35", true}, // minúscula é a mesma inscrição
		{"12ABC34501DE36", false},
		{"12ABC34501DE3A", false}, // dígito verificador é sempre número
		{"12ABC34501D!35", false},
		{"AAAAAAAAAAAAAA", false},
	}
	for _, tc := range cases {
		if got := validation.ValidateCNPJ(tc.cnpj); got != tc.valid {
			t.Errorf("ValidateCNPJ(%q) = %v, want %v", tc.cnpj, got, tc.valid)
		}
		if got := validation.ValidateCNPJOrCPF(tc.cnpj); got != tc.valid {
			t.Errorf("ValidateCNPJOrCPF(%q) = %v, want %v", tc.cnpj, got, tc.valid)
		}
	}
	if validation.ValidateCPF("529.982.247-2A") {
		t.Error("CPF não tem letra")
	}
}

func TestLimparDocumento(t *testing.T) {
	for in, want := range map[string]string{
		"12.abc.345/01de-35": "12ABC34501DE35",
		"11.222.333/0001-81": "11222333000181",
		"529.982.247-25":     "52998224725",
		" CNPJ ":             "CNPJ",
		"":                   "",
	} {
		if got := validation.LimparDocumento(in); got != want {
			t.Errorf("LimparDocumento(%q) = %q, want %q", in, got, want)
		}
	}
	if !validation.CNPJAlfanumerico("12ABC34501DE35") || validation.CNPJAlfanumerico("11222333000181") {
		t.Error("CNPJAlfanumerico deve dizer se há letra no CNPJ")
	}
}

// Chave de acesso com emitente de CNPJ alfanumérico (NT 2025.001): o DV da
// chave também usa ASCII-48 em cada posição.
func TestChaveNFe_EmitenteAlfanumerico(t *testing.T) {
	chave := validation.MontarChaveNFe("35", "2608", "12ABC34501DE35", 1, 123, 4567)
	if len(chave) != 44 {
		t.Fatalf("chave com %d posições", len(chave))
	}
	c, ok := validation.LerChaveNFe(chave)
	if !ok || c.Documento != "12ABC34501DE35" || c.Numero != 123 {
		t.Fatalf("chave alfanumérica não lida: %v %+v", ok, c)
	}
	if _, ok := validation.LerChaveNFe(strings.ToLower(chave)); !ok {
		t.Error("chave em minúscula é a mesma chave")
	}
	// A chave antiga (só números) continua igual.
	if _, ok := validation.LerChaveNFe(validation.MontarChaveNFe("35", "2608", "11222333000181", 1, 123, 4567)); !ok {
		t.Error("chave numérica deixou de valer")
	}
}

func TestFormatarDocumento(t *testing.T) {
	for in, want := range map[string]string{
		"12abc34501de35":  "12.ABC.345/01DE-35",
		"11222333000181":  "11.222.333/0001-81",
		"52998224725":     "529.982.247-25",
		"529.982.247-25":  "529.982.247-25",
		"  texto livre  ": "texto livre",
		"":                "",
	} {
		if got := validation.FormatarDocumento(in); got != want {
			t.Errorf("FormatarDocumento(%q) = %q, want %q", in, got, want)
		}
	}
}
