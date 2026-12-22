package employee

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// Repository grava o funcionário com pgx direto: o sqlc deste repositório não
// regenera (migração 507) e o cadastro ganhou colunas e tabelas filhas.
// Toda consulta filtra pela empresa da sessão; filho (dados pessoais,
// dependente, papel) é gravado por INSERT … SELECT que confere a empresa do pai.
type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const selectEmployee = `
SELECT e.id, e.enterprise_id, e.code, e.name, COALESCE(e.social_name, ''), e.situation::text, e.participates_budget,
       COALESCE(e.role, ''), e.admission_date, e.termination_date, COALESCE(e.termination_reason, ''),
       COALESCE(e.termination_notes, ''), e.contract_type, e.job_position_id, e.department_id, e.cost_center_id,
       e.manager_employee_id, COALESCE(e.work_shift, ''), e.weekly_hours, e.hourly_cost, e.user_id,
       COALESCE(e.work_email, ''), COALESCE(e.work_phone, ''), COALESCE(e.notes, ''),
       e.created_at, e.updated_at, e.created_by, e.updated_by,
       COALESCE(jp.name, ''), COALESCE(d.code, ''), COALESCE(d.name, ''), COALESCE(cc.code::text, ''), COALESCE(m.name, ''), m.code, COALESCE(u.email, ''),
       COALESCE((SELECT json_agg(json_build_object('role', r.role, 'valid_from', r.valid_from, 'valid_until', r.valid_until)
                                 ORDER BY r.role)
                   FROM employee_roles r WHERE r.employee_id = e.id), '[]'),
       COALESCE(e.badge_code, ''), e.pin_hash IS NOT NULL
  FROM employees e
  LEFT JOIN employee_job_positions jp ON jp.id = e.job_position_id
  LEFT JOIN enterprise_departments d  ON d.id = e.department_id
  LEFT JOIN cost_centers cc           ON cc.id = e.cost_center_id
  LEFT JOIN employees m               ON m.id = e.manager_employee_id
  LEFT JOIN users u                   ON u.id = e.user_id
 WHERE e.enterprise_id = $1`

type roleJSON struct {
	Role       string  `json:"role"`
	ValidFrom  *string `json:"valid_from"`
	ValidUntil *string `json:"valid_until"`
}

func parseDate(s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	t, err := time.Parse("2006-01-02", (*s)[:10])
	if err != nil {
		return nil
	}
	return &t
}

func uuidPtr(v pgtype.UUID) *uuid.UUID {
	if !v.Valid {
		return nil
	}
	u := uuid.UUID(v.Bytes)
	return &u
}

func pgUUIDPtr(u *uuid.UUID) pgtype.UUID {
	if u == nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: *u, Valid: true}
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func scanEmployee(row pgx.Row) (*entity.Employee, error) {
	var (
		e                            entity.Employee
		dept, user, createdBy, updBy pgtype.UUID
		weekly, hourly               pgtype.Numeric
		rolesRaw                     []byte
	)
	err := row.Scan(&e.ID, &e.EnterpriseID, &e.Code, &e.Name, &e.SocialName, &e.Situation, &e.ParticipatesBudget,
		&e.Role, &e.AdmissionDate, &e.TerminationDate, &e.TerminationReason, &e.TerminationNotes, &e.ContractType,
		&e.JobPositionID, &dept, &e.CostCenterID, &e.ManagerEmployeeID, &e.WorkShift, &weekly, &hourly, &user,
		&e.WorkEmail, &e.WorkPhone, &e.Notes, &e.CreatedAt, &e.UpdatedAt, &createdBy, &updBy,
		&e.JobPositionName, &e.DepartmentCode, &e.DepartmentName, &e.CostCenterCode, &e.ManagerName, &e.ManagerCode, &e.UserEmail, &rolesRaw,
		&e.BadgeCode, &e.HasPIN)
	if err != nil {
		return nil, err
	}
	e.DepartmentID = uuidPtr(dept)
	e.UserID = uuidPtr(user)
	e.UpdatedBy = uuidPtr(updBy)
	e.CreatedBy = pgutil.FromPgUUID(createdBy)
	e.WeeklyHours = pgutil.FromPgNumericToDecimalPtr(weekly)
	e.HourlyCost = pgutil.FromPgNumericToDecimal(hourly)
	var roles []roleJSON
	if err := json.Unmarshal(rolesRaw, &roles); err != nil {
		return nil, fmt.Errorf("papéis do funcionário %d: %w", e.Code, err)
	}
	for _, r := range roles {
		e.Roles = append(e.Roles, entity.EmployeeRole{Role: r.Role, ValidFrom: parseDate(r.ValidFrom), ValidUntil: parseDate(r.ValidUntil)})
	}
	return &e, nil
}

