package recuperacao

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	dom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// traduzir devolve as recusas do banco (empresa, fornecedor, divergência já
// reclamada) em mensagem para quem usa a tela.
func traduzir(err error, oque string) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return errorsuc.NewConflictError("uma das divergências já está em outra reclamação ao fornecedor")
		case "23503":
			return errorsuc.NewValidationError("o pedido, a divergência ou o arquivo não é deste fornecedor nesta empresa")
		}
	}
	return fmt.Errorf("%s: %w", oque, err)
}

// selDivergencia lê a divergência da doca desta empresa ($1 = empresa id) com
// o preço do pedido. O filtro vem de quem chama.
const selDivergencia = `
	SELECT d.id, d.purchase_order_item_code, COALESCE(d.item_code, 0), COALESCE(NULLIF(i.name, ''), i.pdm_description_technique, ''),
	       COALESCE(NULLIF(i.supplies_purchase_uom, ''), i.warehouse_unit_of_measurement, ''),
	       d.divergence_type, COALESCE(d.expected_qty, 0), COALESCE(d.actual_qty, 0), COALESCE(poi.unit_price, 0),
	       COALESCE(d.notes, ''), d.conferencia_id, d.created_at, COALESCE(u.name, ''),
	       COALESCE(d.purchase_order_code, 0), COALESCE(po.order_number, 0), COALESCE(d.supplier_code, 0), COALESCE(s.name, ''),
	       rr.numero
	  FROM receiving_divergences d
	  JOIN enterprise e ON e.code = d.enterprise_code AND e.id = $1
	  LEFT JOIN purchase_order_items poi ON poi.code = d.purchase_order_item_code
	  LEFT JOIN purchase_orders po ON po.code = d.purchase_order_code AND po.enterprise_code = d.enterprise_code
	  LEFT JOIN items i ON i.code = d.item_code AND i.enterprise_id = $1
	  LEFT JOIN suppliers s ON s.code = d.supplier_code AND s.enterprise_id = $1
	  LEFT JOIN users u ON u.id = d.created_by
	  LEFT JOIN recuperacao_divergencias rd ON rd.divergence_id = d.id AND rd.ativa
	  LEFT JOIN recuperacoes_fornecedor rr ON rr.id = rd.recuperacao_id
	 WHERE d.divergence_type IN ('SHORTAGE', 'EXCESS', 'DAMAGE', 'WRONG_ITEM', 'QUALITY') AND `

func (p *PG) lerDivergencias(ctx context.Context, sql string, args ...any) ([]dom.DivergenciaLivre, []*int64, error) {
	rows, err := p.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []dom.DivergenciaLivre
	var reclamadas []*int64
	for rows.Next() {
		var d dom.DivergenciaLivre
		var numero *int64
		if err := rows.Scan(&d.ID, &d.Linha, &d.ItemCode, &d.ItemNome, &d.Unidade, &d.Tipo, &d.Esperado, &d.Encontrado, &d.PrecoUnitario,
			&d.Observacao, &d.ConferenciaID, &d.RegistradaEm, &d.RegistradaPor, &d.PurchaseOrderCode, &d.PedidoNumero, &d.SupplierCode, &d.FornecedorNome,
			&numero); err != nil {
			return nil, nil, err
		}
		d.Quantidade = dom.QuantidadeReclamada(d.Tipo, d.Esperado, d.Encontrado)
		d.Valor = dom.ValorReclamado(d.Tipo, d.Quantidade, d.PrecoUnitario)
		out = append(out, d)
		reclamadas = append(reclamadas, numero)
	}
	return out, reclamadas, rows.Err()
}

func (p *PG) divergencias(ctx context.Context, empresa int64, filtro string, args ...any) ([]dom.DivergenciaReclamada, error) {
	ls, _, err := p.lerDivergencias(ctx, selDivergencia+filtro+` ORDER BY d.id`, append([]any{empresa}, args...)...)
	if err != nil {
		return nil, err
	}
	out := make([]dom.DivergenciaReclamada, 0, len(ls))
	for _, l := range ls {
		out = append(out, l.DivergenciaReclamada)
	}
	return out, nil
}

