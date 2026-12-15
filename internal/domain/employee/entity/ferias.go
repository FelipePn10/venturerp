package entity

import (
	"fmt"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

// AcquisitionPeriod é um período aquisitivo de férias (12 meses desde a
// admissão) com o prazo para gozo (período concessivo, até Limit).
type AcquisitionPeriod struct {
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	Limit     time.Time `json:"limit"`
	Absences  int       `json:"absences"`  // faltas injustificadas no período
	Right     int       `json:"right"`     // dias de direito (art. 130)
	Fractions []int     `json:"fractions"` // dias de cada parte já lançada
	Used      int       `json:"used"`      // gozados ou programados
	Balance   int       `json:"balance"`
	Status    string    `json:"status"`
}

// Situação do período.
const (
	PeriodAcquiring = "EM_AQUISICAO" // ainda não completou 12 meses
	PeriodOpen      = "A_GOZAR"
	PeriodExpiring  = "VENCENDO" // o prazo para gozo termina em até 60 dias
	PeriodExpired   = "VENCIDO"  // passou do prazo: o saldo é pago em dobro (art. 137)
	PeriodDone      = "QUITADO"
)

// MaxVacationParts: férias em até três partes (CLT art. 134 §1º).
const MaxVacationParts = 3

// Fill calcula saldo e situação em today.
func (p *AcquisitionPeriod) Fill(today time.Time) {
	p.Balance = max(p.Right-p.Used, 0)
	switch {
	case !today.After(p.End):
		p.Status = PeriodAcquiring
	case p.Balance == 0:
		p.Status = PeriodDone
	case today.After(p.Limit):
		p.Status = PeriodExpired
	case !today.AddDate(0, 0, 60).Before(p.Limit):
		p.Status = PeriodExpiring
	default:
		p.Status = PeriodOpen
	}
}

// PeriodForVacation escolhe o período das férias que começam em start: o
// informado (wanted) ou o mais antigo já completo com saldo.
func PeriodForVacation(periods []AcquisitionPeriod, start time.Time, wanted *time.Time) (*AcquisitionPeriod, error) {
	if len(periods) == 0 {
		return nil, domainerr.NewValidation("sem data de admissão não há período aquisitivo: informe a admissão nos dados do vínculo")
	}
	for i := range periods {
		p := &periods[i]
		if wanted != nil {
			if p.Start.Equal(*wanted) {
				return p, nil
			}
			continue
		}
		if p.End.Before(start) && p.Used < p.Right {
			return p, nil
		}
	}
	if wanted != nil {
		return nil, domainerr.NewValidation("o período aquisitivo informado não existe para esta pessoa")
	}
	return nil, domainerr.NewValidation("nenhum período aquisitivo completo com saldo até " + start.Format("02/01/2006") +
		" (o próximo se completa em " + periods[len(periods)-1].End.AddDate(0, 0, 1).Format("02/01/2006") + ")")
}

// CheckVacationPart confere uma parte de days dias que começa em start contra
// o período: só depois de completo, dentro do saldo, até 3 partes, cada uma de
// 5 dias ou mais e uma delas de 14 ou mais (CLT art. 130 e 134 §1º). Devolve um
// aviso quando a parte passa do prazo para gozo (pago em dobro, art. 137).
func CheckVacationPart(p AcquisitionPeriod, start time.Time, days int) (warning string, err error) {
	periodo := fmt.Sprintf("período aquisitivo de %s a %s", p.Start.Format("02/01/2006"), p.End.Format("02/01/2006"))
	if !start.After(p.End) {
		return "", domainerr.NewValidation("o " + periodo + " só se completa em " + p.End.Format("02/01/2006") + ": as férias começam depois disso")
	}
	if p.Right == 0 {
		return "", domainerr.NewValidation(fmt.Sprintf("sem direito a férias no %s: %d faltas injustificadas (CLT art. 130)", periodo, p.Absences))
	}
	saldo := p.Right - p.Used
	if days > saldo {
		return "", domainerr.NewValidation(fmt.Sprintf("o %s tem %d dia(s) de saldo (direito %d, lançados %d)", periodo, max(saldo, 0), p.Right, p.Used))
	}
	if len(p.Fractions) >= MaxVacationParts {
		return "", domainerr.NewValidation("o " + periodo + " já tem as 3 partes permitidas (CLT art. 134 §1º)")
	}
	resto := saldo - days
	if resto > 0 && resto < 5 {
		return "", domainerr.NewValidation(fmt.Sprintf("sobrariam %d dia(s), menos que os 5 de uma parte: lance %d dias", resto, saldo))
	}
	if resto > 0 && len(p.Fractions)+1 == MaxVacationParts {
		return "", domainerr.NewValidation(fmt.Sprintf("esta é a 3ª e última parte: lance os %d dias do saldo", saldo))
	}
	tem14 := days >= 14
	for _, f := range p.Fractions {
		tem14 = tem14 || f >= 14
	}
	if !tem14 {
		switch {
		case p.Right < 14 && days != saldo:
			return "", domainerr.NewValidation(fmt.Sprintf("com %d dias de direito não há parte de 14 dias: as férias são de uma vez só (%d dias)", p.Right, saldo))
		case p.Right >= 14 && resto < 14:
			return "", domainerr.NewValidation(fmt.Sprintf("uma das partes precisa ter 14 dias ou mais (CLT art. 134 §1º): com esta sobram %d dia(s)", resto))
		}
	}
	fim := start.AddDate(0, 0, days-1)
	if fim.After(p.Limit) {
		emDobro := min(int(fim.Sub(p.Limit).Hours()/24), days)
		return fmt.Sprintf("%d dia(s) caem depois de %s, fim do prazo para gozo: são pagos em dobro (CLT art. 137)", emDobro, p.Limit.Format("02/01/2006")), nil
	}
	return "", nil
}
