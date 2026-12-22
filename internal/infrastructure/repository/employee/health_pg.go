package employee

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// Health guarda ausências, ASO, a equipe dos postos e os encargos da folha
// (migração 539). Toda leitura e escrita confere a empresa.
type Health struct{ pool *pgxpool.Pool }

func NewHealth(pool *pgxpool.Pool) *Health { return &Health{pool: pool} }

func (h *Health) Today(ctx context.Context) (time.Time, error) {
	var d time.Time
	err := h.pool.QueryRow(ctx, `SELECT CURRENT_DATE`).Scan(&d)
	return d, err
}

// ── Ausências ──

const absenceCols = `a.id, a.kind, a.starts_on, a.ends_on, COALESCE(a.notes, ''), a.arquivo_id, COALESCE(f.nome, ''),
	(a.ends_on - a.starts_on + 1), e.code, e.name, a.acquisition_start,
	COALESCE((SELECT COALESCE(s.name, NULLIF(u.name, ''), u.email) FROM aprovacao_delegacoes d JOIN users u ON u.id = d.substituto
	           LEFT JOIN employees s ON s.user_id = d.substituto AND s.enterprise_id = d.enterprise_id
	           WHERE d.absence_id = a.id AND d.cancelada_at IS NULL ORDER BY s.situation = 'ACTIVE' DESC LIMIT 1), '')`

