package entity

import (
	"fmt"
	"strings"
	"time"
)

// JanelaDeRecebimento é o horário em que o fornecedor entrega na doca e o
// tempo médio de descarga (VSUP0500 › Compras › Vencimentos). Horários em
// "HH:MM", na hora de parede da empresa.
type JanelaDeRecebimento struct {
	Inicio      string
	Fim         string
	DescargaMin int
}

func minutos(hhmm string) (int, bool) {
	t, err := time.Parse("15:04", strings.TrimSpace(hhmm))
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

func hhmm(m int) string { return fmt.Sprintf("%02d:%02d", (m/60)%24, m%60) }

// Aviso diz por que a chegada agendada para `hora` ("HH:MM") não cabe na
// janela; vazio quando cabe ou quando o fornecedor não tem janela. É aviso,
// não bloqueio: a doca pode aceitar fora do horário combinado.
func (j JanelaDeRecebimento) Aviso(hora string) string {
	h, ok := minutos(hora)
	if !ok {
		return ""
	}
	ini, temIni := minutos(j.Inicio)
	fim, temFim := minutos(j.Fim)
	if temIni && temFim && fim <= ini {
		return "" // janela inconsistente (cadastro antigo): não acusa nada
	}
	faixa := ""
	switch {
	case temIni && temFim:
		faixa = fmt.Sprintf("%s às %s", hhmm(ini), hhmm(fim))
	case temIni:
		faixa = "a partir das " + hhmm(ini)
	case temFim:
		faixa = "até as " + hhmm(fim)
	default:
		return ""
	}
	if temIni && h < ini {
		return fmt.Sprintf("chegada agendada para %s, antes da janela de recebimento do fornecedor (%s)", hhmm(h), faixa)
	}
	if temFim && h > fim {
		return fmt.Sprintf("chegada agendada para %s, depois da janela de recebimento do fornecedor (%s)", hhmm(h), faixa)
	}
	if temFim && j.DescargaMin > 0 && h+j.DescargaMin > fim {
		return fmt.Sprintf("a descarga de %d min termina às %s, depois do fim da janela de recebimento do fornecedor (%s)",
			j.DescargaMin, hhmm(h+j.DescargaMin), hhmm(fim))
	}
	return ""
}
