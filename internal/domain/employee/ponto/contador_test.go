package ponto

import (
	"testing"
	"time"
)

func TestArquivoDeVariaveis(t *testing.T) {
	f := Fechamento{Mes: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Linhas: []LinhaFechamento{
		{Codigo: 1001, ResumoMes: ResumoMes{VencidoPagar: 90, Faltas: 2}},
		{Codigo: 1002, Matricula: "000077", ResumoMes: ResumoMes{VencidoDesc: 25}},
		{Codigo: 1003}, // nada a lançar
	}}
	l := LayoutContador{Separador: ";", FormatoHoras: "DECIMAL", VerbaExtra: "150", VerbaDesconto: "8069", VerbaFalta: "8792"}
	if err := l.Validar(); err != nil {
		t.Fatal(err)
	}
	b, n := ArquivoDeVariaveis(l, f)
	quer := "1001;150;10/2026;1,50\r\n1001;8792;10/2026;2\r\n000077;8069;10/2026;0,42\r\n"
	if string(b) != quer || n != 3 {
		t.Fatalf("%q (%d)", b, n)
	}
	l = LayoutContador{CodigoEmpresa: "45", Separador: "|", FormatoHoras: "HHMM", ComCabecalho: true, VerbaExtra: "150"}
	if err := l.Validar(); err != nil {
		t.Fatal(err)
	}
	b, n = ArquivoDeVariaveis(l, f)
	if string(b) != "45|MATRICULA|VERBA|COMPETENCIA|QUANTIDADE\r\n45|1001|150|10/2026|01:30\r\n" || n != 1 {
		t.Fatalf("%q", b)
	}
	for _, ruim := range []LayoutContador{
		{Separador: ";", FormatoHoras: "DECIMAL"},
		{Separador: ",", FormatoHoras: "DECIMAL", VerbaExtra: "1"},
		{Separador: "\t", FormatoHoras: "DECIMAL", VerbaExtra: "1"},
		{Separador: ";", FormatoHoras: "DECIMAL", VerbaExtra: "1 50"},
		{Separador: "|", FormatoHoras: "HHMM", VerbaExtra: "1", CodigoEmpresa: "4|5"},
	} {
		if ruim.Validar() == nil {
			t.Errorf("aceitou %+v", ruim)
		}
	}
}
