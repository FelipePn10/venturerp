package entity

import (
	"strings"
	"testing"
)

func dadosValidos() DadosFiscais {
	return DadosFiscais{CNPJ: "11.222.333/0001-81", RazaoSocial: "Empresa", UF: "PR", RegimeTributario: "3", CodigoMunicipio: "4115200"}
}

// A inscrição municipal vai para a NFS-e: chega sem espaços, e a tela que não
// manda o campo (nil) não apaga a gravada.
func TestInscricaoMunicipalDaEmpresa(t *testing.T) {
	d := dadosValidos()
	if err := d.Conferir(); err != nil || d.InscricaoMunicipal != nil {
		t.Fatalf("sem o campo: err=%v im=%v", err, d.InscricaoMunicipal)
	}
	im := "  123456 "
	d = dadosValidos()
	d.InscricaoMunicipal = &im
	if err := d.Conferir(); err != nil || *d.InscricaoMunicipal != "123456" {
		t.Fatalf("err=%v im=%q", err, *d.InscricaoMunicipal)
	}
	longa := strings.Repeat("9", 21)
	d = dadosValidos()
	d.InscricaoMunicipal = &longa
	if err := d.Conferir(); err == nil || !strings.Contains(err.Error(), "inscrição municipal") {
		t.Fatalf("aceitou inscrição com 21 caracteres: %v", err)
	}
}

func TestCodigoDoRegimeAceitaOTextoAntigo(t *testing.T) {
	for v, want := range map[string]string{"1": "1", " 2 ": "2", "3": "3", "lucro_real": "3", "Lucro Presumido": "2", "simples_nacional": "1", "": "", "MEI": "MEI"} {
		if got := CodigoDoRegime(v); got != want {
			t.Errorf("CodigoDoRegime(%q) = %q, quero %q", v, got, want)
		}
	}
}

// A empresa com CNPJ alfanumérico (IN RFB 2.229/2024) cadastra os dados fiscais.
func TestDadosFiscaisComCNPJAlfanumerico(t *testing.T) {
	d := dadosValidos()
	d.CNPJ = "12.abc.345/01de-35"
	if err := d.Conferir(); err != nil || d.CNPJ != "12ABC34501DE35" {
		t.Fatalf("err=%v cnpj=%q", err, d.CNPJ)
	}
	d = dadosValidos()
	d.CNPJ = "12ABC34501DE36"
	if err := d.Conferir(); err == nil {
		t.Fatal("CNPJ com dígito errado aceito")
	}
}
