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
)

// HealthStore: ausências, ASO, equipe dos postos e encargos (migração 539).
type HealthStore interface {
	Today(ctx context.Context) (time.Time, error)
	Absences(ctx context.Context, employeeID int64) ([]entity.Absence, error)
	AbsencesBetween(ctx context.Context, from, to time.Time) ([]entity.Absence, error)
	AddAbsence(ctx context.Context, employeeID int64, a *entity.Absence, by uuid.UUID, conferir func([]entity.AcquisitionPeriod) error) error
	AcquisitionPeriods(ctx context.Context, employeeID int64, until time.Time) ([]entity.AcquisitionPeriod, error)
	DeleteAbsence(ctx context.Context, employeeID, id int64, by uuid.UUID) error
	AbsenceFile(ctx context.Context, employeeID, id int64) (*uuid.UUID, error)
	Exams(ctx context.Context, employeeID int64, on time.Time) ([]entity.OccupationalExam, error)
	ExamsDue(ctx context.Context, on time.Time) ([]entity.OccupationalExam, error)
	AddExam(ctx context.Context, employeeID int64, x *entity.OccupationalExam, by uuid.UUID) error
	DeleteExam(ctx context.Context, employeeID, id int64) error
	ExamFile(ctx context.Context, employeeID, id int64) (*uuid.UUID, error)
	MachineTypeID(ctx context.Context, code int64) (int64, error)
	Crew(ctx context.Context, machineTypeID int64, on time.Time) (*entity.WorkCenterCrew, error)
	SaveCrew(ctx context.Context, c *entity.WorkCenterCrew, by uuid.UUID) error
	LaborCharges(ctx context.Context) (*entity.LaborCharges, error)
	SaveLaborCharges(ctx context.Context, manual *decimal.Decimal, by uuid.UUID) error
	AbsenceImpact(ctx context.Context, employeeID int64, from, to time.Time) (*entity.AbsenceImpact, error)
}

// HealthUseCase: ausências e ASO são dados de RH (atestado e exame são dado de
// saúde, LGPD): só quem recebeu o módulo RH lê e grava. A equipe do posto é do
// PCP/engenharia; quem não é do RH vê só "ausente", sem o motivo.
type HealthUseCase struct {
	Store     HealthStore
	Employees repository.EmployeeRepository
	Auth      ports.AuthService
	Acesso    PermissaoExplicita
	Arquivos  LeitorDeArquivos
	Now       func() time.Time
}

func (uc *HealthUseCase) hoje(ctx context.Context) (time.Time, error) {
	if uc.Now != nil {
		return uc.Now(), nil
	}
	return uc.Store.Today(ctx)
}

func (uc *HealthUseCase) rh(ctx context.Context, a acesso.Acao) (bool, error) {
	if uc.Acesso == nil {
		return false, nil
	}
	return uc.Acesso.PodeExplicitamente(ctx, acesso.RH, a)
}

func (uc *HealthUseCase) exigeRH(ctx context.Context, a acesso.Acao) error {
	ok, err := uc.rh(ctx, a)
	if err != nil {
		return err
	}
	if !ok {
		return errorsuc.ErrUnauthorized
	}
	return nil
}

func (uc *HealthUseCase) pessoa(ctx context.Context, code int64) (*entity.Employee, error) {
	return uc.Employees.GetByCode(ctx, code)
}

// ── Ausências ──

type AbsenceDTO struct {
	Kind      string  `json:"kind"`
	StartsOn  string  `json:"starts_on"`
	EndsOn    string  `json:"ends_on"`
	Notes     string  `json:"notes"`
	ArquivoID *string `json:"arquivo_id"`
	// Férias: o período aquisitivo (início, AAAA-MM-DD); vazio = o mais antigo com saldo.
	AcquisitionStart string `json:"acquisition_start"`
	// Quem aprova em nome da pessoa durante a ausência (código do funcionário com login).
	ApprovalSubstituteCode *int64 `json:"approval_substitute_code"`
}

