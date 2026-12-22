package employee

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/accounting/contabilizacao"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/journal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// Provisions calcula e contabiliza a provisão mensal de férias e 13º
// (migração 541) e a baixa dela pela folha lançada.
type Provisions struct{ pool *pgxpool.Pool }

func NewProvisions(pool *pgxpool.Pool) *Provisions { return &Provisions{pool: pool} }

func fimDoMes(c time.Time) time.Time { return c.AddDate(0, 1, -1) }

// contasDaProvisao lê o plano e as contas; plano nil = contabilização não configurada.
func contasDaProvisao(ctx context.Context, q journal.Executor, empresa int64) (*int64, contabilizacao.ContasProvisao, error) {
	var plano *int64
	var c contabilizacao.ContasProvisao
	err := q.QueryRow(ctx, `SELECT plan_id, despesa_ferias_account_id, provisao_ferias_account_id, despesa_13_account_id, provisao_13_account_id
		  FROM accounting_posting_params WHERE enterprise_id = $1`, empresa).
		Scan(&plano, &c.DespesaFerias, &c.ProvisaoFerias, &c.Despesa13, &c.Provisao13)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, c, err
	}
	return plano, c, nil
}

// exigirContas recusa (422) quando falta plano ou conta: provisão sem
// lançamento não serve para nada.
func exigirContas(plano *int64, c contabilizacao.ContasProvisao) error {
	f := c.Faltando()
	if plano == nil {
		f = append([]string{"configure o plano contábil nos parâmetros da contabilização"}, f...)
	}
	if len(f) > 0 {
		return errorsuc.NewValidationError("Contabilidade › Parâmetros: " + strings.Join(f, "; "))
	}
	return nil
}

// calcular monta a provisão do mês: quem tem vínculo com férias/13º, salário
// cadastrado e trabalhou 15 dias ou mais no mês (o avo).
func calcular(ctx context.Context, q journal.Executor, empresa int64, c time.Time) (*entity.PayrollProvision, error) {
	p := &entity.PayrollProvision{Competence: c, Lines: []entity.ProvisionLine{}}
	if err := q.QueryRow(ctx, `SELECT erp_regime_da_empresa($1)`, empresa).
		Scan(&p.Regime); err != nil {
		return nil, err
	}
	p.ChargesPct = contabilizacao.EncargosPatronais(p.Regime)
	rows, err := q.Query(ctx, `
		SELECT e.id, e.code, COALESCE(NULLIF(e.social_name, ''), e.name), e.cost_center_id, COALESCE(cc.description, ''),
		       CASE WHEN p.salary_type = 'HORISTA' THEN p.salary * COALESCE(e.weekly_hours, 0) * 5 ELSE p.salary END, e.contract_type
		  FROM employees e
		  JOIN employee_personal_data p ON p.employee_id = e.id AND p.enterprise_id = e.enterprise_id
		  LEFT JOIN cost_centers cc ON cc.id = e.cost_center_id
		 WHERE e.enterprise_id = $1 AND p.salary > 0 AND e.contract_type = ANY($4)
		   AND (p.salary_type IS DISTINCT FROM 'HORISTA' OR COALESCE(e.weekly_hours, 0) > 0)
		   AND (e.situation = 'ACTIVE' OR e.termination_date IS NOT NULL)
		   AND LEAST(COALESCE(e.termination_date, $3::date), $3::date) - GREATEST(COALESCE(e.admission_date, $2::date), $2::date) + 1 >= 15
		 ORDER BY e.name`, empresa, c, fimDoMes(c), entity.ProvisionContracts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var semCentro []string
	for rows.Next() {
		var l entity.ProvisionLine
		var vinculo string
		if err := rows.Scan(&l.EmployeeID, &l.EmployeeCode, &l.EmployeeName, &l.CostCenterID, &l.CostCenterName, &l.Salary, &vinculo); err != nil {
			return nil, err
		}
		l.Salary = l.Salary.Round(2)
		l.Vacation, l.Thirteenth = contabilizacao.ProvisaoPessoa(l.Salary, contabilizacao.EncargosDoVinculo(p.ChargesPct, vinculo))
		p.Vacation, p.Thirteenth = p.Vacation.Add(l.Vacation), p.Thirteenth.Add(l.Thirteenth)
		if l.CostCenterID == nil {
			semCentro = append(semCentro, fmt.Sprintf("%d · %s", l.EmployeeCode, l.EmployeeName))
		}
		p.Lines = append(p.Lines, l)
	}
	if len(semCentro) > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d pessoa(s) sem centro de custo, a despesa delas entra sem centro: %s",
			len(semCentro), strings.Join(semCentro, ", ")))
	}
	p.People = len(p.Lines)
	return p, rows.Err()
}

