package entity

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Política para quem aponta sem a habilitação exigida pela operação/máquina.
const (
	QualificationNone  = "NONE"  // não confere
	QualificationWarn  = "WARN"  // grava e avisa (fica registrado na linha de horas)
	QualificationBlock = "BLOCK" // recusa o apontamento
)

// Origem das horas por pessoa.
const (
	LaborFromAppointment = "APONTAMENTO"
	LaborFromScan        = "LEITURA"
	LaborFromOperation   = "ETAPA"
)

// MaxPINAttempts erros seguidos travam o crachá por PINLockout.
const (
	MaxPINAttempts = 5
	PINLockout     = 15 * time.Minute
)

// ShopFloorSettings são as regras do chão de fábrica da empresa.
type ShopFloorSettings struct {
	RequirePIN          bool
	QualificationPolicy string
	UpdatedAt           *time.Time
}

func (s *ShopFloorSettings) Normalize() error {
	s.QualificationPolicy = strings.ToUpper(strings.TrimSpace(s.QualificationPolicy))
	if s.QualificationPolicy == "" {
		s.QualificationPolicy = QualificationWarn
	}
	switch s.QualificationPolicy {
	case QualificationNone, QualificationWarn, QualificationBlock:
		return nil
	}
	return domainerr.NewValidation("política de habilitação inválida: use NONE, WARN ou BLOCK")
}

// QualificationTarget é uma operação ou máquina que exige a habilitação.
type QualificationTarget struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// Qualification é uma habilitação do catálogo da empresa.
type Qualification struct {
	ID             int64
	Code           string
	Name           string
	Description    string
	ValidityMonths *int
	Active         bool
	Operations     []QualificationTarget
	Machines       []QualificationTarget
}

var qualificationCode = regexp.MustCompile(`^[A-Z0-9._-]{1,20}$`)

func (q *Qualification) Normalize() error {
	q.Code = strings.ToUpper(strings.TrimSpace(q.Code))
	q.Name = strings.TrimSpace(q.Name)
	q.Description = strings.TrimSpace(q.Description)
	if !qualificationCode.MatchString(q.Code) {
		return domainerr.NewValidation("código da habilitação: até 20 letras, números, ponto, hífen ou sublinhado")
	}
	if q.Name == "" {
		return domainerr.NewValidation("informe o nome da habilitação")
	}
	if q.ValidityMonths != nil && (*q.ValidityMonths < 1 || *q.ValidityMonths > 600) {
		return domainerr.NewValidation("validade da habilitação: de 1 a 600 meses")
	}
	return nil
}

// EmployeeQualification é a habilitação concedida a um funcionário.
type EmployeeQualification struct {
	ID                int64
	EmployeeID        int64
	QualificationID   int64
	QualificationCode string
	QualificationName string
	ObtainedOn        time.Time
	ValidUntil        *time.Time
	Notes             string
	CreatedBy         uuid.UUID
}

// Normalize confere as datas; sem validade informada, aplica a do catálogo.
func (g *EmployeeQualification) Normalize(validityMonths *int) error {
	g.Notes = strings.TrimSpace(g.Notes)
	if g.QualificationID <= 0 {
		return domainerr.NewValidation("informe a habilitação")
	}
	if g.ObtainedOn.IsZero() {
		return domainerr.NewValidation("informe a data em que a habilitação foi obtida")
	}
	if g.ValidUntil == nil && validityMonths != nil {
		v := g.ObtainedOn.AddDate(0, *validityMonths, 0)
		g.ValidUntil = &v
	}
	if g.ValidUntil != nil && dateOf(*g.ValidUntil).Before(dateOf(g.ObtainedOn)) {
		return domainerr.NewValidation("a validade da habilitação não pode ser anterior à obtenção")
	}
	return nil
}

// ValidOn diz se a habilitação vale no dia.
func (g EmployeeQualification) ValidOn(day time.Time) bool {
	d := dateOf(day)
	return !d.Before(dateOf(g.ObtainedOn)) && (g.ValidUntil == nil || !d.After(dateOf(*g.ValidUntil)))
}

// CrewMember é uma pessoa da equipe de um apontamento, já conferida no banco:
// Missing lista as habilitações exigidas que ela não tem válidas no dia.
type CrewMember struct {
	EmployeeID int64
	Code       int64
	Name       string
	Active     bool
	HourlyCost decimal.Decimal
	Hours      decimal.Decimal
	Missing    []string
	// Absence é o tipo da ausência lançada no dia do apontamento ("" = presente).
	Absence string
}