func (r *Repository) query(ctx context.Context, where string, args ...any) ([]*entity.Employee, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, selectEmployee+where+" ORDER BY e.code", append([]any{empresa}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("listando funcionários: %w", err)
	}
	defer rows.Close()
	out := []*entity.Employee{}
	for rows.Next() {
		e, err := scanEmployee(rows)
		if err != nil {
			return nil, fmt.Errorf("lendo funcionário: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *Repository) one(ctx context.Context, what, where string, args ...any) (*entity.Employee, error) {
	list, err := r.query(ctx, where, args...)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errorsuc.NewNotFoundError(what)
	}
	return list[0], nil
}

func (r *Repository) GetByCode(ctx context.Context, code int64) (*entity.Employee, error) {
	return r.one(ctx, fmt.Sprintf("funcionário %d não encontrado", code), " AND e.code = $2", code)
}

func (r *Repository) GetByUserID(ctx context.Context, userID uuid.UUID) (*entity.Employee, error) {
	return r.one(ctx, "o seu usuário não está vinculado a nenhum funcionário", " AND e.user_id = $2", userID)
}

func (r *Repository) List(ctx context.Context) ([]*entity.Employee, error) {
	return r.query(ctx, "")
}

func (r *Repository) ListByRole(ctx context.Context, role string) ([]*entity.Employee, error) {
	return r.query(ctx, ` AND e.situation = 'ACTIVE' AND EXISTS (
		SELECT 1 FROM employee_roles x WHERE x.employee_id = e.id AND x.role = $2
		   AND x.valid_from <= CURRENT_DATE AND (x.valid_until IS NULL OR x.valid_until >= CURRENT_DATE))`, role)
}

// translate dá nome ao conflito que a tela consegue resolver.
func translate(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	switch pg.ConstraintName {
	case "uq_employee_personal_data_matricula":
		return errorsuc.NewConflictError("esta matrícula do contador já é de outro funcionário")
	case "uq_employees_user":
		return errorsuc.NewConflictError("este usuário já está vinculado a outro funcionário")
	case "fk_employees_user":
		return errorsuc.NewValidationError("o usuário informado não tem acesso a esta empresa")
	case "fk_employees_manager":
		return errorsuc.NewValidationError("o gestor informado não é funcionário desta empresa")
	case "fk_employees_job_position":
		return errorsuc.NewValidationError("o cargo informado não existe nesta empresa")
	case "fk_employees_department":
		return errorsuc.NewValidationError("o departamento informado não existe nesta empresa")
	case "employees_code_key", "uq_employees_tenant_code":
		return errorsuc.NewConflictError("já existe funcionário com este código")
	case "uq_employee_personal_cpf":
		return errorsuc.NewConflictError("já existe outro funcionário com este CPF")
	case "employee_personal_data_nationality_country_fkey", "employee_personal_data_birth_country_fkey":
		return errorsuc.NewValidationError("país não cadastrado: inclua-o no cadastro de países")
	case "employee_personal_birth_uf_brasil":
		return errorsuc.NewValidationError("UF de nascimento só para quem nasceu no Brasil")
	case "employee_job_positions_enterprise_id_code_key":
		return errorsuc.NewConflictError("já existe cargo com este código")
	}
	return err
}

func employeeArgs(e *entity.Employee) []any {
	return []any{e.Name, nullIfEmpty(e.SocialName), e.ParticipatesBudget, e.AdmissionDate, e.TerminationDate,
		nullIfEmpty(e.TerminationReason), nullIfEmpty(e.TerminationNotes), e.ContractType, e.JobPositionID,
		nullIfEmpty(e.DepartmentCode), e.CostCenterID, e.ManagerEmployeeID, nullIfEmpty(e.WorkShift),
		pgutil.ToPgNumericFromDecimalPtr(e.WeeklyHours), pgutil.ToPgNumericFromDecimal(e.HourlyCost),
		pgUUIDPtr(e.UserID), nullIfEmpty(e.WorkEmail), nullIfEmpty(e.WorkPhone), nullIfEmpty(e.Notes)}
}

// departmentByCode resolve o setor pelo código ($14) na empresa ($1).
const departmentByCode = `(SELECT d.id FROM enterprise_departments d WHERE d.enterprise_id = $1 AND d.code = $14::text)`

// checkDepartment recusa o código de setor que não existe na empresa — sem
// isto a subconsulta devolveria nulo e o setor sumiria calado.
func checkDepartment(ctx context.Context, tx pgx.Tx, empresa int64, code string) error {
	if strings.TrimSpace(code) == "" {
		return nil
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM enterprise_departments WHERE enterprise_id = $1 AND code = $2)`, empresa, code).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return errorsuc.NewValidationError(fmt.Sprintf("o setor %s não existe nesta empresa", code))
	}
	return nil
}

func (r *Repository) Create(ctx context.Context, e *entity.Employee) (*entity.Employee, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := checkDepartment(ctx, tx, empresa, e.DepartmentCode); err != nil {
			return err
		}
		if e.Code == 0 {
			// O código é único no banco inteiro (FK de planned_orders por código):
			// numera pelo maior de todos, um cadastro por vez.
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('employees.code'))`); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(code), 0) + 1 FROM employees`).Scan(&e.Code); err != nil {
				return err
			}
		}
		args := append([]any{empresa, e.Code, string(e.Situation), pgutil.ToPgUUID(e.CreatedBy)}, employeeArgs(e)...)
		if err := tx.QueryRow(ctx, `
INSERT INTO employees (enterprise_id, code, situation, created_by, updated_by, name, social_name, participates_budget,
                       admission_date, termination_date, termination_reason, termination_notes, contract_type,
                       job_position_id, department_id, cost_center_id, manager_employee_id, work_shift, weekly_hours,
                       hourly_cost, user_id, work_email, work_phone, notes, role, technical_assistant)
VALUES ($1, $2, $3::situation_enum, $4, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, `+departmentByCode+`, $15, $16, $17, $18, $19, $20, $21, $22, $23, '', FALSE)
RETURNING id`, args...).Scan(&e.ID); err != nil {
			return err
		}
		return replaceRoles(ctx, tx, empresa, e.ID, e.Roles)
	})
	if err != nil {
		return nil, fmt.Errorf("criando funcionário: %w", translate(err))
	}
	return r.GetByCode(ctx, e.Code)
}

func (r *Repository) Update(ctx context.Context, e *entity.Employee) (*entity.Employee, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := checkDepartment(ctx, tx, empresa, e.DepartmentCode); err != nil {
			return err
		}
		args := append([]any{empresa, e.Code, string(e.Situation), pgUUIDPtr(e.UpdatedBy)}, employeeArgs(e)...)
		var id int64
		if err := tx.QueryRow(ctx, `
UPDATE employees SET situation = $3::situation_enum, updated_by = $4, name = $5, social_name = $6,
       participates_budget = $7, admission_date = $8, termination_date = $9, termination_reason = $10,
       termination_notes = $11, contract_type = $12, job_position_id = $13, department_id = `+departmentByCode+`, cost_center_id = $15,
       manager_employee_id = $16, work_shift = $17, weekly_hours = $18, hourly_cost = $19, user_id = $20,
       work_email = $21, work_phone = $22, notes = $23, updated_at = NOW()
 WHERE enterprise_id = $1 AND code = $2
RETURNING id`, args...).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errorsuc.NewNotFoundError(fmt.Sprintf("funcionário %d não encontrado", e.Code))
			}
			return err
		}
		return replaceRoles(ctx, tx, empresa, id, e.Roles)
	})
	if err != nil {
		return nil, fmt.Errorf("alterando funcionário: %w", translate(err))
	}
	return r.GetByCode(ctx, e.Code)
}

// replaceRoles regrava os papéis; o início que não veio fica em hoje.
func replaceRoles(ctx context.Context, tx pgx.Tx, empresa, id int64, roles []entity.EmployeeRole) error {
	if _, err := tx.Exec(ctx, `DELETE FROM employee_roles WHERE employee_id = $1 AND enterprise_id = $2`, id, empresa); err != nil {
		return err
	}
	for _, ro := range roles {
		if _, err := tx.Exec(ctx, `
INSERT INTO employee_roles (enterprise_id, employee_id, role, valid_from, valid_until)
SELECT e.enterprise_id, e.id, $3, COALESCE($4::date, CURRENT_DATE), $5::date FROM employees e
 WHERE e.id = $1 AND e.enterprise_id = $2`, id, empresa, ro.Role, ro.ValidFrom, ro.ValidUntil); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) Deactivate(ctx context.Context, code int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE employees SET situation = 'INACTIVE', updated_at = NOW()
		WHERE code = $1 AND enterprise_id = $2`, code, empresa)
	if err != nil {
		return fmt.Errorf("desativando funcionário %d: %w", code, err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("funcionário %d não encontrado", code))
	}
	return nil
}

