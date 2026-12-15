package entity

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

// ── Ausências (férias, atestado, licenças, afastamentos) ──

var AbsenceKinds = []string{"FERIAS", "ATESTADO", "LICENCA_MATERNIDADE", "LICENCA_PATERNIDADE",
	"AFASTAMENTO_INSS", "ACIDENTE_TRABALHO", "FALTA", "FOLGA", "OUTRO"}

// AbsenceNames: o nome do tipo para mensagens e delegações.
var AbsenceNames = map[string]string{"FERIAS": "Férias", "ATESTADO": "Atestado médico", "LICENCA_MATERNIDADE": "Licença-maternidade",
	"LICENCA_PATERNIDADE": "Licença-paternidade", "AFASTAMENTO_INSS": "Afastamento (INSS)", "ACIDENTE_TRABALHO": "Acidente de trabalho",
	"FALTA": "Falta", "FOLGA": "Folga", "OUTRO": "Ausência"}

// Absence tira a pessoa da capacidade do posto entre StartsOn e EndsOn (inclusive).
type Absence struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	StartsOn  time.Time  `json:"starts_on"`
	EndsOn    time.Time  `json:"ends_on"`
	Notes     string     `json:"notes"`
	ArquivoID *uuid.UUID `json:"arquivo_id,omitempty"`
	FileName  string     `json:"file_name,omitempty"`
	Days      int        `json:"days"`
	// Férias: o período aquisitivo de que saem (início dele).
	AcquisitionStart *time.Time `json:"acquisition_start,omitempty"`
	// Aviso da gravação (ex.: dias pagos em dobro).
	Warning string `json:"warning,omitempty"`
	// Delegação de aprovação criada junto (titular = login da pessoa).
	TitularUser    *uuid.UUID `json:"-"`
	SubstituteUser *uuid.UUID `json:"-"`
	SubstituteName string     `json:"approval_substitute_name,omitempty"`
	// Para a lista da empresa (quem está fora).
	EmployeeCode int64  `json:"employee_code,omitempty"`
	EmployeeName string `json:"employee_name,omitempty"`
}

// maxAusenciaDias: o afastamento mais longo previsto (licença-maternidade
// prorrogada é 180 dias; INSS pode passar disso, mas é lançado por períodos).
const maxAusenciaDias = 366

func (a *Absence) Validate() error {
	if !slices.Contains(AbsenceKinds, a.Kind) {
		return domainerr.NewValidation("tipo de ausência inválido")
	}
	if a.StartsOn.IsZero() || a.EndsOn.IsZero() {
		return domainerr.NewValidation("informe o início e o fim da ausência")
	}
	if a.EndsOn.Before(a.StartsOn) {
		return domainerr.NewValidation("o fim da ausência é antes do início")
	}
	a.Days = int(a.EndsOn.Sub(a.StartsOn).Hours()/24) + 1
	if a.Days > maxAusenciaDias {
		return domainerr.NewValidation("ausência de mais de um ano: lance por períodos")
	}
	// CLT art. 130 e 134 §1º: até 30 dias por período aquisitivo, em até três
	// partes, nenhuma com menos de 5 dias corridos.
	if a.Kind == "FERIAS" && (a.Days < 5 || a.Days > 30) {
		return domainerr.NewValidation("férias de 5 a 30 dias corridos por lançamento (CLT art. 130 e 134)")
	}
	if a.Kind == "OUTRO" && strings.TrimSpace(a.Notes) == "" {
		return domainerr.NewValidation("descreva a ausência do tipo \"Outro\"")
	}
	return nil
}

// Overlaps diz se duas ausências da mesma pessoa se cruzam.
func (a Absence) Overlaps(b Absence) bool {
	return !a.EndsOn.Before(b.StartsOn) && !b.EndsOn.Before(a.StartsOn)
}

// ── ASO (exame médico ocupacional, NR-7) ──

var ExamKinds = []string{"ADMISSIONAL", "PERIODICO", "RETORNO", "MUDANCA_FUNCAO", "DEMISSIONAL", "MONITORACAO"}
var ExamResults = []string{"APTO", "APTO_RESTRICAO", "INAPTO"}

type OccupationalExam struct {
	ID           int64      `json:"id"`
	Kind         string     `json:"kind"`
	ExamDate     time.Time  `json:"exam_date"`
	ValidUntil   *time.Time `json:"valid_until,omitempty"`
	Result       string     `json:"result"`
	Restrictions string     `json:"restrictions"`
	Physician    string     `json:"physician"`
	CRM          string     `json:"crm"`
	Notes        string     `json:"notes"`
	ArquivoID    *uuid.UUID `json:"arquivo_id,omitempty"`
	FileName     string     `json:"file_name,omitempty"`
	// Situação no dia: EM_DIA, VENCE_EM_30, VENCIDO (ou vazio sem validade).
	Status       string `json:"status,omitempty"`
	EmployeeCode int64  `json:"employee_code,omitempty"`
	EmployeeName string `json:"employee_name,omitempty"`
}