// porCentro agrupa as linhas por centro de custo para os lançamentos.
func porCentro(ls []entity.ProvisionLine) []contabilizacao.ProvisaoCC {
	idx := map[int64]int{}
	var out []contabilizacao.ProvisaoCC
	for _, l := range ls {
		k := int64(0)
		if l.CostCenterID != nil {
			k = *l.CostCenterID
		}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, contabilizacao.ProvisaoCC{CC: l.CostCenterID})
		}
		out[i].Ferias = out[i].Ferias.Add(l.Vacation)
		out[i].Decimo = out[i].Decimo.Add(l.Thirteenth)
	}
	return out
}

// Preview calcula sem gravar.
func (r *Provisions) Preview(ctx context.Context, c time.Time) (*entity.PayrollProvision, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := calcular(ctx, r.pool, empresa, c)
	if err != nil {
		return nil, err
	}
	plano, contas, err := contasDaProvisao(ctx, r.pool, empresa)
	if err != nil {
		return nil, err
	}
	if err := exigirContas(plano, contas); err != nil {
		p.Warnings = append([]string{err.Error()}, p.Warnings...)
	}
	return p, nil
}

// Post grava e contabiliza a provisão do mês (uma por mês; estorne para refazer).
func (r *Provisions) Post(ctx context.Context, c time.Time, by uuid.UUID) (*entity.PayrollProvision, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := journal.Travar(ctx, tx, empresa, contabilizacao.OrigemProvisaoFolha, c.Unix()); err != nil {
		return nil, err
	}
	var ja bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_provisions WHERE enterprise_id = $1 AND competence = $2 AND status = 'ATIVA')`,
		empresa, c).Scan(&ja); err != nil {
		return nil, err
	}
	if ja {
		return nil, errorsuc.NewConflictError("a provisão de " + c.Format("01/2006") + " já foi feita: estorne-a para refazer")
	}
	plano, contas, err := contasDaProvisao(ctx, tx, empresa)
	if err != nil {
		return nil, err
	}
	if err := exigirContas(plano, contas); err != nil {
		return nil, err
	}
	p, err := calcular(ctx, tx, empresa, c)
	if err != nil {
		return nil, err
	}
	if p.People == 0 {
		return nil, errorsuc.NewValidationError("ninguém para provisionar em " + c.Format("01/2006") +
			": é preciso vínculo CLT, aprendiz ou temporário, salário nos dados pessoais e 15 dias ou mais trabalhados no mês")
	}
	if err := tx.QueryRow(ctx, `INSERT INTO payroll_provisions (enterprise_id, competence, regime, charges_pct, vacation, thirteenth, people, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id, status, created_at`,
		empresa, c, p.Regime, p.ChargesPct, p.Vacation, p.Thirteenth, p.People, by).Scan(&p.ID, &p.Status, &p.CreatedAt); err != nil {
		return nil, err
	}
	for _, l := range p.Lines {
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_provision_lines (enterprise_id, provision_id, employee_id, cost_center_id, salary, vacation, thirteenth)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, empresa, p.ID, l.EmployeeID, l.CostCenterID, l.Salary, l.Vacation, l.Thirteenth); err != nil {
			return nil, err
		}
	}
	ls, faltando := contabilizacao.ProvisaoFolha(porCentro(p.Lines), contas, c.Format("01/2006"))
	if len(faltando) > 0 {
		return nil, errorsuc.NewValidationError(strings.Join(faltando, "; "))
	}
	if err := journal.Gravar(ctx, tx, empresa, contabilizacao.Lote{PlanID: *plano, Data: fimDoMes(c), Prefixo: "PRV",
		SourceType: contabilizacao.OrigemProvisaoFolha, SourceID: p.ID, Lancamentos: ls}); err != nil {
		return nil, err
	}
	return p, tx.Commit(ctx)
}

const provisionCols = `id, competence, status, regime, charges_pct, vacation, thirteenth, people, created_at`

func scanProvision(row pgx.Row) (entity.PayrollProvision, error) {
	var p entity.PayrollProvision
	err := row.Scan(&p.ID, &p.Competence, &p.Status, &p.Regime, &p.ChargesPct, &p.Vacation, &p.Thirteenth, &p.People, &p.CreatedAt)
	return p, err
}

func (r *Provisions) List(ctx context.Context, year int) ([]entity.PayrollProvision, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT `+provisionCols+` FROM payroll_provisions
		WHERE enterprise_id = $1 AND EXTRACT(YEAR FROM competence) = $2 ORDER BY competence DESC, id DESC`, empresa, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.PayrollProvision{}
	for rows.Next() {
		p, err := scanProvision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Provisions) Get(ctx context.Context, id int64) (*entity.PayrollProvision, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := scanProvision(r.pool.QueryRow(ctx, `SELECT `+provisionCols+` FROM payroll_provisions WHERE enterprise_id = $1 AND id = $2`, empresa, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("provisão não encontrada")
	}
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT l.employee_id, e.code, COALESCE(NULLIF(e.social_name, ''), e.name), l.cost_center_id, COALESCE(cc.description, ''),
		       l.salary, l.vacation, l.thirteenth
		  FROM payroll_provision_lines l
		  JOIN employees e ON e.id = l.employee_id AND e.enterprise_id = l.enterprise_id
		  LEFT JOIN cost_centers cc ON cc.id = l.cost_center_id
		 WHERE l.enterprise_id = $1 AND l.provision_id = $2 ORDER BY e.name`, empresa, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	p.Lines = []entity.ProvisionLine{}
	for rows.Next() {
		var l entity.ProvisionLine
		if err := rows.Scan(&l.EmployeeID, &l.EmployeeCode, &l.EmployeeName, &l.CostCenterID, &l.CostCenterName, &l.Salary, &l.Vacation, &l.Thirteenth); err != nil {
			return nil, err
		}
		p.Lines = append(p.Lines, l)
	}
	return &p, rows.Err()
}

// Balance: provisões ativas menos o que as folhas lançadas pagaram.
func (r *Provisions) Balance(ctx context.Context) (*entity.ProvisionBalance, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var b entity.ProvisionBalance
	err = r.pool.QueryRow(ctx, `SELECT
		COALESCE((SELECT SUM(vacation) FROM payroll_provisions WHERE enterprise_id = $1 AND status = 'ATIVA'), 0),
		COALESCE((SELECT SUM(thirteenth) FROM payroll_provisions WHERE enterprise_id = $1 AND status = 'ATIVA'), 0),
		COALESCE((SELECT SUM(vacation_paid) FROM payroll_runs WHERE enterprise_id = $1 AND status = 'LANCADA'), 0),
		COALESCE((SELECT SUM(thirteenth_paid) FROM payroll_runs WHERE enterprise_id = $1 AND status = 'LANCADA'), 0)`, empresa).
		Scan(&b.Vacation, &b.Thirteenth, &b.VacationPaid, &b.ThirteenthPaid)
	return &b, err
}

// Cancel estorna a provisão (o mês fica livre para refazer).
func (r *Provisions) Cancel(ctx context.Context, id int64, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM payroll_provisions WHERE enterprise_id = $1 AND id = $2 FOR UPDATE`, empresa, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError("provisão não encontrada")
	}
	if err != nil {
		return err
	}
	if status != "ATIVA" {
		return errorsuc.NewConflictError("a provisão já está estornada")
	}
	var hoje time.Time
	if err := tx.QueryRow(ctx, `SELECT CURRENT_DATE`).Scan(&hoje); err != nil {
		return err
	}
	if _, err := journal.Estornar(ctx, tx, empresa, contabilizacao.OrigemProvisaoFolha, id, contabilizacao.OrigemProvisaoFolhaEstorno, "PRVE", hoje); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payroll_provisions SET status = 'ESTORNADA', canceled_by = $3, canceled_at = NOW() WHERE enterprise_id = $1 AND id = $2`,
		empresa, id, by); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// baixarProvisao contabiliza, na transação da folha, o que ela pagou de férias
// e 13º, rateado pelos centros de custo dos líquidos.
func baixarProvisao(ctx context.Context, tx pgx.Tx, empresa int64, run *entity.PayrollRun) error {
	if !run.VacationPaid.IsPositive() && !run.ThirteenthPaid.IsPositive() {
		return nil
	}
	plano, contas, err := contasDaProvisao(ctx, tx, empresa)
	if err != nil {
		return err
	}
	if err := exigirContas(plano, contas); err != nil {
		return err
	}
	pesos := map[int64]decimal.Decimal{}
	var ordem []*int64
	for _, l := range run.Lines {
		if l.Kind != entity.PayrollNet {
			continue
		}
		k := int64(0)
		if l.CostCenterID != nil {
			k = *l.CostCenterID
		}
		if _, ok := pesos[k]; !ok {
			ordem = append(ordem, l.CostCenterID)
		}
		pesos[k] = pesos[k].Add(l.Amount)
	}
	var partes []contabilizacao.Parte
	for _, cc := range ordem {
		k := int64(0)
		if cc != nil {
			k = *cc
		}
		partes = append(partes, contabilizacao.Parte{CC: cc, Peso: pesos[k]})
	}
	ls, faltando := contabilizacao.BaixaProvisao(run.VacationPaid, run.ThirteenthPaid, partes, contas, run.Competence.Format("01/2006"))
	if len(faltando) > 0 {
		return errorsuc.NewValidationError(strings.Join(faltando, "; "))
	}
	return journal.Gravar(ctx, tx, empresa, contabilizacao.Lote{PlanID: *plano, Data: fimDoMes(run.Competence), Prefixo: "BPV",
		SourceType: contabilizacao.OrigemBaixaProvisao, SourceID: run.ID, Lancamentos: ls})
}

// FusoDaEmpresa: o "hoje" dos casos de uso é o da empresa, não o do servidor.
func (p *Provisions) FusoDaEmpresa(ctx context.Context) (*time.Location, error) {
	return tenant.Fuso(ctx, p.pool)
}
