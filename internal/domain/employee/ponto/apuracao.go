package ponto

import (
	"fmt"
	"sort"
	"time"
)

// Jornada é um ciclo de dias com os minutos previstos em cada um, a partir da
// âncora: semana fixa = ciclo de 7 começando numa segunda; 12x36 = [720, 0].
type Jornada struct {
	Nome   string    `json:"name"`
	Ciclo  []int     `json:"cycle_minutes"`
	Ancora time.Time `json:"anchor"`
}

// Validar confere o ciclo (1 a 62 dias, 0 a 24 h cada, ao menos um dia de trabalho).
func (j Jornada) Validar() error {
	if len(j.Ciclo) == 0 || len(j.Ciclo) > 62 {
		return fmt.Errorf("o ciclo da jornada tem de 1 a 62 dias")
	}
	total := 0
	for _, m := range j.Ciclo {
		if m < 0 || m > 1440 {
			return fmt.Errorf("cada dia do ciclo tem de 0 a 24 horas")
		}
		total += m
	}
	if total == 0 {
		return fmt.Errorf("a jornada precisa de ao menos um dia de trabalho")
	}
	if j.Ancora.IsZero() {
		return fmt.Errorf("informe o dia em que o ciclo começa")
	}
	return nil
}

// Prevista: minutos previstos no dia.
func (j Jornada) Prevista(d time.Time) int {
	n := len(j.Ciclo)
	if n == 0 {
		return 0
	}
	dias := int(dia(d).Sub(dia(j.Ancora)).Hours() / 24)
	return j.Ciclo[((dias%n)+n)%n]
}

// JornadaPadrao: sem jornada cadastrada, as horas semanais divididas de segunda a sexta.
func JornadaPadrao(horasSemana int) Jornada {
	if horasSemana <= 0 {
		horasSemana = 44
	}
	m := horasSemana * 60 / 5
	return Jornada{Nome: fmt.Sprintf("padrão (%dh ÷ 5 dias)", horasSemana), Ciclo: []int{m, m, m, m, m, 0, 0}, Ancora: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)}
}

// Batida é uma marcação na hora de parede da empresa.
type Batida struct {
	ID      int64     `json:"id"`
	Momento time.Time `json:"at"`
	Origem  string    `json:"source"` // AFD ou MANUAL
	Motivo  string    `json:"reason,omitempty"`
}

// Dia apurado.
type Dia struct {
	Data        time.Time `json:"date"`
	Prevista    int       `json:"expected"`
	Trabalhada  int       `json:"worked"`
	Saldo       int       `json:"balance"` // vai para o banco
	Batidas     []Batida  `json:"punches"`
	Abono       string    `json:"excused,omitempty"` // feriado ou ausência que tira a jornada
	Falta       bool      `json:"absence"`
	Pendente    bool      `json:"pending"`
	Ocorrencias []string  `json:"warnings,omitempty"`
}

// Regras da apuração.
type Regras struct {
	Jornada      Jornada
	Tolerancia   int // minutos por dia que não contam (CLT art. 58 §1º: até 10)
	Admissao     time.Time
	Desligamento time.Time
	Feriado      func(time.Time) string // nome do feriado ou ""
	Ausencia     func(time.Time) string // tipo da ausência (fase 1) ou ""
}

// Uma jornada termina depois de uma SAÍDA (batidas em número par) seguida de
// mais de 6 h sem batida; e nunca passa de 16 h desde a primeira batida (a
// saída esquecida não engole o dia seguinte). Assim o turno que vira a
// meia-noite fica no dia em que começou, e um plantão 12x36 não se parte.
const (
	quebraDeJornada = 6 * time.Hour
	jornadaMaxima   = 16 * time.Hour
)

func agrupar(bs []Batida) [][]Batida {
	sort.Slice(bs, func(i, j int) bool { return bs[i].Momento.Before(bs[j].Momento) })
	var out [][]Batida
	for i, b := range bs {
		var gap time.Duration
		if i > 0 {
			gap = b.Momento.Sub(bs[i-1].Momento)
		}
		if i == 0 || (len(out[len(out)-1])%2 == 0 && gap > quebraDeJornada) || b.Momento.Sub(out[len(out)-1][0].Momento) > jornadaMaxima {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], b)
	}
	return out
}

