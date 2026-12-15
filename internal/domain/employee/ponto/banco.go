package ponto

import "time"

// ResumoMes é o banco de horas de uma pessoa num mês (minutos).
type ResumoMes struct {
	SaldoAnterior int `json:"prior_balance"`
	Creditos      int `json:"credits"`
	Debitos       int `json:"debits"`      // positivo
	VencidoPagar  int `json:"to_pay"`      // crédito que venceu: hora extra a pagar
	VencidoDesc   int `json:"to_discount"` // débito que venceu: horas a descontar
	SaldoFinal    int `json:"final_balance"`
	Faltas        int `json:"absences"` // dias de falta (desconto na folha)
	Pendentes     int `json:"pending"`  // dias a tratar
}

type lote struct {
	vence time.Time
	min   int // >0 crédito, <0 débito
}

// Banco calcula o mês [mesIni, mesFim] com todos os dias desde o início do
// banco. Compensação do mais antigo para o mais novo; o que passa da validade
// (meses) sem compensar vence: crédito vira hora extra a pagar, débito vira
// desconto.
func Banco(dias []Dia, validadeMeses int, mesIni, mesFim time.Time) ResumoMes {
	var r ResumoMes
	var fila []lote
	ini, fim := dia(mesIni), dia(mesFim)
	vencer := func(ate time.Time, conta bool) {
		k := 0
		for _, l := range fila {
			if !l.vence.After(ate) {
				if conta && !l.vence.Before(ini) {
					if l.min > 0 {
						r.VencidoPagar += l.min
					} else {
						r.VencidoDesc -= l.min
					}
				}
				continue
			}
			fila[k] = l
			k++
		}
		fila = fila[:k]
	}
	saldo := func() int {
		s := 0
		for _, l := range fila {
			s += l.min
		}
		return s
	}
	anteriorFeito := false
	for _, d := range dias {
		if d.Data.After(fim) {
			break
		}
		noMes := !d.Data.Before(ini)
		if noMes && !anteriorFeito {
			vencer(d.Data.AddDate(0, 0, -1), false)
			r.SaldoAnterior, anteriorFeito = saldo(), true
		}
		vencer(d.Data, noMes)
		if noMes {
			if d.Falta {
				r.Faltas++
			}
			if d.Pendente {
				r.Pendentes++
			}
			if d.Saldo > 0 {
				r.Creditos += d.Saldo
			} else {
				r.Debitos -= d.Saldo
			}
		}
		m := d.Saldo
		// compensa com os lotes de sinal contrário, do mais antigo para o mais novo
		for i := 0; i < len(fila) && m != 0; i++ {
			if (fila[i].min > 0) == (m > 0) || fila[i].min == 0 {
				continue
			}
			if abs(fila[i].min) <= abs(m) {
				m += fila[i].min
				fila[i].min = 0
			} else {
				fila[i].min += m
				m = 0
			}
		}
		k := 0
		for _, l := range fila {
			if l.min != 0 {
				fila[k] = l
				k++
			}
		}
		fila = fila[:k]
		if m != 0 {
			fila = append(fila, lote{vence: d.Data.AddDate(0, validadeMeses, 0), min: m})
		}
	}
	if !anteriorFeito {
		vencer(ini.AddDate(0, 0, -1), false)
		r.SaldoAnterior = saldo()
	}
	vencer(fim, true) // o que vence até o último dia do mês, mesmo sem dia apurado depois
	r.SaldoFinal = saldo()
	return r
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