// AcquisitionPeriods: os períodos aquisitivos de férias com saldo e prazo (RH).
func (uc *HealthUseCase) AcquisitionPeriods(ctx context.Context, code int64) ([]entity.AcquisitionPeriod, error) {
	if err := uc.exigeRH(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return nil, err
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	ps, err := uc.Store.AcquisitionPeriods(ctx, e.ID, hoje)
	if err != nil {
		return nil, err
	}
	for i := range ps {
		ps[i].Fill(hoje)
	}
	return ps, nil
}

func (uc *HealthUseCase) Absences(ctx context.Context, code int64) ([]entity.Absence, error) {
	if err := uc.exigeRH(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return nil, err
	}
	return uc.Store.Absences(ctx, e.ID)
}

// AbsenceImpact: o que a ausência de from a to mexe na fábrica (RH).
func (uc *HealthUseCase) AbsenceImpact(ctx context.Context, code int64, from, to string) (*entity.AbsenceImpact, error) {
	if err := uc.exigeRH(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return nil, err
	}
	de, err := data(from, time.Time{})
	if err != nil {
		return nil, err
	}
	if de.IsZero() {
		return nil, errorsuc.NewValidationError("informe o início da ausência")
	}
	ate, err := data(to, de)
	if err != nil {
		return nil, err
	}
	if ate.Before(de) || ate.Sub(de) > 400*24*time.Hour {
		return nil, errorsuc.NewValidationError("período inválido (até 400 dias)")
	}
	return uc.Store.AbsenceImpact(ctx, e.ID, de, ate)
}

// AbsencesBetween: quem está fora no período (RH).
func (uc *HealthUseCase) AbsencesBetween(ctx context.Context, from, to string) ([]entity.Absence, error) {
	if err := uc.exigeRH(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	de, err := data(from, hoje)
	if err != nil {
		return nil, err
	}
	ate, err := data(to, de.AddDate(0, 0, 30))
	if err != nil {
		return nil, err
	}
	if ate.Before(de) || ate.Sub(de) > 400*24*time.Hour {
		return nil, errorsuc.NewValidationError("período inválido (até 400 dias)")
	}
	return uc.Store.AbsencesBetween(ctx, de, ate)
}

func (uc *HealthUseCase) AddAbsence(ctx context.Context, code int64, dto AbsenceDTO) (*entity.Absence, error) {
	if err := uc.exigeRH(ctx, acesso.IncluirAlterar); err != nil {
		return nil, err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return nil, err
	}
	ini, err := data(dto.StartsOn, time.Time{})
	if err != nil {
		return nil, err
	}
	fim, err := data(dto.EndsOn, ini)
	if err != nil {
		return nil, err
	}
	file, err := arquivoOpcional(dto.ArquivoID)
	if err != nil {
		return nil, err
	}
	a := entity.Absence{Kind: strings.ToUpper(strings.TrimSpace(dto.Kind)), StartsOn: ini, EndsOn: fim, Notes: strings.TrimSpace(dto.Notes), ArquivoID: file}
	if err := a.Validate(); err != nil {
		return nil, err
	}
	if e.TerminationDate != nil && a.StartsOn.After(*e.TerminationDate) {
		return nil, errorsuc.NewValidationError("a ausência começa depois da saída de " + e.Name)
	}
	// Ausência só dentro do vínculo: antes da admissão ou além do desligamento
	// ela tiraria a pessoa da capacidade e do ponto num período em que não trabalhava.
	if e.AdmissionDate != nil && a.StartsOn.Before(*e.AdmissionDate) {
		return nil, errorsuc.NewValidationError("a ausência começa antes da admissão de " + e.Name + " (" + e.AdmissionDate.Format("02/01/2006") + ")")
	}
	if e.TerminationDate != nil && a.EndsOn.After(*e.TerminationDate) {
		return nil, errorsuc.NewValidationError("a ausência vai além da saída de " + e.Name + " (" + e.TerminationDate.Format("02/01/2006") + ")")
	}
	if dto.ApprovalSubstituteCode != nil {
		if err := uc.substitutoDasAprovacoes(ctx, e, *dto.ApprovalSubstituteCode, &a); err != nil {
			return nil, err
		}
	}
	var conferir func([]entity.AcquisitionPeriod) error
	if a.Kind == "FERIAS" {
		var periodo *time.Time
		if s := strings.TrimSpace(dto.AcquisitionStart); s != "" {
			d, err := data(s, time.Time{})
			if err != nil {
				return nil, err
			}
			periodo = &d
		}
		conferir = func(ps []entity.AcquisitionPeriod) error {
			p, err := entity.PeriodForVacation(ps, a.StartsOn, periodo)
			if err != nil {
				return err
			}
			if a.Warning, err = entity.CheckVacationPart(*p, a.StartsOn, a.Days); err != nil {
				return err
			}
			a.AcquisitionStart = &p.Start
			return nil
		}
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := uc.Store.AddAbsence(ctx, e.ID, &a, actor, conferir); err != nil {
		return nil, err
	}
	a.EmployeeCode, a.EmployeeName = e.Code, e.Name
	return &a, nil
}

// substitutoDasAprovacoes: durante a ausência, o substituto aprova em nome da
// pessoa (delegação gravada junto com a ausência). Os dois precisam de login.
func (uc *HealthUseCase) substitutoDasAprovacoes(ctx context.Context, e *entity.Employee, code int64, a *entity.Absence) error {
	if e.UserID == nil {
		return errorsuc.NewValidationError(e.Name + " não tem login no sistema: não há aprovações a delegar")
	}
	if code == e.Code {
		return errorsuc.NewValidationError("o substituto nas aprovações é outra pessoa")
	}
	// Mesma regra da delegação (VAPR0100): só o próprio titular ou o
	// administrador entrega as aprovações de alguém a outra pessoa.
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return errorsuc.ErrUnauthorized
	}
	if ator != *e.UserID && !ehAdmin(ctx, uc.Auth) {
		return fmt.Errorf("%w: só o administrador delega as aprovações de outra pessoa", errorsuc.ErrUnauthorized)
	}
	s, err := uc.pessoa(ctx, code)
	if err != nil {
		return err
	}
	switch {
	case s.Situation != entity.EmployeeActive || (s.TerminationDate != nil && s.TerminationDate.Before(a.EndsOn)):
		return errorsuc.NewValidationError(s.Name + " não está ativo no período: escolha outro substituto")
	case s.UserID == nil:
		return errorsuc.NewValidationError(s.Name + " não tem login no sistema: não pode aprovar")
	case *s.UserID == *e.UserID:
		return errorsuc.NewValidationError("o substituto nas aprovações é outra pessoa")
	}
	a.TitularUser, a.SubstituteUser, a.SubstituteName = e.UserID, s.UserID, s.Name
	return nil
}

func (uc *HealthUseCase) DeleteAbsence(ctx context.Context, code, id int64) error {
	if err := uc.exigeRH(ctx, acesso.Excluir); err != nil {
		return err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return err
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return errorsuc.ErrUnauthorized
	}
	return uc.Store.DeleteAbsence(ctx, e.ID, id, actor)
}

func (uc *HealthUseCase) abrir(ctx context.Context, id *uuid.UUID, err error) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if err != nil {
		return nil, nil, err
	}
	if id == nil {
		return nil, nil, errorsuc.NewNotFoundError("sem arquivo anexado")
	}
	if uc.Arquivos == nil {
		return nil, nil, errorsuc.NewValidationError("o armazenamento de arquivos não está configurado")
	}
	return uc.Arquivos.Abrir(ctx, *id)
}

func (uc *HealthUseCase) OpenAbsenceFile(ctx context.Context, code, id int64) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if err := uc.exigeRH(ctx, acesso.Ler); err != nil {
		return nil, nil, err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return nil, nil, err
	}
	f, err := uc.Store.AbsenceFile(ctx, e.ID, id)
	return uc.abrir(ctx, f, err)
}

