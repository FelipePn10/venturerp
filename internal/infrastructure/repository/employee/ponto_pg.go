package employee

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/ponto"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// Ponto grava as marcações do relógio, as jornadas e os fechamentos do banco
// de horas (migração 543). Hora de parede = fuso da empresa.
type Ponto struct{ pool *pgxpool.Pool }

func NewPonto(pool *pgxpool.Pool) *Ponto { return &Ponto{pool: pool} }

const fusoDaEmpresa = `COALESCE((SELECT NULLIF(timezone, '') FROM enterprise_notification_settings WHERE enterprise_id = $1), 'America/Sao_Paulo')`

func (p *Ponto) Configuracao(ctx context.Context) (*ponto.ConfiguracaoPonto, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return nil, terr
	}
	c := &ponto.ConfiguracaoPonto{ValidadeMeses: 6, Tolerancia: 10}
	err := p.pool.QueryRow(ctx, `SELECT validity_months, tolerance_minutes, start_date FROM enterprise_time_bank_settings WHERE enterprise_id = $1`,
		empresa).Scan(&c.ValidadeMeses, &c.Tolerancia, &c.Inicio)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return c, nil
}

func (p *Ponto) SalvarConfiguracao(ctx context.Context, c ponto.ConfiguracaoPonto, by uuid.UUID) error {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return terr
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO enterprise_time_bank_settings (enterprise_id, validity_months, tolerance_minutes, start_date, updated_by)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (enterprise_id) DO UPDATE SET validity_months = $2, tolerance_minutes = $3, start_date = $4, updated_by = $5, updated_at = NOW()`,
		empresa, c.ValidadeMeses, c.Tolerancia, c.Inicio, by)
	return err
}

func (p *Ponto) Jornadas(ctx context.Context) ([]ponto.JornadaCadastrada, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return nil, terr
	}
	rows, err := p.pool.Query(ctx, `
		SELECT s.id, s.name, s.cycle_minutes, s.anchor,
		       (SELECT COUNT(*) FROM employees e WHERE e.enterprise_id = s.enterprise_id AND e.work_schedule_id = s.id)
		  FROM work_schedules s WHERE s.enterprise_id = $1 ORDER BY s.name`, empresa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ponto.JornadaCadastrada{}
	for rows.Next() {
		var j ponto.JornadaCadastrada
		var ciclo []int32
		if err := rows.Scan(&j.ID, &j.Nome, &ciclo, &j.Ancora, &j.Pessoas); err != nil {
			return nil, err
		}
		for _, m := range ciclo {
			j.Ciclo = append(j.Ciclo, int(m))
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func nomeRepetido(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return errorsuc.NewConflictError("já existe uma jornada com esse nome")
	}
	return err
}

// SalvarJornada inclui (id 0) ou altera.
func (p *Ponto) SalvarJornada(ctx context.Context, id int64, j ponto.Jornada, by uuid.UUID) (int64, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return 0, terr
	}
	if id == 0 {
		err := p.pool.QueryRow(ctx, `INSERT INTO work_schedules (enterprise_id, name, cycle_minutes, anchor, created_by)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, empresa, j.Nome, j.Ciclo, j.Ancora, by).Scan(&id)
		return id, nomeRepetido(err)
	}
	tag, err := p.pool.Exec(ctx, `UPDATE work_schedules SET name = $3, cycle_minutes = $4, anchor = $5 WHERE enterprise_id = $1 AND id = $2`,
		empresa, id, j.Nome, j.Ciclo, j.Ancora)
	if err != nil {
		return 0, nomeRepetido(err)
	}
	if tag.RowsAffected() == 0 {
		return 0, errorsuc.NewNotFoundError("jornada não encontrada")
	}
	return id, nil
}

func (p *Ponto) ExcluirJornada(ctx context.Context, id int64) error {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return terr
	}
	tag, err := p.pool.Exec(ctx, `DELETE FROM work_schedules WHERE enterprise_id = $1 AND id = $2`, empresa, id)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return errorsuc.NewConflictError("a jornada está em uso: troque a jornada dessas pessoas antes de excluir")
	}
	if err == nil && tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("jornada não encontrada")
	}
	return err
}

