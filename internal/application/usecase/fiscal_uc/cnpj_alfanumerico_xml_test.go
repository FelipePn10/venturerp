package fiscal_uc

import (
	"os"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/pkg/validation"
)

// CNPJ alfanumérico (IN RFB 2.229/2024, NT 2025.001): o XML de quem já tem a
// inscrição nova traz letras no CNPJ e na chave. A leitura guarda as letras
// (em maiúscula) — apagar o que não é número destruía a inscrição e a chave.
const cnpjNovo = "12ABC34501DE35"

func TestLerNFe_EmitenteComCNPJAlfanumerico(t *testing.T) {
	b, err := os.ReadFile("testdata/nfe_mp_epi.xml")
	if err != nil {
		t.Fatal(err)
	}
	chave := validation.MontarChaveNFe("41", "2610", cnpjNovo, 1, 12345, 100012345)
	s := strings.ReplaceAll(string(b), "41261012345678000190550010000123451000123450", chave)
	s = strings.Replace(s, "<CNPJ>12345678000190</CNPJ>", "<CNPJ>12abc34501de35</CNPJ>", 1)
	s = strings.Replace(s, "<dest><CNPJ>98765432000110</CNPJ>", "<dest><CNPJ>"+cnpjNovo+"</CNPJ>", 1)
	n, err := LerNFe([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	if n.EmitenteCNPJ != cnpjNovo || n.DestinatarioCNPJ != cnpjNovo {
		t.Fatalf("CNPJ lido: emitente %q destinatário %q", n.EmitenteCNPJ, n.DestinatarioCNPJ)
	}
	if n.ChaveAcesso != chave {
		t.Fatalf("chave lida %q, quer %q", n.ChaveAcesso, chave)
	}
}

func TestLerCTe_EmitenteComCNPJAlfanumerico(t *testing.T) {
	b, err := os.ReadFile("testdata/cte_frete.xml")
	if err != nil {
		t.Fatal(err)
	}
	chaveNFe := validation.MontarChaveNFe("41", "2610", cnpjNovo, 1, 12345, 100012345)
	s := strings.ReplaceAll(string(b), "41261012345678000190550010000123451000123450", chaveNFe)
	s = strings.Replace(s, "<CNPJ>11222333000181</CNPJ>", "<CNPJ>"+cnpjNovo+"</CNPJ>", 1)
	c, err := LerCTe([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	if c.EmitenteCNPJ != cnpjNovo {
		t.Fatalf("transportadora lida %q", c.EmitenteCNPJ)
	}
	if len(c.ChavesNFe) != 1 || c.ChavesNFe[0] != chaveNFe {
		t.Fatalf("nota transportada com chave alfanumérica perdida: %v", c.ChavesNFe)
	}
}
