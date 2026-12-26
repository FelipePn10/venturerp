package recuperacao

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	dom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// TratarRecusa grava o tratamento da reclamação recusada (ver migração 582).
func (p *PG) TratarRecusa(ctx context.Context, id int64, t dom.Tratamento, hoje time.Time) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var r dom.Reclamacao
	var resposta *string
	err = tx.QueryRow(ctx, `SELECT situacao, desfecho, contestacoes, origem, resposta, valor_reclamado, valor_recuperado, numero, motivo, purchase_order_code, supplier_code
		  FROM recuperacoes_fornecedor WHERE enterprise_id=$1 AND id=$2 FOR UPDATE`, empresa, id).
		Scan(&r.Situacao, &r.Desfecho, &r.Contestacoes, &r.Origem, &resposta, &r.ValorReclamado, &r.ValorRecuperado, &r.Numero, &r.Motivo, &r.PedidoCompra, &r.SupplierCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError(fmt.Sprintf("reclamação ao fornecedor %d", id))
	}
	if err != nil {
		return err
	}
	// Os tipos das divergências que a reclamação cobra hoje (vínculo ativo):
	// a transportadora só responde por avaria e falta.
	tipos, err := tx.Query(ctx, `SELECT d.divergence_type FROM recuperacao_divergencias x
		  JOIN receiving_divergences d ON d.id = x.divergence_id
		 WHERE x.recuperacao_id = $1 AND x.ativa`, id)
	if err != nil {
		return err
	}
	for tipos.Next() {
		var d dom.DivergenciaReclamada
		if err := tipos.Scan(&d.Tipo); err != nil {
			tipos.Close()
			return err
		}
		r.Divergencias = append(r.Divergencias, d)
	}
	tipos.Close()
	if err := tipos.Err(); err != nil {
		return err
	}
	if err := t.Conferir(r, hoje); err != nil {
		return err
	}
	perda := r.ValorReclamado.Sub(r.ValorRecuperado)
	if perda.IsNegative() {
		perda = decimal.Zero
	}
	var causa *string
	if t.Causa != "" {
		causa = &t.Causa
	}
	var valor *decimal.Decimal
	var gerada *int64

	// As divergências da reclamação (vínculo ativo).
	const daReclamacao = `id IN (SELECT divergence_id FROM recuperacao_divergencias WHERE recuperacao_id = $1 AND ativa)`

	switch t.Tipo {
	case dom.Contestacao:
		if _, err := tx.Exec(ctx, `UPDATE recuperacoes_fornecedor SET situacao='RECLAMADA', resposta=NULL, enviada_em=NULL, prazo_resposta=$3::date,
			     contestacoes = contestacoes + 1, updated_by=$4, updated_at=NOW()
			  WHERE enterprise_id=$1 AND id=$2`, empresa, id, *t.Prazo, t.Por); err != nil {
			return fmt.Errorf("reabrindo a reclamação contestada: %w", err)
		}
	case dom.FornecedorComRazao:
		// O erro foi nosso: dispensada e fora do IQF. A devolução já feita fica.
		if _, err := tx.Exec(ctx, `UPDATE receiving_divergences SET affects_supplier_score = FALSE,
			     resolution = CASE WHEN resolution IN ('PENDING', 'SUPPLIER_DEBIT', 'ACCEPTED') THEN 'WAIVED' ELSE resolution END,
			     resolved_at = COALESCE(resolved_at, NOW())
			  WHERE `+daReclamacao, id); err != nil {
			return fmt.Errorf("dispensando as divergências: %w", err)
		}
	case dom.PerdaAssumida:
		valor = &perda
		if _, err := tx.Exec(ctx, `UPDATE receiving_divergences SET resolution = 'ACCEPTED', resolved_at = NOW()
			  WHERE resolution = 'PENDING' AND `+daReclamacao, id); err != nil {
			return fmt.Errorf("aceitando as divergências: %w", err)
		}
	case dom.Transportadora:
		valor = &perda
		var fornecedorDoFrete int64
		err := tx.QueryRow(ctx, `SELECT supplier_code FROM shipping_carriers WHERE enterprise_id=$1 AND id=$2 AND is_active`, empresa, *t.TransportadoraID).Scan(&fornecedorDoFrete)
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError(fmt.Sprintf("transportadora %d", *t.TransportadoraID))
		}
		if err != nil {
			return err
		}
		if err := dom.ConferirTransportadora(r, fornecedorDoFrete); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('recuperacoes_fornecedor'), $1::int)`, empresa); err != nil {
			return err
		}
		motivo := fmt.Sprintf("Avaria no transporte — reclamação %d recusada pelo fornecedor. %s", r.Numero, t.Texto)
		// Sem o pedido: o ressarcimento da transportadora não abate o título do
		// fornecedor do material — vira crédito a receber dela.
		var novo int64
		if err := tx.QueryRow(ctx, `INSERT INTO recuperacoes_fornecedor (enterprise_id, numero, supplier_code, motivo, valor_reclamado, created_by, updated_by,
			     origem, exigencia, prazo_resposta, origem_recuperacao_id, shipping_carrier_id)
			 VALUES ($1, (SELECT COALESCE(MAX(numero),0)+1 FROM recuperacoes_fornecedor WHERE enterprise_id=$1), $2, $3, $4, $5, $5,
			     'TRANSPORTE', 'RESSARCIMENTO', $6::date, $7, $8)
			 RETURNING id`, empresa, fornecedorDoFrete, motivo, perda.Round(2), t.Por, *t.Prazo, id, *t.TransportadoraID).Scan(&novo); err != nil {
			return traduzir(err, "abrindo a reclamação da transportadora")
		}
		gerada = &novo
		rows, err := tx.Query(ctx, `UPDATE recuperacao_divergencias SET ativa = FALSE WHERE recuperacao_id = $1 AND ativa RETURNING divergence_id`, id)
		if err != nil {
			return err
		}
		var divs []int64
		for rows.Next() {
			var d int64
			if err := rows.Scan(&d); err != nil {
				rows.Close()
				return err
			}
			divs = append(divs, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, d := range divs {
			if _, err := tx.Exec(ctx, `INSERT INTO recuperacao_divergencias (recuperacao_id, divergence_id) VALUES ($1, $2)`, novo, d); err != nil {
				return traduzir(err, fmt.Sprintf("passando a divergência %d para a transportadora", d))
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE receiving_divergences SET affects_supplier_score = FALSE WHERE id = ANY($1)`, divs); err != nil {
			return err
		}
	}
	if t.Tipo != dom.Contestacao {
		if _, err := tx.Exec(ctx, `UPDATE recuperacoes_fornecedor SET desfecho=$3, updated_by=$4, updated_at=NOW() WHERE enterprise_id=$1 AND id=$2`,
			empresa, id, t.Tipo, t.Por); err != nil {
			return fmt.Errorf("gravando o desfecho: %w", err)
		}
	}
	var prazo *time.Time
	if t.Tipo == dom.Contestacao {
		prazo = t.Prazo
	}
	if _, err := tx.Exec(ctx, `INSERT INTO recuperacao_tratativas (enterprise_id, recuperacao_id, tipo, causa, texto, resposta_anterior, prazo, valor, reclamacao_gerada_id, created_by)
		 VALUES ($1,$2,$3,$4,$5,$6,$7::date,$8,$9,$10)`, empresa, id, t.Tipo, causa, t.Texto, resposta, prazo, valor, gerada, t.Por); err != nil {
		return fmt.Errorf("registrando o tratamento: %w", err)
	}
	return tx.Commit(ctx)
}