func scanAbsences(rows pgx.Rows) ([]entity.Absence, error) {
	defer rows.Close()
	out := []entity.Absence{}
	for rows.Next() {
		var a entity.Absence
		if err := rows.Scan(&a.ID, &a.Kind, &a.StartsOn, &a.EndsOn, &a.Notes, &a.ArquivoID, &a.FileName, &a.Days, &a.EmployeeCode, &a.EmployeeName, &a.AcquisitionStart, &a.SubstituteName); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (h *Health) Absences(ctx context.Context, employeeID int64) ([]entity.Absence, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.pool.Query(ctx, `SELECT `+absenceCols+` FROM employee_absences a
		JOIN employees e ON e.id = a.employee_id AND e.enterprise_id = a.enterprise_id
		LEFT JOIN arquivos f ON f.id = a.arquivo_id AND f.enterprise_id = a.enterprise_id
		WHERE a.enterprise_id = $1 AND a.employee_id = $2 ORDER BY a.starts_on DESC`, empresa, employeeID)
	if err != nil {
		return nil, err
	}
	return scanAbsences(rows)
}

// AbsencesBetween: quem está (ou estará) fora no período, para o PCP e o RH.
func (h *Health) AbsencesBetween(ctx context.Context, from, to time.Time) ([]entity.Absence, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.pool.Query(ctx, `SELECT `+absenceCols+` FROM employee_absences a
		JOIN employees e ON e.id = a.employee_id AND e.enterprise_id = a.enterprise_id
		LEFT JOIN arquivos f ON f.id = a.arquivo_id AND f.enterprise_id = a.enterprise_id
		WHERE a.enterprise_id = $1 AND a.starts_on <= $3 AND a.ends_on >= $2 ORDER BY a.starts_on, e.name`, empresa, from, to)
	if err != nil {
		return nil, err
	}
	return scanAbsences(rows)
}

// AcquisitionPeriods: os períodos aquisitivos da pessoa até a data (migração 551).
func (h *Health) AcquisitionPeriods(ctx context.Context, employeeID int64, until time.Time) ([]entity.AcquisitionPeriod, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	return periodosAquisitivos(ctx, h.pool, empresa, employeeID, until)
}

func periodosAquisitivos(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, empresa, employeeID int64, until time.Time) ([]entity.AcquisitionPeriod, error) {
	rows, err := q.Query(ctx, `SELECT inicio, fim, limite, faltas, direito, fracoes, gozados
		FROM erp_periodos_aquisitivos($1, $2, $3::date)`, empresa, employeeID, until)
	if err != nil {
		return nil, fmt.Errorf("calculando os períodos aquisitivos: %w", err)
	}
	defer rows.Close()
	out := []entity.AcquisitionPeriod{}
	for rows.Next() {
		var p entity.AcquisitionPeriod
		var fr []int32
		if err := rows.Scan(&p.Start, &p.End, &p.Limit, &p.Absences, &p.Right, &fr, &p.Used); err != nil {
			return nil, err
		}
		p.Fractions = make([]int, len(fr))
		for i, f := range fr {
			p.Fractions[i] = int(f)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddAbsence grava a ausência; recusa (409) se cruzar outra da mesma pessoa.
// conferir (férias) recebe os períodos aquisitivos lidos sob a trava do
// funcionário — duas férias simultâneas não estouram o saldo — e preenche o
// período escolhido em a.
func (h *Health) AddAbsence(ctx context.Context, employeeID int64, a *entity.Absence, by uuid.UUID, conferir func([]entity.AcquisitionPeriod) error) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Trava o funcionário: duas gravações ao mesmo tempo não passam pela conferência.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM employees WHERE enterprise_id = $1 AND id = $2 FOR UPDATE`, empresa, employeeID); err != nil {
		return err
	}
	if err := mesDoPontoFechado(ctx, tx, empresa, employeeID, a.StartsOn, a.EndsOn); err != nil {
		return err
	}
	var cruza string
	err = tx.QueryRow(ctx, `SELECT kind || ' de ' || to_char(starts_on, 'DD/MM/YYYY') || ' a ' || to_char(ends_on, 'DD/MM/YYYY')
		FROM employee_absences WHERE enterprise_id = $1 AND employee_id = $2 AND starts_on <= $4 AND ends_on >= $3 LIMIT 1`,
		empresa, employeeID, a.StartsOn, a.EndsOn).Scan(&cruza)
	if err == nil {
		return errorsuc.NewConflictError("a ausência cruza com outra já lançada: " + cruza)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if conferir != nil {
		ps, err := periodosAquisitivos(ctx, tx, empresa, employeeID, a.StartsOn)
		if err != nil {
			return err
		}
		if err := conferir(ps); err != nil {
			return err
		}
	}
	if err := tx.QueryRow(ctx, `INSERT INTO employee_absences (enterprise_id, employee_id, kind, starts_on, ends_on, notes, arquivo_id, created_by, acquisition_start)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8, $9) RETURNING id`,
		empresa, employeeID, a.Kind, a.StartsOn, a.EndsOn, a.Notes, a.ArquivoID, by, a.AcquisitionStart).Scan(&a.ID); err != nil {
		return referencia(err, "funcionário ou arquivo não é desta empresa", "ausência repetida")
	}
	if a.SubstituteUser != nil && a.TitularUser != nil {
		// Delegação de aprovação no período da ausência; sai junto com ela.
		if _, err := tx.Exec(ctx, `INSERT INTO aprovacao_delegacoes (enterprise_id, titular, substituto, inicio, fim, motivo, absence_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, empresa, *a.TitularUser, *a.SubstituteUser, a.StartsOn, a.EndsOn,
			entity.AbsenceNames[a.Kind], a.ID, by); err != nil {
			return referencia(err, "o substituto não é desta empresa", "delegação repetida")
		}
	}
	return tx.Commit(ctx)
}

func (h *Health) DeleteAbsence(ctx context.Context, employeeID, id int64, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var de, ate time.Time
	err = h.pool.QueryRow(ctx, `SELECT starts_on, ends_on FROM employee_absences WHERE enterprise_id = $1 AND employee_id = $2 AND id = $3`, empresa, employeeID, id).Scan(&de, &ate)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError("ausência não encontrada")
	}
	if err != nil {
		return err
	}
	if err := mesDoPontoFechado(ctx, h.pool, empresa, employeeID, de, ate); err != nil {
		return err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// A delegação pode ter aprovado algo (histórico imutável): fica cancelada.
	if _, err := tx.Exec(ctx, `UPDATE aprovacao_delegacoes SET cancelada_at = NOW(), cancelada_by = $3
		 WHERE enterprise_id = $1 AND absence_id = $2 AND cancelada_at IS NULL`, empresa, id, by); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM employee_absences WHERE enterprise_id = $1 AND employee_id = $2 AND id = $3`, empresa, employeeID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("ausência não encontrada")
	}
	return tx.Commit(ctx)
}

// AbsenceFile devolve o arquivo da ausência (nil = sem arquivo).
func (h *Health) AbsenceFile(ctx context.Context, employeeID, id int64) (*uuid.UUID, error) {
	return h.arquivo(ctx, `SELECT arquivo_id FROM employee_absences WHERE enterprise_id = $1 AND employee_id = $2 AND id = $3`, employeeID, id, "ausência não encontrada")
}

func (h *Health) arquivo(ctx context.Context, sql string, employeeID, id int64, naoAchou string) (*uuid.UUID, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var f *uuid.UUID
	err = h.pool.QueryRow(ctx, sql, empresa, employeeID, id).Scan(&f)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(naoAchou)
	}
	return f, err
}

// ── ASO ──

const examCols = `x.id, x.kind, x.exam_date, x.valid_until, x.result, COALESCE(x.restrictions, ''), COALESCE(x.physician, ''),
	COALESCE(x.crm, ''), COALESCE(x.notes, ''), x.arquivo_id, COALESCE(f.nome, ''), e.code, e.name`

func scanExams(rows pgx.Rows, on time.Time) ([]entity.OccupationalExam, error) {
	defer rows.Close()
	out := []entity.OccupationalExam{}
	for rows.Next() {
		var x entity.OccupationalExam
		if err := rows.Scan(&x.ID, &x.Kind, &x.ExamDate, &x.ValidUntil, &x.Result, &x.Restrictions, &x.Physician, &x.CRM, &x.Notes,
			&x.ArquivoID, &x.FileName, &x.EmployeeCode, &x.EmployeeName); err != nil {
			return nil, err
		}
		x.Status = entity.ExamStatus(x.ValidUntil, on)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (h *Health) Exams(ctx context.Context, employeeID int64, on time.Time) ([]entity.OccupationalExam, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.pool.Query(ctx, `SELECT `+examCols+` FROM occupational_exams x
		JOIN employees e ON e.id = x.employee_id AND e.enterprise_id = x.enterprise_id
		LEFT JOIN arquivos f ON f.id = x.arquivo_id AND f.enterprise_id = x.enterprise_id
		WHERE x.enterprise_id = $1 AND x.employee_id = $2 ORDER BY x.exam_date DESC, x.id DESC`, empresa, employeeID)
	if err != nil {
		return nil, err
	}
	return scanExams(rows, on)
}

// ExamsDue: o último ASO de cada funcionário ativo, vencido ou vencendo em 30
// dias — e quem está ativo sem ASO nenhum (Status "SEM_ASO").
func (h *Health) ExamsDue(ctx context.Context, on time.Time) ([]entity.OccupationalExam, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.pool.Query(ctx, `SELECT COALESCE(x.id, 0), COALESCE(x.kind, ''), COALESCE(x.exam_date, '0001-01-01'), x.valid_until,
		       COALESCE(x.result, ''), '', '', '', '', NULL::uuid, '', e.code, e.name
		  FROM employees e
		  LEFT JOIN LATERAL (SELECT * FROM occupational_exams o WHERE o.enterprise_id = e.enterprise_id AND o.employee_id = e.id
		                      ORDER BY o.exam_date DESC, o.id DESC LIMIT 1) x ON TRUE
		 WHERE e.enterprise_id = $1 AND e.situation = 'ACTIVE'
		   AND (x.id IS NULL OR (x.kind <> 'DEMISSIONAL' AND x.valid_until <= $2::date + 30))
		 ORDER BY x.valid_until NULLS FIRST, e.name`, empresa, on)
	if err != nil {
		return nil, err
	}
	out, err := scanExams(rows, on)
	for i := range out {
		if out[i].ID == 0 {
			out[i].Status = "SEM_ASO"
		}
	}
	return out, err
}

func (h *Health) AddExam(ctx context.Context, employeeID int64, x *entity.OccupationalExam, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	err = h.pool.QueryRow(ctx, `INSERT INTO occupational_exams (enterprise_id, employee_id, kind, exam_date, valid_until, result, restrictions,
		physician, crm, notes, arquivo_id, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''), $11, $12) RETURNING id`,
		empresa, employeeID, x.Kind, x.ExamDate, x.ValidUntil, x.Result, x.Restrictions, x.Physician, x.CRM, x.Notes, x.ArquivoID, by).Scan(&x.ID)
	if err != nil {
		return referencia(err, "funcionário ou arquivo não é desta empresa", "exame repetido")
	}
	return nil
}

func (h *Health) DeleteExam(ctx context.Context, employeeID, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := h.pool.Exec(ctx, `DELETE FROM occupational_exams WHERE enterprise_id = $1 AND employee_id = $2 AND id = $3`, empresa, employeeID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("exame não encontrado")
	}
	return nil
}

func (h *Health) ExamFile(ctx context.Context, employeeID, id int64) (*uuid.UUID, error) {
	return h.arquivo(ctx, `SELECT arquivo_id FROM occupational_exams WHERE enterprise_id = $1 AND employee_id = $2 AND id = $3`, employeeID, id, "exame não encontrado")
}

// ── Equipe do posto ──

// MachineTypeID traduz o código do centro de trabalho (tipo de máquina) desta empresa.
func (h *Health) MachineTypeID(ctx context.Context, code int64) (int64, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var id int64
	err = h.pool.QueryRow(ctx, `SELECT id FROM machine_types WHERE code = $1 AND enterprise_id = $2`, code, empresa).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errorsuc.NewNotFoundError("centro de trabalho não encontrado")
	}
	return id, err
}

func (h *Health) Crew(ctx context.Context, machineTypeID int64, on time.Time) (*entity.WorkCenterCrew, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	c := entity.WorkCenterCrew{MachineTypeID: machineTypeID, OperatorsPerMachine: decimal.NewFromInt(1), Operators: []entity.CrewOperator{}}
	var por pgtype.Numeric
	err = h.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM machines m JOIN machine_types t ON t.code = m.machine_type_code AND t.enterprise_id = m.enterprise_id
		                          WHERE t.id = mt.id AND m.enterprise_id = $1 AND m.is_active),
		       c.operators_per_machine
		  FROM machine_types mt LEFT JOIN work_center_crews c ON c.enterprise_id = $1 AND c.machine_type_id = mt.id
		 WHERE mt.id = $2 AND mt.enterprise_id = $1`, empresa, machineTypeID).Scan(&c.Machines, &por)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("centro de trabalho não encontrado")
	}
	if err != nil {
		return nil, err
	}
	if por.Valid {
		c.Configured = true
		c.OperatorsPerMachine = pgutil.FromPgNumericToDecimal(por)
	}
	rows, err := h.pool.Query(ctx, `SELECT e.id, e.code, e.name,
		       COALESCE((SELECT a.kind FROM employee_absences a WHERE a.enterprise_id = o.enterprise_id AND a.employee_id = e.id
		                   AND $3::date BETWEEN a.starts_on AND a.ends_on LIMIT 1), '')
		  FROM work_center_operators o JOIN employees e ON e.id = o.employee_id AND e.enterprise_id = o.enterprise_id
		 WHERE o.enterprise_id = $1 AND o.machine_type_id = $2 ORDER BY e.name`, empresa, machineTypeID, on)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var o entity.CrewOperator
		if err := rows.Scan(&o.EmployeeID, &o.Code, &o.Name, &o.AbsentKind); err != nil {
			return nil, err
		}
		c.Operators = append(c.Operators, o)
	}
	return &c, rows.Err()
}

