package entity

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

// ── Folha do mês → contas a pagar ──
//
// O ERP não calcula folha: recebe o resumo do contador (líquido de cada pessoa
// e as guias) e gera os títulos a pagar.

const (
	PayrollNet   = "LIQUIDO"
	PayrollFGTS  = "FGTS"
	PayrollINSS  = "INSS"
	PayrollIRRF  = "IRRF"
	PayrollOther = "OUTRO"

	PayrollPosted   = "LANCADA"
	PayrollCanceled = "CANCELADA"
)

var codigoDeBarras = regexp.MustCompile(`^[0-9]{44,48}$`)

var payrollKinds = []string{PayrollNet, PayrollFGTS, PayrollINSS, PayrollIRRF, PayrollOther}

type PayrollLine struct {
	ID           int64           `json:"id"`
	Kind         string          `json:"kind"`
	EmployeeID   *int64          `json:"employee_id,omitempty"`
	EmployeeCode *int64          `json:"employee_code,omitempty"`
	EmployeeName string          `json:"employee_name,omitempty"`
	Description  string          `json:"description,omitempty"`
	Amount       decimal.Decimal `json:"amount"`
	DueDate      time.Time       `json:"due_date"`
	CostCenterID *int64          `json:"cost_center_id,omitempty"`
	ContaPagarID *int64          `json:"conta_pagar_id,omitempty"`
	// Código de barras / linha digitável da guia (só dígitos), lido do arquivo do contador.
	Barcode string `json:"barcode,omitempty"`
	// Situação do título no contas a pagar (PENDENTE, APROVADO, PAGO…).
	PayableStatus string `json:"payable_status,omitempty"`
}

type PayrollRun struct {
	ID               int64           `json:"id"`
	Competence       time.Time       `json:"competence"`
	Status           string          `json:"status"`
	SalaryAccountID  *int64          `json:"salary_account_id,omitempty"`
	ChargesAccountID *int64          `json:"charges_account_id,omitempty"`
	Notes            string          `json:"notes,omitempty"`
	Total            decimal.Decimal `json:"total"`
	// Quanto desta folha foi de férias e 13º: baixa a provisão (migração 541).
	VacationPaid   decimal.Decimal `json:"vacation_paid"`
	ThirteenthPaid decimal.Decimal `json:"thirteenth_paid"`
	People         int             `json:"people"`
	Paid           int             `json:"paid"`
	CreatedAt      time.Time       `json:"created_at"`
	CreatedBy      uuid.UUID       `json:"-"`
	Lines          []PayrollLine   `json:"lines,omitempty"`
	// Arquivos do contador (PDF dos líquidos, guias, remessa CNAB) guardados com a folha.
	Files []PayrollFile `json:"files,omitempty"`
}

// Tipos de arquivo anexado à folha.
var PayrollFileKinds = []string{"LIQUIDOS", "GUIA", "CNAB", "OUTRO"}

type PayrollFile struct {
	ArquivoID uuid.UUID `json:"arquivo_id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name,omitempty"`
	// Payslips: as páginas de cada pessoa neste PDF (holerite por pessoa).
	Payslips []Payslip `json:"payslips,omitempty"`
}

// Payslip: o holerite de uma pessoa = páginas do PDF da folha.
type Payslip struct {
	EmployeeID int64     `json:"employee_id"`
	Pages      []int     `json:"pages"`
	RunID      int64     `json:"run_id,omitempty"`
	Competence time.Time `json:"competence,omitempty"`
	RunStatus  string    `json:"run_status,omitempty"`
	ArquivoID  uuid.UUID `json:"-"`
}

// PayrollCandidate: quem entra na folha da competência, com o líquido do mês anterior para sugerir.
type PayrollCandidate struct {
	EmployeeID     int64            `json:"employee_id"`
	EmployeeCode   int64            `json:"employee_code"`
	Name           string           `json:"name"`
	ContractType   string           `json:"contract_type"`
	CostCenterID   *int64           `json:"cost_center_id,omitempty"`
	CostCenterName string           `json:"cost_center_name,omitempty"`
	HasBankData    bool             `json:"has_bank_data"`
	CPF            string           `json:"cpf,omitempty"` // casa a linha do PDF do contador
	LastNet        *decimal.Decimal `json:"last_net,omitempty"`
}

// PayrollContracts: vínculos pagos pela folha. Terceiro, PJ e autônomo emitem nota/RPA.
var PayrollContracts = []string{"CLT", "APRENDIZ", "ESTAGIO", "TEMPORARIO", "SOCIO"}

