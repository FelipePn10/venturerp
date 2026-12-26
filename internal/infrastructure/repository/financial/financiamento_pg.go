package financial

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

var _ repository.FinanciamentoRepository = (*FinancialRepositoryPG)(nil)

func (r *FinancialRepositoryPG) CriarFinanciamento(ctx context.Context, f *entity.Financiamento, titulos []*entity.ContaPagar) (*entity.Financiamento, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	if len(titulos) != len(f.Parcelas) {
		return nil, fmt.Errorf("financiamento: %d títulos para %d parcelas", len(titulos), len(f.Parcelas))
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx,
		`INSERT INTO financiamentos
			(enterprise_id, numero_contrato, descricao, tipo, sistema, fornecedor_id, credor, conta_bancaria_id, forma_pagamento,
			 data_contratacao, primeiro_vencimento, quantidade_parcelas, valor_financiado, taxa_mensal, valor_parcela,
			 total_juros, total_pagar, plano_contas_principal_id, plano_contas_juros_id, centro_custo_id, status, observacao, criado_por)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)
		 RETURNING id, created_at, updated_at`,
		empresa, f.NumeroContrato, f.Descricao, string(f.Tipo), string(f.Sistema), f.FornecedorID, f.Credor, f.ContaBancariaID, f.FormaPagamento,
		f.DataContratacao, f.PrimeiroVencimento, f.QuantidadeParcelas, f.ValorFinanciado, f.TaxaMensal, f.ValorParcela,
		f.TotalJuros, f.TotalPagar, f.PlanoContasPrincipalID, f.PlanoContasJurosID, f.CentroCustoID, string(f.Status), f.Observacao, f.CriadoPor,
	).Scan(&f.ID, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, errorsuc.NewConflictError(fmt.Sprintf("o contrato %s já está cadastrado nesta empresa", f.NumeroContrato))
		}
		return nil, fmt.Errorf("gravando financiamento: %w", err)
	}

	for i, c := range titulos {
		if i > 0 {
			c.ParcelaPaiID = &titulos[0].ID
		}
		if err = inserirContaPagar(ctx, tx, empresa, c); err != nil {
			return nil, err
		}
		p := &f.Parcelas[i]
		p.ContaPagarID = &c.ID
		if err = tx.QueryRow(ctx,
			`INSERT INTO financiamento_parcelas
				(enterprise_id, financiamento_id, numero, data_vencimento, valor, principal, juros, saldo_devedor, conta_pagar_id)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			empresa, f.ID, p.Numero, p.DataVencimento, p.Valor, p.Principal, p.Juros, p.SaldoDevedor, c.ID,
		).Scan(&p.ID); err != nil {
			return nil, fmt.Errorf("gravando parcela %d do financiamento: %w", p.Numero, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return f, nil
}

const colunasFinanciamento = `f.id, f.numero_contrato, f.descricao, f.tipo, f.sistema, f.fornecedor_id, f.credor, f.conta_bancaria_id, f.forma_pagamento,
	f.data_contratacao, f.primeiro_vencimento, f.quantidade_parcelas, f.valor_financiado, f.taxa_mensal, f.valor_parcela,
	f.total_juros, f.total_pagar, f.plano_contas_principal_id, f.plano_contas_juros_id, f.centro_custo_id, f.status, f.observacao,
	f.criado_por, f.created_at, f.updated_at`

func scanFinanciamento(row pgx.Row, extra ...any) (*entity.Financiamento, error) {
	f := &entity.Financiamento{}
	var tipo, sistema, status string
	dest := []any{&f.ID, &f.NumeroContrato, &f.Descricao, &tipo, &sistema, &f.FornecedorID, &f.Credor, &f.ContaBancariaID, &f.FormaPagamento,
		&f.DataContratacao, &f.PrimeiroVencimento, &f.QuantidadeParcelas, &f.ValorFinanciado, &f.TaxaMensal, &f.ValorParcela,
		&f.TotalJuros, &f.TotalPagar, &f.PlanoContasPrincipalID, &f.PlanoContasJurosID, &f.CentroCustoID, &status, &f.Observacao,
		&f.CriadoPor, &f.CreatedAt, &f.UpdatedAt}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	f.Tipo, f.Sistema, f.Status = entity.FinanciamentoTipo(tipo), entity.SistemaAmortizacao(sistema), entity.FinanciamentoStatus(status)
	return f, nil
}

func (r *FinancialRepositoryPG) ListFinanciamentos(ctx context.Context, filtro repository.FinanciamentoFilter) ([]*entity.Financiamento, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	args := []any{empresa}
	where := []string{"f.enterprise_id = $1"}
	// Status efetivo, o mesmo da resposta (entity.StatusEfetivo, que segue os
	// residuais "/P"): ATIVO e QUITADO saem de contratos ativos e quitados e
	// são filtrados depois de ler as parcelas.
	querStatus := ""
	if filtro.Status != nil && strings.TrimSpace(*filtro.Status) != "" {
		querStatus = strings.ToUpper(strings.TrimSpace(*filtro.Status))
		gravado := []string{querStatus}
		if querStatus == string(entity.FinanciamentoAtivo) || querStatus == string(entity.FinanciamentoQuitado) {
			gravado = []string{string(entity.FinanciamentoAtivo), string(entity.FinanciamentoQuitado)}
		}
		args = append(args, gravado)
		where = append(where, fmt.Sprintf(`f.status = ANY($%d)`, len(args)))
	}
	if filtro.Busca != nil && strings.TrimSpace(*filtro.Busca) != "" {
		args = append(args, "%"+strings.TrimSpace(*filtro.Busca)+"%")
		n := len(args)
		where = append(where, fmt.Sprintf(`(f.numero_contrato ILIKE $%d OR f.descricao ILIKE $%d OR f.credor ILIKE $%d
			OR EXISTS (SELECT 1 FROM suppliers s WHERE s.code = f.fornecedor_id AND s.enterprise_id = f.enterprise_id AND s.name ILIKE $%d))`, n, n, n, n))
	}
	rows, err := r.pool.Query(ctx, `SELECT `+colunasFinanciamento+`
		  FROM financiamentos f
		 WHERE `+strings.Join(where, " AND ")+`
		 ORDER BY f.data_contratacao DESC, f.id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("listando financiamentos: %w", err)
	}
	defer rows.Close()
	var out []*entity.Financiamento
	for rows.Next() {
		f, err := scanFinanciamento(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.anexarParcelas(ctx, empresa, out); err != nil {
		return nil, err
	}
	if querStatus == "" {
		return out, nil
	}
	filtrados := out[:0]
	for _, f := range out {
		if string(f.StatusEfetivo()) == querStatus {
			filtrados = append(filtrados, f)
		}
	}
	return filtrados, nil
}

func (r *FinancialRepositoryPG) GetFinanciamento(ctx context.Context, id int64) (*entity.Financiamento, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	f, err := scanFinanciamento(r.pool.QueryRow(ctx, `SELECT `+colunasFinanciamento+`
		  FROM financiamentos f WHERE f.id = $1 AND f.enterprise_id = $2`, id, empresa))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("financiamento %d não encontrado", id))
	}
	if err != nil {
		return nil, fmt.Errorf("lendo financiamento %d: %w", id, err)
	}
	return f, r.anexarParcelas(ctx, empresa, []*entity.Financiamento{f})
}