// Apurar devolve os dias de de a ate (inclusive). As batidas podem passar das
// pontas: a jornada vale para o dia em que começou.
func Apurar(batidas []Batida, de, ate time.Time, r Regras) []Dia {
	jornadas := map[time.Time][][]Batida{}
	var anterior time.Time // fim da jornada anterior (interjornada)
	interjornada := map[time.Time]time.Duration{}
	for _, j := range agrupar(append([]Batida(nil), batidas...)) {
		d := dia(j[0].Momento)
		jornadas[d] = append(jornadas[d], j)
		if !anterior.IsZero() {
			if g := j[0].Momento.Sub(anterior); g < 11*time.Hour {
				interjornada[d] = g
			}
		}
		anterior = j[len(j)-1].Momento
	}
	var out []Dia
	for d := dia(de); !d.After(dia(ate)); d = d.AddDate(0, 0, 1) {
		if (!r.Admissao.IsZero() && d.Before(dia(r.Admissao))) || (!r.Desligamento.IsZero() && d.After(dia(r.Desligamento))) {
			continue
		}
		x := Dia{Data: d, Prevista: r.Jornada.Prevista(d)}
		if r.Feriado != nil {
			if f := r.Feriado(d); f != "" {
				x.Prevista, x.Abono = 0, "Feriado: "+f
			}
		}
		if r.Ausencia != nil {
			switch a := r.Ausencia(d); a {
			case "":
			case "FOLGA": // folga compensatória: a jornada sai do banco
				x.Abono = "Folga (banco de horas)"
			case "FALTA":
				x.Prevista, x.Abono, x.Falta = 0, "Falta (desconto na folha)", true
			default:
				x.Prevista, x.Abono = 0, rotuloAusencia(a)
			}
		}
		pares := 0
		for _, j := range jornadas[d] {
			x.Batidas = append(x.Batidas, j...)
			for i := 0; i+1 < len(j); i += 2 {
				x.Trabalhada += int(j[i+1].Momento.Sub(j[i].Momento).Minutes())
				pares++
			}
			if len(j)%2 == 1 {
				x.Pendente = true
				x.Ocorrencias = append(x.Ocorrencias, fmt.Sprintf("marcação ímpar (%d): inclua a que falta ou desconsidere a errada", len(j)))
			}
			if len(j) >= 4 && x.Trabalhada > 6*60 {
				// Vale o maior intervalo: o café curto antes do almoço não é o intervalo do art. 71.
				var iv time.Duration
				for k := 2; k+1 < len(j); k += 2 {
					iv = max(iv, j[k].Momento.Sub(j[k-1].Momento))
				}
				if iv < time.Hour {
					x.Ocorrencias = append(x.Ocorrencias, fmt.Sprintf("intervalo de %d min, menor que 1 h (art. 71)", int(iv.Minutes())))
				}
			}
			if len(j) == 2 && x.Trabalhada > 6*60 {
				x.Ocorrencias = append(x.Ocorrencias, "mais de 6 h sem intervalo marcado (art. 71)")
			}
		}
		if g, ok := interjornada[d]; ok && len(x.Batidas) > 0 {
			x.Ocorrencias = append(x.Ocorrencias, fmt.Sprintf("interjornada de %s, menor que 11 h (art. 66)", horas(int(g.Minutes()))))
		}
		if len(x.Batidas) == 0 && x.Prevista > 0 && x.Abono == "" {
			x.Pendente = true
			x.Ocorrencias = append(x.Ocorrencias, "sem marcação num dia de trabalho: lance a ausência (falta, atestado, folga) ou inclua as marcações")
		}
		if !x.Pendente {
			diff := x.Trabalhada - x.Prevista
			if diff <= r.Tolerancia && diff >= -r.Tolerancia {
				diff = 0
			}
			x.Saldo = diff
			if diff > 120 {
				x.Ocorrencias = append(x.Ocorrencias, "mais de 2 h extras no dia (art. 59)")
			}
		}
		out = append(out, x)
	}
	return out
}

func rotuloAusencia(a string) string {
	if r, ok := map[string]string{"FERIAS": "Férias", "ATESTADO": "Atestado", "LICENCA_MATERNIDADE": "Licença-maternidade",
		"LICENCA_PATERNIDADE": "Licença-paternidade", "AFASTAMENTO_INSS": "Afastamento INSS", "ACIDENTE_TRABALHO": "Acidente de trabalho"}[a]; ok {
		return r
	}
	return "Ausência abonada"
}

func dia(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }

// Horas formata minutos como "+1:05" / "-0:30".
func Horas(m int) string {
	s := "+"
	if m < 0 {
		s, m = "-", -m
	}
	return fmt.Sprintf("%s%d:%02d", s, m/60, m%60)
}

func horas(m int) string { return fmt.Sprintf("%d:%02d", m/60, m%60) }

// InicioDaJornada: a primeira batida da jornada a que em pertence, pela mesma
// regra da apuração (a saída da madrugada é da jornada da véspera).
func InicioDaJornada(bs []Batida, em time.Time) time.Time {
	for _, j := range agrupar(append([]Batida(nil), bs...)) {
		if !em.Before(j[0].Momento) && !em.After(j[len(j)-1].Momento) {
			return j[0].Momento
		}
	}
	return em
}
