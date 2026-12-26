package focusnfe

import (
	"encoding/json"
	"strings"
	"testing"
)

// CNPJ alfanumérico (IN RFB 2.229/2024; NF-e/CT-e aceitam desde 01/07/2026 —
// NT 2025.001/2026.004): o envio à Focus e a prévia guardam as letras, em maiúscula.
func TestCNPJAlfanumericoNoEnvio(t *testing.T) {
	const novo = "12ABC34501DE35"
	p := NFEPayload{
		NaturezaOperacao: "Venda", TipoDocumento: 1, LocalDestino: 1, FinalidadeEmissao: 1,
		Emitente:      NFEEmitente{CNPJ: "12.abc.345/01de-35", Nome: "EMPRESA"},
		Destinatario:  NFEDestinatario{CNPJCPF: "12.ABC.345/01DE-35", Nome: "CLIENTE"},
		Transportador: &NFETransportador{CNPJCPF: "12ABC34501DE35", Nome: "TRANSP"},
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"cnpj_emitente", "cnpj_destinatario", "cnpj_transportador"} {
		if m[k] != novo {
			t.Errorf("%s = %v, quer %s", k, m[k], novo)
		}
	}
	if _, cpf := m["cpf_destinatario"]; cpf {
		t.Error("CNPJ alfanumérico foi mandado como CPF")
	}
	n := NFSeNacional{PrestadorCNPJ: "12.abc.345/01de-35", TomadorCNPJ: novo}
	c := n.Campos()
	if c["cnpj_prestador"] != novo || c["cnpj_tomador"] != novo {
		t.Errorf("NFS-e: prestador %v tomador %v", c["cnpj_prestador"], c["cnpj_tomador"])
	}
	cte := map[string]any{}
	parte(cte, "remetente", &CTeParte{CNPJ: "12abc34501de35"}, false)
	if cte["cnpj_remetente"] != novo {
		t.Errorf("CT-e remetente %v", cte["cnpj_remetente"])
	}
	xml := string(XMLDaPrevia(p, DadosDaPrevia{}))
	if !strings.Contains(xml, "<CNPJ>"+novo+"</CNPJ>") {
		t.Errorf("prévia sem o CNPJ alfanumérico: %s", xml[:min(400, len(xml))])
	}
}