func (x *OccupationalExam) Validate() error {
	if !slices.Contains(ExamKinds, x.Kind) {
		return domainerr.NewValidation("tipo de exame inválido")
	}
	if !slices.Contains(ExamResults, x.Result) {
		return domainerr.NewValidation("resultado do exame inválido")
	}
	if x.ExamDate.IsZero() {
		return domainerr.NewValidation("informe a data do exame")
	}
	if x.ValidUntil != nil && x.ValidUntil.Before(x.ExamDate) {
		return domainerr.NewValidation("a validade do ASO é antes da data do exame")
	}
	if x.Result == "APTO_RESTRICAO" && strings.TrimSpace(x.Restrictions) == "" {
		return domainerr.NewValidation("descreva as restrições do apto com restrição")
	}
	// Demissional encerra: não tem próximo exame.
	if x.Kind == "DEMISSIONAL" {
		x.ValidUntil = nil
	}
	return nil
}

// ExamStatus é a situação do ASO no dia.
func ExamStatus(validUntil *time.Time, on time.Time) string {
	switch {
	case validUntil == nil:
		return ""
	case validUntil.Before(on):
		return "VENCIDO"
	case !validUntil.After(on.AddDate(0, 0, 30)):
		return "VENCE_EM_30"
	}
	return "EM_DIA"
}

// ── Equipe do posto ──

// WorkCenterCrew: quantos operadores cada máquina do centro de trabalho
// precisa e quem opera ali. A capacidade do dia conta só as máquinas com
// operador presente (férias e afastamentos tiram gente).
type WorkCenterCrew struct {
	MachineTypeID       int64           `json:"machine_type_id"`
	OperatorsPerMachine decimal.Decimal `json:"operators_per_machine"`
	Operators           []CrewOperator  `json:"operators"`
	Machines            int             `json:"machines"`
	Configured          bool            `json:"configured"`
}

type CrewOperator struct {
	EmployeeID int64  `json:"employee_id"`
	Code       int64  `json:"code"`
	Name       string `json:"name"`
	// Ausência no dia consultado (vazio = presente).
	AbsentKind string `json:"absent_kind,omitempty"`
}

func (c *WorkCenterCrew) Validate() error {
	if !c.OperatorsPerMachine.IsPositive() || c.OperatorsPerMachine.GreaterThan(decimal.NewFromInt(50)) {
		return domainerr.NewValidation("operadores por máquina: entre 0,01 e 50")
	}
	visto := map[int64]bool{}
	for _, o := range c.Operators {
		if visto[o.EmployeeID] {
			return domainerr.NewValidation("operador repetido no posto")
		}
		visto[o.EmployeeID] = true
	}
	return nil
}

// ── Encargos sobre a folha ──

type LaborCharges struct {
	Pct      decimal.Decimal  `json:"pct"`
	Origin   string           `json:"origin"` // FOLHA, PADRAO_<regime>, AJUSTE_RH
	Months   int              `json:"months"`
	Cost     decimal.Decimal  `json:"cost"`
	Salaries decimal.Decimal  `json:"salaries"`
	Regime   string           `json:"regime"`
	Manual   *decimal.Decimal `json:"manual_pct,omitempty"`
}

var Regimes = []string{"SIMPLES", "PRESUMIDO", "REAL"}

// Loaded é o custo-hora com os encargos.
func (l LaborCharges) Loaded(hourly decimal.Decimal) decimal.Decimal {
	return hourly.Mul(decimal.NewFromInt(1).Add(l.Pct.Div(decimal.NewFromInt(100)))).Round(4)
}

// AbsenceImpact: o que a ausência mexe na fábrica. Os postos em que a pessoa
// opera e os dias úteis em que alguma máquina fica sem operador; as operações
// já programadas (APS) nessas máquinas e dias, que precisam ser reprogramadas.
type AbsenceImpact struct {
	Centers    []CenterImpact       `json:"work_centers"`
	Operations []ScheduledOperation `json:"operations"`
}

type CenterImpact struct {
	Name string      `json:"name"`
	Days []CenterDay `json:"days"`
}

type CenterDay struct {
	Date     time.Time `json:"date"`
	Machines []string  `json:"machines"`
}

type ScheduledOperation struct {
	OrderNumber string    `json:"order_number"`
	Operation   string    `json:"operation"`
	Machine     string    `json:"machine"`
	Start       time.Time `json:"scheduled_start"`
}
