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

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// LGPD: acessos aos dados do titular, relatório completo e anonimização
// (migração 544).
type LGPD struct{ pool *pgxpool.Pool }

func NewLGPD(pool *pgxpool.Pool) *LGPD { return &LGPD{pool: pool} }

// rotas que devolvem os dados de todos: entram no relatório de cada titular
var rotasColetivas = []string{
	"/api/employee-rh/payroll/", "/api/employee-rh/payroll/{id}", "/api/employee-rh/payroll/suggestion",
	"/api/employee-rh/provisions/{id}", "/api/employee-rh/provisions/preview",
	"/api/employee-rh/ponto/month", "/api/employee-rh/ponto/closings/{id}", "/api/employee-rh/ponto/closings/{id}/csv",
	"/api/employee-rh/ponto/closings/{id}/accountant", "/api/employee-rh/payroll/{id}/files/{arquivo}",
	"/api/employee-rh/health/absences", "/api/employee-rh/health/exams-due",
}

func (l *LGPD) Titular(ctx context.Context, codigo int64) (*entity.Titular, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	t := &entity.Titular{}
	err = l.pool.QueryRow(ctx, `
		SELECT e.id, e.code, e.name, e.admission_date, e.termination_date, e.anonymized_at,
		       EXISTS (SELECT 1 FROM occupational_exams x WHERE x.enterprise_id = e.enterprise_id AND x.employee_id = e.id)
		  FROM employees e WHERE e.enterprise_id = $1 AND e.code = $2`, empresa, codigo).
		Scan(&t.ID, &t.Codigo, &t.Nome, &t.Admissao, &t.Desligamento, &t.Anonimizado, &t.TemExame)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("funcionário não encontrado")
	}
	return t, err
}

// Acessos: quem leu ou alterou os dados do titular (e as listagens com todos
// desde a admissão), do mais recente para o mais antigo.
func (l *LGPD) Acessos(ctx context.Context, t *entity.Titular, limite int) ([]entity.Acesso, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	desde := time.Time{}
	if t.Admissao != nil {
		desde = *t.Admissao
	}
	rows, err := l.pool.Query(ctx, `
		SELECT a.occurred_at, COALESCE(u.name, a.user_id, ''), COALESCE(u.email, ''), a.method, a.route, a.status, COALESCE(a.ip, ''),
		       a.subject_employee_code IS NULL
		  FROM audit_log a
		  LEFT JOIN users u ON u.id::text = a.user_id
		 WHERE a.enterprise_id = $1
		   AND (a.subject_employee_code = $2
		        OR (a.subject_employee_code IS NULL AND a.method = 'GET' AND a.route = ANY($3) AND a.occurred_at >= $4))
		 ORDER BY a.occurred_at DESC LIMIT $5`, empresa, t.Codigo, rotasColetivas, desde, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.Acesso{}
	for rows.Next() {
		var a entity.Acesso
		if err := rows.Scan(&a.Em, &a.Usuario, &a.Email, &a.Metodo, &a.Rota, &a.Status, &a.IP, &a.Coletivo); err != nil {
			return nil, err
		}
		a.OQue = entity.RotuloDaLeitura(a.Metodo, a.Rota)
		out = append(out, a)
	}
	return out, rows.Err()
}

// colunas que nunca saem no relatório (segredo, não dado do titular)
func segredo(col string) bool {
	return strings.HasSuffix(col, "_hash") || strings.Contains(col, "password") || strings.Contains(col, "token") || col == "content"
}

// Tabelas que são da pessoa: saem inteiras. Nas outras (carga, OF, chamado…)
// a linha traz dado de terceiros (cliente, outros funcionários): sai só quantos
// registros citam a pessoa.
var tabelasDaPessoa = map[string]bool{
	"employees": true, "employee_personal_data": true, "employee_dependents": true, "employee_contacts": true,
	"employee_absences": true, "occupational_exams": true, "employee_qualifications": true, "employee_functions": true,
	"employee_roles": true, "employee_assignment_history": true, "epi_deliveries": true, "training_records": true,
	"payroll_lines": true, "payroll_provision_lines": true, "time_punches": true, "time_bank_closing_lines": true,
	"tool_custody": true, "work_center_operators": true,
}

// Relatorio junta todo registro ligado ao funcionário (toda tabela com chave
// estrangeira para employees), para o direito de acesso do titular (art. 18).
func (l *LGPD) Relatorio(ctx context.Context, t *entity.Titular) ([]entity.Secao, error) {
	rows, err := l.pool.Query(ctx, `
		SELECT DISTINCT cl.relname, a.attname
		  FROM pg_constraint c
		  JOIN pg_class cl ON cl.oid = c.conrelid
		  JOIN pg_class rt ON rt.oid = c.confrelid
		  JOIN LATERAL unnest(c.conkey, c.confkey) AS k(col, refcol) ON TRUE
		  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.col
		  JOIN pg_attribute ra ON ra.attrelid = c.confrelid AND ra.attnum = k.refcol
		 WHERE c.contype = 'f' AND rt.relname = 'employees' AND ra.attname = 'id'
		   AND cl.relnamespace = 'public'::regnamespace AND cl.relname <> 'employee_photos'
		 ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	type ref struct{ tabela, coluna string }
	var refs []ref
	for rows.Next() {
		var r ref
		if err := rows.Scan(&r.tabela, &r.coluna); err != nil {
			rows.Close()
			return nil, err
		}
		refs = append(refs, r)
	}
	rows.Close()
	refs = append([]ref{{"employees", "id"}}, refs...)
	const maximo = 2000
	out := []entity.Secao{}
	for _, r := range refs {
		// Outras colunas de employees (gestor de alguém) apontam para a ficha
		// de OUTRA pessoa: só contagem.
		if !tabelasDaPessoa[r.tabela] || (r.tabela == "employees" && r.coluna != "id") {
			var n int
			q := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s = $1`, pgx.Identifier{r.tabela}.Sanitize(), pgx.Identifier{r.coluna}.Sanitize())
			if err := l.pool.QueryRow(ctx, q, t.ID).Scan(&n); err != nil {
				return nil, fmt.Errorf("%s: %w", r.tabela, err)
			}
			if n > 0 {
				out = append(out, entity.Secao{Tabela: r.tabela, Coluna: r.coluna, Total: n})
			}
			continue
		}
		q := fmt.Sprintf(`SELECT to_jsonb(x) FROM %s x WHERE %s = $1 LIMIT %d`,
			pgx.Identifier{r.tabela}.Sanitize(), pgx.Identifier{r.coluna}.Sanitize(), maximo+1)
		rs, err := l.pool.Query(ctx, q, t.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.tabela, err)
		}
		s := entity.Secao{Tabela: r.tabela, Coluna: r.coluna, Linhas: []map[string]any{}}
		for rs.Next() {
			var m map[string]any
			if err := rs.Scan(&m); err != nil {
				rs.Close()
				return nil, err
			}
			for k := range m {
				if segredo(k) {
					delete(m, k)
				}
			}
			s.Linhas = append(s.Linhas, m)
		}
		rs.Close()
		if err := rs.Err(); err != nil {
			return nil, err
		}
		if len(s.Linhas) > maximo {
			s.Linhas, s.Cortado = s.Linhas[:maximo], true
		}
		s.Total = len(s.Linhas)
		if len(s.Linhas) > 0 {
			out = append(out, s)
		}
	}
	return out, nil
}

