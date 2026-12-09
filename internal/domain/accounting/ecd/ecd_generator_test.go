package ecd

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// QA-049 (09/12/2026): 9999 trazia bytes, 9900 omitia os registros do bloco
// 9 e o 0000 repetia IND_SIT_ESP.
func TestArquivoECDFechaAsContagens(t *testing.T) {
	txt := Generate(ECDParams{
		Empresa: ECDEmpresa{Nome: "EMPRESA", CNPJ: "11222333000181", IndSitEsp: "0"},
		Periodo: ECDPeriodo{DataInicial: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), DataFinal: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)},
		Contas:  []ECDConta{{CodCta: "1.1.01", TipoCta: "A"}, {CodCta: "2.1.01", TipoCta: "A"}},
		Lancamentos: []ECDLancamento{{NumLcto: "1", DtLcto: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Partidas: []ECDPartida{
			{CodCta: "1.1.01", VlLcto: decimal.NewFromInt(10), IndDC: "D"}, {CodCta: "2.1.01", VlLcto: decimal.NewFromInt(10), IndDC: "C"}}}},
	})
	linhas := strings.Split(strings.TrimSuffix(txt, "\n"), "\n")
	porReg := map[string]int{}
	declarado := map[string]int{}
	bloco9 := 0
	for _, l := range linhas {
		f := strings.Split(strings.Trim(l, "|"), "|")
		porReg[f[0]]++
		if f[0][0] == '9' {
			bloco9++
		}
		if f[0] == "9900" {
			declarado[f[1]], _ = strconv.Atoi(f[2])
		}
	}
	for reg, n := range porReg {
		if declarado[reg] != n {
			t.Errorf("9900 de %s declara %d, o arquivo tem %d", reg, declarado[reg], n)
		}
	}
	campo := func(reg string) string {
		for _, l := range linhas {
			if strings.HasPrefix(l, "|"+reg+"|") {
				return strings.Split(l, "|")[2]
			}
		}
		return ""
	}
	if campo("9999") != strconv.Itoa(len(linhas)) {
		t.Errorf("9999=%s, o arquivo tem %d linhas", campo("9999"), len(linhas))
	}
	if campo("9990") != strconv.Itoa(bloco9) {
		t.Errorf("9990=%s, o bloco 9 tem %d linhas", campo("9990"), bloco9)
	}
	if n := len(strings.Split(linhas[0], "|")); n != 23 {
		t.Errorf("0000 com %d separadores: %s", n, linhas[0])
	}
	if !strings.Contains(txt, "|I250|1.1.01|") {
		t.Error("I250 não cita a conta pelo código do I050")
	}
	if Generate(ECDParams{}) != Generate(ECDParams{}) {
		t.Error("o arquivo muda de uma geração para outra")
	}
}