func (p *PG) DivergenciasParaReclamar(ctx context.Context, ids []int64) ([]dom.DivergenciaLivre, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	ls, reclamadas, err := p.lerDivergencias(ctx, selDivergencia+`d.id = ANY($2) ORDER BY d.id`, empresa, ids)
	if err != nil {
		return nil, err
	}
	if len(ls) != len(uniq(ids)) {
		return nil, errorsuc.NewNotFoundError("uma das divergências escolhidas não existe nesta empresa")
	}
	var decidida int64
	var decisao string
	err = p.pool.QueryRow(ctx, `SELECT d.id, d.resolution FROM receiving_divergences d JOIN enterprise e ON e.code = d.enterprise_code AND e.id = $1
		 WHERE d.id = ANY($2) AND d.resolution IN `+encerradas+` ORDER BY d.id LIMIT 1`, empresa, ids).Scan(&decidida, &decisao)
	if err == nil {
		rotulo := map[string]string{"ACCEPTED": "aceita como veio", "WAIVED": "dispensada"}[decisao]
		return nil, errorsuc.NewConflictError(fmt.Sprintf("a divergência %d já foi decidida na VAVR0200 (%s): o comprador escolheu não cobrar o fornecedor", decidida, rotulo))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	for i, n := range reclamadas {
		if n != nil {
			return nil, errorsuc.NewConflictError(fmt.Sprintf("a divergência %d já está na reclamação %d", ls[i].ID, *n))
		}
	}
	return ls, nil
}

func uniq(ids []int64) map[int64]bool {
	m := map[int64]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

// encerradas: decisões da VAVR0200 em que o comprador desistiu de cobrar —
// aceitou como veio ou dispensou. "Debitar" (fica com o material e cobra a
// diferença) e devolver (crédito ou troca) seguem para a reclamação.
const encerradas = `('ACCEPTED', 'WAIVED')`

// DivergenciasLivres: as da doca ainda não reclamadas nem encerradas pelo
// comprador, do pedido ou do fornecedor, mais recentes primeiro.
func (p *PG) DivergenciasLivres(ctx context.Context, pedido, fornecedor *int64) ([]dom.DivergenciaLivre, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	ls, _, err := p.lerDivergencias(ctx, selDivergencia+`rd.divergence_id IS NULL AND d.supplier_code IS NOT NULL AND d.resolution NOT IN `+encerradas+`
		   AND ($2::bigint IS NULL OR d.purchase_order_code = $2) AND ($3::bigint IS NULL OR d.supplier_code = $3)
		 ORDER BY d.created_at DESC, d.id LIMIT 500`, empresa, pedido, fornecedor)
	if ls == nil && err == nil {
		ls = []dom.DivergenciaLivre{}
	}
	return ls, err
}

// provas: as fotos e documentos da conferência das divergências reclamadas
// (da linha delas) e os juntados à reclamação.
func (p *PG) provas(ctx context.Context, empresa, id int64) ([]dom.Prova, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT NULL::bigint, ca.arquivo_id, a.nome, a.tipo_conteudo, ca.tipo, COALESCE(ca.legenda, ''), 'CONFERENCIA',
		       ca.purchase_order_item_code, ca.created_at, COALESCE(u.name, '')
		  FROM conferencia_arquivos ca
		  JOIN arquivos a ON a.id = ca.arquivo_id AND a.enterprise_id = ca.enterprise_id AND a.conteudo_removido_em IS NULL
		  JOIN conferencias_da_doca c ON c.id = ca.conferencia_id
		  LEFT JOIN users u ON u.id = c.created_by
		 WHERE ca.enterprise_id = $1
		   AND EXISTS (SELECT 1 FROM recuperacao_divergencias rd JOIN receiving_divergences d ON d.id = rd.divergence_id
		                WHERE rd.recuperacao_id = $2 AND d.conferencia_id = ca.conferencia_id
		                  AND (ca.purchase_order_item_code IS NULL OR d.purchase_order_item_code = ca.purchase_order_item_code))
		UNION ALL
		SELECT ra.id, ra.arquivo_id, a.nome, a.tipo_conteudo,
		       CASE WHEN a.formato = 'IMAGEM' THEN 'FOTO' ELSE 'DOCUMENTO' END, COALESCE(ra.legenda, ''), 'RECLAMACAO',
		       NULL::bigint, ra.created_at, COALESCE(u.name, '')
		  FROM recuperacao_arquivos ra
		  JOIN arquivos a ON a.id = ra.arquivo_id AND a.enterprise_id = ra.enterprise_id AND a.conteudo_removido_em IS NULL
		  LEFT JOIN users u ON u.id = ra.created_by
		 WHERE ra.enterprise_id = $1 AND ra.recuperacao_id = $2
		 ORDER BY 9, 2`, empresa, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dom.Prova{}
	for rows.Next() {
		var pv dom.Prova
		if err := rows.Scan(&pv.ID, &pv.ArquivoID, &pv.Nome, &pv.TipoConteudo, &pv.Tipo, &pv.Legenda, &pv.Origem, &pv.Linha, &pv.CriadoEm, &pv.CriadoPor); err != nil {
			return nil, err
		}
		out = append(out, pv)
	}
	return out, rows.Err()
}

func (p *PG) DiaUtil(ctx context.Context, de time.Time, n int) (time.Time, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if n < 1 {
		n = 1
	}
	var d time.Time
	err = p.pool.QueryRow(ctx, `
		SELECT g::date FROM generate_series($2::date + 1, $2::date + 120, interval '1 day') g
		  LEFT JOIN industrial_calendar c ON c.enterprise_id = $1 AND c.year = EXTRACT(YEAR FROM g)::int
		        AND c.month = EXTRACT(MONTH FROM g)::int AND c.day = EXTRACT(DAY FROM g)::int
		 WHERE COALESCE(c.is_workday, EXTRACT(ISODOW FROM g) < 6)
		 ORDER BY g OFFSET $3 LIMIT 1`, empresa, de, n-1).Scan(&d)
	return d, err
}

// reclamacaoAberta trava a reclamação desta empresa e recusa a encerrada.
func reclamacaoAberta(ctx context.Context, tx pgx.Tx, empresa, id int64) error {
	var sit string
	err := tx.QueryRow(ctx, `SELECT situacao FROM recuperacoes_fornecedor WHERE enterprise_id = $1 AND id = $2 FOR UPDATE`, empresa, id).Scan(&sit)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError(fmt.Sprintf("reclamação ao fornecedor %d", id))
	}
	if err != nil {
		return err
	}
	if sit == dom.Recuperada || sit == dom.Recusada {
		return errorsuc.NewValidationError(fmt.Sprintf("a reclamação está %s: não muda mais", dom.Rotulo(sit)))
	}
	return nil
}

func (p *PG) emTx(ctx context.Context, id int64, fn func(tx pgx.Tx, empresa int64) error) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := reclamacaoAberta(ctx, tx, empresa, id); err != nil {
		return err
	}
	if err := fn(tx, empresa); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *PG) JuntarProva(ctx context.Context, id int64, arquivo uuid.UUID, legenda *string, por *uuid.UUID) error {
	return p.emTx(ctx, id, func(tx pgx.Tx, empresa int64) error {
		_, err := tx.Exec(ctx, `INSERT INTO recuperacao_arquivos (enterprise_id, recuperacao_id, arquivo_id, legenda, created_by)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT (recuperacao_id, arquivo_id) DO UPDATE SET legenda = EXCLUDED.legenda`, empresa, id, arquivo, legenda, por)
		if err != nil {
			return traduzir(err, "juntando a prova")
		}
		return nil
	})
}

func (p *PG) TirarProva(ctx context.Context, id, provaID int64) error {
	return p.emTx(ctx, id, func(tx pgx.Tx, empresa int64) error {
		tag, err := tx.Exec(ctx, `DELETE FROM recuperacao_arquivos WHERE enterprise_id = $1 AND recuperacao_id = $2 AND id = $3`, empresa, id, provaID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errorsuc.NewNotFoundError("a prova não é desta reclamação (as fotos da conferência ficam com a conferência)")
		}
		return nil
	})
}

func (p *PG) MarcarEnviada(ctx context.Context, id int64, por *uuid.UUID) error {
	return p.emTx(ctx, id, func(tx pgx.Tx, empresa int64) error {
		_, err := tx.Exec(ctx, `UPDATE recuperacoes_fornecedor SET enviada_em = NOW(), updated_by = $3, updated_at = NOW()
			WHERE enterprise_id = $1 AND id = $2`, empresa, id, por)
		return err
	})
}

// DadosParaImpressao: o fornecedor (com endereço e e-mail) e as notas de
// entrada do pedido da reclamação, desta empresa.
func (p *PG) DadosParaImpressao(ctx context.Context, r *dom.Reclamacao) (*dom.DadosDaImpressao, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var d dom.DadosDaImpressao
	err = p.pool.QueryRow(ctx, `
		SELECT s.name, COALESCE(s.trade_name, ''), COALESCE(s.document_number, ''),
		       COALESCE(a.city, ''), COALESCE(a.uf, ''),
		       COALESCE((SELECT e.email FROM supplier_emails e WHERE e.supplier_id = s.id AND e.is_active ORDER BY e.ranking NULLS LAST, e.id LIMIT 1), '')
		  FROM suppliers s
		  LEFT JOIN LATERAL (SELECT city, uf FROM supplier_addresses WHERE supplier_id = s.id ORDER BY is_default DESC, id LIMIT 1) a ON TRUE
		 WHERE s.code = $1 AND s.enterprise_id = $2`, r.SupplierCode, empresa).Scan(&d.FornecedorNome, &d.FornecedorFantasia, &d.FornecedorDocumento,
		&d.FornecedorCidade, &d.FornecedorUF, &d.FornecedorEmail)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d", r.SupplierCode))
	}
	if err != nil {
		return nil, err
	}
	if r.PedidoCompra != nil {
		rows, err := p.pool.Query(ctx, `
			SELECT DISTINCT fe.numero_nf::text || COALESCE('/' || NULLIF(fe.serie, ''), '')
			  FROM fiscal_entries fe
			 WHERE fe.enterprise_id = $1 AND fe.status <> 'CANCELLED'
			   AND (fe.purchase_order_code = $2 OR EXISTS (
			        SELECT 1 FROM fiscal_entry_items fi JOIN purchase_order_items poi ON poi.code = fi.purchase_order_item_code
			         WHERE fi.fiscal_entry_id = fe.id AND poi.purchase_order_code = $2))
			 ORDER BY 1`, empresa, *r.PedidoCompra)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return nil, err
			}
			d.Notas = append(d.Notas, n)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return &d, nil
}