// AtribuirJornada liga a pessoa (pelo código) a uma jornada da empresa; nil desliga.
func (p *Ponto) AtribuirJornada(ctx context.Context, codigo int64, jornada *int64) error {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return terr
	}
	tag, err := p.pool.Exec(ctx, `UPDATE employees SET work_schedule_id = $3 WHERE enterprise_id = $1 AND code = $2`, empresa, codigo, jornada)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return errorsuc.NewNotFoundError("jornada não encontrada")
	}
	if err == nil && tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("funcionário não encontrado")
	}
	return err
}

// Importar grava as marcações do AFD numa transação. A mesma batida não entra
// duas vezes (o AFD é acumulado); batida em mês fechado não entra.
func (p *Ponto) Importar(ctx context.Context, nome, sha string, a *ponto.AFD, by uuid.UUID) (*ponto.Importacao, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return nil, terr
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if a.CNPJ != "" {
		var cnpj string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(regexp_replace(upper(cnpj_empresa), '[^0-9A-Z]', '', 'g'), '') FROM fiscal_configs WHERE enterprise_id = $1`, empresa).
			Scan(&cnpj); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if len(cnpj) == 14 && cnpj[:8] != a.CNPJ[:8] {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("o relógio deste arquivo é do CNPJ %s, de outra empresa", a.CNPJ))
		}
	}
	var imp ponto.Importacao
	err = tx.QueryRow(ctx, `INSERT INTO time_clock_imports (enterprise_id, file_name, sha256, format, punches, imported, duplicated, unmatched, closed_period, created_by)
		VALUES ($1, $2, $3, $4, $5, 0, 0, 0, 0, $6) RETURNING id, created_at`, empresa, nome, sha, a.Formato, len(a.Marcacoes), by).Scan(&imp.ID, &imp.CriadoEm)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return nil, errorsuc.NewConflictError("este arquivo já foi importado")
	}
	if err != nil {
		return nil, err
	}
	n := len(a.Marcacoes)
	nsr, doc, utc, parede := make([]int64, n), make([]string, n), make([]*time.Time, n), make([]*string, n)
	for i, m := range a.Marcacoes {
		nsr[i] = m.NSR
		doc[i] = m.CPF + m.PIS
		if m.ComFuso {
			t := m.Momento
			utc[i] = &t
		} else {
			s := m.Momento.Format("2006-01-02 15:04:05")
			parede[i] = &s
		}
	}
	// pessoa por CPF (671) ou PIS (1510); momento: com fuso do arquivo ou hora de parede da empresa
	rows, err := tx.Query(ctx, `
		WITH m AS (
			SELECT x.nsr, x.doc, COALESCE(x.utc, x.parede::timestamp AT TIME ZONE `+fusoDaEmpresa+`) AS em
			  FROM unnest($2::bigint[], $3::text[], $4::timestamptz[], $5::text[]) AS x(nsr, doc, utc, parede)
		), p AS (
			SELECT m.*, e.id AS employee_id,
			       EXISTS (SELECT 1 FROM time_bank_closings c WHERE c.enterprise_id = $1 AND c.status = 'FECHADO'
			                AND c.month = date_trunc('month', m.em AT TIME ZONE `+fusoDaEmpresa+`)::date)
			       AND NOT EXISTS (SELECT 1 FROM time_punches t WHERE t.enterprise_id = $1 AND t.employee_id = e.id
			                AND t.punched_at = m.em AND t.source = 'AFD') AS fechado
			  FROM m
			  -- CPF no 671, PIS no 1510; o mesmo documento em dois cadastros
			  -- (recontratação) fica com o ativo mais recente — uma pessoa por batida.
			  LEFT JOIN LATERAL (
			       SELECT e.id FROM employee_personal_data d
			         JOIN employees e ON e.id = d.employee_id AND e.enterprise_id = $1
			        WHERE d.enterprise_id = $1
			          AND CASE WHEN $6 = '1510' THEN regexp_replace(COALESCE(d.pis, ''), '\D', '', 'g')
			                   ELSE regexp_replace(COALESCE(d.cpf, ''), '\D', '', 'g') END = m.doc
			        ORDER BY (e.situation = 'ACTIVE' AND e.termination_date IS NULL) DESC, e.admission_date DESC NULLS LAST, e.id DESC
			        LIMIT 1) e ON true
		), ins AS (
			INSERT INTO time_punches (enterprise_id, employee_id, punched_at, source, nsr, import_id, created_by)
			SELECT $1, employee_id, em, 'AFD', nsr, $7, $8 FROM p WHERE employee_id IS NOT NULL AND NOT fechado
			ON CONFLICT (enterprise_id, employee_id, punched_at) WHERE source = 'AFD' DO NOTHING
			RETURNING 1
		)
		SELECT (SELECT COUNT(*) FROM ins), (SELECT COUNT(*) FROM p WHERE employee_id IS NOT NULL AND fechado),
		       (SELECT MIN(em) FROM p), (SELECT MAX(em) FROM p),
		       COALESCE((SELECT array_agg(DISTINCT doc ORDER BY doc) FROM p WHERE employee_id IS NULL), '{}')`,
		empresa, nsr, doc, utc, parede, a.Formato, imp.ID, by)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		if err := rows.Scan(&imp.Importadas, &imp.MesFechado, &imp.Primeira, &imp.Ultima, &imp.Desconhecidos); err != nil {
			rows.Close()
			return nil, err
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sem := 0
	conhecidos := map[string]bool{}
	for _, d := range imp.Desconhecidos {
		conhecidos[d] = true
	}
	for _, m := range a.Marcacoes {
		if conhecidos[m.CPF+m.PIS] {
			sem++
		}
	}
	imp.SemCadastro = sem
	imp.Repetidas = n - imp.Importadas - imp.MesFechado - sem
	imp.Arquivo, imp.Formato, imp.Marcacoes = nome, a.Formato, n
	if _, err := tx.Exec(ctx, `UPDATE time_clock_imports SET imported = $3, duplicated = $4, unmatched = $5, closed_period = $6, first_at = $7, last_at = $8
		WHERE enterprise_id = $1 AND id = $2`, empresa, imp.ID, imp.Importadas, imp.Repetidas, imp.SemCadastro, imp.MesFechado, imp.Primeira, imp.Ultima); err != nil {
		return nil, err
	}
	return &imp, tx.Commit(ctx)
}

func (p *Ponto) Importacoes(ctx context.Context) ([]ponto.Importacao, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return nil, terr
	}
	rows, err := p.pool.Query(ctx, `SELECT id, file_name, format, punches, imported, duplicated, unmatched, closed_period, first_at, last_at, created_at
		  FROM time_clock_imports WHERE enterprise_id = $1 ORDER BY id DESC LIMIT 50`, empresa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ponto.Importacao{}
	for rows.Next() {
		var i ponto.Importacao
		if err := rows.Scan(&i.ID, &i.Arquivo, &i.Formato, &i.Marcacoes, &i.Importadas, &i.Repetidas, &i.SemCadastro, &i.MesFechado, &i.Primeira, &i.Ultima, &i.CriadoEm); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// MesFechado diz se o mês (1º dia) está fechado.
func mesFechado(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, empresa int64, mes time.Time) (bool, error) {
	var f bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM time_bank_closings WHERE enterprise_id = $1 AND month = $2 AND status = 'FECHADO')`, empresa, mes).Scan(&f)
	return f, err
}

