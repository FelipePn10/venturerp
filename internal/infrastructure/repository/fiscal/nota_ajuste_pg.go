package fiscal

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
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// NotaAjustePG: nota de crédito/débito da reforma (finNFe 5 e 6).
type NotaAjustePG struct {
	pool *pgxpool.Pool
}

func NewNotaAjustePG(pool *pgxpool.Pool) *NotaAjustePG { return &NotaAjustePG{pool: pool} }

var _ repository.NotaAjusteRepository = (*NotaAjustePG)(nil)

func (r *NotaAjustePG) AjustadoPorLinha(ctx context.Context, vendaID int64, finalidade int) (map[int64]decimal.Decimal, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT i.fiscal_exit_item_origem_id,
		       -- crédito 01 (multa e juros) não reduz o valor da linha: aparece com zero.
		       SUM(CASE WHEN x.finalidade = 5 AND x.tipo_nota_ajuste = '01' THEN 0 ELSE i.total_price END)
		  FROM fiscal_exit_items i JOIN fiscal_exits x ON x.id = i.fiscal_exit_id
		 WHERE x.enterprise_id = $1 AND x.nota_ajustada_id = $2 AND x.finalidade = $3 AND x.is_active
		   AND x.status <> 'CANCELLED' AND i.fiscal_exit_item_origem_id IS NOT NULL
		 GROUP BY i.fiscal_exit_item_origem_id`, empresa, vendaID, finalidade)
	if err != nil {
		return nil, fmt.Errorf("lendo os ajustes da NF-e %d: %w", vendaID, err)
	}
	defer rows.Close()
	out := map[int64]decimal.Decimal{}
	for rows.Next() {
		var id int64
		var v decimal.Decimal
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}

func (r *NotaAjustePG) DevolvidoPorLinha(ctx context.Context, vendaID int64) (map[int64]decimal.Decimal, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	// Mesma conta do teto (conferirTetoDoCredito).
	rows, err := r.pool.Query(ctx, `
		SELECT it.id, ROUND(it.total_price * SUM(di.quantidade) / it.quantity, 2)
		  FROM fiscal_exit_items it
		  JOIN fiscal_exits x ON x.id = it.fiscal_exit_id AND x.enterprise_id = $1
		  JOIN devolucoes_venda_itens di ON di.fiscal_exit_item_id = it.id
		  JOIN devolucoes_venda dv ON dv.id = di.devolucao_id AND dv.enterprise_id = $1 AND dv.situacao <> 'CANCELADA'
		 WHERE it.fiscal_exit_id = $2 AND it.quantity > 0
		 GROUP BY it.id, it.total_price, it.quantity`, empresa, vendaID)
	if err != nil {
		return nil, fmt.Errorf("lendo as devoluções da NF-e %d: %w", vendaID, err)
	}
	defer rows.Close()
	out := map[int64]decimal.Decimal{}
	for rows.Next() {
		var id int64
		var v decimal.Decimal
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}

func (r *NotaAjustePG) GravarNotaDeAjuste(ctx context.Context, nota *entity.FiscalExit, itens []*entity.FiscalExitItem) (*entity.FiscalExit, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := conferirTetoDoCredito(ctx, tx, nota, itens); err != nil {
		return nil, err
	}
	fis := NewFiscalRepositoryTx(tx)
	if nota.NumeroNF, err = fis.GetNextNFNumber(ctx); err != nil {
		return nil, err
	}
	criada, err := fis.CreateExit(ctx, nota)
	if err != nil {
		return nil, err
	}
	for _, it := range itens {
		it.FiscalExitID = criada.ID
		linha, err := fis.CreateExitItem(ctx, it)
		if err != nil {
			return nil, err
		}
		if it.ClassTribIBSCBS != nil {
			if _, err := tx.Exec(ctx, `UPDATE fiscal_exit_items SET ibscbs_cclass_trib = $1 WHERE id = $2 AND fiscal_exit_id = $3`,
				*it.ClassTribIBSCBS, linha.ID, criada.ID); err != nil {
				return nil, fmt.Errorf("gravando o cClassTrib da linha %d: %w", it.Sequence, err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return criada, nil
}

func (r *NotaAjustePG) AbaterNotaDeCredito(ctx context.Context, notaID int64, data time.Time, por uuid.UUID) (entity.AbatimentoDaNota, error) {
	var res entity.AbatimentoDaNota
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return res, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(ctx)
	// A trava da nota serializa duas autorizações ao mesmo tempo (transmitir e consultar).
	var vendaID int64
	var numero int64
	var cliente *int64
	var total decimal.Decimal
	err = tx.QueryRow(ctx, `
		SELECT x.nota_ajustada_id, x.numero_nf, v.customer_code, x.valor_total + COALESCE(x.valor_ibs,0) + COALESCE(x.valor_cbs,0)
		  FROM fiscal_exits x JOIN fiscal_exits v ON v.id = x.nota_ajustada_id AND v.enterprise_id = x.enterprise_id
		 WHERE x.id = $1 AND x.enterprise_id = $2 AND x.finalidade = $3 AND x.status = 'AUTHORIZED'
		 FOR UPDATE OF x`, notaID, empresa, entity.FinalidadeNotaCredito).Scan(&vendaID, &numero, &cliente, &total)
	if errors.Is(err, pgx.ErrNoRows) {
		return res, errorsuc.NewNotFoundError(fmt.Sprintf("nota de crédito autorizada %d não encontrada", notaID))
	}
	if err != nil {
		return res, fmt.Errorf("lendo a nota de crédito %d: %w", notaID, err)
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fiscal_return_settlements WHERE enterprise_id = $1 AND fiscal_exit_id = $2 AND estornado_em IS NULL)`,
		empresa, notaID).Scan(&res.JaFeito); err != nil {
		return res, err
	}
	if res.JaFeito {
		return res, nil
	}

	rows, err := tx.Query(ctx, `SELECT id, valor_bruto - COALESCE(desconto,0) - COALESCE(valor_recebido,0)
		  FROM contas_receber WHERE enterprise_id = $1 AND fiscal_exit_id = $2 AND is_active AND status IN ('PENDENTE','APROVADO','VENCIDO')
		 ORDER BY data_vencimento DESC, id DESC FOR UPDATE`, empresa, vendaID)
	if err != nil {
		return res, err
	}
	type aberto struct {
		id    int64
		saldo decimal.Decimal
	}
	var abertos []aberto
	for rows.Next() {
		var a aberto
		if err := rows.Scan(&a.id, &a.saldo); err != nil {
			rows.Close()
			return res, err
		}
		if a.saldo.IsPositive() {
			abertos = append(abertos, a)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	// O desconto sai da última parcela para a primeira, como na devolução.
	restante := total.Round(2)
	for _, a := range abertos {
		if !restante.IsPositive() {
			break
		}
		v := decimal.Min(restante, a.saldo)
		quita := v.Equal(a.saldo)
		if _, err := tx.Exec(ctx, `UPDATE contas_receber SET desconto = COALESCE(desconto,0) + $3,
				status = CASE WHEN $4 THEN 'RECEBIDO' ELSE status END,
				data_recebimento = CASE WHEN $4 THEN $5::date ELSE data_recebimento END, updated_at = NOW()
			  WHERE id = $1 AND enterprise_id = $2`, a.id, empresa, v, quita, data); err != nil {
			return res, fmt.Errorf("abatendo o título %d: %w", a.id, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fiscal_return_settlements (enterprise_id, fiscal_exit_id, conta_receber_id, valor, quitou_titulo)
			VALUES ($1, $2, $3, $4, $5)`, empresa, notaID, a.id, v, quita); err != nil {
			return res, err
		}
		restante = restante.Sub(v)
		res.Abatido = res.Abatido.Add(v)
	}
	// A venda já recebida: o crédito fica com o cliente.
	if restante.IsPositive() {
		if cliente == nil {
			return res, errorsuc.NewValidationError("a venda não tem cliente para receber o crédito da nota de crédito")
		}
		var adiantamento int64
		if err := tx.QueryRow(ctx, `INSERT INTO adiantamentos (tipo, parceiro_id, numero_documento, data_adiantamento, valor_original, valor_utilizado, status, descricao, is_active, created_by, enterprise_id)
			VALUES ('RECEBER', $1, $2, $3::date, $4, 0, 'ABERTO', $5, TRUE, $6, $7) RETURNING id`, *cliente, fmt.Sprintf("NC-%d", numero), data, restante,
			fmt.Sprintf("crédito da nota de crédito %d", numero), por, empresa).Scan(&adiantamento); err != nil {
			return res, fmt.Errorf("gerando o crédito do cliente: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fiscal_return_settlements (enterprise_id, fiscal_exit_id, adiantamento_id, valor) VALUES ($1, $2, $3, $4)`,
			empresa, notaID, adiantamento, restante); err != nil {
			return res, err
		}
		res.CreditoCliente, res.AdiantamentoID = restante, &adiantamento
	}
	return res, tx.Commit(ctx)
}

func (r *NotaAjustePG) TemAbatimento(ctx context.Context, notaID int64) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var tem bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fiscal_return_settlements WHERE enterprise_id = $1 AND fiscal_exit_id = $2 AND estornado_em IS NULL)`,
		empresa, notaID).Scan(&tem)
	return tem, err
}

// conferirTetoDoCredito trava a venda (a mesma trava da devolução de venda) e
// confere, já dentro da transação, que o crédito de cada linha cabe no que
// resta dela: o valor da linha menos a parte devolvida (proporcional à
// quantidade) e menos os créditos que não foram cancelados.
func conferirTetoDoCredito(ctx context.Context, tx pgx.Tx, nota *entity.FiscalExit, itens []*entity.FiscalExitItem) error {
	if nota.NotaAjustadaID == nil {
		return errorsuc.NewValidationError("nota de ajuste sem a NF-e de venda referenciada")
	}
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var achou int64
	err = tx.QueryRow(ctx, `SELECT id FROM fiscal_exits WHERE id = $1 AND enterprise_id = $2 FOR UPDATE`, *nota.NotaAjustadaID, empresa).Scan(&achou)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError(fmt.Sprintf("NF-e de venda %d não encontrada", *nota.NotaAjustadaID))
	}
	if err != nil {
		return err
	}
	if nota.Finalidade != entity.FinalidadeNotaCredito || (nota.TipoNotaAjuste != nil && *nota.TipoNotaAjuste == "01") {
		return nil // débito e crédito de multa e juros não têm teto
	}
	pedido := map[int64]decimal.Decimal{}
	for _, it := range itens {
		if it.FiscalExitItemOrigemID != nil {
			pedido[*it.FiscalExitItemOrigemID] = pedido[*it.FiscalExitItemOrigemID].Add(it.TotalPrice)
		}
	}
	for linha, valor := range pedido {
		var resta decimal.Decimal
		var seq int
		err := tx.QueryRow(ctx, `
			SELECT it.sequence,
			       it.total_price
			       - CASE WHEN it.quantity > 0 THEN ROUND(it.total_price * COALESCE((SELECT SUM(di.quantidade) FROM devolucoes_venda_itens di
			             JOIN devolucoes_venda dv ON dv.id = di.devolucao_id
			            WHERE di.fiscal_exit_item_id = it.id AND dv.enterprise_id = $3 AND dv.situacao <> 'CANCELADA'), 0) / it.quantity, 2) ELSE 0 END
			       - COALESCE((SELECT SUM(c.total_price) FROM fiscal_exit_items c JOIN fiscal_exits x ON x.id = c.fiscal_exit_id
			            WHERE c.fiscal_exit_item_origem_id = it.id AND x.enterprise_id = $3 AND x.finalidade = $4 AND x.is_active AND x.status <> 'CANCELLED'
			              AND COALESCE(x.tipo_nota_ajuste, '') <> '01'), 0)
			  FROM fiscal_exit_items it WHERE it.id = $1 AND it.fiscal_exit_id = $2`,
			linha, *nota.NotaAjustadaID, empresa, entity.FinalidadeNotaCredito).Scan(&seq, &resta)
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewValidationError(fmt.Sprintf("a linha %d não é da NF-e de venda", linha))
		}
		if err != nil {
			return fmt.Errorf("conferindo o teto do crédito da linha %d: %w", linha, err)
		}
		if valor.GreaterThan(resta) {
			return errorsuc.NewValidationError(fmt.Sprintf("linha %d: o crédito de %s passa do que resta da linha (%s, já descontados devoluções e créditos anteriores)",
				seq, emReais(valor), emReais(decimal.Max(resta, decimal.Zero))))
		}
	}
	return nil
}

func emReais(v decimal.Decimal) string {
	return "R$ " + strings.Replace(v.StringFixed(2), ".", ",", 1)
}