// ── ASO ──

type ExamDTO struct {
	Kind         string  `json:"kind"`
	ExamDate     string  `json:"exam_date"`
	ValidUntil   *string `json:"valid_until"`
	Result       string  `json:"result"`
	Restrictions string  `json:"restrictions"`
	Physician    string  `json:"physician"`
	CRM          string  `json:"crm"`
	Notes        string  `json:"notes"`
	ArquivoID    *string `json:"arquivo_id"`
}

func (uc *HealthUseCase) Exams(ctx context.Context, code int64) ([]entity.OccupationalExam, error) {
	if err := uc.exigeRH(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return nil, err
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	return uc.Store.Exams(ctx, e.ID, hoje)
}

// ExamsDue: ASO vencido, vencendo em 30 dias ou inexistente, dos ativos.
func (uc *HealthUseCase) ExamsDue(ctx context.Context) ([]entity.OccupationalExam, error) {
	if err := uc.exigeRH(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	return uc.Store.ExamsDue(ctx, hoje)
}

func (uc *HealthUseCase) AddExam(ctx context.Context, code int64, dto ExamDTO) (*entity.OccupationalExam, error) {
	if err := uc.exigeRH(ctx, acesso.IncluirAlterar); err != nil {
		return nil, err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return nil, err
	}
	feito, err := data(dto.ExamDate, time.Time{})
	if err != nil {
		return nil, err
	}
	validade, err := dataOpcional(dto.ValidUntil)
	if err != nil {
		return nil, err
	}
	file, err := arquivoOpcional(dto.ArquivoID)
	if err != nil {
		return nil, err
	}
	x := entity.OccupationalExam{Kind: strings.ToUpper(strings.TrimSpace(dto.Kind)), ExamDate: feito, ValidUntil: validade,
		Result: strings.ToUpper(strings.TrimSpace(dto.Result)), Restrictions: strings.TrimSpace(dto.Restrictions),
		Physician: strings.TrimSpace(dto.Physician), CRM: strings.TrimSpace(dto.CRM), Notes: strings.TrimSpace(dto.Notes), ArquivoID: file}
	if err := x.Validate(); err != nil {
		return nil, err
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := uc.Store.AddExam(ctx, e.ID, &x, actor); err != nil {
		return nil, err
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	x.Status = entity.ExamStatus(x.ValidUntil, hoje)
	x.EmployeeCode, x.EmployeeName = e.Code, e.Name
	return &x, nil
}

func (uc *HealthUseCase) DeleteExam(ctx context.Context, code, id int64) error {
	if err := uc.exigeRH(ctx, acesso.Excluir); err != nil {
		return err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return err
	}
	return uc.Store.DeleteExam(ctx, e.ID, id)
}

func (uc *HealthUseCase) OpenExamFile(ctx context.Context, code, id int64) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if err := uc.exigeRH(ctx, acesso.Ler); err != nil {
		return nil, nil, err
	}
	e, err := uc.pessoa(ctx, code)
	if err != nil {
		return nil, nil, err
	}
	f, err := uc.Store.ExamFile(ctx, e.ID, id)
	return uc.abrir(ctx, f, err)
}

// ── Equipe do posto ──

type CrewDTO struct {
	// Vazio (nil) apaga a equipe: o posto deixa de depender de gente.
	OperatorsPerMachine *string `json:"operators_per_machine"`
	EmployeeIDs         []int64 `json:"employee_ids"`
}

// Crew devolve a equipe do centro de trabalho (código do tipo de máquina) com a
// presença no dia (vazio = hoje).
func (uc *HealthUseCase) Crew(ctx context.Context, typeCode int64, on string) (*entity.WorkCenterCrew, error) {
	machineTypeID, err := uc.Store.MachineTypeID(ctx, typeCode)
	if err != nil {
		return nil, err
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	dia, err := data(on, hoje)
	if err != nil {
		return nil, err
	}
	c, err := uc.Store.Crew(ctx, machineTypeID, dia)
	if err != nil {
		return nil, err
	}
	if ok, err := uc.rh(ctx, acesso.Ler); err != nil {
		return nil, err
	} else if !ok {
		for i := range c.Operators {
			if c.Operators[i].AbsentKind != "" {
				c.Operators[i].AbsentKind = "AUSENTE" // motivo é dado do RH
			}
		}
	}
	return c, nil
}

func (uc *HealthUseCase) SaveCrew(ctx context.Context, typeCode int64, dto CrewDTO) (*entity.WorkCenterCrew, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	machineTypeID, err := uc.Store.MachineTypeID(ctx, typeCode)
	if err != nil {
		return nil, err
	}
	c := entity.WorkCenterCrew{MachineTypeID: machineTypeID}
	if dto.OperatorsPerMachine != nil {
		por, err := decimal.NewFromString(strings.ReplaceAll(strings.TrimSpace(*dto.OperatorsPerMachine), ",", "."))
		if err != nil {
			return nil, errorsuc.NewValidationError("operadores por máquina inválido")
		}
		c.OperatorsPerMachine = por
		c.Operators = make([]entity.CrewOperator, 0, len(dto.EmployeeIDs))
		for _, id := range dto.EmployeeIDs {
			c.Operators = append(c.Operators, entity.CrewOperator{EmployeeID: id})
		}
		if err := c.Validate(); err != nil {
			return nil, err
		}
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := uc.Store.SaveCrew(ctx, &c, actor); err != nil {
		return nil, err
	}
	return uc.Crew(ctx, typeCode, "")
}

// ── Encargos ──

// LaborChargesDTO: o regime vem do cadastro da empresa (migração 546).
type LaborChargesDTO struct {
	// Vazio = apurado (folha ou padrão do regime).
	ManualPct *string `json:"manual_pct"`
}

// LaborCharges: o percentual e a origem são lidos por quem custeia (sem dado
// pessoal: só totais); gravar é do RH.
func (uc *HealthUseCase) LaborCharges(ctx context.Context) (*entity.LaborCharges, error) {
	return uc.Store.LaborCharges(ctx)
}

func (uc *HealthUseCase) SaveLaborCharges(ctx context.Context, dto LaborChargesDTO) (*entity.LaborCharges, error) {
	if err := uc.exigeRH(ctx, acesso.IncluirAlterar); err != nil {
		return nil, err
	}
	var manual *decimal.Decimal
	if dto.ManualPct != nil && strings.TrimSpace(*dto.ManualPct) != "" {
		m, err := decimal.NewFromString(strings.ReplaceAll(strings.TrimSpace(*dto.ManualPct), ",", "."))
		if err != nil || m.IsNegative() || m.GreaterThan(decimal.NewFromInt(300)) {
			return nil, errorsuc.NewValidationError("percentual de encargos entre 0 e 300")
		}
		manual = &m
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := uc.Store.SaveLaborCharges(ctx, manual, actor); err != nil {
		return nil, err
	}
	return uc.Store.LaborCharges(ctx)
}