// ponto.Periodo junta o material da apuração até o fim do mês. codigo 0 = todos que
// têm jornada ou marcação no mês.
func (p *Ponto) Periodo(ctx context.Context, mes time.Time, codigo int64) (*ponto.Periodo, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return nil, terr
	}
	fim := mes.AddDate(0, 1, -1)
	cfg, err := p.Configuracao(ctx)
	if err != nil {
		return nil, err
	}
	out := &ponto.Periodo{Config: *cfg, Feriados: map[string]string{}}
	if err := p.pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&out.LidoEm); err != nil {
		return nil, err
	}
	if cfg.Inicio != nil {
		out.Inicio = *cfg.Inicio
	} else {
		var primeira *time.Time
		if err := p.pool.QueryRow(ctx, `SELECT date_trunc('month', MIN(punched_at AT TIME ZONE `+fusoDaEmpresa+`))::date FROM time_punches WHERE enterprise_id = $1`, empresa).
			Scan(&primeira); err != nil {
			return nil, err
		}
		out.Inicio = mes
		if primeira != nil && primeira.Before(mes) {
			out.Inicio = *primeira
		}
	}
	if out.Fechado, err = mesFechado(ctx, p.pool, empresa, mes); err != nil {
		return nil, err
	}
	// feriados do calendário industrial (o fim de semana é da jornada, não do calendário)
	rows, err := p.pool.Query(ctx, `SELECT make_date(year, month, day), description FROM industrial_calendar
		 WHERE enterprise_id = $1 AND NOT is_workday AND COALESCE(description, '') <> '' AND description NOT ILIKE 'fim de semana%'
		   AND make_date(year, month, day) BETWEEN $2 AND $3`, empresa, out.Inicio, fim)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d time.Time
		var nome string
		if err := rows.Scan(&d, &nome); err != nil {
			rows.Close()
			return nil, err
		}
		out.Feriados[d.Format("2006-01-02")] = nome
	}
	rows.Close()
	rows, err = p.pool.Query(ctx, `
		SELECT e.id, e.code, COALESCE(NULLIF(e.social_name, ''), e.name), COALESCE(d.cpf, ''), e.admission_date, e.termination_date,
		       COALESCE(e.weekly_hours, 0), s.name, s.cycle_minutes, s.anchor
		  FROM employees e
		  LEFT JOIN employee_personal_data d ON d.employee_id = e.id AND d.enterprise_id = e.enterprise_id
		  LEFT JOIN work_schedules s ON s.enterprise_id = e.enterprise_id AND s.id = e.work_schedule_id
		 WHERE e.enterprise_id = $1 AND ($4::bigint = 0 OR e.code = $4)
		   AND (e.termination_date IS NULL OR e.termination_date >= $2)
		   AND (e.admission_date IS NULL OR e.admission_date <= $3)
		   AND (e.work_schedule_id IS NOT NULL OR $4::bigint <> 0 OR EXISTS (
		        SELECT 1 FROM time_punches t WHERE t.enterprise_id = $1 AND t.employee_id = e.id
		           AND t.punched_at >= ($5::timestamp AT TIME ZONE `+fusoDaEmpresa+`)
		           AND t.punched_at < (($3::date + 1)::timestamp AT TIME ZONE `+fusoDaEmpresa+`)))
		 ORDER BY e.name`, empresa, mes, fim, codigo, out.Inicio)
	if err != nil {
		return nil, err
	}
	idx := map[int64]int{}
	for rows.Next() {
		var x ponto.PessoaPonto
		var nomeJ *string
		var ciclo []int32
		var ancora *time.Time
		if err := rows.Scan(&x.ID, &x.Codigo, &x.Nome, &x.CPF, &x.Admissao, &x.Desligamento, &x.HorasSemana, &nomeJ, &ciclo, &ancora); err != nil {
			rows.Close()
			return nil, err
		}
		if nomeJ != nil {
			j := ponto.Jornada{Nome: *nomeJ, Ancora: *ancora}
			for _, m := range ciclo {
				j.Ciclo = append(j.Ciclo, int(m))
			}
			x.Jornada = &j
		}
		x.Ausencias = map[string]string{}
		idx[x.ID] = len(out.Pessoas)
		out.Pessoas = append(out.Pessoas, x)
	}
	rows.Close()
	if codigo != 0 && len(out.Pessoas) == 0 {
		return nil, errorsuc.NewNotFoundError("funcionário não encontrado ou sem vínculo no mês")
	}
	ids := make([]int64, 0, len(idx))
	for id := range idx {
		ids = append(ids, id)
	}
	// batidas desde o início do banco (com um dia de folga para a jornada que vira a meia-noite)
	rows, err = p.pool.Query(ctx, `
		SELECT t.id, t.employee_id, t.punched_at AT TIME ZONE `+fusoDaEmpresa+`, t.source, COALESCE(t.reason, ''), t.status
		  FROM time_punches t
		 WHERE t.enterprise_id = $1 AND t.employee_id = ANY($4)
		   AND t.punched_at >= (($2::timestamp - INTERVAL '16 hours') AT TIME ZONE `+fusoDaEmpresa+`) -- o turno que começou na véspera
		   AND t.punched_at < (($3::date + 2)::timestamp AT TIME ZONE `+fusoDaEmpresa+`)
		 ORDER BY t.punched_at`, empresa, out.Inicio, fim, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b ponto.Batida
		var emp int64
		var status string
		if err := rows.Scan(&b.ID, &emp, &b.Momento, &b.Origem, &b.Motivo, &status); err != nil {
			rows.Close()
			return nil, err
		}
		x := &out.Pessoas[idx[emp]]
		if status == "ATIVA" {
			x.Batidas = append(x.Batidas, b)
		} else {
			x.Ignoradas = append(x.Ignoradas, b)
		}
	}
	rows.Close()
	rows, err = p.pool.Query(ctx, `SELECT employee_id, kind, GREATEST(starts_on, $2::date), LEAST(ends_on, $3::date)
		  FROM employee_absences WHERE enterprise_id = $1 AND employee_id = ANY($4) AND ends_on >= $2 AND starts_on <= $3`,
		empresa, out.Inicio, fim, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var emp int64
		var tipo string
		var de, ate time.Time
		if err := rows.Scan(&emp, &tipo, &de, &ate); err != nil {
			return nil, err
		}
		for d := de; !d.After(ate); d = d.AddDate(0, 0, 1) {
			out.Pessoas[idx[emp]].Ausencias[d.Format("2006-01-02")] = tipo
		}
	}
	return out, rows.Err()
}

