// Package ponto: o arquivo do relógio (AFD), a apuração diária da jornada e o
// banco de horas com validade. Tudo puro: horários chegam como hora de parede
// da empresa (o fuso é convertido no banco de dados).
package ponto

import (
	"bufio"
	"fmt"
	"strings"
	"time"
)

// Marcacao é uma batida lida do AFD. Momento traz o fuso do arquivo (671) ou é
// hora de parede sem fuso (1510: o banco converte pelo fuso da empresa).
type Marcacao struct {
	NSR      int64
	Momento  time.Time
	ComFuso  bool
	CPF, PIS string
	Linha    int
}

// AFD é o arquivo lido.
type AFD struct {
	Formato   string // "671" ou "1510"
	CNPJ      string // do cabeçalho; vazio quando o empregador é CPF
	Marcacoes []Marcacao
	Ignoradas int // registros que não são marcação (ajuste de relógio, empregado, eventos)
}

// LerAFD lê o Arquivo-Fonte de Dados do relógio (Portaria 671/2021: marcações
// tipo 3 e 7, com CPF; Portaria 1510/2009: tipo 3, com PIS).
func LerAFD(conteudo string) (*AFD, error) {
	out := &AFD{}
	sc := bufio.NewScanner(strings.NewReader(conteudo))
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		l := strings.TrimRight(sc.Text(), "\r\n ")
		if l == "" || len(l) < 10 {
			continue
		}
		if !digitos(l[:9]) { // assinatura digital ou trailer fora do padrão
			continue
		}
		switch tipo := l[9]; {
		case tipo == '1' && len(l) >= 25:
			if l[10] == '1' {
				out.CNPJ = l[11:25]
			}
		// REP-C/REP-P trazem o CRC-16 no fim (50 posições); o REP-A não (46).
		case tipo == '3' && len(l) >= 46 && l[14] == '-' && l[20] == 'T':
			m, err := marcacao671(l, n)
			if err != nil {
				return nil, err
			}
			out.Formato = "671"
			out.Marcacoes = append(out.Marcacoes, m)
		case tipo == '7' && len(l) >= 46 && l[14] == '-':
			m, err := marcacao671(l, n)
			if err != nil {
				return nil, err
			}
			out.Formato = "671"
			out.Marcacoes = append(out.Marcacoes, m)
		case tipo == '3' && len(l) >= 34:
			t, err := time.Parse("020120061504", l[10:22])
			if err != nil {
				return nil, fmt.Errorf("linha %d: data/hora da marcação inválida (%q)", n, l[10:22])
			}
			if !digitos(l[22:34]) {
				return nil, fmt.Errorf("linha %d: PIS inválido", n)
			}
			out.Formato = "1510"
			out.Marcacoes = append(out.Marcacoes, Marcacao{NSR: nsr(l), Momento: t, PIS: l[23:34], Linha: n})
		case tipo == '9':
		default:
			out.Ignoradas++
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out.Marcacoes) == 0 {
		return nil, fmt.Errorf("o arquivo não tem marcações de ponto: é o AFD do relógio?")
	}
	return out, nil
}

func marcacao671(l string, n int) (Marcacao, error) {
	t, err := time.Parse("2006-01-02T15:04:05-0700", l[10:34])
	if err != nil {
		return Marcacao{}, fmt.Errorf("linha %d: data/hora da marcação inválida (%q)", n, l[10:34])
	}
	if !digitos(l[34:46]) {
		return Marcacao{}, fmt.Errorf("linha %d: CPF inválido", n)
	}
	return Marcacao{NSR: nsr(l), Momento: t, ComFuso: true, CPF: l[35:46], Linha: n}, nil
}

func nsr(l string) int64 {
	var v int64
	for _, c := range l[:9] {
		v = v*10 + int64(c-'0')
	}
	return v
}

func digitos(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}
