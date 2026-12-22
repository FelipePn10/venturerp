package employee

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/accounting/contabilizacao"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/pagamento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/journal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// PayrollCandidates lista quem entra na folha da competência: ativo no mês, com
// vínculo pago pela folha, e o líquido da última folha lançada para sugerir.
func (s *Safety) PayrollCandidates(ctx context.Context, competence time.Time) ([]entity.PayrollCandidate, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.code, COALESCE(NULLIF(e.social_name, ''), e.name), COALESCE(e.contract_type, 'CLT'),
		       e.cost_center_id, cc.description,
		       (COALESCE(p.pix_key, '') <> '' OR COALESCE(p.bank_account, '') <> ''), COALESCE(p.cpf, ''),
		       (SELECT l.amount FROM payroll_lines l JOIN payroll_runs r ON r.id = l.run_id AND r.enterprise_id = l.enterprise_id
		         WHERE l.enterprise_id = $1 AND l.employee_id = e.id AND l.kind = 'LIQUIDO' AND r.status = 'LANCADA' AND r.competence < $2
		         ORDER BY r.competence DESC LIMIT 1)
		  FROM employees e
		  LEFT JOIN cost_centers cc ON cc.id = e.cost_center_id
		  LEFT JOIN employee_personal_data p ON p.employee_id = e.id AND p.enterprise_id = e.enterprise_id
		 WHERE e.enterprise_id = $1
		   AND COALESCE(e.contract_type, 'CLT') = ANY($3)
		   AND (e.admission_date IS NULL OR e.admission_date < ($2::date + INTERVAL '1 month'))
		   AND (e.termination_date IS NULL OR e.termination_date >= $2::date)
		   AND (e.situation = 'ACTIVE' OR e.termination_date IS NOT NULL)
		 ORDER BY 3`, empresa, entity.MonthStart(competence), entity.PayrollContracts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.PayrollCandidate{}
	for rows.Next() {
		var c entity.PayrollCandidate
		var ccName *string
		if err := rows.Scan(&c.EmployeeID, &c.EmployeeCode, &c.Name, &c.ContractType, &c.CostCenterID, &ccName, &c.HasBankData, &c.CPF, &c.LastNet); err != nil {
			return nil, err
		}
		if ccName != nil {
			c.CostCenterName = *ccName
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

type pessoaDaFolha struct {
	code       int64
	name       string
	costCenter *int64
	bank       string
}

// PostPayroll grava a folha e gera um título por linha, tudo numa transação:
// folha lançada pela metade deixaria salário sem título.
func (s *Safety) PostPayroll(ctx context.Context, run *entity.PayrollRun) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	ids := []int64{}
	for _, l := range run.Lines {
		if l.EmployeeID != nil {
			ids = append(ids, *l.EmployeeID)
		}
	}
	// Centro de custo e dados de pagamento vêm do cadastro, não da tela.
	pessoas := map[int64]pessoaDaFolha{}
	rows, err := tx.Query(ctx, `
		SELECT e.id, e.code, COALESCE(NULLIF(e.social_name, ''), e.name), e.cost_center_id,
		       concat_ws(' · ',
		         CASE WHEN COALESCE(p.pix_key, '') <> '' THEN 'PIX ' || p.pix_key END,
		         CASE WHEN COALESCE(p.bank_account, '') <> '' THEN
		           concat_ws(' ', 'Banco ' || p.bank_code, 'ag. ' || p.bank_agency, 'conta ' || p.bank_account, p.bank_account_type) END)
		  FROM employees e
		  LEFT JOIN employee_personal_data p ON p.employee_id = e.id AND p.enterprise_id = e.enterprise_id
		 WHERE e.enterprise_id = $1 AND e.id = ANY($2)`, empresa, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var p pessoaDaFolha
		if err := rows.Scan(&id, &p.code, &p.name, &p.costCenter, &p.bank); err != nil {
			rows.Close()
			return err
		}
		pessoas[id] = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range run.Lines {
		l := &run.Lines[i]
		if l.EmployeeID == nil {
			continue
		}
		p, ok := pessoas[*l.EmployeeID]
		if !ok {
			return errorsuc.NewNotFoundError("funcionário da folha não encontrado")
		}
		l.CostCenterID, l.EmployeeCode, l.EmployeeName = p.costCenter, &p.code, p.name
	}

	if err := tx.QueryRow(ctx, `INSERT INTO payroll_runs (enterprise_id, competence, salary_account_id, charges_account_id, notes, created_by, vacation_paid, thirteenth_paid)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8) RETURNING id, created_at`,
		empresa, run.Competence, run.SalaryAccountID, run.ChargesAccountID, run.Notes, run.CreatedBy, run.VacationPaid, run.ThirteenthPaid).Scan(&run.ID, &run.CreatedAt); err != nil {
		return referencia(err, "conta do plano de contas inválida",
			fmt.Sprintf("a folha de %s já foi lançada: cancele-a antes de lançar de novo", run.Competence.Format("01/2006")))
	}
	run.Status = entity.PayrollPosted

	comp := run.Competence.Format("01/2006")
	for i := range run.Lines {
		l := &run.Lines[i]
		doc, obs, conta := fmt.Sprintf("%s %s", rotuloFolha(l), comp), "Folha "+comp, run.ChargesAccountID
		if conta == nil {
			conta = run.SalaryAccountID
		}
		if l.Kind == entity.PayrollNet {
			conta = run.SalaryAccountID
			doc = fmt.Sprintf("FOLHA %s · %d %s", comp, *l.EmployeeCode, l.EmployeeName)
			if b := pessoas[*l.EmployeeID].bank; b != "" {
				obs += " — " + b
			} else {
				obs += " — sem dados bancários no cadastro"
			}
		}
		if l.Barcode != "" {
			obs += " — cód. barras " + l.Barcode
		}
		var rateio []entity.CostCenterShare
		centro := l.CostCenterID
		if l.Kind != entity.PayrollNet {
			centro = nil
		}
		// Rateio precisa da conta do plano; sem conta, a guia fica sem centro.
		if l.Kind != entity.PayrollNet && conta != nil {
			rateio = entity.SplitByCostCenter(l.Amount, run.Lines)
			if len(rateio) == 1 {
				centro = &rateio[0].CostCenterID
			}
		}
		var cp int64
		if err := tx.QueryRow(ctx, `INSERT INTO contas_pagar
				(numero_documento, tipo_documento, data_lancamento, data_emissao, data_vencimento, valor_bruto,
				 desconto, juros, multa, valor_pago, parcela_numero, parcela_total, plano_contas_id, centro_custo_id,
				 status_aprovacao, status, observacao, is_active, criado_por, enterprise_id, codigo_barras)
			VALUES ($1, 'FOLHA', CURRENT_DATE, $2, $3, $4, 0, 0, 0, 0, 1, 1, $5, $6, 'PENDENTE', 'PENDENTE', $7, TRUE, $8, $9, $10)
			RETURNING id`, truncar(doc, 60), run.Competence, l.DueDate, l.Amount, conta, centro, obs, run.CreatedBy, empresa, codigoDaGuia(l.Barcode)).Scan(&cp); err != nil {
			return referencia(err, "conta do plano de contas ou centro de custo de outra empresa", "título repetido")
		}
		if len(rateio) > 1 {
			for _, r := range rateio {
				if _, err := tx.Exec(ctx, `INSERT INTO contas_pagar_rateios (enterprise_id, conta_pagar_id, plano_contas_id, centro_custo_id, valor)
					VALUES ($1, $2, $3, $4, $5)`, empresa, cp, conta, r.CostCenterID, r.Amount); err != nil {
					return fmt.Errorf("gravando o rateio da guia: %w", err)
				}
			}
		}
		l.ContaPagarID = &cp
		if err := tx.QueryRow(ctx, `INSERT INTO payroll_lines (enterprise_id, run_id, kind, employee_id, description, amount, due_date, cost_center_id, conta_pagar_id, barcode)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, NULLIF($10, '')) RETURNING id`,
			empresa, run.ID, l.Kind, l.EmployeeID, l.Description, l.Amount, l.DueDate, l.CostCenterID, cp, l.Barcode).Scan(&l.ID); err != nil {
			return referencia(err, "funcionário de outra empresa", "funcionário repetido na folha")
		}
	}
	// FK (empresa, arquivo): arquivo de outra empresa não entra.
	for _, f := range run.Files {
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_run_files (enterprise_id, run_id, arquivo_id, kind) VALUES ($1, $2, $3, $4)`,
			empresa, run.ID, f.ArquivoID, f.Kind); err != nil {
			return referencia(err, "arquivo da folha não encontrado", "arquivo repetido na folha")
		}
		for _, p := range f.Payslips {
			// FK (empresa, funcionário): pessoa de outra empresa não entra.
			if _, err := tx.Exec(ctx, `INSERT INTO payroll_payslips (enterprise_id, run_id, arquivo_id, employee_id, pages) VALUES ($1, $2, $3, $4, $5)`,
				empresa, run.ID, f.ArquivoID, p.EmployeeID, p.Pages); err != nil {
				return referencia(err, "funcionário do holerite não é desta empresa", "holerite repetido")
			}
		}
	}
	if err := baixarProvisao(ctx, tx, empresa, run); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func rotuloFolha(l *entity.PayrollLine) string {
	switch l.Kind {
	case entity.PayrollFGTS:
		return "FGTS"
	case entity.PayrollINSS:
		return "INSS (DCTFWeb)"
	case entity.PayrollIRRF:
		return "IRRF"
	}
	return strings.ToUpper(l.Description)
}

