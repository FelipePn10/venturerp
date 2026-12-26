package fiscal

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
)

// cobrirReclamacoes liga a devolução de compra às reclamações ao fornecedor
// que cobram o mesmo material (avaria e reprovado na inspeção da mesma linha
// do pedido), para o fornecedor ressarcir uma vez só:
//
//   - reclamação aberta: a devolução cobre a quantidade (trilha DEVOLUCAO) e,
//     cobrindo o reclamado inteiro, a quita com a forma DEVOLUCAO — o
//     financeiro fica com o abatimento da própria devolução;
//   - reclamação já ressarcida em dinheiro: a devolução do mesmo material não
//     abate de novo (trilha DESCONTADO_NA_DEVOLUCAO); o valor que ela deixa de
//     abater volta como "descontar".
//
// A quantidade devolvida (unidade de estoque) vai para a unidade do pedido
// pelo fator da linha; cada reclamação vale pelo preço do pedido. As
// reclamações mais antigas são cobertas primeiro.
func cobrirReclamacoes(ctx context.Context, tx pgx.Tx, empresa int64, e repository.EfetivacaoDevolucao) (decimal.Decimal, error) {
	descontar := decimal.Zero
	quitar := map[int64]bool{}
	for _, s := range e.Saidas {
		if !s.Quantidade.IsPositive() {
			continue
		}
		var linha *int64
		var fator, preco decimal.Decimal
		err := tx.QueryRow(ctx, `
			SELECT poi.code,
			       CASE WHEN COALESCE(poi.internal_qty,0) > 0 AND poi.requested_qty > 0 THEN poi.internal_qty / poi.requested_qty ELSE 1 END,
			       poi.unit_price
			  FROM fiscal_entry_items fi
			  JOIN fiscal_entries fe ON fe.id = fi.fiscal_entry_id AND fe.enterprise_id = $1
			  JOIN purchase_order_items poi ON poi.code = fi.purchase_order_item_code
			  JOIN purchase_orders po ON po.code = poi.purchase_order_code AND po.enterprise_code = (SELECT code FROM enterprise WHERE id = $1)
			 WHERE fi.id = $2`, empresa, s.FiscalEntryItemID).Scan(&linha, &fator, &preco)
		if err == pgx.ErrNoRows || linha == nil {
			continue // linha da nota sem pedido: não há reclamação do recebimento a cobrir
		}
		if err != nil {
			return decimal.Zero, fmt.Errorf("lendo a linha do pedido da devolução: %w", err)
		}
		sobra := s.Quantidade.Div(fator).Round(6)
		// Trava as reclamações da linha (a devolução e o ressarcimento não correm juntos).
		if _, err := tx.Exec(ctx, `SELECT r.id FROM recuperacoes_fornecedor r
			WHERE r.enterprise_id = $1 AND EXISTS (SELECT 1 FROM recuperacao_divergencias rd JOIN receiving_divergences d ON d.id = rd.divergence_id
			      WHERE rd.recuperacao_id = r.id AND d.purchase_order_item_code = $2)
			ORDER BY r.id FOR UPDATE`, empresa, *linha); err != nil {
			return decimal.Zero, err
		}
		// O que cada reclamação desta linha ainda tem a cobrir pela devolução.
		rows, err := tx.Query(ctx, `
			WITH reclamado AS (
			  SELECT r.id, r.situacao, r.valor_recuperado, SUM(d.actual_qty) AS qtd
			    FROM recuperacoes_fornecedor r
			    JOIN recuperacao_divergencias rd ON rd.recuperacao_id = r.id
			    JOIN receiving_divergences d ON d.id = rd.divergence_id
			   WHERE r.enterprise_id = $1 AND r.origem IN ('DOCA', 'INSPECAO')
			     AND d.purchase_order_item_code = $2 AND d.divergence_type IN ('DAMAGE', 'QUALITY')
			     AND (r.situacao IN ('RECLAMADA', 'ACEITA')
			          OR (r.situacao = 'RECUPERADA' AND r.forma IN ('NOTA_CREDITO', 'DEBITO', 'DESCONTO')))
			   GROUP BY r.id, r.situacao, r.valor_recuperado
			)
			SELECT rc.id, rc.situacao, rc.qtd - COALESCE((SELECT SUM(ab.quantidade) FROM recuperacao_abatimentos ab
			         WHERE ab.recuperacao_id = rc.id AND ab.purchase_order_item_code = $2 AND ab.estornado_em IS NULL
			           AND ab.tipo IN ('DEVOLUCAO', 'DESCONTADO_NA_DEVOLUCAO')), 0),
			       -- Dinheiro já ressarcido e ainda não descontado de devolução.
			       rc.valor_recuperado - COALESCE((SELECT SUM(ab.valor) FROM recuperacao_abatimentos ab
			         WHERE ab.recuperacao_id = rc.id AND ab.estornado_em IS NULL AND ab.tipo IN ('DEVOLUCAO', 'DESCONTADO_NA_DEVOLUCAO')), 0)
			  FROM reclamado rc
			 ORDER BY rc.id`, empresa, *linha)
		if err != nil {
			return decimal.Zero, fmt.Errorf("lendo as reclamações da linha %d: %w", *linha, err)
		}
		type rec struct {
			id              int64
			situacao        string
			falta, dinheiro decimal.Decimal
		}
		var rs []rec
		for rows.Next() {
			var r rec
			if err := rows.Scan(&r.id, &r.situacao, &r.falta, &r.dinheiro); err != nil {
				rows.Close()
				return decimal.Zero, err
			}
			if r.falta.IsPositive() {
				rs = append(rs, r)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return decimal.Zero, err
		}
		for _, r := range rs {
			if !sobra.IsPositive() {
				break
			}
			q := decimal.Min(sobra, r.falta)
			valor := q.Mul(preco).Round(2)
			tipo := "DEVOLUCAO"
			if r.situacao == "RECUPERADA" {
				// Já ressarcida em dinheiro: a devolução deixa de abater esse valor.
				valor = decimal.Min(valor, decimal.Max(r.dinheiro, decimal.Zero))
				tipo = "DESCONTADO_NA_DEVOLUCAO"
				descontar = descontar.Add(valor)
			} else {
				quitar[r.id] = true
			}
			sobra = sobra.Sub(q)
			if !valor.IsPositive() {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO recuperacao_abatimentos
				(enterprise_id, recuperacao_id, tipo, fiscal_exit_id, purchase_order_item_code, quantidade, valor, situacao_anterior)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, empresa, r.id, tipo, e.ExitID, *linha, q, valor, r.situacao); err != nil {
				return decimal.Zero, fmt.Errorf("registrando a devolução na reclamação: %w", err)
			}
		}
	}
	// A reclamação aberta que a devolução cobriu inteira fica quitada.
	for id := range quitar {
		if _, err := tx.Exec(ctx, `
			UPDATE recuperacoes_fornecedor r
			   SET situacao = 'RECUPERADA', forma = 'DEVOLUCAO', valor_recuperado = r.valor_reclamado,
			       documento = COALESCE(r.documento, 'NF-e de devolução ' || $3::bigint::text), recuperado_em = $4::date, updated_at = NOW()
			 WHERE r.enterprise_id = $1 AND r.id = $2 AND r.situacao IN ('RECLAMADA', 'ACEITA')
			   AND (SELECT COALESCE(SUM(ab.valor),0) FROM recuperacao_abatimentos ab
			         WHERE ab.recuperacao_id = r.id AND ab.tipo = 'DEVOLUCAO' AND ab.estornado_em IS NULL) >= r.valor_reclamado`,
			empresa, id, e.NumeroNF, e.Data); err != nil {
			return decimal.Zero, fmt.Errorf("quitando a reclamação pela devolução: %w", err)
		}
	}
	return descontar.Round(2), nil
}

// estornarCoberturas desfaz a ligação da devolução com as reclamações: a
// reclamação que ela quitou volta para a situação anterior.
func estornarCoberturas(ctx context.Context, tx pgx.Tx, empresa, exitID int64) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT recuperacao_id, situacao_anterior FROM recuperacao_abatimentos
		WHERE enterprise_id=$1 AND fiscal_exit_id=$2 AND tipo='DEVOLUCAO' AND estornado_em IS NULL`, empresa, exitID)
	if err != nil {
		return err
	}
	type volta struct {
		id       int64
		situacao string
	}
	var vs []volta
	for rows.Next() {
		var v volta
		if err := rows.Scan(&v.id, &v.situacao); err != nil {
			rows.Close()
			return err
		}
		vs = append(vs, v)
	}
	rows.Close()
	if _, err := tx.Exec(ctx, `UPDATE recuperacao_abatimentos SET estornado_em = NOW()
		WHERE enterprise_id=$1 AND fiscal_exit_id=$2 AND estornado_em IS NULL`, empresa, exitID); err != nil {
		return err
	}
	for _, v := range vs {
		if _, err := tx.Exec(ctx, `UPDATE recuperacoes_fornecedor
			   SET situacao = $3, forma = NULL, valor_recuperado = 0, documento = NULL, recuperado_em = NULL, updated_at = NOW()
			 WHERE enterprise_id = $1 AND id = $2 AND situacao = 'RECUPERADA' AND forma = 'DEVOLUCAO'`, empresa, v.id, v.situacao); err != nil {
			return fmt.Errorf("reabrindo a reclamação %d: %w", v.id, err)
		}
	}
	return nil
}

// checarCoberturas: a devolução que cobriu parte de uma reclamação depois
// ressarcida em dinheiro não pode ser cancelada — o ressarcimento contou com ela.
func (r *FiscalRepositoryPG) checarCoberturas(ctx context.Context, empresa, exitID int64) error {
	var numero *int64
	err := r.db.QueryRow(ctx, `SELECT MIN(rf.numero) FROM recuperacao_abatimentos ab
		JOIN recuperacoes_fornecedor rf ON rf.id = ab.recuperacao_id AND rf.enterprise_id = ab.enterprise_id
		WHERE ab.enterprise_id=$1 AND ab.fiscal_exit_id=$2 AND ab.tipo='DEVOLUCAO' AND ab.estornado_em IS NULL
		  AND rf.situacao = 'RECUPERADA' AND rf.forma <> 'DEVOLUCAO'`, empresa, exitID).Scan(&numero)
	if err != nil {
		return err
	}
	if numero != nil {
		return errorsuc.NewValidationError(fmt.Sprintf(
			"a reclamação ao fornecedor %d foi ressarcida contando com esta devolução: cancelar a devolução deixaria o fornecedor devendo sem cobrança", *numero))
	}
	return nil
}