// ausenciaQueImpede: nesses dias a pessoa não trabalha por lei ou contrato;
// apontar por ela é erro de lançamento (ou a ausência está errada).
var ausenciaQueImpede = map[string]string{"FERIAS": "de férias", "LICENCA_MATERNIDADE": "em licença-maternidade",
	"LICENCA_PATERNIDADE": "em licença-paternidade", "AFASTAMENTO_INSS": "em afastamento pelo INSS", "ACIDENTE_TRABALHO": "em afastamento por acidente de trabalho"}

var rotuloAusencia = map[string]string{"ATESTADO": "atestado", "FALTA": "falta", "FOLGA": "folga", "OUTRO": "outra ausência"}

// LaborEntry é a linha de horas de uma pessoa numa OF.
type LaborEntry struct {
	ProductionOrderID    int64
	OrderOperationID     *int64
	AppointmentID        *int64
	EmployeeID           int64
	WorkDate             time.Time
	Hours                decimal.Decimal
	HourlyCost           decimal.Decimal
	Source               string
	QualificationMissing *string
	CreatedBy            uuid.UUID
}

// CheckCrew aplica as regras à equipe: ninguém repetido nem inativo, horas não
// negativas e a política de habilitação. Devolve os avisos (política WARN).
func CheckCrew(policy string, crew []CrewMember) ([]string, error) {
	if len(crew) == 0 {
		return nil, domainerr.NewValidation("informe o operador")
	}
	seen := map[int64]bool{}
	var warnings, faltas []string
	for _, m := range crew {
		if seen[m.EmployeeID] {
			return nil, domainerr.NewValidation(fmt.Sprintf("%s aparece duas vezes na equipe", m.Name))
		}
		seen[m.EmployeeID] = true
		if !m.Active {
			return nil, domainerr.NewValidation(fmt.Sprintf("%s está inativo e não pode apontar", m.Name))
		}
		if motivo, ok := ausenciaQueImpede[m.Absence]; ok {
			return nil, domainerr.NewValidation(fmt.Sprintf("%s está %s neste dia: aponte com quem trabalhou ou corrija a ausência na ficha (RH › Ausências)", m.Name, motivo))
		}
		if m.Absence != "" {
			warnings = append(warnings, fmt.Sprintf("%s tem ausência lançada neste dia (%s): confira a ficha", m.Name, rotuloAusencia[m.Absence]))
		}
		if m.Hours.IsNegative() {
			return nil, domainerr.NewValidation("as horas da equipe não podem ser negativas")
		}
		if len(m.Missing) > 0 && policy != QualificationNone {
			faltas = append(faltas, fmt.Sprintf("%s não tem habilitação válida em %s", m.Name, strings.Join(m.Missing, ", ")))
		}
	}
	if len(faltas) == 0 {
		return warnings, nil
	}
	if policy == QualificationBlock {
		return nil, domainerr.NewValidation(strings.Join(faltas, "; "))
	}
	warnings = append(warnings, faltas...)
	return warnings, nil
}

var badgeCode = regexp.MustCompile(`^[A-Za-z0-9._-]{1,30}$`)

// NormalizeBadge limpa o crachá; vazio tira o crachá.
func NormalizeBadge(b string) (*string, error) {
	b = strings.TrimSpace(b)
	if b == "" {
		return nil, nil
	}
	if !badgeCode.MatchString(b) {
		return nil, domainerr.NewValidation("crachá: até 30 letras, números, ponto, hífen ou sublinhado")
	}
	return &b, nil
}

// ValidatePIN: 4 a 8 dígitos, sem sequência óbvia nem número repetido.
func ValidatePIN(pin string) error {
	if len(pin) < 4 || len(pin) > 8 {
		return domainerr.NewValidation("o PIN deve ter de 4 a 8 dígitos")
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return domainerr.NewValidation("o PIN deve ter só dígitos")
		}
	}
	if strings.Count(pin, pin[:1]) == len(pin) || strings.Contains("0123456789", pin) || strings.Contains("9876543210", pin) {
		return domainerr.NewValidation("o PIN é fácil demais (repetido ou em sequência)")
	}
	return nil
}
