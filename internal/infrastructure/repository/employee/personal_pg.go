package employee

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// Colunas texto de employee_personal_data, na ordem de personalText.
var personalTextCols = []string{"cpf", "rg", "rg_issuer", "rg_uf", "gender", "marital_status", "nationality",
	"birth_city", "birth_uf", "mother_name", "father_name", "pis", "ctps_number", "ctps_series", "ctps_uf",
	"voter_title", "military_certificate", "cnh_number", "cnh_category", "education_level", "race",
	"disability_notes", "zip_code", "street", "street_number", "complement", "district", "city", "uf",
	"personal_email", "personal_phone", "emergency_name", "emergency_phone", "salary_type", "bank_code",
	"bank_agency", "bank_account", "bank_account_type", "pix_key", "nationality_country", "birth_country", "passport", "rnm", "payroll_registration"}

func personalText(p *entity.PersonalData) []*string {
	return []*string{&p.CPF, &p.RG, &p.RGIssuer, &p.RGUF, &p.Gender, &p.MaritalStatus, &p.Nationality,
		&p.BirthCity, &p.BirthUF, &p.MotherName, &p.FatherName, &p.PIS, &p.CTPSNumber, &p.CTPSSeries, &p.CTPSUF,
		&p.VoterTitle, &p.MilitaryCert, &p.CNHNumber, &p.CNHCategory, &p.EducationLevel, &p.Race,
		&p.DisabilityNotes, &p.ZipCode, &p.Street, &p.StreetNumber, &p.Complement, &p.District, &p.City, &p.UF,
		&p.PersonalEmail, &p.PersonalPhone, &p.EmergencyName, &p.EmergencyPhone, &p.SalaryType, &p.BankCode,
		&p.BankAgency, &p.BankAccount, &p.BankAccountType, &p.PixKey, &p.NationalityCountry, &p.BirthCountry, &p.Passport, &p.RNM, &p.PayrollRegistration}
}

// employeeID confere que o código é de funcionário da empresa da sessão.
func (r *Repository) employeeID(ctx context.Context, code int64) (int64, int64, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, 0, err
	}
	var id int64
	if err := r.pool.QueryRow(ctx, `SELECT id FROM employees WHERE code = $1 AND enterprise_id = $2`, code, empresa).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, 0, errorsuc.NewNotFoundError(fmt.Sprintf("funcionário %d não encontrado", code))
		}
		return 0, 0, err
	}
	return id, empresa, nil
}

// GetPersonalData devolve vazio quando ainda não há dados gravados.
func (r *Repository) GetPersonalData(ctx context.Context, code int64) (*entity.PersonalData, error) {
	id, empresa, err := r.employeeID(ctx, code)
	if err != nil {
		return nil, err
	}
	p := &entity.PersonalData{}
	cols := make([]string, len(personalTextCols))
	for i, c := range personalTextCols {
		cols[i] = "COALESCE(" + c + ", '')"
	}
	var salary pgtype.Numeric
	dest := []any{&p.RGIssueDate, &p.BirthDate, &p.CNHExpiry, &p.HasDisability, &salary, &p.UpdatedAt, &p.ArrivalDate}
	for _, s := range personalText(p) {
		dest = append(dest, s)
	}
	err = r.pool.QueryRow(ctx, `SELECT rg_issue_date, birth_date, cnh_expiry, has_disability, salary, updated_at, arrival_date, `+
		strings.Join(cols, ", ")+` FROM employee_personal_data WHERE employee_id = $1 AND enterprise_id = $2`, id, empresa).Scan(dest...)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return nil, fmt.Errorf("dados pessoais do funcionário %d: %w", code, err)
	}
	p.Salary = pgutil.FromPgNumericToDecimalPtr(salary)
	return p, nil
}