// Anonimizar apaga os dados que identificam o ex-funcionário e mantém o
// histórico (folha, apontamentos, ponto) ligado ao código. A guarda legal é
// conferida de novo dentro da transação.
func (l *LGPD) Anonimizar(ctx context.Context, codigo int64, motivo string, hoje time.Time, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := l.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id int64
	var deslig, anon *time.Time
	var exame bool
	err = tx.QueryRow(ctx, `
		SELECT e.id, e.termination_date, e.anonymized_at,
		       EXISTS (SELECT 1 FROM occupational_exams x WHERE x.enterprise_id = e.enterprise_id AND x.employee_id = e.id)
		  FROM employees e WHERE e.enterprise_id = $1 AND e.code = $2 FOR UPDATE`, empresa, codigo).Scan(&id, &deslig, &anon, &exame)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError("funcionário não encontrado")
	}
	if err != nil {
		return err
	}
	g := entity.CalcularGuarda(deslig, exame, hoje, anon)
	if !g.PodeAnonimizar {
		if g.Ate != nil {
			return errorsuc.NewValidationError(fmt.Sprintf("os dados têm de ser guardados até %s: %s", g.Ate.Format("02/01/2006"), g.Motivo))
		}
		return errorsuc.NewValidationError("não dá para anonimizar: " + g.Motivo)
	}
	for _, q := range []string{
		`DELETE FROM employee_photos WHERE enterprise_id = $1 AND employee_id = $2`,
		`DELETE FROM employee_personal_data WHERE enterprise_id = $1 AND employee_id = $2`,
		`DELETE FROM employee_dependents WHERE enterprise_id = $1 AND employee_id = $2`,
		`DELETE FROM employee_contacts WHERE enterprise_id = $1 AND employee_id = $2`,
		// A delegação da ausência fica no histórico das aprovações, cancelada.
		`UPDATE aprovacao_delegacoes d SET cancelada_at = NOW(), cancelada_by = $3
		   FROM employee_absences x
		  WHERE x.enterprise_id = $1 AND x.employee_id = $2 AND d.absence_id = x.id AND d.cancelada_at IS NULL`,
		// atestados, ASO e certificados: as linhas saem e a varredura de órfãos tira o arquivo do disco
		`DELETE FROM employee_absences WHERE enterprise_id = $1 AND employee_id = $2`,
		`DELETE FROM occupational_exams WHERE enterprise_id = $1 AND employee_id = $2`,
		`DELETE FROM payroll_payslips WHERE enterprise_id = $1 AND employee_id = $2`,
		`UPDATE training_records SET certificate_file_id = NULL, instructor = NULL, notes = NULL WHERE enterprise_id = $1 AND employee_id = $2`,
	} {
		args := []any{empresa, id}
		if strings.Contains(q, "$3") {
			args = append(args, by)
		}
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			return fmt.Errorf("anonimizando: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE employees SET name = 'EX-FUNCIONÁRIO ' || code, social_name = NULL, work_email = NULL, work_phone = NULL,
		       notes = NULL, termination_notes = NULL, badge_code = NULL, pin_hash = NULL, pin_updated_at = NULL, user_id = NULL,
		       hourly_cost = 0,
		       anonymized_at = NOW(), anonymized_by = $3, anonymization_reason = $4, updated_by = $3, updated_at = NOW()
		 WHERE enterprise_id = $1 AND id = $2`, empresa, id, by, motivo); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