// SaveCrew troca a equipe inteira; operators nil apaga a equipe (o posto volta
// a não depender de gente).
func (h *Health) SaveCrew(ctx context.Context, c *entity.WorkCenterCrew, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var existe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM machine_types WHERE id = $1 AND enterprise_id = $2)`, c.MachineTypeID, empresa).Scan(&existe); err != nil {
		return err
	}
	if !existe {
		return errorsuc.NewNotFoundError("centro de trabalho não encontrado")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM work_center_crews WHERE enterprise_id = $1 AND machine_type_id = $2`, empresa, c.MachineTypeID); err != nil {
		return err
	}
	if c.Operators != nil {
		if _, err := tx.Exec(ctx, `INSERT INTO work_center_crews (enterprise_id, machine_type_id, operators_per_machine, updated_by) VALUES ($1, $2, $3, $4)`,
			empresa, c.MachineTypeID, c.OperatorsPerMachine.String(), by); err != nil {
			return err
		}
		for _, o := range c.Operators {
			if _, err := tx.Exec(ctx, `INSERT INTO work_center_operators (enterprise_id, machine_type_id, employee_id) VALUES ($1, $2, $3)`,
				empresa, c.MachineTypeID, o.EmployeeID); err != nil {
				return referencia(err, "funcionário não é desta empresa", "operador repetido no posto")
			}
		}
	}
	return tx.Commit(ctx)
}

