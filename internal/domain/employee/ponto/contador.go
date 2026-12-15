package ponto

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// LayoutContador: como o sistema de folha do escritório de contabilidade lê o
// arquivo de variáveis do mês (uma linha por pessoa e verba). Cada escritório
// usa um sistema (Domínio, Questor, Alterdata, Fortes…); o que muda entre eles
// é o separador, o formato das horas, o cabeçalho e os códigos das verbas, que
// o escritório informa.
type LayoutContador struct {
	CodigoEmpresa string     `json:"office_company_code"`
	Separador     string     `json:"separator"`
	FormatoHoras  string     `json:"hours_format"` // DECIMAL (1,50) ou HHMM (01:30)
	ComCabecalho  bool       `json:"with_header"`
	VerbaExtra    string     `json:"event_overtime"`
	VerbaDesconto string     `json:"event_hours_discount"`
	VerbaFalta    string     `json:"event_absence"`
	AtualizadoEm  *time.Time `json:"updated_at,omitempty"`
	Configurado   bool       `json:"configured"`
}

var codigoDeVerba = regexp.MustCompile(`^[A-Za-z0-9]{1,10}$`)

// LayoutPadrao: ponto e vírgula, horas em decimal, sem verbas (o contador informa).
func LayoutPadrao() LayoutContador {
	return LayoutContador{Separador: ";", FormatoHoras: "DECIMAL"}
}

func (l *LayoutContador) Validar() error {
	l.CodigoEmpresa = strings.TrimSpace(l.CodigoEmpresa)
	for _, v := range []*string{&l.VerbaExtra, &l.VerbaDesconto, &l.VerbaFalta} {
		*v = strings.ToUpper(strings.TrimSpace(*v))
		if *v != "" && !codigoDeVerba.MatchString(*v) {
			return fmt.Errorf("código de verba inválido: %q (letras e números, até 10)", *v)
		}
	}
	if l.Separador != ";" && l.Separador != "|" && l.Separador != "," {
		return fmt.Errorf("separador inválido: use ; | ou ,")
	}
	if l.FormatoHoras != "DECIMAL" && l.FormatoHoras != "HHMM" {
		return fmt.Errorf("formato das horas inválido")
	}
	if len(l.CodigoEmpresa) > 20 || strings.Contains(l.CodigoEmpresa, l.Separador) {
		return fmt.Errorf("código da empresa no escritório inválido (até 20, sem o separador)")
	}
	if l.Separador == "," && l.FormatoHoras == "DECIMAL" {
		return fmt.Errorf("com vírgula como separador, use as horas em hh:mm (a vírgula decimal quebraria a coluna)")
	}
	if l.VerbaExtra == "" && l.VerbaDesconto == "" && l.VerbaFalta == "" {
		return fmt.Errorf("informe o código de ao menos uma verba (hora extra, desconto de horas ou falta)")
	}
	return nil
}

// horas em minutos, sem float: DECIMAL = 1,50 (centésimos arredondados) e HHMM = 01:30.
func (l LayoutContador) horas(min int) string {
	if l.FormatoHoras == "HHMM" {
		return fmt.Sprintf("%02d:%02d", min/60, min%60)
	}
	c := (min*100 + 30) / 60
	return fmt.Sprintf("%d,%02d", c/100, c%100)
}

// ArquivoDeVariaveis: [empresa;]matrícula;verba;competência(MM/AAAA);quantidade.
// Linha só para verba configurada e quantidade > 0. A matrícula é a do
// contador; sem ela, o código do funcionário.
func ArquivoDeVariaveis(l LayoutContador, f Fechamento) ([]byte, int) {
	var b bytes.Buffer
	sep := l.Separador
	linha := func(campos ...string) {
		if l.CodigoEmpresa != "" {
			campos = append([]string{l.CodigoEmpresa}, campos...)
		}
		b.WriteString(strings.Join(campos, sep) + "\r\n")
	}
	if l.ComCabecalho {
		linha("MATRICULA", "VERBA", "COMPETENCIA", "QUANTIDADE")
	}
	comp, n := f.Mes.Format("01/2006"), 0
	for _, p := range f.Linhas {
		mat := p.Matricula
		if mat == "" {
			mat = fmt.Sprint(p.Codigo)
		}
		for _, v := range []struct {
			verba string
			qtd   int
			texto string
		}{{l.VerbaExtra, p.VencidoPagar, l.horas(p.VencidoPagar)}, {l.VerbaDesconto, p.VencidoDesc, l.horas(p.VencidoDesc)}, {l.VerbaFalta, p.Faltas, fmt.Sprint(p.Faltas)}} {
			if v.verba == "" || v.qtd <= 0 {
				continue
			}
			linha(mat, v.verba, comp, v.texto)
			n++
		}
	}
	return b.Bytes(), n
}