// travaPonto: uma alteração de ponto por vez na empresa (tratar, fechar, reabrir).
func travaPonto(ctx context.Context, tx pgx.Tx, empresa int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ponto:' || $1::bigint, 0))`, empresa)
	return err
}

// jornadaEmMesFechado: a batida em (hora de parede) cai em mês fechado — o dela
// ou o da jornada a que pertence (a saída de 01/02 06:00 é do turno de 31/01).
func jornadaEmMesFechado(ctx context.Context, tx pgx.Tx, empresa, pessoa int64, em time.Time, nova bool) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT id, punched_at AT TIME ZONE `+fusoDaEmpresa+` FROM time_punches
		 WHERE enterprise_id = $1 AND employee_id = $2 AND status = 'ATIVA'
		   AND punched_at BETWEEN (($3::timestamp - INTERVAL '32 hours') AT TIME ZONE `+fusoDaEmpresa+`)
		                      AND (($3::timestamp + INTERVAL '16 hours') AT TIME ZONE `+fusoDaEmpresa+`)`,
		empresa, pessoa, em.Format("2006-01-02 15:04:05"))
	if err != nil {
		return false, err
	}
	var bs []ponto.Batida
	for rows.Next() {
		var b ponto.Batida
		if err := rows.Scan(&b.ID, &b.Momento); err != nil {
			rows.Close()
			return false, err
		}
		bs = append(bs, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	if nova {
		bs = append(bs, ponto.Batida{Momento: em})
	}
	for _, d := range []time.Time{em, ponto.InicioDaJornada(bs, em)} {
		if f, err := mesFechado(ctx, tx, empresa, time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)); err != nil || f {
			return f, err
		}
	}
	return false, nil
}

var errMesFechado = errorsuc.NewValidationError("o mês está fechado: reabra o fechamento para tratar o ponto")

// IncluirBatida grava uma marcação manual (hora de parede da empresa) com motivo.
func (p *Ponto) IncluirBatida(ctx context.Context, codigo int64, em time.Time, motivo string, by uuid.UUID) (int64, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return 0, terr
	}
	var id int64
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if err := travaPonto(ctx, tx, empresa); err != nil {
			return err
		}
		var pessoa int64
		err := tx.QueryRow(ctx, `SELECT id FROM employees WHERE enterprise_id = $1 AND code = $2`, empresa, codigo).Scan(&pessoa)
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError("funcionário não encontrado")
		}
		if err != nil {
			return err
		}
		if f, err := jornadaEmMesFechado(ctx, tx, empresa, pessoa, em, true); err != nil || f {
			if f {
				return errMesFechado
			}
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO time_punches (enterprise_id, employee_id, punched_at, source, reason, created_by)
			SELECT $1, $2, $3::timestamp AT TIME ZONE `+fusoDaEmpresa+`, 'MANUAL', $4, $5
			 WHERE NOT EXISTS (SELECT 1 FROM time_punches t WHERE t.enterprise_id = $1 AND t.employee_id = $2 AND t.status = 'ATIVA'
			                    AND t.punched_at = $3::timestamp AT TIME ZONE `+fusoDaEmpresa+`)
			RETURNING id`, empresa, pessoa, em.Format("2006-01-02 15:04:05"), motivo, by).Scan(&id)
		var pg *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pg) && pg.Code == "23505") {
			return errorsuc.NewConflictError("já existe uma marcação nesse horário")
		}
		return err
	})
	return id, err
}