func (r *Repository) SavePersonalData(ctx context.Context, code int64, p *entity.PersonalData, by uuid.UUID) error {
	id, empresa, err := r.employeeID(ctx, code)
	if err != nil {
		return err
	}
	cols := append([]string{"employee_id", "enterprise_id", "updated_by", "rg_issue_date", "birth_date", "cnh_expiry",
		"has_disability", "salary", "arrival_date"}, personalTextCols...)
	args := []any{id, empresa, pgutil.ToPgUUID(by), p.RGIssueDate, p.BirthDate, p.CNHExpiry, p.HasDisability,
		pgutil.ToPgNumericFromDecimalPtr(p.Salary), p.ArrivalDate}
	for _, s := range personalText(p) {
		args = append(args, nullIfEmpty(*s))
	}
	ph := make([]string, len(cols))
	set := make([]string, 0, len(cols))
	for i, c := range cols {
		ph[i] = fmt.Sprintf("$%d", i+1)
		if i >= 2 {
			set = append(set, c+" = EXCLUDED."+c)
		}
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO employee_personal_data (`+strings.Join(cols, ", ")+`) VALUES (`+
		strings.Join(ph, ", ")+`) ON CONFLICT (employee_id) DO UPDATE SET `+strings.Join(set, ", ")+`, updated_at = NOW()`, args...)
	if err != nil {
		return fmt.Errorf("gravando dados pessoais do funcionário %d: %w", code, translate(err))
	}
	return nil
}

func (r *Repository) ListDependents(ctx context.Context, code int64) ([]entity.Dependent, error) {
	id, empresa, err := r.employeeID(ctx, code)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id, name, relationship, birth_date, COALESCE(cpf, ''), income_tax,
		family_allowance, health_plan FROM employee_dependents WHERE employee_id = $1 AND enterprise_id = $2 ORDER BY id`, id, empresa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.Dependent{}
	for rows.Next() {
		var d entity.Dependent
		if err := rows.Scan(&d.ID, &d.Name, &d.Relationship, &d.BirthDate, &d.CPF, &d.IncomeTax, &d.FamilyAllowance, &d.HealthPlan); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *Repository) SaveDependent(ctx context.Context, code int64, d *entity.Dependent) (*entity.Dependent, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	args := []any{code, empresa, d.Name, d.Relationship, d.BirthDate, nullIfEmpty(d.CPF), d.IncomeTax, d.FamilyAllowance, d.HealthPlan}
	if d.ID == 0 {
		err = r.pool.QueryRow(ctx, `
INSERT INTO employee_dependents (enterprise_id, employee_id, name, relationship, birth_date, cpf, income_tax, family_allowance, health_plan)
SELECT e.enterprise_id, e.id, $3, $4, $5, $6, $7, $8, $9 FROM employees e WHERE e.code = $1 AND e.enterprise_id = $2
RETURNING id`, args...).Scan(&d.ID)
	} else {
		err = r.pool.QueryRow(ctx, `
UPDATE employee_dependents x SET name = $3, relationship = $4, birth_date = $5, cpf = $6, income_tax = $7,
       family_allowance = $8, health_plan = $9
  FROM employees e
 WHERE x.id = $10 AND x.employee_id = e.id AND x.enterprise_id = e.enterprise_id AND e.code = $1 AND e.enterprise_id = $2
RETURNING x.id`, append(args, d.ID)...).Scan(&d.ID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("dependente ou funcionário não encontrado")
	}
	if err != nil {
		return nil, fmt.Errorf("gravando dependente: %w", err)
	}
	return d, nil
}

func (r *Repository) DeleteDependent(ctx context.Context, code, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM employee_dependents x USING employees e
		WHERE x.id = $3 AND x.employee_id = e.id AND x.enterprise_id = e.enterprise_id AND e.code = $1 AND e.enterprise_id = $2`,
		code, empresa, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("dependente não encontrado")
	}
	return nil
}

func (r *Repository) ListJobPositions(ctx context.Context) ([]entity.JobPosition, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id, code, name, COALESCE(cbo, ''), COALESCE(description, ''), active
		FROM employee_job_positions WHERE enterprise_id = $1 ORDER BY name`, empresa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.JobPosition{}
	for rows.Next() {
		var j entity.JobPosition
		if err := rows.Scan(&j.ID, &j.Code, &j.Name, &j.CBO, &j.Description, &j.Active); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (r *Repository) SaveJobPosition(ctx context.Context, j *entity.JobPosition) (*entity.JobPosition, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	args := []any{empresa, j.Code, j.Name, nullIfEmpty(j.CBO), nullIfEmpty(j.Description), j.Active}
	if j.ID == 0 {
		err = r.pool.QueryRow(ctx, `INSERT INTO employee_job_positions (enterprise_id, code, name, cbo, description, active)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, args...).Scan(&j.ID)
	} else {
		err = r.pool.QueryRow(ctx, `UPDATE employee_job_positions SET code = $2, name = $3, cbo = $4, description = $5,
			active = $6, updated_at = NOW() WHERE id = $7 AND enterprise_id = $1 RETURNING id`, append(args, j.ID)...).Scan(&j.ID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("cargo não encontrado")
	}
	if err != nil {
		return nil, fmt.Errorf("gravando cargo: %w", translate(err))
	}
	return j, nil
}

func (r *Repository) DeleteJobPosition(ctx context.Context, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM employee_job_positions WHERE id = $1 AND enterprise_id = $2`, id, empresa)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return errorsuc.NewConflictError("o cargo está em uso por funcionários; desative-o em vez de excluir")
	}
	if err != nil {
		return fmt.Errorf("excluindo cargo: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("cargo não encontrado")
	}
	return nil
}

func (r *Repository) SalaryOf(ctx context.Context, code int64) (*decimal.Decimal, string, error) {
	id, empresa, err := r.employeeID(ctx, code)
	if err != nil {
		return nil, "", err
	}
	var salary pgtype.Numeric
	var tipo string
	err = r.pool.QueryRow(ctx, `SELECT salary, COALESCE(salary_type, '') FROM employee_personal_data WHERE employee_id = $1 AND enterprise_id = $2`,
		id, empresa).Scan(&salary, &tipo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("salário do funcionário %d: %w", code, err)
	}
	return pgutil.FromPgNumericToDecimalPtr(salary), tipo, nil
}

func (r *Repository) SetHourlyCost(ctx context.Context, code int64, v decimal.Decimal) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `UPDATE employees SET hourly_cost = $3 WHERE code = $1 AND enterprise_id = $2 AND hourly_cost IS DISTINCT FROM $3`,
		code, empresa, pgutil.ToPgNumericFromDecimal(v))
	return err
}