// ── Encargos ──

func (h *Health) LaborCharges(ctx context.Context) (*entity.LaborCharges, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var l entity.LaborCharges
	var pct, custo, salarios pgtype.Numeric
	var manual pgtype.Numeric
	err = h.pool.QueryRow(ctx, `SELECT f.pct, f.origem, COALESCE(f.meses, 0), f.custo, f.salarios,
		       erp_regime_da_empresa($1), c.manual_pct
		  FROM erp_encargos_folha($1) f LEFT JOIN enterprise_labor_charges c ON c.enterprise_id = $1`, empresa).
		Scan(&pct, &l.Origin, &l.Months, &custo, &salarios, &l.Regime, &manual)
	if err != nil {
		return nil, err
	}
	l.Pct, l.Cost, l.Salaries = pgutil.FromPgNumericToDecimal(pct), pgutil.FromPgNumericToDecimal(custo), pgutil.FromPgNumericToDecimal(salarios)
	if manual.Valid {
		m := pgutil.FromPgNumericToDecimal(manual)
		l.Manual = &m
	}
	return &l, nil
}

func (h *Health) SaveLaborCharges(ctx context.Context, manual *decimal.Decimal, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var m *string
	if manual != nil {
		s := manual.String()
		m = &s
	}
	_, err = h.pool.Exec(ctx, `INSERT INTO enterprise_labor_charges (enterprise_id, manual_pct, updated_by) VALUES ($1, $2::numeric, $3)
		ON CONFLICT (enterprise_id) DO UPDATE SET manual_pct = EXCLUDED.manual_pct, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		empresa, m, by)
	return err
}

// mesDoPontoFechado recusa mexer em ausência de mês cujo banco de horas já foi
// fechado com a pessoa: o fechamento foi para o contador com aquele abono.
func mesDoPontoFechado(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, empresa, employeeID int64, de, ate time.Time) error {
	var mes *time.Time
	if err := q.QueryRow(ctx, `SELECT MIN(c.month) FROM time_bank_closings c
		  JOIN time_bank_closing_lines l ON l.closing_id = c.id AND l.enterprise_id = c.enterprise_id
		 WHERE c.enterprise_id = $1 AND c.status = 'FECHADO' AND l.employee_id = $2
		   AND c.month <= $4::date AND c.month + INTERVAL '1 month' > $3::date`, empresa, employeeID, de, ate).Scan(&mes); err != nil {
		return err
	}
	if mes != nil {
		return errorsuc.NewValidationError(fmt.Sprintf("o banco de horas de %s já foi fechado com esta pessoa: reabra o fechamento do ponto para mexer nas ausências do mês", mes.Format("01/2006")))
	}
	return nil
}

// AbsenceImpact: dias úteis da máquina (calendário dela ou segunda a sexta) em
// que ela fica sem operador, nos postos onde a pessoa opera; e as operações do
// APS em aberto nessas máquinas e dias.
func (h *Health) AbsenceImpact(ctx context.Context, employeeID int64, from, to time.Time) (*entity.AbsenceImpact, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	const parada = `WITH dias AS (SELECT d::date AS dia FROM generate_series($3::date, $4::date, INTERVAL '1 day') d),
	parada AS (
	  SELECT mt.name AS posto, x.dia, m.id AS maquina, m.name AS nome
	    FROM work_center_operators o
	    JOIN machine_types mt ON mt.id = o.machine_type_id AND mt.enterprise_id = o.enterprise_id
	    JOIN machines m ON m.enterprise_id = o.enterprise_id AND m.machine_type_code = mt.code AND m.is_active
	    CROSS JOIN dias x
	   WHERE o.enterprise_id = $1 AND o.employee_id = $2
	     AND CASE WHEN m.calendar_id IS NULL THEN EXTRACT(ISODOW FROM x.dia) < 6
	              ELSE EXISTS (SELECT 1 FROM machine_calendar_intervals i WHERE i.calendar_id = m.calendar_id AND i.weekday = EXTRACT(DOW FROM x.dia)) END
	     AND erp_maquina_sem_operador($1, m.id, x.dia))`
	rows, err := h.pool.Query(ctx, parada+`
	  SELECT posto, dia, array_agg(nome ORDER BY nome) FROM parada GROUP BY posto, dia ORDER BY posto, dia`, empresa, employeeID, from, to)
	if err != nil {
		return nil, err
	}
	out := &entity.AbsenceImpact{Centers: []entity.CenterImpact{}, Operations: []entity.ScheduledOperation{}}
	for rows.Next() {
		var posto string
		var d entity.CenterDay
		if err := rows.Scan(&posto, &d.Date, &d.Machines); err != nil {
			rows.Close()
			return nil, err
		}
		if n := len(out.Centers); n == 0 || out.Centers[n-1].Name != posto {
			out.Centers = append(out.Centers, entity.CenterImpact{Name: posto})
		}
		c := &out.Centers[len(out.Centers)-1]
		c.Days = append(c.Days, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = h.pool.Query(ctx, parada+`
	  SELECT po.order_number, COALESCE(op.operation_name, ''), p.nome, s.scheduled_start
	    FROM production_sequences s
	    JOIN parada p ON p.maquina = s.machine_id AND p.dia = (s.scheduled_start AT TIME ZONE COALESCE((SELECT NULLIF(timezone, '') FROM enterprise_notification_settings WHERE enterprise_id = $1), 'America/Sao_Paulo'))::date
	    JOIN production_orders po ON po.id = s.production_order_id AND po.enterprise_id = $1
	    LEFT JOIN production_order_operations op ON op.id = s.operation_id AND op.enterprise_id = $1
	   WHERE s.enterprise_id = $1 AND s.status NOT IN ('COMPLETED', 'CANCELLED')
	   ORDER BY s.scheduled_start, po.order_number
	   LIMIT 200`, empresa, employeeID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var o entity.ScheduledOperation
		if err := rows.Scan(&o.OrderNumber, &o.Operation, &o.Machine, &o.Start); err != nil {
			return nil, err
		}
		out.Operations = append(out.Operations, o)
	}
	return out, rows.Err()
}