// DesconsiderarBatida tira a marcação da apuração sem apagá-la (fica no espelho, com o motivo).
func (p *Ponto) DesconsiderarBatida(ctx context.Context, id int64, motivo string, by uuid.UUID) error {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return terr
	}
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if err := travaPonto(ctx, tx, empresa); err != nil {
			return err
		}
		var pessoa int64
		var parede time.Time
		err := tx.QueryRow(ctx, `SELECT employee_id, punched_at AT TIME ZONE `+fusoDaEmpresa+` FROM time_punches
			 WHERE enterprise_id = $1 AND id = $2 AND status = 'ATIVA' FOR UPDATE`, empresa, id).Scan(&pessoa, &parede)
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError("marcação não encontrada")
		}
		if err != nil {
			return err
		}
		if f, err := jornadaEmMesFechado(ctx, tx, empresa, pessoa, parede, false); err != nil || f {
			if f {
				return errMesFechado
			}
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE time_punches SET status = 'DESCONSIDERADA', reason = $3, updated_by = $4, updated_at = NOW()
			WHERE enterprise_id = $1 AND id = $2 AND status = 'ATIVA'`, empresa, id, motivo, by)
		return err
	})
}

// Fechar grava o fechamento; a partir daí o mês não aceita tratamento nem
// importação. Recusa se uma marcação do mês mudou depois da leitura (lido) que
// gerou as linhas: o saldo gravado seria de um ponto que já não existe.
// shortcut: confere só as marcações; ausência lançada entre a leitura e o
// fechamento não é detectada — levar para cá se aparecer na prática.
func (p *Ponto) Fechar(ctx context.Context, mes time.Time, linhas []ponto.LinhaFechamento, lido time.Time, by uuid.UUID) (int64, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return 0, terr
	}
	var id int64
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if err := travaPonto(ctx, tx, empresa); err != nil {
			return err
		}
		var mudou bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM time_punches WHERE enterprise_id = $1
			   AND GREATEST(created_at, COALESCE(updated_at, created_at)) > $2
			   AND punched_at >= (($3::timestamp - INTERVAL '16 hours') AT TIME ZONE `+fusoDaEmpresa+`)
			   AND punched_at < ((($3::date + INTERVAL '1 month')::date + 2)::timestamp AT TIME ZONE `+fusoDaEmpresa+`))`,
			empresa, lido, mes).Scan(&mudou); err != nil {
			return err
		}
		if mudou {
			return errorsuc.NewConflictError("o ponto do mês mudou enquanto o fechamento era calculado: confira e feche de novo")
		}
		err := tx.QueryRow(ctx, `INSERT INTO time_bank_closings (enterprise_id, month, created_by) VALUES ($1, $2, $3) RETURNING id`, empresa, mes, by).Scan(&id)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return errorsuc.NewConflictError("o mês já está fechado")
		}
		if err != nil {
			return err
		}
		for _, l := range linhas {
			if _, err := tx.Exec(ctx, `INSERT INTO time_bank_closing_lines (enterprise_id, closing_id, employee_id, prior_balance, credits, debits, to_pay, to_discount, final_balance, absences)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, empresa, id, l.PessoaID, l.SaldoAnterior, l.Creditos, l.Debitos, l.VencidoPagar, l.VencidoDesc, l.SaldoFinal, l.Faltas); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

// Reabrir só o último mês fechado (os seguintes partem do saldo dele).
func (p *Ponto) Reabrir(ctx context.Context, id int64, by uuid.UUID) error {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return terr
	}
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if err := travaPonto(ctx, tx, empresa); err != nil {
			return err
		}
		var posterior bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM time_bank_closings o WHERE o.enterprise_id = $1 AND o.status = 'FECHADO' AND o.month > c.month)
			  FROM time_bank_closings c WHERE c.enterprise_id = $1 AND c.id = $2 AND c.status = 'FECHADO' FOR UPDATE OF c`, empresa, id).Scan(&posterior)
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError("fechamento não encontrado ou já reaberto")
		}
		if err != nil {
			return err
		}
		if posterior {
			return errorsuc.NewValidationError("reabra antes os meses seguintes: o saldo deles parte deste")
		}
		_, err = tx.Exec(ctx, `UPDATE time_bank_closings SET status = 'REABERTO', reopened_by = $3, reopened_at = NOW() WHERE enterprise_id = $1 AND id = $2`, empresa, id, by)
		return err
	})
}

