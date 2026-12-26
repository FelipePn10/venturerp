package lote

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	uc "github.com/FelipePn10/panossoerp/internal/application/usecase/lote_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// Consultas: a fila e o contexto do lote da VINS0300 (só leitura).
type Consultas struct{ pool *pgxpool.Pool }

func NewConsultas(pool *pgxpool.Pool) *Consultas { return &Consultas{pool: pool} }

// necessidadeDasOFs: o pendente das OFs abertas que pedem o item do lote
// (alias l), e o estoque livre do item nos almoxarifados disponíveis.
const necessidadeDasOFs = `
	  LEFT JOIN LATERAL (
	        SELECT COUNT(DISTINCT op.id) AS ofs, SUM(m.quantity - m.attended_quantity) AS pendente, MIN(op.start_date) AS primeira
	          FROM production_order_materials m
	          JOIN production_orders op ON op.id = m.production_order_id AND op.enterprise_id = $1
	         WHERE m.enterprise_id = $1 AND m.material_kind = 'DEMAND' AND m.item_code = l.item_code
	           AND COALESCE(m.mask, '') = COALESCE(l.mask, '') AND m.quantity > m.attended_quantity
	           AND op.is_active AND op.status IN ('OPEN', 'RELEASED', 'IN_PROGRESS')) nec ON TRUE
	  LEFT JOIN LATERAL (
	        SELECT SUM(b.quantity - b.reserved_qty) AS livre
	          FROM stock_balances b
	          JOIN warehouse w ON w.id = b.warehouse_id AND w.enterprise_id = $1
	         WHERE b.enterprise_id = $1 AND b.item_code = l.item_code AND COALESCE(b.mask, '') = COALESCE(l.mask, '')
	           AND w.disposition AND w.location::text NOT IN ('INSPECAO', 'REJEICAO', 'TRANSITO', 'TERCEIRO')) est ON TRUE`

