package employee

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// DB é o pool ou a transação de quem chama (as horas por pessoa entram na
// transação do apontamento ou da etapa).
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// ShopFloor implementa o crachá/PIN, as habilitações e as horas por pessoa.
type ShopFloor struct{ db DB }

func NewShopFloor(db DB) *ShopFloor { return &ShopFloor{db: db} }

func (r *ShopFloor) GetSettings(ctx context.Context) (entity.ShopFloorSettings, error) {
	s := entity.ShopFloorSettings{QualificationPolicy: entity.QualificationWarn}
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return s, err
	}
	err = r.db.QueryRow(ctx, `SELECT require_pin, qualification_policy, updated_at FROM shop_floor_settings WHERE enterprise_id = $1`, empresa).
		Scan(&s.RequirePIN, &s.QualificationPolicy, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	return s, err
}

func (r *ShopFloor) SaveSettings(ctx context.Context, s entity.ShopFloorSettings, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `INSERT INTO shop_floor_settings (enterprise_id, require_pin, qualification_policy, updated_by)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (enterprise_id) DO UPDATE SET require_pin = EXCLUDED.require_pin,
		    qualification_policy = EXCLUDED.qualification_policy, updated_at = NOW(), updated_by = EXCLUDED.updated_by`,
		empresa, s.RequirePIN, s.QualificationPolicy, by)
	return err
}

const selectQualification = `
SELECT q.id, q.code, q.name, COALESCE(q.description, ''), q.validity_months, q.active,
       COALESCE((SELECT json_agg(json_build_object('id', o.id, 'code', o.code::text, 'name', o.name) ORDER BY o.code)
                   FROM qualification_requirements r JOIN operations o ON o.id = r.operation_id
                  WHERE r.qualification_id = q.id), '[]'),
       COALESCE((SELECT json_agg(json_build_object('id', m.id, 'code', m.code::text, 'name', m.name) ORDER BY m.code)
                   FROM qualification_requirements r JOIN machines m ON m.id = r.machine_id
                  WHERE r.qualification_id = q.id), '[]')
  FROM qualifications q
 WHERE q.enterprise_id = $1`

func scanQualification(row pgx.Row) (*entity.Qualification, error) {
	var q entity.Qualification
	var ops, maqs []entity.QualificationTarget
	if err := row.Scan(&q.ID, &q.Code, &q.Name, &q.Description, &q.ValidityMonths, &q.Active, &ops, &maqs); err != nil {
		return nil, err
	}
	q.Operations, q.Machines = ops, maqs
	return &q, nil
}

func (r *ShopFloor) ListQualifications(ctx context.Context) ([]entity.Qualification, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, selectQualification+` ORDER BY q.code`, empresa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.Qualification{}
	for rows.Next() {
		q, err := scanQualification(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *q)
	}
	return out, rows.Err()
}

func (r *ShopFloor) GetQualification(ctx context.Context, id int64) (*entity.Qualification, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	q, err := scanQualification(r.db.QueryRow(ctx, selectQualification+` AND q.id = $2`, empresa, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("habilitação %d não encontrada", id))
	}
	return q, err
}