// anexarParcelas lê as parcelas com a situação do título — a verdade de "paga"
// é o contas a pagar, não uma cópia no contrato.
func (r *FinancialRepositoryPG) anexarParcelas(ctx context.Context, empresa int64, fs []*entity.Financiamento) error {
	if len(fs) == 0 {
		return nil
	}
	ids := make([]int64, len(fs))
	porID := make(map[int64]*entity.Financiamento, len(fs))
	for i, f := range fs {
		ids[i] = f.ID
		porID[f.ID] = f
	}
	// A parcela é a CADEIA de títulos: o original e os residuais "/P" das
	// baixas parciais (parcela_pai_id; o mesmo campo liga as parcelas à 1ª,
	// por isso título de outra parcela fica fora). Em aberto se algum título da cadeia
	// estiver; pago o que todos pagaram (QA-086).
	rows, err := r.pool.Query(ctx,
		`WITH RECURSIVE cadeia AS (
		     SELECT p.id AS parcela, cp.id, cp.status, cp.valor_pago, cp.valor_adiantamento_abatido, cp.data_pagamento
		       FROM financiamento_parcelas p
		       JOIN contas_pagar cp ON cp.id = p.conta_pagar_id AND cp.enterprise_id = p.enterprise_id
		      WHERE p.enterprise_id = $1 AND p.financiamento_id = ANY($2)
		     UNION ALL
		     SELECT c.parcela, f.id, f.status, f.valor_pago, f.valor_adiantamento_abatido, f.data_pagamento
		       FROM cadeia c JOIN contas_pagar f ON f.parcela_pai_id = c.id AND f.enterprise_id = $1
		      -- parcela_pai_id também liga as parcelas à 1ª: título de parcela não é residual.
		      WHERE NOT EXISTS (SELECT 1 FROM financiamento_parcelas o WHERE o.conta_pagar_id = f.id)
		 ), situacao AS (
		     SELECT parcela,
		            COALESCE((array_agg(status ORDER BY id DESC) FILTER (WHERE status IN ('PENDENTE','APROVADO','VENCIDO')))[1],
		                     (array_agg(status ORDER BY id))[1]) AS status,
		            SUM(COALESCE(valor_pago, 0) + COALESCE(valor_adiantamento_abatido, 0)) AS pago,
		            MAX(data_pagamento) AS data_pagamento
		       FROM cadeia GROUP BY parcela
		 )
		 SELECT p.financiamento_id, p.id, p.numero, p.data_vencimento, p.valor, p.principal, p.juros, p.saldo_devedor,
		        p.conta_pagar_id, s.status, COALESCE(s.pago, 0), s.data_pagamento
		   FROM financiamento_parcelas p
		   LEFT JOIN situacao s ON s.parcela = p.id
		  WHERE p.enterprise_id = $1 AND p.financiamento_id = ANY($2)
		  ORDER BY p.financiamento_id, p.numero`, empresa, ids)
	if err != nil {
		return fmt.Errorf("lendo parcelas do financiamento: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var fid int64
		var p entity.FinanciamentoParcela
		var pago decimal.Decimal
		var dataPag *time.Time
		if err := rows.Scan(&fid, &p.ID, &p.Numero, &p.DataVencimento, &p.Valor, &p.Principal, &p.Juros, &p.SaldoDevedor,
			&p.ContaPagarID, &p.StatusTitulo, &pago, &dataPag); err != nil {
			return err
		}
		p.ValorPago, p.DataPagamento = pago, dataPag
		porID[fid].Parcelas = append(porID[fid].Parcelas, p)
	}
	return rows.Err()
}

func (r *FinancialRepositoryPG) CancelarFinanciamento(ctx context.Context, id int64) (int, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM financiamentos WHERE id = $1 AND enterprise_id = $2 FOR UPDATE`, id, empresa).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errorsuc.NewNotFoundError(fmt.Sprintf("financiamento %d não encontrado", id))
	}
	if err != nil {
		return 0, err
	}
	if status != string(entity.FinanciamentoAtivo) {
		return 0, errorsuc.NewConflictError(fmt.Sprintf("o financiamento %d já está %s", id, strings.ToLower(status)))
	}
	// Os títulos do contrato: os das parcelas e os residuais "/P" delas.
	const titulos = `WITH RECURSIVE cadeia AS (
	        SELECT cp.id FROM financiamento_parcelas p JOIN contas_pagar cp ON cp.id = p.conta_pagar_id AND cp.enterprise_id = p.enterprise_id
	         WHERE p.financiamento_id = $1 AND p.enterprise_id = $2
	        UNION ALL
	        SELECT f.id FROM cadeia c JOIN contas_pagar f ON f.parcela_pai_id = c.id AND f.enterprise_id = $2
	         WHERE NOT EXISTS (SELECT 1 FROM financiamento_parcelas o WHERE o.conta_pagar_id = f.id))`
	// Mesma regra do cancelamento avulso: só título em aberto, sem baixa e sem
	// adiantamento abatido (o adiantamento ficaria aplicado num título cancelado).
	tag, err := tx.Exec(ctx, titulos+`
		UPDATE contas_pagar cp SET status = 'CANCELADO', is_active = false, updated_at = NOW()
		 WHERE cp.id IN (SELECT id FROM cadeia) AND cp.enterprise_id = $2
		   AND cp.status IN ('PENDENTE','APROVADO','VENCIDO') AND COALESCE(cp.valor_pago, 0) = 0
		   AND COALESCE(cp.valor_adiantamento_abatido, 0) = 0`, id, empresa)
	if err != nil {
		return 0, fmt.Errorf("cancelando títulos do financiamento %d: %w", id, err)
	}
	// Sobrou título em aberto (com adiantamento abatido em parte): o contrato
	// não está quitado nem cancelado — antes virava QUITADO com dívida aberta.
	var aberto *string
	if err = tx.QueryRow(ctx, titulos+`
		SELECT MIN(COALESCE(cp.numero_documento, cp.id::text)) FROM contas_pagar cp
		 WHERE cp.id IN (SELECT id FROM cadeia) AND cp.enterprise_id = $2 AND cp.status IN ('PENDENTE','APROVADO','VENCIDO')`, id, empresa).Scan(&aberto); err != nil {
		return 0, err
	}
	if aberto != nil {
		return 0, errorsuc.NewConflictError(fmt.Sprintf("o título %s do financiamento tem baixa ou adiantamento abatido e continua em aberto: quite-o ou estorne o que foi abatido antes de cancelar o contrato", *aberto))
	}
	var comBaixa bool
	if err = tx.QueryRow(ctx, titulos+`
		SELECT EXISTS (SELECT 1 FROM contas_pagar cp WHERE cp.id IN (SELECT id FROM cadeia) AND cp.enterprise_id = $2
		                 AND (cp.valor_pago > 0 OR COALESCE(cp.valor_adiantamento_abatido, 0) > 0))`, id, empresa).Scan(&comBaixa); err != nil {
		return 0, err
	}
	novo := entity.FinanciamentoCancelado
	if comBaixa {
		novo = entity.FinanciamentoQuitado
	}
	if _, err = tx.Exec(ctx, `UPDATE financiamentos SET status = $3, updated_at = NOW() WHERE id = $1 AND enterprise_id = $2`, id, empresa, string(novo)); err != nil {
		return 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (r *FinancialRepositoryPG) FornecedorExiste(ctx context.Context, codigo int64) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var ok bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM suppliers WHERE code = $1 AND enterprise_id = $2 AND is_active)`, codigo, empresa).Scan(&ok)
	return ok, err
}

func (r *FinancialRepositoryPG) ContaBancariaExiste(ctx context.Context, id int64) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var ok bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contas_bancarias WHERE id = $1 AND enterprise_id = $2 AND is_active)`, id, empresa).Scan(&ok)
	return ok, err
}

// NewFinanciamentoRepositoryPG devolve o repositório dos contratos de
// financiamento (o mesmo do contas a pagar, que grava os títulos na mesma transação).
func NewFinanciamentoRepositoryPG(pool *pgxpool.Pool) repository.FinanciamentoRepository {
	return &FinancialRepositoryPG{pool: pool}
}

// FormaPadraoDoFornecedor: a forma de pagamento padrão do fornecedor desta
// empresa (VSUP0500 › Financeiro); vazia quando não tem ou não é da empresa.
func (r *FinancialRepositoryPG) FormaPadraoDoFornecedor(ctx context.Context, codigo int64) (string, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return "", err
	}
	var forma string
	err = r.pool.QueryRow(ctx, `SELECT COALESCE((SELECT default_payment_method FROM suppliers WHERE code = $1 AND enterprise_id = $2), '')`, codigo, empresa).Scan(&forma)
	return forma, err
}