func (c *Consultas) Fila(ctx context.Context, f uc.FiltroDaFila) ([]uc.LoteNaFila, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx, `
		SELECT l.id, l.numero, l.origem, l.status, l.item_code, COALESCE(NULLIF(i.name, ''), i.pdm_description_technique, ''), COALESCE(i.warehouse_unit_of_measurement::text, ''),
		       l.quantidade, l.lote, l.supplier_code, COALESCE(NULLIF(s.name, ''), s.trade_name, ''), po.order_number,
		       COALESCE(fe.numero_nf::text, l.nota_fornecedor, ''), op.order_number, l.created_at,
		       GREATEST(FLOOR(EXTRACT(EPOCH FROM (COALESCE(d.decided_at, NOW()) - l.created_at)) / 3600), 0)::bigint,
		       d.decisao, l.pulado, (l.plano->>'n')::bigint, (l.plano->>'ac')::int, COALESCE(l.plano->>'severidade', ''),
		       COALESCE(nec.ofs, 0)::int, GREATEST(COALESCE(nec.pendente, 0) - GREATEST(COALESCE(est.livre, 0), 0), 0), nec.primeira
		  FROM quality_inspection_lots l
		  LEFT JOIN items i ON i.code = l.item_code AND i.enterprise_id = l.enterprise_id
		  LEFT JOIN suppliers s ON s.code = l.supplier_code AND s.enterprise_id = l.enterprise_id
		  LEFT JOIN enterprise e ON e.id = l.enterprise_id
		  LEFT JOIN purchase_orders po ON po.code = l.purchase_order_code AND po.enterprise_code = e.code
		  LEFT JOIN fiscal_entries fe ON fe.id = l.fiscal_entry_code AND fe.enterprise_id = l.enterprise_id
		  LEFT JOIN production_orders op ON op.id = l.production_order_id AND op.enterprise_id = l.enterprise_id
		  LEFT JOIN quality_lot_decisions d ON d.lot_id = l.id AND d.enterprise_id = l.enterprise_id`+necessidadeDasOFs+`
		 WHERE l.enterprise_id = $1
		   AND ($2 = '' OR l.status = $2) AND ($3 = '' OR l.origem = $3)
		   AND ($4::bigint = 0 OR l.item_code = $4) AND ($5::bigint = 0 OR l.supplier_code = $5)
		 ORDER BY l.created_at DESC
		 LIMIT 500`, empresa, f.Status, f.Origem, f.ItemCode, f.SupplierCode)
	if err != nil {
		return nil, fmt.Errorf("lendo a fila da inspeção: %w", err)
	}
	defer rows.Close()
	out := []uc.LoteNaFila{}
	for rows.Next() {
		var x uc.LoteNaFila
		if err := rows.Scan(&x.ID, &x.Numero, &x.Origem, &x.Status, &x.ItemCode, &x.ItemNome, &x.Unidade, &x.Quantidade, &x.Lote, &x.SupplierCode,
			&x.FornecedorNome, &x.PedidoNumero, &x.NotaFiscal, &x.OFNumero, &x.AbertoEm, &x.HorasEsperando, &x.Decisao, &x.Pulado,
			&x.AmostraN, &x.AmostraAc, &x.Severidade, &x.OFsEsperando, &x.Falta, &x.PrimeiraOF); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (c *Consultas) Contexto(ctx context.Context, id int64) (*uc.ContextoDoLote, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var item int64
	var fornecedor, proc, aviso, linha *int64
	var mask string
	var chave *string
	err = c.pool.QueryRow(ctx, `SELECT item_code, mask, supplier_code, sampling_procedure_id, chave_amostragem, receiving_notice_code, purchase_order_item_code
		  FROM quality_inspection_lots WHERE enterprise_id = $1 AND id = $2`, empresa, id).Scan(&item, &mask, &fornecedor, &proc, &chave, &aviso, &linha)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("lote de inspeção %d", id))
	}
	if err != nil {
		return nil, err
	}
	cx := &uc.ContextoDoLote{Historico: []uc.LoteAnterior{}, OFs: []uc.OFQueEspera{}, Fotos: []uc.FotoDaChegada{}, NCs: []int64{}, CAPAs: []uc.CapaDoLote{}}

	if proc != nil {
		var p uc.ProcedimentoDoLote
		err := c.pool.QueryRow(ctx, `SELECT codigo::text, descricao, tipo, COALESCE(nivel, ''), COALESCE(nqa::text, ''), permite_atenuada, skip_apos, skip_frequencia, amostra_fixa
			  FROM quality_sampling_procedures WHERE enterprise_id = $1 AND id = $2`, empresa, *proc).
			Scan(&p.Codigo, &p.Descricao, &p.Tipo, &p.Nivel, &p.NQA, &p.PermiteAtenuada, &p.SkipApos, &p.SkipFrequencia, &p.AmostraFixa)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("lendo o procedimento de amostragem: %w", err)
		}
		if err == nil {
			cx.Procedimento = &p
		}
		if chave != nil {
			var e uc.EstadoDaAmostragem
			err := c.pool.QueryRow(ctx, `SELECT severidade, pontuacao, suspensa, aceitos_seguidos, lotes_desde_inspecao
				  FROM quality_sampling_states WHERE enterprise_id = $1 AND procedure_id = $2 AND item_code = $3 AND chave = $4`, empresa, *proc, item, *chave).
				Scan(&e.Severidade, &e.Pontuacao, &e.Suspensa, &e.AceitosSeguidos, &e.LotesDesdeInspecao)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, fmt.Errorf("lendo o estado da amostragem: %w", err)
			}
			if err == nil {
				cx.Estado = &e
			}
		}
	}

	// Histórico: os últimos lotes decididos do item com o mesmo fornecedor
	// (ou do item, sem fornecedor), e o resumo de 12 meses.
	rows, err := c.pool.Query(ctx, `
		SELECT l.id, l.numero, d.decided_at, l.quantidade, d.decisao, d.qtd_rejeitada + d.qtd_sucata, l.pulado
		  FROM quality_inspection_lots l
		  JOIN quality_lot_decisions d ON d.lot_id = l.id AND d.enterprise_id = l.enterprise_id
		 WHERE l.enterprise_id = $1 AND l.item_code = $2 AND l.id <> $3 AND l.supplier_code IS NOT DISTINCT FROM $4
		 ORDER BY d.decided_at DESC LIMIT 10`, empresa, item, id, fornecedor)
	if err != nil {
		return nil, fmt.Errorf("lendo o histórico do item: %w", err)
	}
	for rows.Next() {
		var h uc.LoteAnterior
		if err := rows.Scan(&h.ID, &h.Numero, &h.Em, &h.Quantidade, &h.Decisao, &h.Rejeitada, &h.Pulado); err != nil {
			rows.Close()
			return nil, err
		}
		cx.Historico = append(cx.Historico, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := c.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int, COUNT(*) FILTER (WHERE d.decisao IN ('ACEITO', 'ACEITO_COM_RESTRICAO'))::int, COUNT(*) FILTER (WHERE d.decisao IN ('REJEITADO', 'PARCIAL'))::int
		  FROM quality_inspection_lots l
		  JOIN quality_lot_decisions d ON d.lot_id = l.id AND d.enterprise_id = l.enterprise_id
		 WHERE l.enterprise_id = $1 AND l.item_code = $2 AND l.id <> $3 AND l.supplier_code IS NOT DISTINCT FROM $4
		   AND d.decided_at >= NOW() - INTERVAL '12 months'`, empresa, item, id, fornecedor).
		Scan(&cx.Resumo.Lotes, &cx.Resumo.Aceitos, &cx.Resumo.Rejeitados); err != nil {
		return nil, fmt.Errorf("resumindo o histórico do item: %w", err)
	}

	// As OFs abertas que pedem o item.
	rows, err = c.pool.Query(ctx, `
		SELECT op.id, op.order_number, op.start_date, SUM(m.quantity - m.attended_quantity)
		  FROM production_order_materials m
		  JOIN production_orders op ON op.id = m.production_order_id AND op.enterprise_id = $1
		 WHERE m.enterprise_id = $1 AND m.material_kind = 'DEMAND' AND m.item_code = $2 AND COALESCE(m.mask, '') = $3
		   AND m.quantity > m.attended_quantity AND op.is_active AND op.status IN ('OPEN', 'RELEASED', 'IN_PROGRESS')
		 GROUP BY op.id, op.order_number, op.start_date
		 ORDER BY op.start_date NULLS LAST, op.id LIMIT 20`, empresa, item, mask)
	if err != nil {
		return nil, fmt.Errorf("lendo as OFs que esperam o item: %w", err)
	}
	for rows.Next() {
		var o uc.OFQueEspera
		if err := rows.Scan(&o.ID, &o.Numero, &o.Inicio, &o.Pendente); err != nil {
			rows.Close()
			return nil, err
		}
		cx.OFs = append(cx.OFs, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Fotos da conferência da chegada deste material.
	if aviso != nil {
		rows, err = c.pool.Query(ctx, `SELECT ca.arquivo_id, a.nome, a.tipo_conteudo, COALESCE(ca.legenda, ''), ca.created_at
			  FROM conferencia_arquivos ca
			  JOIN conferencias_da_doca cd ON cd.id = ca.conferencia_id
			  JOIN arquivos a ON a.id = ca.arquivo_id AND a.enterprise_id = ca.enterprise_id AND a.conteudo_removido_em IS NULL
			 WHERE ca.enterprise_id = $1 AND cd.notice_id = $2 AND (ca.purchase_order_item_code IS NULL OR $3::bigint IS NULL OR ca.purchase_order_item_code = $3)
			 ORDER BY ca.created_at, ca.id`, empresa, *aviso, linha)
		if err != nil {
			return nil, fmt.Errorf("lendo as fotos da chegada: %w", err)
		}
		for rows.Next() {
			var ft uc.FotoDaChegada
			if err := rows.Scan(&ft.ArquivoID, &ft.Nome, &ft.TipoConteudo, &ft.Legenda, &ft.Em); err != nil {
				rows.Close()
				return nil, err
			}
			cx.Fotos = append(cx.Fotos, ft)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	// O que nasceu da rejeição: a divergência a reclamar, as NCs e as CAPAs.
	var dv uc.DivergenciaDoLote
	err = c.pool.QueryRow(ctx, `
		SELECT d.id, d.resolution, rf.id, rf.numero, COALESCE(rf.situacao, '')
		  FROM receiving_divergences d
		  JOIN enterprise e ON e.code = d.enterprise_code AND e.id = $1
		  LEFT JOIN recuperacao_divergencias rdv ON rdv.divergence_id = d.id AND rdv.ativa
		  LEFT JOIN recuperacoes_fornecedor rf ON rf.id = rdv.recuperacao_id AND rf.enterprise_id = $1
		 WHERE d.quality_lot_id = $2`, empresa, id).Scan(&dv.ID, &dv.Situacao, &dv.ReclamacaoID, &dv.ReclamacaoNumero, &dv.ReclamacaoSituacao)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("lendo a divergência do lote: %w", err)
	}
	if err == nil {
		cx.Divergencia = &dv
	}
	rows, err = c.pool.Query(ctx, `SELECT id FROM non_conformances WHERE lot_id = $1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		cx.NCs = append(cx.NCs, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = c.pool.Query(ctx, `SELECT DISTINCT c.id, c.numero, c.titulo, c.status
		  FROM quality_capas c JOIN quality_capa_ncs cn ON cn.capa_id = c.id
		  JOIN non_conformances n ON n.id = cn.nc_id AND n.lot_id = $2
		 WHERE c.enterprise_id = $1 ORDER BY c.id`, empresa, id)
	if err != nil {
		return nil, fmt.Errorf("lendo as CAPAs do lote: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var k uc.CapaDoLote
		if err := rows.Scan(&k.ID, &k.Numero, &k.Titulo, &k.Status); err != nil {
			return nil, err
		}
		cx.CAPAs = append(cx.CAPAs, k)
	}
	return cx, rows.Err()
}

// FotoDoLote: o arquivo é foto da conferência da chegada do lote.
func (c *Consultas) FotoDoLote(ctx context.Context, loteID int64, arq uuid.UUID) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var ok bool
	err = c.pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM quality_inspection_lots l
		  JOIN conferencias_da_doca cd ON cd.notice_id = l.receiving_notice_code
		  JOIN conferencia_arquivos ca ON ca.conferencia_id = cd.id AND ca.enterprise_id = l.enterprise_id
		 WHERE l.enterprise_id = $1 AND l.id = $2 AND ca.arquivo_id = $3)`, empresa, loteID, arq).Scan(&ok)
	return ok, err
}