func (r *ShopFloor) SaveQualification(ctx context.Context, q *entity.Qualification) (*entity.Qualification, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	b, ok := r.db.(beginner)
	if !ok {
		return nil, fmt.Errorf("habilitação: repositório sem transação")
	}
	err = pgx.BeginFunc(ctx, b, func(tx pgx.Tx) error {
		if q.ID == 0 {
			err := tx.QueryRow(ctx, `INSERT INTO qualifications (enterprise_id, code, name, description, validity_months, active)
				VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6) RETURNING id`,
				empresa, q.Code, q.Name, q.Description, q.ValidityMonths, q.Active).Scan(&q.ID)
			if err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE qualifications SET code = $3, name = $4, description = NULLIF($5, ''),
				validity_months = $6, active = $7 WHERE enterprise_id = $1 AND id = $2`,
				empresa, q.ID, q.Code, q.Name, q.Description, q.ValidityMonths, q.Active)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errorsuc.NewNotFoundError(fmt.Sprintf("habilitação %d não encontrada", q.ID))
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM qualification_requirements WHERE qualification_id = $1`, q.ID); err != nil {
			return err
		}
		ids := func(ts []entity.QualificationTarget) []int64 {
			out := make([]int64, 0, len(ts))
			for _, t := range ts {
				out = append(out, t.ID)
			}
			return out
		}
		// Só entra operação/máquina da empresa; id de outra empresa conta como inexistente.
		for _, alvo := range []struct {
			coluna, tabela, nome string
			ids                  []int64
		}{{"operation_id", "operations", "operação", ids(q.Operations)}, {"machine_id", "machines", "máquina", ids(q.Machines)}} {
			if len(alvo.ids) == 0 {
				continue
			}
			tag, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO qualification_requirements (enterprise_id, qualification_id, %s)
				SELECT $1, $2, x.id FROM %s x WHERE x.enterprise_id = $1 AND x.id = ANY($3::bigint[])`, alvo.coluna, alvo.tabela),
				empresa, q.ID, alvo.ids)
			if err != nil {
				return err
			}
			if int(tag.RowsAffected()) != len(alvo.ids) {
				return errorsuc.NewValidationError(fmt.Sprintf("alguma %s informada não existe nesta empresa (ou está repetida)", alvo.nome))
			}
		}
		return nil
	})
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "uq_qualifications_code" {
			return nil, errorsuc.NewConflictError("já existe habilitação com este código")
		}
		return nil, err
	}
	return r.GetQualification(ctx, q.ID)
}

func (r *ShopFloor) DeleteQualification(ctx context.Context, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `DELETE FROM qualifications WHERE enterprise_id = $1 AND id = $2`, empresa, id)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return errorsuc.NewConflictError("há funcionários ou treinamentos com esta habilitação; desative-a em vez de excluir")
	}
	if err == nil && tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("habilitação %d não encontrada", id))
	}
	return err
}

func (r *ShopFloor) ListEmployeeQualifications(ctx context.Context, employeeID int64) ([]entity.EmployeeQualification, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `SELECT g.id, g.employee_id, g.qualification_id, q.code, q.name, g.obtained_on, g.valid_until, COALESCE(g.notes, '')
		  FROM employee_qualifications g JOIN qualifications q ON q.id = g.qualification_id
		 WHERE g.enterprise_id = $1 AND g.employee_id = $2 ORDER BY q.code`, empresa, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.EmployeeQualification{}
	for rows.Next() {
		var g entity.EmployeeQualification
		if err := rows.Scan(&g.ID, &g.EmployeeID, &g.QualificationID, &g.QualificationCode, &g.QualificationName, &g.ObtainedOn, &g.ValidUntil, &g.Notes); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SaveEmployeeQualification grava (ou renova) a habilitação do funcionário. A
// FK composta recusa funcionário ou habilitação de outra empresa.
func (r *ShopFloor) SaveEmployeeQualification(ctx context.Context, g *entity.EmployeeQualification) (*entity.EmployeeQualification, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	err = r.db.QueryRow(ctx, `INSERT INTO employee_qualifications (enterprise_id, employee_id, qualification_id, obtained_on, valid_until, notes, created_by)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7)
		ON CONFLICT (employee_id, qualification_id) DO UPDATE SET obtained_on = EXCLUDED.obtained_on,
		    valid_until = EXCLUDED.valid_until, notes = EXCLUDED.notes
		RETURNING id`, empresa, g.EmployeeID, g.QualificationID, g.ObtainedOn, g.ValidUntil, g.Notes, g.CreatedBy).Scan(&g.ID)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return nil, errorsuc.NewValidationError("funcionário ou habilitação não existe nesta empresa")
	}
	return g, err
}

func (r *ShopFloor) DeleteEmployeeQualification(ctx context.Context, employeeID, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `DELETE FROM employee_qualifications WHERE enterprise_id = $1 AND employee_id = $2 AND id = $3`, empresa, employeeID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("habilitação do funcionário não encontrada")
	}
	return err
}

func (r *ShopFloor) SetBadge(ctx context.Context, employeeID int64, badge *string) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `UPDATE employees SET badge_code = $3, updated_at = NOW() WHERE enterprise_id = $1 AND id = $2`, empresa, employeeID, badge)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "uq_employees_badge" {
		return errorsuc.NewConflictError("este crachá já é de outro funcionário")
	}
	if err == nil && tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("funcionário não encontrado")
	}
	return err
}

func (r *ShopFloor) SetPIN(ctx context.Context, employeeID int64, pin string) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var hash *string
	if pin != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		s := string(h)
		hash = &s
	}
	tag, err := r.db.Exec(ctx, `UPDATE employees SET pin_hash = $3, pin_updated_at = NOW(), pin_failed_attempts = 0,
		pin_locked_until = NULL WHERE enterprise_id = $1 AND id = $2`, empresa, employeeID, hash)
	if err == nil && tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("funcionário não encontrado")
	}
	return err
}

func (r *ShopFloor) VerifyPIN(ctx context.Context, employeeID int64, pin string) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	b, ok := r.db.(beginner)
	if !ok {
		return fmt.Errorf("PIN: repositório sem transação")
	}
	// A linha fica travada da leitura até a contagem: tentativas simultâneas
	// fazem fila e cada uma vê a trava e a contagem da anterior.
	var recusa error
	err = pgx.BeginFunc(ctx, b, func(tx pgx.Tx) error {
		var (
			nome   string
			hash   *string
			travou *time.Time
		)
		err := tx.QueryRow(ctx, `SELECT name, pin_hash, pin_locked_until FROM employees WHERE enterprise_id = $1 AND id = $2 FOR UPDATE`, empresa, employeeID).
			Scan(&nome, &hash, &travou)
		if errors.Is(err, pgx.ErrNoRows) {
			recusa = errorsuc.NewValidationError("funcionário não encontrado nesta empresa")
			return nil
		}
		if err != nil {
			return err
		}
		if travou != nil && travou.After(time.Now()) {
			recusa = errorsuc.NewValidationError(fmt.Sprintf("o crachá de %s está travado por PIN errado; tente de novo às %s", nome, travou.Local().Format("15:04")))
			return nil
		}
		if hash == nil {
			recusa = errorsuc.NewValidationError(fmt.Sprintf("%s ainda não tem PIN: cadastre no funcionário", nome))
			return nil
		}
		if pin != "" && bcrypt.CompareHashAndPassword([]byte(*hash), []byte(pin)) == nil {
			_, err = tx.Exec(ctx, `UPDATE employees SET pin_failed_attempts = 0, pin_locked_until = NULL WHERE id = $1 AND pin_failed_attempts > 0`, employeeID)
			return err
		}
		// Erro conta; no limite trava e zera a contagem para a próxima janela.
		var tentativas int
		if err := tx.QueryRow(ctx, `UPDATE employees SET
			    pin_locked_until = CASE WHEN pin_failed_attempts + 1 >= $2 THEN NOW() + make_interval(mins => $3) ELSE pin_locked_until END,
			    pin_failed_attempts = CASE WHEN pin_failed_attempts + 1 >= $2 THEN 0 ELSE pin_failed_attempts + 1 END
			  WHERE id = $1 RETURNING pin_failed_attempts`, employeeID, entity.MaxPINAttempts, int(entity.PINLockout.Minutes())).Scan(&tentativas); err != nil {
			return err
		}
		if tentativas == 0 {
			recusa = errorsuc.NewValidationError(fmt.Sprintf("PIN de %s errado %d vezes: crachá travado por %d minutos", nome, entity.MaxPINAttempts, int(entity.PINLockout.Minutes())))
		} else {
			recusa = errorsuc.NewValidationError(fmt.Sprintf("PIN de %s não confere", nome))
		}
		return nil
	})
	if err != nil {
		return err
	}
	return recusa
}

func (r *ShopFloor) FindByBadge(ctx context.Context, badge string) (*entity.Employee, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var e entity.Employee
	err = r.db.QueryRow(ctx, `SELECT id, code, name FROM employees WHERE enterprise_id = $1 AND badge_code = $2`, empresa, badge).Scan(&e.ID, &e.Code, &e.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("crachá %s não cadastrado nesta empresa", badge))
	}
	return &e, err
}

func (r *ShopFloor) Crew(ctx context.Context, employeeIDs []int64, orderOperationID, machineID *int64, day time.Time) ([]entity.CrewMember, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT e.id, e.code, e.name,
		       e.situation = 'ACTIVE' AND (e.termination_date IS NULL OR e.termination_date >= $3::date), -- o último dia ainda é trabalhado
		       -- Custo carregado: custo-hora do salário mais os encargos da empresa (migração 539).
		       round(e.hourly_cost * (1 + (SELECT pct FROM erp_encargos_folha($1)) / 100), 4),
		       COALESCE((SELECT array_agg(DISTINCT q.name)
		                   FROM qualification_requirements r
		                   JOIN qualifications q ON q.id = r.qualification_id AND q.active
		                  WHERE r.enterprise_id = $1
		                    AND (r.machine_id = $5::bigint
		                         OR r.operation_id = (SELECT ro.operation_id FROM production_order_operations poo
		                                                JOIN route_operations ro ON ro.id = poo.route_operation_id
		                                               WHERE poo.id = $4::bigint AND poo.enterprise_id = $1))
		                    AND NOT EXISTS (SELECT 1 FROM employee_qualifications g
		                                     WHERE g.employee_id = e.id AND g.qualification_id = q.id
		                                       AND g.obtained_on <= $3::date AND (g.valid_until IS NULL OR g.valid_until >= $3::date))),
		                '{}'),
		       COALESCE((SELECT a.kind FROM employee_absences a
		                  WHERE a.enterprise_id = $1 AND a.employee_id = e.id AND $3::date BETWEEN a.starts_on AND a.ends_on
		                  ORDER BY a.starts_on LIMIT 1), '')
		  FROM employees e
		 WHERE e.enterprise_id = $1 AND e.id = ANY($2::bigint[])`,
		empresa, employeeIDs, day, orderOperationID, machineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	porID := map[int64]entity.CrewMember{}
	for rows.Next() {
		var m entity.CrewMember
		var custo pgtype.Numeric
		if err := rows.Scan(&m.EmployeeID, &m.Code, &m.Name, &m.Active, &custo, &m.Missing, &m.Absence); err != nil {
			return nil, err
		}
		m.HourlyCost = pgutil.FromPgNumericToDecimal(custo)
		porID[m.EmployeeID] = m
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]entity.CrewMember, 0, len(employeeIDs))
	for _, id := range employeeIDs {
		m, ok := porID[id]
		if !ok {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("o funcionário %d não existe nesta empresa", id))
		}
		out = append(out, m)
	}
	return out, nil
}

func (r *ShopFloor) RecordLabor(ctx context.Context, entries []entity.LaborEntry) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if _, err := r.db.Exec(ctx, `INSERT INTO production_labor_entries
			(enterprise_id, production_order_id, order_operation_id, appointment_id, employee_id, work_date, hours, hourly_cost, source, qualification_missing, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			empresa, e.ProductionOrderID, e.OrderOperationID, e.AppointmentID, e.EmployeeID, e.WorkDate,
			pgutil.ToPgNumericFromDecimal(e.Hours), pgutil.ToPgNumericFromDecimal(e.HourlyCost), e.Source, e.QualificationMissing, e.CreatedBy); err != nil {
			return fmt.Errorf("gravando as horas do funcionário %d: %w", e.EmployeeID, err)
		}
	}
	return nil
}
