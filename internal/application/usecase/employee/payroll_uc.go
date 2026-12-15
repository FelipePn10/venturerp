package employee

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/pagamento"
)

// PayrollStore guarda a folha do mês e os títulos que ela gera.
type PayrollStore interface {
	PayrollCandidates(ctx context.Context, competence time.Time) ([]entity.PayrollCandidate, error)
	PostPayroll(ctx context.Context, run *entity.PayrollRun) error
	PayrollRuns(ctx context.Context, year int) ([]entity.PayrollRun, error)
	PayrollRun(ctx context.Context, id int64) (*entity.PayrollRun, error)
	CancelPayroll(ctx context.Context, id int64, by uuid.UUID) error
	PayrollHasFile(ctx context.Context, runID int64, file uuid.UUID) (bool, error)
	Payslips(ctx context.Context, employeeID int64) ([]entity.Payslip, error)
}

// CortadorDePDF tira as páginas escolhidas de um PDF (holerite por pessoa).
type CortadorDePDF interface {
	Paginas(pdf io.ReadSeeker, paginas []int) ([]byte, error)
	Contar(pdf io.ReadSeeker) (int, error)
}

// PayrollUseCase: folha vista só por quem recebeu o módulo de RH (salário é
// dado pessoal); lançar e cancelar exigem também o contas a pagar.
type PayrollUseCase struct {
	Store  PayrollStore
	Auth   ports.AuthService
	Acesso PermissaoExplicita
	// Arquivos abre os anexos da folha (arquivo_uc).
	Arquivos LeitorDeArquivos
	// Employees acha o funcionário pelo código; PDF corta o holerite.
	Employees repository.EmployeeRepository
	PDF       CortadorDePDF
}

// Payslips: os holerites da pessoa (folhas em que o PDF trazia o recibo dela).
func (uc *PayrollUseCase) Payslips(ctx context.Context, code int64) ([]entity.Payslip, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return uc.Store.Payslips(ctx, e.ID)
}

// Payslip: o PDF só com as páginas da pessoa naquela folha.
func (uc *PayrollUseCase) Payslip(ctx context.Context, code, runID int64) (string, []byte, error) {
	lista, err := uc.Payslips(ctx, code)
	if err != nil {
		return "", nil, err
	}
	if uc.Arquivos == nil || uc.PDF == nil {
		return "", nil, errorsuc.NewValidationError("o armazenamento de arquivos não está configurado")
	}
	for _, p := range lista {
		if p.RunID != runID {
			continue
		}
		_, r, err := uc.Arquivos.Abrir(ctx, p.ArquivoID)
		if err != nil {
			return "", nil, err
		}
		defer r.Close()
		b, err := uc.PDF.Paginas(r, p.Pages)
		if err != nil {
			return "", nil, errorsuc.NewValidationError("não consegui separar o holerite do PDF da folha: " + err.Error())
		}
		return fmt.Sprintf("holerite-%d-%s.pdf", code, p.Competence.Format("2006-01")), b, nil
	}
	return "", nil, errorsuc.NewNotFoundError("holerite não encontrado nesta folha")
}

// conferePaginas: a página do holerite tem de existir no PDF já no lançamento,
// senão o erro só apareceria quando alguém fosse baixar o holerite.
func (uc *PayrollUseCase) conferePaginas(ctx context.Context, files []entity.PayrollFile) error {
	for _, f := range files {
		if len(f.Payslips) == 0 {
			continue
		}
		if uc.Arquivos == nil || uc.PDF == nil {
			return errorsuc.NewValidationError("o armazenamento de arquivos não está configurado para separar holerites")
		}
		_, r, err := uc.Arquivos.Abrir(ctx, f.ArquivoID)
		if err != nil {
			return err
		}
		n, err := uc.PDF.Contar(r)
		r.Close()
		if err != nil {
			return errorsuc.NewValidationError("o arquivo com os holerites não é um PDF legível")
		}
		for _, p := range f.Payslips {
			for _, pg := range p.Pages {
				if pg > n {
					return errorsuc.NewValidationError(fmt.Sprintf("holerite na página %d, mas o PDF tem %d página(s)", pg, n))
				}
			}
		}
	}
	return nil
}

func (uc *PayrollUseCase) exige(ctx context.Context, a acesso.Acao) error {
	if uc.Acesso == nil {
		return errorsuc.ErrUnauthorized
	}
	ok, err := uc.Acesso.PodeExplicitamente(ctx, acesso.RH, a)
	if err != nil {
		return err
	}
	if !ok {
		return errorsuc.ErrUnauthorized
	}
	return nil
}

type PayrollLineDTO struct {
	Kind        string          `json:"kind"`
	EmployeeID  *int64          `json:"employee_id,omitempty"`
	Description string          `json:"description,omitempty"`
	Amount      decimal.Decimal `json:"amount"`
	DueDate     string          `json:"due_date,omitempty"`
	Barcode     string          `json:"barcode,omitempty"`
}

type PayrollFileDTO struct {
	ArquivoID string           `json:"arquivo_id"`
	Kind      string           `json:"kind"`
	Payslips  []entity.Payslip `json:"payslips,omitempty"`
}