func (r *Repository) CompanyUsers(ctx context.Context) ([]entity.CompanyUser, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
SELECT u.id, COALESCE(u.name, ''), COALESCE(u.email, ''), COALESCE(u.is_active, TRUE), e.code, COALESCE(e.name, '')
  FROM user_enterprises ue
  JOIN users u ON u.id = ue.user_id
  LEFT JOIN employees e ON e.user_id = u.id AND e.enterprise_id = ue.enterprise_id
 WHERE ue.enterprise_id = $1
 ORDER BY lower(u.name)`, empresa)
	if err != nil {
		return nil, fmt.Errorf("usuários da empresa: %w", err)
	}
	defer rows.Close()
	out := []entity.CompanyUser{}
	for rows.Next() {
		var c entity.CompanyUser
		if err := rows.Scan(&c.UserID, &c.Name, &c.Email, &c.Active, &c.EmployeeCode, &c.EmployeeName); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *Repository) History(ctx context.Context, code int64) ([]entity.AssignmentChange, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
SELECT h.changed_at, h.changed_by, COALESCE(u.email, ''), COALESCE(h.contract_type, ''), h.job_position_id,
       COALESCE(jp.name, ''), h.department_id, COALESCE(d.name, ''), h.cost_center_id, COALESCE(cc.code::text, ''),
       h.manager_employee_id, COALESCE(m.name, ''), h.hourly_cost, COALESCE(h.situation, '')
  FROM employee_assignment_history h
  JOIN employees e ON e.id = h.employee_id AND e.enterprise_id = h.enterprise_id
  LEFT JOIN users u ON u.id = h.changed_by
  LEFT JOIN employee_job_positions jp ON jp.id = h.job_position_id
  LEFT JOIN enterprise_departments d ON d.id = h.department_id
  LEFT JOIN cost_centers cc ON cc.id = h.cost_center_id
  LEFT JOIN employees m ON m.id = h.manager_employee_id
 WHERE e.code = $1 AND e.enterprise_id = $2
 ORDER BY h.changed_at DESC, h.id DESC`, code, empresa)
	if err != nil {
		return nil, fmt.Errorf("histórico do funcionário %d: %w", code, err)
	}
	defer rows.Close()
	out := []entity.AssignmentChange{}
	for rows.Next() {
		var (
			h        entity.AssignmentChange
			by, dept pgtype.UUID
			hourly   pgtype.Numeric
		)
		if err := rows.Scan(&h.ChangedAt, &by, &h.ChangedByEmail, &h.ContractType, &h.JobPositionID, &h.JobPositionName,
			&dept, &h.DepartmentName, &h.CostCenterID, &h.CostCenterCode, &h.ManagerEmployeeID, &h.ManagerName,
			&hourly, &h.Situation); err != nil {
			return nil, err
		}
		h.ChangedBy, h.DepartmentID, h.HourlyCost = uuidPtr(by), uuidPtr(dept), pgutil.FromPgNumericToDecimalPtr(hourly)
		out = append(out, h)
	}
	return out, rows.Err()
}

// LoginEhAdministrador: o login tem papel de administrador nesta empresa.
func (r *Repository) LoginEhAdministrador(ctx context.Context, userID uuid.UUID) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var adm bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_enterprises WHERE user_id = $1 AND enterprise_id = $2 AND role = 'ADMIN')`, userID, empresa).Scan(&adm)
	return adm, err
}