func (p *PG) tratativas(ctx context.Context, empresa, id int64) ([]dom.Tratativa, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, tipo, causa, texto, resposta_anterior, prazo, valor, reclamacao_gerada_id, created_at
		  FROM recuperacao_tratativas WHERE enterprise_id=$1 AND recuperacao_id=$2 ORDER BY created_at, id`, empresa, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dom.Tratativa{}
	for rows.Next() {
		var x dom.Tratativa
		if err := rows.Scan(&x.ID, &x.Tipo, &x.Causa, &x.Texto, &x.RespostaAnterior, &x.Prazo, &x.Valor, &x.ReclamacaoGerada, &x.Em); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// transportadoraSugerida: a do aviso de recebimento das divergências.
func (p *PG) transportadoraSugerida(ctx context.Context, empresa, id int64) (*int64, error) {
	var c *int64
	err := p.pool.QueryRow(ctx, `SELECT n.shipping_carrier_id
		  FROM recuperacao_divergencias rd
		  JOIN receiving_divergences d ON d.id = rd.divergence_id
		  JOIN receiving_notices n ON n.id = d.notice_id AND n.enterprise_code = d.enterprise_code
		  JOIN enterprise e ON e.code = n.enterprise_code AND e.id = $1
		  JOIN shipping_carriers sc ON sc.id = n.shipping_carrier_id AND sc.enterprise_id = $1
		 WHERE rd.recuperacao_id = $2 AND n.shipping_carrier_id IS NOT NULL
		 ORDER BY d.id LIMIT 1`, empresa, id).Scan(&c)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return c, err
}