func (p *Ponto) Fechamentos(ctx context.Context, ano int) ([]ponto.Fechamento, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return nil, terr
	}
	rows, err := p.pool.Query(ctx, `SELECT id, month, status, created_at, reopened_at FROM time_bank_closings
		 WHERE enterprise_id = $1 AND EXTRACT(YEAR FROM month) = $2 ORDER BY month DESC, id DESC`, empresa, ano)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ponto.Fechamento{}
	for rows.Next() {
		var f ponto.Fechamento
		if err := rows.Scan(&f.ID, &f.Mes, &f.Status, &f.CriadoEm, &f.ReabertoEm); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (p *Ponto) Fechamento(ctx context.Context, id int64) (*ponto.Fechamento, error) {
	empresa, terr := tenant.ID(ctx)
	if terr != nil {
		return nil, terr
	}
	f := &ponto.Fechamento{}
	err := p.pool.QueryRow(ctx, `SELECT id, month, status, created_at, reopened_at FROM time_bank_closings WHERE enterprise_id = $1 AND id = $2`, empresa, id).
		Scan(&f.ID, &f.Mes, &f.Status, &f.CriadoEm, &f.ReabertoEm)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("fechamento não encontrado")
	}
	if err != nil {
		return nil, err
	}
	rows, err := p.pool.Query(ctx, `
		SELECT e.code, COALESCE(NULLIF(e.social_name, ''), e.name), COALESCE(d.cpf, ''), COALESCE(d.payroll_registration, ''), l.prior_balance, l.credits, l.debits, l.to_pay, l.to_discount, l.final_balance, l.absences
		  FROM time_bank_closing_lines l
		  JOIN employees e ON e.id = l.employee_id AND e.enterprise_id = l.enterprise_id
		  LEFT JOIN employee_personal_data d ON d.employee_id = e.id AND d.enterprise_id = e.enterprise_id
		 WHERE l.enterprise_id = $1 AND l.closing_id = $2 ORDER BY e.name`, empresa, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	f.Linhas = []ponto.LinhaFechamento{}
	for rows.Next() {
		var l ponto.LinhaFechamento
		if err := rows.Scan(&l.Codigo, &l.Nome, &l.CPF, &l.Matricula, &l.SaldoAnterior, &l.Creditos, &l.Debitos, &l.VencidoPagar, &l.VencidoDesc, &l.SaldoFinal, &l.Faltas); err != nil {
			return nil, err
		}
		f.Linhas = append(f.Linhas, l)
	}
	return f, rows.Err()
}

func (p *Ponto) LayoutContador(ctx context.Context) (*ponto.LayoutContador, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	l := ponto.LayoutPadrao()
	err = p.pool.QueryRow(ctx, `SELECT COALESCE(office_company_code, ''), separator, hours_format, with_header,
		COALESCE(event_overtime, ''), COALESCE(event_hours_discount, ''), COALESCE(event_absence, ''), updated_at
		FROM enterprise_accountant_layouts WHERE enterprise_id = $1`, empresa).
		Scan(&l.CodigoEmpresa, &l.Separador, &l.FormatoHoras, &l.ComCabecalho, &l.VerbaExtra, &l.VerbaDesconto, &l.VerbaFalta, &l.AtualizadoEm)
	if errors.Is(err, pgx.ErrNoRows) {
		return &l, nil
	}
	l.Configurado = err == nil
	return &l, err
}

func (p *Ponto) SalvarLayoutContador(ctx context.Context, l ponto.LayoutContador, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, `
		INSERT INTO enterprise_accountant_layouts (enterprise_id, office_company_code, separator, hours_format, with_header,
			event_overtime, event_hours_discount, event_absence, updated_by)
		VALUES ($1, NULLIF($2, ''), $3, $4, $5, NULLIF($6, ''), NULLIF($7, ''), NULLIF($8, ''), $9)
		ON CONFLICT (enterprise_id) DO UPDATE SET office_company_code = EXCLUDED.office_company_code, separator = EXCLUDED.separator,
			hours_format = EXCLUDED.hours_format, with_header = EXCLUDED.with_header, event_overtime = EXCLUDED.event_overtime,
			event_hours_discount = EXCLUDED.event_hours_discount, event_absence = EXCLUDED.event_absence,
			updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		empresa, l.CodigoEmpresa, l.Separador, l.FormatoHoras, l.ComCabecalho, l.VerbaExtra, l.VerbaDesconto, l.VerbaFalta, by)
	return err
}

// FusoDaEmpresa: o "hoje" dos casos de uso é o da empresa, não o do servidor.
func (p *Ponto) FusoDaEmpresa(ctx context.Context) (*time.Location, error) {
	return tenant.Fuso(ctx, p.pool)
}