type PayrollDTO struct {
	Competence       string `json:"competence"` // AAAA-MM
	SalaryAccountID  *int64 `json:"salary_account_id,omitempty"`
	ChargesAccountID *int64 `json:"charges_account_id,omitempty"`
	Notes            string `json:"notes,omitempty"`
	// Quanto desta folha foi de férias e 13º (resumo do contador): baixa a provisão.
	VacationPaid   decimal.Decimal  `json:"vacation_paid"`
	ThirteenthPaid decimal.Decimal  `json:"thirteenth_paid"`
	Lines          []PayrollLineDTO `json:"lines"`
	Files          []PayrollFileDTO `json:"files,omitempty"`
}

// PayrollSuggestion: quem entra na competência e os vencimentos padrão.
type PayrollSuggestion struct {
	Competence string                    `json:"competence"`
	People     []entity.PayrollCandidate `json:"people"`
	DueDates   map[string]string         `json:"due_dates"`
}

func competencia(s string) (time.Time, error) {
	d, err := time.Parse("2006-01", s)
	if err != nil {
		return d, errorsuc.NewValidationError("competência inválida: use AAAA-MM")
	}
	return d, nil
}

func (uc *PayrollUseCase) Suggestion(ctx context.Context, comp string) (*PayrollSuggestion, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	c, err := competencia(comp)
	if err != nil {
		return nil, err
	}
	people, err := uc.Store.PayrollCandidates(ctx, c)
	if err != nil {
		return nil, err
	}
	venc := map[string]string{}
	for _, k := range []string{entity.PayrollNet, entity.PayrollFGTS, entity.PayrollINSS, entity.PayrollIRRF, entity.PayrollOther} {
		venc[k] = entity.DefaultDueDate(k, c).Format("2006-01-02")
	}
	return &PayrollSuggestion{Competence: c.Format("2006-01"), People: people, DueDates: venc}, nil
}

func (uc *PayrollUseCase) Post(ctx context.Context, dto PayrollDTO) (*entity.PayrollRun, error) {
	if err := uc.exige(ctx, acesso.IncluirAlterar); err != nil {
		return nil, err
	}
	if !uc.Auth.CanCreateContaPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	c, err := competencia(dto.Competence)
	if err != nil {
		return nil, err
	}
	run := &entity.PayrollRun{Competence: c, SalaryAccountID: dto.SalaryAccountID, ChargesAccountID: dto.ChargesAccountID,
		Notes: dto.Notes, CreatedBy: actor, VacationPaid: dto.VacationPaid, ThirteenthPaid: dto.ThirteenthPaid}
	for _, l := range dto.Lines {
		line := entity.PayrollLine{Kind: l.Kind, EmployeeID: l.EmployeeID, Description: l.Description, Amount: l.Amount,
			Barcode: soDigitos(l.Barcode)}
		// Confere o dígito da guia já aqui: o código errado só apareceria no banco.
		if n := len(line.Barcode); n >= 44 && n <= 48 {
			if _, err := pagamento.CodigoDeBarras(line.Barcode); err != nil {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("código de barras da guia %s: %v", l.Kind, err))
			}
		}
		if l.DueDate != "" {
			if line.DueDate, err = time.Parse("2006-01-02", l.DueDate); err != nil {
				return nil, errorsuc.NewValidationError("vencimento inválido")
			}
		}
		run.Lines = append(run.Lines, line)
	}
	for _, f := range dto.Files {
		id, err := uuid.Parse(strings.TrimSpace(f.ArquivoID))
		if err != nil {
			return nil, errorsuc.NewValidationError("arquivo da folha inválido")
		}
		run.Files = append(run.Files, entity.PayrollFile{ArquivoID: id, Kind: f.Kind, Payslips: f.Payslips})
	}
	if err := run.Validate(); err != nil {
		return nil, err
	}
	if err := uc.conferePaginas(ctx, run.Files); err != nil {
		return nil, err
	}
	if err := uc.Store.PostPayroll(ctx, run); err != nil {
		return nil, err
	}
	return uc.Store.PayrollRun(ctx, run.ID)
}

func (uc *PayrollUseCase) List(ctx context.Context, year int) ([]entity.PayrollRun, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	return uc.Store.PayrollRuns(ctx, year)
}

func (uc *PayrollUseCase) Get(ctx context.Context, id int64) (*entity.PayrollRun, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	return uc.Store.PayrollRun(ctx, id)
}

// OpenFile abre um arquivo anexado à folha (o da outra empresa não é achado).
func (uc *PayrollUseCase) OpenFile(ctx context.Context, runID int64, file string) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, nil, err
	}
	if uc.Arquivos == nil {
		return nil, nil, errorsuc.NewValidationError("o armazenamento de arquivos não está configurado")
	}
	id, err := uuid.Parse(file)
	if err != nil {
		return nil, nil, errorsuc.NewNotFoundError("arquivo não encontrado")
	}
	ok, err := uc.Store.PayrollHasFile(ctx, runID, id)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, errorsuc.NewNotFoundError("arquivo não encontrado nesta folha")
	}
	return uc.Arquivos.Abrir(ctx, id)
}

// soDigitos tira pontos e espaços da linha digitável.
func soDigitos(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (uc *PayrollUseCase) Cancel(ctx context.Context, id int64) error {
	if err := uc.exige(ctx, acesso.Excluir); err != nil {
		return err
	}
	if !uc.Auth.CanCancelContaPagar(ctx) {
		return errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return err
	}
	return uc.Store.CancelPayroll(ctx, id, actor)
}
