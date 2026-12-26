// Package recuperacao grava as reclamações de custo de garantia ao fornecedor
// e a ligação do chamado com a CAPA da qualidade, sempre da empresa da sessão.
package recuperacao

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	dom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

type PG struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *PG { return &PG{pool: pool} }

const colunas = `r.id, r.numero, r.supplier_code, COALESCE(NULLIF(s.name, ''), s.trade_name, ''), r.os_id, o.numero, r.call_code, c.call_number, r.item_code, COALESCE(NULLIF(i.name,''), i.pdm_description_technique, ''),
	r.capa_id, r.motivo, r.valor_reclamado, r.valor_recuperado, r.situacao, r.forma, r.documento, r.resposta, r.recuperado_em, r.created_at, r.updated_at,
	r.origem, r.purchase_order_code, po.order_number, r.exigencia, r.prazo_resposta, r.enviada_em,
	(r.situacao = 'RECLAMADA' AND r.prazo_resposta IS NOT NULL AND r.prazo_resposta < CURRENT_DATE),
	r.desfecho, r.contestacoes, r.origem_recuperacao_id, ro.numero, r.shipping_carrier_id`

const de = ` FROM recuperacoes_fornecedor r
	LEFT JOIN suppliers s ON s.code = r.supplier_code AND s.enterprise_id = r.enterprise_id
	LEFT JOIN ordens_servico o ON o.id = r.os_id AND o.enterprise_id = r.enterprise_id
	LEFT JOIN technical_assistance_calls c ON c.code = r.call_code
	LEFT JOIN items i ON i.code = r.item_code AND i.enterprise_id = r.enterprise_id
	LEFT JOIN purchase_orders po ON po.code = r.purchase_order_code
	LEFT JOIN recuperacoes_fornecedor ro ON ro.id = r.origem_recuperacao_id AND ro.enterprise_id = r.enterprise_id`

func scan(row pgx.Row) (*dom.Reclamacao, error) {
	var r dom.Reclamacao
	err := row.Scan(&r.ID, &r.Numero, &r.SupplierCode, &r.FornecedorNome, &r.OSID, &r.OSNumero, &r.CallCode, &r.CallNumero, &r.ItemCode, &r.ItemNome,
		&r.CapaID, &r.Motivo, &r.ValorReclamado, &r.ValorRecuperado, &r.Situacao, &r.Forma, &r.Documento, &r.Resposta, &r.RecuperadoEm, &r.CreatedAt, &r.UpdatedAt,
		&r.Origem, &r.PedidoCompra, &r.PedidoNumero, &r.Exigencia, &r.PrazoResposta, &r.EnviadaEm, &r.Vencida,
		&r.Desfecho, &r.Contestacoes, &r.OrigemRecuperacaoID, &r.OrigemNumero, &r.TransportadoraID)
	return &r, err
}