func truncar(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// PayrollRuns lista as folhas do ano, com total, pessoas e quantos títulos já foram pagos.
func (s *Safety) PayrollRuns(ctx context.Context, year int) ([]entity.PayrollRun, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.competence, r.status, r.salary_account_id, r.charges_account_id, COALESCE(r.notes, ''), r.created_at,
		       COALESCE(SUM(l.amount), 0), COUNT(l.employee_id), COUNT(*) FILTER (WHERE cp.status = 'PAGO')
		  FROM payroll_runs r
		  LEFT JOIN payroll_lines l ON l.run_id = r.id AND l.enterprise_id = r.enterprise_id
		  LEFT JOIN contas_pagar cp ON cp.id = l.conta_pagar_id AND cp.enterprise_id = r.enterprise_id
		 WHERE r.enterprise_id = $1 AND EXTRACT(YEAR FROM r.competence) = $2
		 GROUP BY r.id ORDER BY r.competence DESC, r.id DESC`, empresa, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.PayrollRun{}
	for rows.Next() {
		var r entity.PayrollRun
		if err := rows.Scan(&r.ID, &r.Competence, &r.Status, &r.SalaryAccountID, &r.ChargesAccountID, &r.Notes, &r.CreatedAt,
			&r.Total, &r.People, &r.Paid); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PayrollRun devolve a folha com as linhas e a situação de cada título.
func (s *Safety) PayrollRun(ctx context.Context, id int64) (*entity.PayrollRun, error) {
	run, err := s.payrollRunHeader(ctx, id)
	if err != nil {
		return nil, err
	}
	empresa, _ := tenant.ID(ctx)
	r := &run
	rows, err := s.pool.Query(ctx, `
		SELECT l.id, l.kind, l.employee_id, e.code, COALESCE(NULLIF(e.social_name, ''), e.name, ''), COALESCE(l.description, ''),
		       l.amount, l.due_date, l.cost_center_id, l.conta_pagar_id, COALESCE(cp.status, ''), COALESCE(l.barcode, '')
		  FROM payroll_lines l
		  LEFT JOIN employees e ON e.id = l.employee_id AND e.enterprise_id = l.enterprise_id
		  LEFT JOIN contas_pagar cp ON cp.id = l.conta_pagar_id AND cp.enterprise_id = l.enterprise_id
		 WHERE l.enterprise_id = $1 AND l.run_id = $2
		 ORDER BY (l.kind <> 'LIQUIDO'), 5, l.id`, empresa, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r.Lines = []entity.PayrollLine{}
	for rows.Next() {
		var l entity.PayrollLine
		if err := rows.Scan(&l.ID, &l.Kind, &l.EmployeeID, &l.EmployeeCode, &l.EmployeeName, &l.Description,
			&l.Amount, &l.DueDate, &l.CostCenterID, &l.ContaPagarID, &l.PayableStatus, &l.Barcode); err != nil {
			return nil, err
		}
		r.Lines = append(r.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	files, err := s.pool.Query(ctx, `
		SELECT f.arquivo_id, f.kind, a.nome FROM payroll_run_files f
		  JOIN arquivos a ON a.id = f.arquivo_id AND a.enterprise_id = f.enterprise_id
		 WHERE f.enterprise_id = $1 AND f.run_id = $2 ORDER BY f.kind, a.nome`, empresa, id)
	if err != nil {
		return nil, err
	}
	defer files.Close()
	for files.Next() {
		var f entity.PayrollFile
		if err := files.Scan(&f.ArquivoID, &f.Kind, &f.Name); err != nil {
			return nil, err
		}
		r.Files = append(r.Files, f)
	}
	return r, files.Err()
}

// PayrollHasFile diz se o arquivo está anexado a esta folha da empresa.
func (s *Safety) PayrollHasFile(ctx context.Context, runID int64, file uuid.UUID) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var ok bool
	err = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_run_files WHERE enterprise_id = $1 AND run_id = $2 AND arquivo_id = $3)`,
		empresa, runID, file).Scan(&ok)
	return ok, err
}