// MonthStart devolve o dia 1 do mês da data.
func MonthStart(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// DefaultDueDate: líquido no 5º dia útil do mês seguinte (sábado conta, domingo
// não); FGTS, INSS (DCTFWeb) e IRRF no dia 20 do mês seguinte, antecipado se
// cair em fim de semana.
// shortcut: feriados não entram no cálculo; a data fica editável na tela.
func DefaultDueDate(kind string, competence time.Time) time.Time {
	next := MonthStart(competence).AddDate(0, 1, 0)
	if kind == PayrollNet {
		d, uteis := next, 0
		for {
			if d.Weekday() != time.Sunday {
				uteis++
				if uteis == 5 {
					return d
				}
			}
			d = d.AddDate(0, 0, 1)
		}
	}
	d := next.AddDate(0, 0, 19)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// Validate confere a folha antes de gerar os títulos.
func (r *PayrollRun) Validate() error {
	r.Competence = MonthStart(r.Competence)
	if r.Competence.IsZero() || r.Competence.Year() < 2000 {
		return domainerr.NewValidation("informe a competência da folha")
	}
	if len(r.Lines) == 0 {
		return domainerr.NewValidation("a folha não tem nenhum valor")
	}
	if r.VacationPaid.IsNegative() || r.ThirteenthPaid.IsNegative() {
		return domainerr.NewValidation("férias e 13º pagos não podem ser negativos")
	}
	var liquidos decimal.Decimal
	for _, l := range r.Lines {
		if l.Kind == PayrollNet {
			liquidos = liquidos.Add(l.Amount)
		}
	}
	if r.VacationPaid.Add(r.ThirteenthPaid).GreaterThan(liquidos.Add(liquidos)) {
		// shortcut: teto grosseiro (2× os líquidos) só pega erro de digitação; o valor exato vem do resumo do contador.
		return domainerr.NewValidation("férias e 13º pagos passam do dobro dos líquidos da folha: confira o valor")
	}
	vistos := map[int64]bool{}
	for i := range r.Lines {
		l := &r.Lines[i]
		if !slices.Contains(payrollKinds, l.Kind) {
			return domainerr.NewValidation(fmt.Sprintf("tipo de lançamento inválido: %s", l.Kind))
		}
		if !l.Amount.IsPositive() {
			return domainerr.NewValidation("todo valor da folha precisa ser maior que zero")
		}
		if !l.Amount.Equal(l.Amount.Round(2)) {
			return domainerr.NewValidation("valor com mais de duas casas decimais")
		}
		if l.Barcode != "" && !codigoDeBarras.MatchString(l.Barcode) {
			return domainerr.NewValidation("código de barras da guia inválido: 44 a 48 dígitos")
		}
		if l.DueDate.IsZero() {
			l.DueDate = DefaultDueDate(l.Kind, r.Competence)
		}
		if l.DueDate.Before(r.Competence) {
			return domainerr.NewValidation("vencimento antes da competência")
		}
		if l.Kind == PayrollNet {
			if l.EmployeeID == nil {
				return domainerr.NewValidation("o líquido precisa do funcionário")
			}
			if vistos[*l.EmployeeID] {
				return domainerr.NewValidation("funcionário repetido na folha")
			}
			vistos[*l.EmployeeID] = true
		} else {
			l.EmployeeID = nil
			if l.Kind == PayrollOther && l.Description == "" {
				return domainerr.NewValidation("descreva o lançamento \"outro\"")
			}
		}
	}
	anexos, holerite := map[uuid.UUID]bool{}, map[int64]bool{}
	for _, f := range r.Files {
		if !slices.Contains(PayrollFileKinds, f.Kind) {
			return domainerr.NewValidation(fmt.Sprintf("tipo de arquivo da folha inválido: %s", f.Kind))
		}
		if anexos[f.ArquivoID] {
			return domainerr.NewValidation("arquivo repetido na folha")
		}
		anexos[f.ArquivoID] = true
		for _, p := range f.Payslips {
			if p.EmployeeID <= 0 || len(p.Pages) == 0 || len(p.Pages) > 20 {
				return domainerr.NewValidation("holerite sem pessoa ou sem páginas (até 20)")
			}
			if holerite[p.EmployeeID] {
				return domainerr.NewValidation("duas vezes o holerite da mesma pessoa na folha")
			}
			holerite[p.EmployeeID] = true
			for _, n := range p.Pages {
				if n < 1 || n > 5000 {
					return domainerr.NewValidation("página do holerite inválida")
				}
			}
		}
	}
	return nil
}

// CostCenterShare é a parte de um centro de custo num rateio.
type CostCenterShare struct {
	CostCenterID int64
	Amount       decimal.Decimal
}

// SplitByCostCenter rateia o valor de uma guia na proporção do líquido de cada
// centro de custo; a diferença de centavos vai para o maior. Líquido sem centro
// não entra: sem nenhum centro, não há rateio.
// shortcut: proporção pelo líquido, não pela base de cada encargo; trocar quando o resumo trouxer a base por pessoa.
func SplitByCostCenter(amount decimal.Decimal, nets []PayrollLine) []CostCenterShare {
	pesos := map[int64]decimal.Decimal{}
	total := decimal.Zero
	for _, l := range nets {
		if l.Kind != PayrollNet || l.CostCenterID == nil {
			continue
		}
		pesos[*l.CostCenterID] = pesos[*l.CostCenterID].Add(l.Amount)
		total = total.Add(l.Amount)
	}
	if total.IsZero() {
		return nil
	}
	out := make([]CostCenterShare, 0, len(pesos))
	for cc, p := range pesos {
		out = append(out, CostCenterShare{CostCenterID: cc, Amount: amount.Mul(p).Div(total).Round(2)})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Amount.Equal(out[j].Amount) {
			return out[i].Amount.GreaterThan(out[j].Amount)
		}
		return out[i].CostCenterID < out[j].CostCenterID
	})
	soma := decimal.Zero
	for _, s := range out {
		soma = soma.Add(s.Amount)
	}
	out[0].Amount = out[0].Amount.Add(amount.Sub(soma))
	return out
}
