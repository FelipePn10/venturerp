package fiscal_uc

import (
	"os"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// O valor do item fecha com o vNF: FCP-ST, II e IPI devolvido somam; o ICMS
// desonerado sai quando a nota o deduziu do preço. A base reduzida (pRedBC) é
// lida — é ela que explica um ICMS menor que alíquota × valor do produto.
func TestValorContabilFechaComOTotalDaNota(t *testing.T) {
	base, err := os.ReadFile("testdata/nfe_mp_epi.xml")
	if err != nil {
		t.Fatal(err)
	}
	icms00 := `<ICMS><ICMS00><orig>0</orig><CST>00</CST><modBC>3</modBC><vBC>48500.00</vBC><pICMS>12.00</pICMS><vICMS>5820.00</vICMS></ICMS00></ICMS>`
	s := string(base)
	if !strings.Contains(s, icms00) {
		t.Fatal("o XML de teste mudou: ajuste o teste")
	}
	s = strings.Replace(s, icms00,
		`<ICMS><ICMS70><orig>0</orig><CST>70</CST><modBC>3</modBC><pRedBC>33.33</pRedBC><vBC>32335.00</vBC><pICMS>12.00</pICMS><vICMS>3880.20</vICMS>
		 <vBCFCPST>1000.00</vBCFCPST><pFCPST>2.00</pFCPST><vFCPST>20.00</vFCPST><vICMSDeson>100.00</vICMSDeson><motDesICMS>9</motDesICMS><indDeduzDeson>1</indDeduzDeson></ICMS70></ICMS>
		 <II><vBC>48000.00</vBC><vDespAdu>0</vDespAdu><vII>300.00</vII><vIOF>0</vIOF></II>`, 1)
	s = strings.Replace(s, "</imposto>\n      </det>\n      <det nItem=\"2\">",
		"</imposto>\n        <impostoDevol><pDevol>100.00</pDevol><IPI><vIPIDevol>40.00</vIPIDevol></IPI></impostoDevol>\n      </det>\n      <det nItem=\"2\">", 1)
	n, err := LerNFe([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	it := n.Itens[0]
	if !it.PercRedBC.Equal(decimal.RequireFromString("33.33")) || !it.BaseICMS.Equal(decimal.NewFromInt(32335)) {
		t.Fatalf("base reduzida: pRedBC %s, vBC %s", it.PercRedBC, it.BaseICMS)
	}
	// 48.000 + 500 frete + 1.500 IPI + 20 FCP-ST + 300 II + 40 IPI devolvido − 100 desonerado.
	if quer := decimal.NewFromInt(50260); !it.ValorContabil().Equal(quer) {
		t.Fatalf("valor contábil = %s, quer %s", it.ValorContabil(), quer)
	}
	it.DeduzICMSDeson = false
	if quer := decimal.NewFromInt(50360); !it.ValorContabil().Equal(quer) {
		t.Fatalf("sem dedução da desoneração = %s, quer %s", it.ValorContabil(), quer)
	}
}

func TestAvisoDoAmbienteDFe(t *testing.T) {
	if avisoDoAmbienteDFe("producao") != nil {
		t.Fatal("produção não tem aviso")
	}
	for _, amb := range []string{"homologacao", "", "HOMOLOGACAO"} {
		if a := avisoDoAmbienteDFe(amb); a == nil || !strings.Contains(*a, "HOMOLOGAÇÃO") {
			t.Fatalf("ambiente %q: aviso %v", amb, a)
		}
	}
}