func existe(ctx context.Context, tx pgx.Tx, sql string, args ...any) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(`+sql+`)`, args...).Scan(&ok)
	return ok, err
}

func (p *PG) Abrir(ctx context.Context, r *dom.Reclamacao, por *uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if ok, err := existe(ctx, tx, `SELECT 1 FROM suppliers WHERE code=$1 AND enterprise_id=$2`, r.SupplierCode, empresa); err != nil {
		return err
	} else if !ok {
		return errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d", r.SupplierCode))
	}
	if r.OSID != nil {
		// A OS dá o chamado, o item (se não veio) e a CAPA do chamado.
		var call, item *int64
		var situacaoOS string
		err := tx.QueryRow(ctx, `SELECT o.call_code, o.item_code, o.situacao FROM ordens_servico o WHERE o.enterprise_id=$1 AND o.id=$2`, empresa, *r.OSID).Scan(&call, &item, &situacaoOS)
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError(fmt.Sprintf("ordem de serviço %d", *r.OSID))
		}
		if err != nil {
			return err
		}
		if situacaoOS != "CONCLUIDA" && situacaoOS != "FATURADA" {
			return errorsuc.NewValidationError("só a ordem de serviço concluída gera reclamação ao fornecedor: conclua a OS antes")
		}
		r.CallCode = call
		if r.ItemCode == nil {
			r.ItemCode = item
		}
	}
	if r.CallCode != nil {
		err := tx.QueryRow(ctx, `SELECT c.capa_id FROM technical_assistance_calls c WHERE c.code=$2 AND c.enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
			empresa, *r.CallCode).Scan(&r.CapaID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError(fmt.Sprintf("chamado %d", *r.CallCode))
		}
		if err != nil {
			return err
		}
	}
	if r.ItemCode != nil {
		if ok, err := existe(ctx, tx, `SELECT 1 FROM items WHERE code=$1 AND enterprise_id=$2`, *r.ItemCode, empresa); err != nil {
			return err
		} else if !ok {
			return errorsuc.NewNotFoundError(fmt.Sprintf("item %d", *r.ItemCode))
		}
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('recuperacoes_fornecedor'), $1::int)`, empresa); err != nil {
		return err
	}
	// Uma reclamação por OS (a recusada não conta: a empresa pode cobrar de novo).
	if r.OSID != nil {
		var ja *int64
		if err := tx.QueryRow(ctx, `SELECT MIN(numero) FROM recuperacoes_fornecedor WHERE enterprise_id=$1 AND os_id=$2 AND situacao <> 'RECUSADA'`,
			empresa, *r.OSID).Scan(&ja); err != nil {
			return err
		}
		if ja != nil {
			return errorsuc.NewConflictError(fmt.Sprintf("esta ordem de serviço já está na reclamação ao fornecedor %d", *ja))
		}
	}
	if r.Origem == "" {
		r.Origem = dom.OrigemGarantia
	}
	err = tx.QueryRow(ctx, `INSERT INTO recuperacoes_fornecedor (enterprise_id, numero, supplier_code, os_id, call_code, item_code, capa_id, motivo, valor_reclamado, created_by, updated_by,
			origem, purchase_order_code, exigencia, prazo_resposta)
		VALUES ($1, (SELECT COALESCE(MAX(numero),0)+1 FROM recuperacoes_fornecedor WHERE enterprise_id=$1), $2,$3,$4,$5,$6,$7,$8,$9,$9,$10,$11,$12,$13)
		RETURNING id, numero`, empresa, r.SupplierCode, r.OSID, r.CallCode, r.ItemCode, r.CapaID, r.Motivo, r.ValorReclamado.Round(2), por,
		r.Origem, r.PedidoCompra, r.Exigencia, r.PrazoResposta).Scan(&r.ID, &r.Numero)
	if err != nil {
		return traduzir(err, "gravando a reclamação ao fornecedor")
	}
	for _, d := range r.Divergencias {
		if _, err := tx.Exec(ctx, `INSERT INTO recuperacao_divergencias (recuperacao_id, divergence_id) VALUES ($1,$2)`, r.ID, d.ID); err != nil {
			return traduzir(err, fmt.Sprintf("ligando a divergência %d", d.ID))
		}
	}
	return tx.Commit(ctx)
}

func (p *PG) Obter(ctx context.Context, id int64) (*dom.Reclamacao, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := scan(p.pool.QueryRow(ctx, `SELECT `+colunas+de+` WHERE r.enterprise_id=$1 AND r.id=$2`, empresa, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("reclamação ao fornecedor %d", id))
	}
	if err != nil {
		return nil, err
	}
	// Todas as divergências que passaram pela reclamação (a que foi para a
	// transportadora continua no histórico da do fornecedor).
	if r.Divergencias, err = p.divergencias(ctx, empresa, `EXISTS (SELECT 1 FROM recuperacao_divergencias x WHERE x.divergence_id = d.id AND x.recuperacao_id = $2)`, id); err != nil {
		return nil, err
	}
	if r.Provas, err = p.provas(ctx, empresa, id); err != nil {
		return nil, err
	}
	if r.Abatimentos, err = p.abatimentos(ctx, empresa, id); err != nil {
		return nil, err
	}
	if r.Tratativas, err = p.tratativas(ctx, empresa, id); err != nil {
		return nil, err
	}
	if r.Situacao == dom.Recusada && r.Desfecho == nil && r.Origem == dom.OrigemDoca {
		if r.TransportadoraSugerida, err = p.transportadoraSugerida(ctx, empresa, id); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (p *PG) Listar(ctx context.Context, f dom.Filtro) ([]dom.Reclamacao, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := p.pool.Query(ctx, `SELECT `+colunas+de+` WHERE r.enterprise_id=$1
		   AND ($2 = '' OR r.situacao = $2) AND ($3::bigint IS NULL OR r.supplier_code = $3) AND ($4::bigint IS NULL OR r.os_id = $4)
		   AND ($5 = '' OR r.origem = $5) AND ($6::bigint IS NULL OR r.purchase_order_code = $6)
		   AND (NOT $7 OR (r.situacao = 'RECLAMADA' AND r.prazo_resposta < CURRENT_DATE))
		 ORDER BY r.numero DESC LIMIT 500`, empresa, f.Situacao, f.Fornecedor, f.OSID, f.Origem, f.Pedido, f.Vencidas)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dom.Reclamacao{}
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (p *PG) Mudar(ctx context.Context, id int64, m dom.Mudanca) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var atual string
	var reclamado = m.ValorRecuperado
	var numero, fornecedor int64
	var pedido *int64
	var criador *uuid.UUID
	err = tx.QueryRow(ctx, `SELECT situacao, valor_reclamado, numero, supplier_code, purchase_order_code, created_by
		FROM recuperacoes_fornecedor WHERE enterprise_id=$1 AND id=$2 FOR UPDATE`, empresa, id).Scan(&atual, &reclamado, &numero, &fornecedor, &pedido, &criador)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError(fmt.Sprintf("reclamação ao fornecedor %d", id))
	}
	if err != nil {
		return err
	}
	if err := m.Conferir(atual, reclamado); err != nil {
		return err
	}
	// A devolução de compra já cobriu parte do reclamado: o ressarcimento
	// informado vai só até o que falta, e o recuperado soma os dois.
	var coberto decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(valor),0) FROM recuperacao_abatimentos
		WHERE enterprise_id=$1 AND recuperacao_id=$2 AND tipo='DEVOLUCAO' AND estornado_em IS NULL`, empresa, id).Scan(&coberto); err != nil {
		return err
	}
	recuperado := m.ValorRecuperado.Round(2)
	if m.Para == dom.Recuperada && coberto.IsPositive() {
		falta := reclamado.Sub(coberto)
		if recuperado.GreaterThan(falta) {
			return errorsuc.NewValidationError(fmt.Sprintf(
				"a devolução de compra já cobriu R$ %s desta reclamação: o ressarcimento vai até R$ %s", coberto.StringFixed(2), falta.StringFixed(2)))
		}
		recuperado = recuperado.Add(coberto)
	}
	_, err = tx.Exec(ctx, `UPDATE recuperacoes_fornecedor SET situacao=$3::text, resposta=COALESCE($4, resposta),
			valor_recuperado=CASE WHEN $3::text='RECUPERADA' THEN $5 ELSE valor_recuperado END,
			forma=COALESCE($6, forma), documento=COALESCE($7, documento), recuperado_em=COALESCE($8, recuperado_em),
			updated_by=$9, updated_at=NOW()
		WHERE enterprise_id=$1 AND id=$2`, empresa, id, m.Para, m.Resposta, recuperado, m.Forma, m.Documento, m.RecuperadoEm, m.Por)
	if err != nil {
		return fmt.Errorf("atualizando a reclamação ao fornecedor: %w", err)
	}
	if m.AbateNoFinanceiro() {
		por := m.Por
		if por == nil {
			por = criador
		}
		if err := abaterRessarcimento(ctx, tx, empresa, id, numero, fornecedor, pedido, m.ValorRecuperado.Round(2), *m.RecuperadoEm, por); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// abaterRessarcimento leva o ressarcimento ao contas a pagar: abate os títulos
// em aberto do pedido da reclamação (do último vencimento para o primeiro; o
// zerado fica PAGO) e o que não cabe vira crédito a receber do fornecedor.
// Reclamação sem pedido vira crédito direto. Cada passo fica na trilha.
func abaterRessarcimento(ctx context.Context, tx pgx.Tx, empresa, id, numero, fornecedor int64, pedido *int64, valor decimal.Decimal, data time.Time, por *uuid.UUID) error {
	restante := valor
	obs := fmt.Sprintf("abatimento da reclamação ao fornecedor %d", numero)
	if pedido != nil {
		rows, err := tx.Query(ctx,
			`SELECT id, valor_bruto + COALESCE(juros,0) + COALESCE(multa,0) - COALESCE(desconto,0) - COALESCE(valor_pago,0) - COALESCE(valor_adiantamento_abatido,0)
			   FROM contas_pagar
			  WHERE enterprise_id=$1 AND purchase_order_id=$2 AND is_active AND tipo_documento <> 'RETENCAO'
			    AND status IN ('PENDENTE','APROVADO','VENCIDO')
			  ORDER BY data_vencimento DESC, id DESC FOR UPDATE`, empresa, *pedido)
		if err != nil {
			return err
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
				return err
			}
			if a.saldo.IsPositive() {
				abertos = append(abertos, a)
			}
		}
		rows.Close()
		for _, a := range abertos {
			if !restante.IsPositive() {
				break
			}
			v := decimal.Min(restante, a.saldo)
			quita := v.Equal(a.saldo)
			if _, err := tx.Exec(ctx,
				`UPDATE contas_pagar SET desconto = COALESCE(desconto,0) + $3,
				     status = CASE WHEN $4 THEN 'PAGO' ELSE status END,
				     data_pagamento = CASE WHEN $4 THEN $5::date ELSE data_pagamento END,
				     observacao = left(COALESCE(observacao || ' | ', '') || $6, 1000), updated_at = NOW()
				  WHERE id=$1 AND enterprise_id=$2`, a.id, empresa, v, quita, data, obs); err != nil {
				return fmt.Errorf("abatendo o título %d: %w", a.id, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO recuperacao_abatimentos (enterprise_id, recuperacao_id, conta_pagar_id, valor, quitou_titulo, tipo) VALUES ($1,$2,$3,$4,$5,'TITULO')`,
				empresa, id, a.id, v, quita); err != nil {
				return err
			}
			restante = restante.Sub(v)
		}
	}
	if !restante.IsPositive() {
		return nil
	}
	if por == nil {
		return errorsuc.NewValidationError("não foi possível identificar quem registrou o ressarcimento")
	}
	var crID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO contas_receber (numero_documento, fornecedor_id, data_lancamento, data_emissao, data_vencimento,
		     valor_bruto, desconto, juros, multa, valor_recebido, parcela_numero, parcela_total, status, is_active, criado_por, enterprise_id)
		 VALUES ($1,$2,$3::date,$3::date,$4::date,$5,0,0,0,0,1,1,'PENDENTE',TRUE,$6,$7) RETURNING id`,
		fmt.Sprintf("RECL-%d", numero), fornecedor, data, data.AddDate(0, 0, 30), restante, *por, empresa).Scan(&crID); err != nil {
		return fmt.Errorf("gerando o crédito a receber do fornecedor: %w", err)
	}
	_, err := tx.Exec(ctx, `INSERT INTO recuperacao_abatimentos (enterprise_id, recuperacao_id, conta_receber_id, valor, tipo) VALUES ($1,$2,$3,$4,'CREDITO')`,
		empresa, id, crID, restante)
	return err
}

func (p *PG) ChamadoParaCAPA(ctx context.Context, callCode int64) (*dom.ChamadoCAPA, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	c := dom.ChamadoCAPA{CallCode: callCode, Itens: map[int64]int64{}}
	err = p.pool.QueryRow(ctx, `SELECT c.call_number, c.customer_code, c.subject, c.capa_id FROM technical_assistance_calls c
		 WHERE c.code=$2 AND c.enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`, empresa, callCode).Scan(&c.CallNumber, &c.CustomerCode, &c.Assunto, &c.CapaID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("chamado %d", callCode))
	}
	if err != nil {
		return nil, err
	}
	rows, err := p.pool.Query(ctx, `SELECT code, item_code FROM technical_assistance_call_items WHERE call_code=$1 ORDER BY sequence, code`, callCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code, item int64
		if err := rows.Scan(&code, &item); err != nil {
			return nil, err
		}
		c.Itens[code] = item
	}
	return &c, rows.Err()
}

func (p *PG) VincularCAPA(ctx context.Context, callCode, capaID int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := p.pool.Exec(ctx, `UPDATE technical_assistance_calls c SET capa_id=$3, updated_at=NOW()
		 WHERE c.code=$2 AND c.capa_id IS NULL AND c.enterprise_code=(SELECT code FROM enterprise WHERE id=$1)
		   AND EXISTS (SELECT 1 FROM quality_capas q WHERE q.id=$3 AND q.enterprise_id=$1)`, empresa, callCode, capaID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewValidationError("o chamado já tem CAPA ligada")
	}
	return nil
}

// abatimentos: onde o ressarcimento foi parar no financeiro.
func (p *PG) abatimentos(ctx context.Context, empresa, id int64) ([]dom.Abatimento, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT ab.valor, ab.quitou_titulo, ab.created_at, ab.tipo,
		       COALESCE(cp.numero_documento, cr.numero_documento, 'NF-e ' || fs.numero_nf::text, ''), COALESCE(cp.data_vencimento, cr.data_vencimento)
		  FROM recuperacao_abatimentos ab
		  LEFT JOIN contas_pagar cp ON cp.id = ab.conta_pagar_id AND cp.enterprise_id = ab.enterprise_id
		  LEFT JOIN contas_receber cr ON cr.id = ab.conta_receber_id AND cr.enterprise_id = ab.enterprise_id
		  LEFT JOIN fiscal_exits fs ON fs.id = ab.fiscal_exit_id AND fs.enterprise_id = ab.enterprise_id
		 WHERE ab.enterprise_id = $1 AND ab.recuperacao_id = $2 AND ab.estornado_em IS NULL
		 ORDER BY ab.id`, empresa, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dom.Abatimento{}
	for rows.Next() {
		var a dom.Abatimento
		if err := rows.Scan(&a.Valor, &a.QuitouTitulo, &a.Em, &a.Tipo, &a.Documento, &a.Vencimento); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