func (s *Safety) payrollRunHeader(ctx context.Context, id int64) (entity.PayrollRun, error) {
	var r entity.PayrollRun
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return r, err
	}
	err = s.pool.QueryRow(ctx, `
		SELECT r.id, r.competence, r.status, r.salary_account_id, r.charges_account_id, COALESCE(r.notes, ''), r.created_at, r.vacation_paid, r.thirteenth_paid,
		       COALESCE((SELECT SUM(amount) FROM payroll_lines WHERE run_id = r.id AND enterprise_id = r.enterprise_id), 0)
		  FROM payroll_runs r WHERE r.enterprise_id = $1 AND r.id = $2`, empresa, id).
		Scan(&r.ID, &r.Competence, &r.Status, &r.SalaryAccountID, &r.ChargesAccountID, &r.Notes, &r.CreatedAt, &r.VacationPaid, &r.ThirteenthPaid, &r.Total)
	if err == pgx.ErrNoRows {
		return r, errorsuc.NewNotFoundError("folha não encontrada")
	}
	return r, err
}

// CancelPayroll cancela a folha e os títulos dela. Recusa se algum título já
// teve baixa: aí o estorno é pelo contas a pagar.
func (s *Safety) CancelPayroll(ctx context.Context, id int64, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM payroll_runs WHERE id = $1 AND enterprise_id = $2 FOR UPDATE`, id, empresa).Scan(&status); err != nil {
		if err == pgx.ErrNoRows {
			return errorsuc.NewNotFoundError("folha não encontrada")
		}
		return err
	}
	if status != entity.PayrollPosted {
		return errorsuc.NewConflictError("a folha já está cancelada")
	}
	// Trava os títulos: a baixa que corre junto não pode terminar em título pago e cancelado.
	var pagos int
	if err := tx.QueryRow(ctx, `
		WITH t AS (SELECT cp.status, cp.valor_pago, cp.valor_adiantamento_abatido
		             FROM contas_pagar cp
		            WHERE cp.enterprise_id = $1
		              AND cp.id IN (SELECT conta_pagar_id FROM payroll_lines WHERE enterprise_id = $1 AND run_id = $2)
		              FOR UPDATE)
		SELECT COUNT(*) FROM t WHERE status = 'PAGO' OR valor_pago > 0 OR COALESCE(valor_adiantamento_abatido, 0) > 0`,
		empresa, id).Scan(&pagos); err != nil {
		return err
	}
	// Depois da trava dos títulos: a remessa gerada junto (que trava os mesmos
	// títulos) já gravou os itens quando a trava chega aqui.
	var noBanco int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM payment_remittance_items
		 WHERE enterprise_id = $1 AND status IN ('ENVIADO', 'AGENDADO')
		   AND conta_pagar_id IN (SELECT conta_pagar_id FROM payroll_lines WHERE enterprise_id = $1 AND run_id = $2)`, empresa, id).Scan(&noBanco); err != nil {
		return err
	}
	if noBanco > 0 {
		return errorsuc.NewConflictError(fmt.Sprintf("%d título(s) desta folha estão numa remessa enviada ao banco: cancele a remessa (e o agendamento no banco) antes", noBanco))
	}
	if pagos > 0 {
		return errorsuc.NewConflictError(fmt.Sprintf("%d título(s) desta folha já tiveram baixa: estorne no contas a pagar antes de cancelar", pagos))
	}
	if _, err := tx.Exec(ctx, `UPDATE contas_pagar SET status = 'CANCELADO', is_active = false, updated_at = NOW()
		 WHERE enterprise_id = $1 AND id IN (SELECT conta_pagar_id FROM payroll_lines WHERE enterprise_id = $1 AND run_id = $2)
		   AND status <> 'CANCELADO'`, empresa, id); err != nil {
		return err
	}
	var hoje time.Time
	if err := tx.QueryRow(ctx, `SELECT CURRENT_DATE`).Scan(&hoje); err != nil {
		return err
	}
	if _, err := journal.Estornar(ctx, tx, empresa, contabilizacao.OrigemBaixaProvisao, id, contabilizacao.OrigemBaixaProvisaoEstorno, "BPVE", hoje); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payroll_runs SET status = 'CANCELADA', canceled_by = $3, canceled_at = NOW()
		 WHERE id = $1 AND enterprise_id = $2`, id, empresa, by); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// codigoDaGuia: os 44 dígitos do código de barras da guia, para o pagamento
// pelo banco (migração 542). Linha que não confere fica só na observação.
func codigoDaGuia(linha string) *string {
	if linha == "" {
		return nil
	}
	cb, err := pagamento.CodigoDeBarras(linha)
	if err != nil {
		return nil
	}
	return &cb
}

// Payslips: os holerites da pessoa, da folha mais nova para a mais antiga.
func (s *Safety) Payslips(ctx context.Context, employeeID int64) ([]entity.Payslip, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.run_id, r.competence, r.status, p.pages, p.arquivo_id FROM payroll_payslips p
		  JOIN payroll_runs r ON r.id = p.run_id AND r.enterprise_id = p.enterprise_id
		 WHERE p.enterprise_id = $1 AND p.employee_id = $2 ORDER BY r.competence DESC, p.run_id DESC`, empresa, employeeID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (entity.Payslip, error) {
		p := entity.Payslip{EmployeeID: employeeID}
		err := r.Scan(&p.RunID, &p.Competence, &p.RunStatus, &p.Pages, &p.ArquivoID)
		return p, err
	})
}
