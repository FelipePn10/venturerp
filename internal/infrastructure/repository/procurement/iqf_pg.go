package procurement

import (
	"context"
	"errors"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/iqffoto"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/procurement/iqf"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// IQFRepository implementa iqf.Repositorio (pgx direto: o sqlc generate não
// roda desde a migração 507).
type IQFRepository struct {
	pool *pgxpool.Pool
}

func NewIQF(pool *pgxpool.Pool) *IQFRepository { return &IQFRepository{pool: pool} }

var _ iqf.Repositorio = (*IQFRepository)(nil)

func (r *IQFRepository) Criterios(ctx context.Context) (iqf.Criterios, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return iqf.Criterios{}, err
	}
	c := iqf.Padrao()
	err = r.pool.QueryRow(ctx, `
		SELECT peso_prazo, peso_quantidade, peso_qualidade, peso_preco, peso_documentacao, peso_comercial, peso_atendimento,
		       tolerancia_atraso_dias, pontos_por_dia_atraso, pontos_por_pct_preco, penalidade_rnc,
		       faixa_a, faixa_b, faixa_c, janela_meses, minimo_recebimentos, ponderar_por_valor, decaimento_mensal,
		       efeito_aviso_b, efeito_autorizacao_c, efeito_bloqueio_d
		  FROM supplier_evaluation_settings WHERE enterprise_id = $1`, empresa).Scan(
		&c.PesoPrazo, &c.PesoQuantidade, &c.PesoQualidade, &c.PesoPreco, &c.PesoDocumentacao, &c.PesoComercial, &c.PesoAtendimento,
		&c.ToleranciaDias, &c.PontosPorDia, &c.PontosPorPctPreco, &c.PenalidadeRNC,
		&c.FaixaA, &c.FaixaB, &c.FaixaC, &c.JanelaMeses, &c.MinimoRecebimentos, &c.PonderarPorValor, &c.DecaimentoMensal,
		&c.EfeitoAvisoB, &c.EfeitoAutorizacaoC, &c.EfeitoBloqueioD)
	if errors.Is(err, pgx.ErrNoRows) {
		return iqf.Padrao(), nil
	}
	if err != nil {
		return iqf.Criterios{}, fmt.Errorf("lendo os critérios do IQF: %w", err)
	}
	return c, nil
}

func (r *IQFRepository) SalvarCriterios(ctx context.Context, c iqf.Criterios, ator uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO supplier_evaluation_settings (enterprise_id, peso_prazo, peso_quantidade, peso_qualidade, peso_preco,
		       peso_documentacao, peso_comercial, peso_atendimento, tolerancia_atraso_dias, pontos_por_dia_atraso,
		       pontos_por_pct_preco, penalidade_rnc, faixa_a, faixa_b, faixa_c, janela_meses, minimo_recebimentos,
		       ponderar_por_valor, decaimento_mensal, efeito_aviso_b, efeito_autorizacao_c, efeito_bloqueio_d,
		       updated_at, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,NOW(),$23)
		ON CONFLICT (enterprise_id) DO UPDATE SET
		       peso_prazo = EXCLUDED.peso_prazo, peso_quantidade = EXCLUDED.peso_quantidade,
		       peso_qualidade = EXCLUDED.peso_qualidade, peso_preco = EXCLUDED.peso_preco,
		       peso_documentacao = EXCLUDED.peso_documentacao,
		       peso_comercial = EXCLUDED.peso_comercial, peso_atendimento = EXCLUDED.peso_atendimento,
		       tolerancia_atraso_dias = EXCLUDED.tolerancia_atraso_dias, pontos_por_dia_atraso = EXCLUDED.pontos_por_dia_atraso,
		       pontos_por_pct_preco = EXCLUDED.pontos_por_pct_preco, penalidade_rnc = EXCLUDED.penalidade_rnc,
		       faixa_a = EXCLUDED.faixa_a, faixa_b = EXCLUDED.faixa_b, faixa_c = EXCLUDED.faixa_c,
		       janela_meses = EXCLUDED.janela_meses, minimo_recebimentos = EXCLUDED.minimo_recebimentos,
		       ponderar_por_valor = EXCLUDED.ponderar_por_valor, decaimento_mensal = EXCLUDED.decaimento_mensal,
		       efeito_aviso_b = EXCLUDED.efeito_aviso_b, efeito_autorizacao_c = EXCLUDED.efeito_autorizacao_c,
		       efeito_bloqueio_d = EXCLUDED.efeito_bloqueio_d,
		       updated_at = NOW(), updated_by = EXCLUDED.updated_by`,
		empresa, c.PesoPrazo, c.PesoQuantidade, c.PesoQualidade, c.PesoPreco, c.PesoDocumentacao, c.PesoComercial, c.PesoAtendimento,
		c.ToleranciaDias, c.PontosPorDia, c.PontosPorPctPreco, c.PenalidadeRNC, c.FaixaA, c.FaixaB, c.FaixaC,
		c.JanelaMeses, c.MinimoRecebimentos, c.PonderarPorValor, c.DecaimentoMensal,
		c.EfeitoAvisoB, c.EfeitoAutorizacaoC, c.EfeitoBloqueioD, ator)
	if err != nil {
		return fmt.Errorf("gravando os critérios do IQF: %w", err)
	}
	return nil
}

// Os eventos avaliados (ver iqf.Tipo) saem de três lugares, sem contar o mesmo
// material duas vezes:
//
//   - recebimento físico pelo pedido: os movimentos de entrada de estoque com
//     referência ao pedido gravados juntos (mesmo created_at = mesma transação);
//   - nota de entrada aprovada: documentação sempre; prazo, quantidade e
//     qualidade só do que a própria nota entregou — a quantidade do item menos
//     o que já tinha chegado pelo pedido (qtd_recebida_antes, avaliado no
//     recebimento físico); o simples faturamento de entrega futura (CFOP
//     5922/6922, 1922/2922) não entrega nada;
//   - divergência da doca (VAVR0200) marcada "afeta IQF" e não dispensada.
//
// Quantidade e preço seguem a regra da conferência (entrada.Divergencias), na
// unidade de estoque: a entrada diverge em quantidade quando passa do saldo da
// linha do pedido naquele momento — (pedido − cancelado) × fator − entradas
// anteriores (físicas e por nota) — mais a tolerância; e em preço quando o
// unitário da nota passa do pedido mais a tolerância. Entrega parcial não é
// divergência. fiscal_entry_divergences NÃO é usada (alerta da conferência).

// cteEntradas: cada entrada de estoque de material comprado, com a linha do
// pedido e o saldo antes dela. $1 empresa (id), $2 fornecedores, $4 até.
const cteEntradas = `
fuso AS (
  SELECT COALESCE((SELECT timezone FROM enterprise_notification_settings WHERE enterprise_id = $1), 'America/Sao_Paulo') AS tz
), entradas AS (
  SELECT 'NF:' || fe.id AS chave, poi.code AS linha,
         COALESCE(i.quantidade_estoque, i.quantity) - COALESCE(i.qtd_recebida_antes, 0) AS qtd,
         COALESCE(sm.created_at, fe.approved_at, fe.data_entrada::timestamptz) AS ts, i.id AS mov, fe.data_entrada AS data,
         COALESCE(i.total_price, 0) AS valor
    FROM fiscal_entries fe
    JOIN enterprise e ON e.id = fe.enterprise_id
    JOIN fiscal_entry_items i ON i.fiscal_entry_id = fe.id
    LEFT JOIN stock_movements sm ON sm.id = i.stock_movement_id AND sm.enterprise_id = fe.enterprise_id
    JOIN LATERAL (
         SELECT poi.code FROM purchase_order_items poi
           JOIN purchase_orders po ON po.code = poi.purchase_order_code AND po.enterprise_code = e.code
          WHERE (i.purchase_order_item_code IS NOT NULL AND poi.code = i.purchase_order_item_code)
             OR (i.purchase_order_item_code IS NULL AND fe.purchase_order_code IS NOT NULL
                 AND poi.purchase_order_code = fe.purchase_order_code AND poi.item_code = i.item_code AND poi.is_active)
          ORDER BY poi.sequence LIMIT 1) poi ON TRUE
   WHERE fe.enterprise_id = $1 AND fe.supplier_code = ANY($2)
     AND fe.status IN ('APPROVED', 'WRITTEN_OFF') AND COALESCE(fe.is_active, TRUE) AND fe.data_entrada <= $4::date
     -- o que a própria nota entregou: menos o que já tinha chegado pelo pedido;
     -- simples faturamento de entrega futura não entrega nada (vem depois).
     AND COALESCE(i.quantidade_estoque, i.quantity) - COALESCE(i.qtd_recebida_antes, 0) > 0.0001
     AND COALESCE(i.cfop, '') NOT IN ('5922', '6922') AND COALESCE(i.cfop_entrada, '') NOT IN ('1922', '2922')
  UNION ALL
  SELECT 'PC:' || po.code || ':' || (extract(epoch FROM sm.created_at) * 1000000)::bigint, poi.code, sm.quantity, sm.created_at, sm.id,
         COALESCE(sm.movement_date, (sm.created_at AT TIME ZONE fuso.tz)::date), COALESCE(sm.total_price, 0)
    FROM stock_movements sm
    CROSS JOIN fuso
    JOIN enterprise e ON e.id = sm.enterprise_id
    JOIN purchase_orders po ON po.code = sm.reference_code AND po.enterprise_code = e.code
    -- A linha gravada no recebimento (purchase_receipt_lines, migração 571);
    -- entrada antiga sem ela cai na primeira linha do item no pedido.
    LEFT JOIN purchase_receipt_lines rl ON rl.stock_movement_id = sm.id
    JOIN LATERAL (
         SELECT poi.code FROM purchase_order_items poi
          WHERE poi.purchase_order_code = po.code
            AND (poi.code = rl.purchase_order_item_code
                 OR (rl.stock_movement_id IS NULL AND poi.item_code = sm.item_code
                     AND COALESCE(poi.mask, '') = COALESCE(sm.mask, '') AND poi.is_active))
          ORDER BY poi.sequence LIMIT 1) poi ON TRUE
   WHERE sm.enterprise_id = $1 AND sm.reference_type = 'PURCHASE_ORDER' AND sm.movement_type = 'IN'
     AND sm.reversed_by_movement_id IS NULL AND po.supplier_code = ANY($2)
     AND COALESCE(sm.movement_date, (sm.created_at AT TIME ZONE fuso.tz)::date) <= $4::date
), conferidas AS (
  SELECT en.*, po.code AS pedido,
         COALESCE(poi.promised_date, poi.delivery_date, po.delivery_date) AS prometida,
         poi.requested_qty - COALESCE(poi.cancelled_qty, 0) AS pedida,
         CASE WHEN COALESCE(poi.internal_qty, 0) > 0 AND poi.requested_qty > 0
              THEN poi.internal_qty / poi.requested_qty ELSE 1 END AS fator,
         1 + COALESCE(poi.tolerance_pct, 0) / 100 AS tolerancia,
         COALESCE(SUM(en.qtd) OVER (PARTITION BY en.linha ORDER BY en.ts, en.mov
                                    ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0) AS anteriores
    FROM entradas en
    JOIN purchase_order_items poi ON poi.code = en.linha
    JOIN purchase_orders po ON po.code = poi.purchase_order_code
), por_evento AS (
  SELECT chave, MIN(pedido) AS pedido, MIN(data) AS data, MIN(ts) AS ts, MIN(prometida) AS prometida,
         count(DISTINCT linha) AS itens,
         count(DISTINCT linha) FILTER (WHERE qtd - (pedida * fator - anteriores) * tolerancia > 0.0001) AS excesso,
         SUM(valor) AS valor
    FROM conferidas GROUP BY chave
)`

// sqlNotas: notas de entrada aprovadas no período.
const sqlNotas = `WITH ` + cteEntradas + `,
ligados AS (
  SELECT fe_id, count(*) AS itens,
         count(*) FILTER (WHERE unit_nf - preco * tolerancia > 0.0001) AS preco_acima,
         SUM(preco * qtd) AS preco_base,
         SUM((unit_nf - preco) * qtd) FILTER (WHERE unit_nf - preco * tolerancia > 0.0001) AS preco_excedente
    FROM (
      SELECT fe.id AS fe_id, COALESCE(i.quantidade_estoque, i.quantity) AS qtd,
             (i.total_price - COALESCE(i.valor_desconto, 0)) / COALESCE(i.quantidade_estoque, i.quantity) AS unit_nf,
             CASE WHEN COALESCE(poi.internal_price, 0) > 0 THEN poi.internal_price
                  ELSE poi.unit_price / CASE WHEN COALESCE(poi.internal_qty, 0) > 0 AND poi.requested_qty > 0
                                             THEN poi.internal_qty / poi.requested_qty ELSE 1 END END AS preco,
             1 + COALESCE(poi.tolerance_pct, 0) / 100 AS tolerancia
        FROM fiscal_entries fe
        JOIN enterprise e ON e.id = fe.enterprise_id
        JOIN fiscal_entry_items i ON i.fiscal_entry_id = fe.id
        JOIN LATERAL (
             SELECT poi.* FROM purchase_order_items poi
               JOIN purchase_orders po ON po.code = poi.purchase_order_code AND po.enterprise_code = e.code
              WHERE (i.purchase_order_item_code IS NOT NULL AND poi.code = i.purchase_order_item_code)
                 OR (i.purchase_order_item_code IS NULL AND fe.purchase_order_code IS NOT NULL
                     AND poi.purchase_order_code = fe.purchase_order_code AND poi.item_code = i.item_code AND poi.is_active)
              ORDER BY poi.sequence LIMIT 1) poi ON TRUE
       WHERE fe.enterprise_id = $1 AND fe.supplier_code = ANY($2) AND fe.data_entrada BETWEEN $3::date AND $4::date
         AND COALESCE(i.quantidade_estoque, i.quantity) > 0) x
   GROUP BY fe_id
), certificados AS (
  -- Item que exige certificado e entrou no estoque pela própria nota sem o
  -- certificado no lote (o recebimento pelo pedido já o exige na doca).
  SELECT fe.id AS fe_id, count(*) AS sem_certificado
    FROM fiscal_entries fe
    JOIN fiscal_entry_items i ON i.fiscal_entry_id = fe.id
    JOIN items it ON it.code = i.item_code AND it.enterprise_id = fe.enterprise_id AND it.supplies_requires_certificate
    -- O lote (e a máscara) da entrada está no movimento de estoque da linha.
    LEFT JOIN stock_movements sm ON sm.id = i.stock_movement_id AND sm.enterprise_id = fe.enterprise_id
   WHERE fe.enterprise_id = $1 AND fe.supplier_code = ANY($2) AND fe.data_entrada BETWEEN $3::date AND $4::date
     AND COALESCE(i.movimenta_estoque, TRUE)
     AND COALESCE(i.quantidade_estoque, i.quantity) - COALESCE(i.qtd_recebida_antes, 0) > 0.0001
     AND NOT EXISTS (SELECT 1 FROM stock_lots sl
                      WHERE sl.enterprise_id = fe.enterprise_id AND sl.item_code = i.item_code
                        AND COALESCE(sl.mask, '') = COALESCE(sm.mask, '') AND sl.lot = sm.lot
                        AND COALESCE(btrim(sl.certificate), '') <> '')
   GROUP BY fe.id
)
SELECT fe.id, fe.supplier_code, fe.numero_nf, COALESCE(fe.serie, ''), fe.data_entrada,
       COALESCE(pe.pedido, fe.purchase_order_code, 0),
       (lg.fe_id IS NOT NULL OR fe.purchase_order_code IS NOT NULL),
       pe.prometida, COALESCE(pe.itens, 0), COALESCE(pe.excesso, 0), COALESCE(lg.preco_acima, 0),
       COALESCE(lg.preco_base, 0), COALESCE(lg.preco_excedente, 0), COALESCE(ct.sem_certificado, 0),
       COALESCE(NULLIF(fe.valor_total, 0), fe.valor_produtos, 0),
       (lg.fe_id IS NOT NULL AND pe.chave IS NULL),
       (COALESCE(fe.modelo, '55') = '55'
         AND COALESCE(btrim(fe.xml_content), '') = '' AND COALESCE(btrim(fe.xml_path), '') = ''),
       COALESCE(q.inspecionada, 0), COALESCE(q.nao_conforme, 0),
       COALESCE(q.decididos, 0), COALESCE(q.reprovados, 0), COALESCE(q.abertos, 0)
  FROM fiscal_entries fe
  LEFT JOIN ligados lg ON lg.fe_id = fe.id
  LEFT JOIN certificados ct ON ct.fe_id = fe.id
  LEFT JOIN por_evento pe ON pe.chave = 'NF:' || fe.id
  LEFT JOIN LATERAL (` + sqlLotes + `
        WHERE l.enterprise_id = fe.enterprise_id AND l.fiscal_entry_code = fe.id AND l.status <> 'CANCELADO') q ON TRUE
 WHERE fe.enterprise_id = $1 AND fe.supplier_code = ANY($2)
   AND fe.status IN ('APPROVED', 'WRITTEN_OFF') AND COALESCE(fe.is_active, TRUE)
   AND fe.data_entrada BETWEEN $3::date AND $4::date`

// sqlLotes: o resumo dos lotes de inspeção (decisão marcada para não afetar o
// IQF não conta; lote cancelado também não).
const sqlLotes = `
       SELECT SUM(l.quantidade) FILTER (WHERE d.afeta_iqf) AS inspecionada,
              SUM(d.qtd_rejeitada + d.qtd_sucata + d.qtd_retrabalho) FILTER (WHERE d.afeta_iqf) AS nao_conforme,
              count(*) FILTER (WHERE d.afeta_iqf) AS decididos,
              count(*) FILTER (WHERE d.afeta_iqf AND d.aceito_amostragem = FALSE) AS reprovados,
              count(*) FILTER (WHERE l.status = 'ABERTO') AS abertos
         FROM quality_inspection_lots l
         LEFT JOIN quality_lot_decisions d ON d.lot_id = l.id AND d.enterprise_id = l.enterprise_id`

// sqlFisicos: recebimentos físicos pelo pedido no período. O lote de inspeção
// aberto pelo recebimento físico (sem nota) é do último recebimento do mesmo
// pedido gravado até a abertura dele.
const sqlFisicos = `WITH ` + cteEntradas + `,
fisicos AS (
  SELECT pe.*, LEAD(pe.ts) OVER (PARTITION BY pe.pedido ORDER BY pe.ts) AS proximo
    FROM por_evento pe WHERE pe.chave LIKE 'PC:%'
)
SELECT f.chave, po.supplier_code, f.pedido, f.data, f.prometida, f.itens, f.excesso, COALESCE(f.valor, 0),
       COALESCE(q.inspecionada, 0), COALESCE(q.nao_conforme, 0),
       COALESCE(q.decididos, 0), COALESCE(q.reprovados, 0), COALESCE(q.abertos, 0)
  FROM fisicos f
  JOIN purchase_orders po ON po.code = f.pedido
  LEFT JOIN LATERAL (` + sqlLotes + `
        WHERE l.enterprise_id = $1 AND l.fiscal_entry_code IS NULL AND l.purchase_order_code = f.pedido
          AND l.origem = 'RECEBIMENTO' AND l.status <> 'CANCELADO'
          AND l.created_at >= f.ts AND (f.proximo IS NULL OR l.created_at < f.proximo)) q ON TRUE
 WHERE f.data BETWEEN $3::date AND $4::date`

// sqlDivergencias: divergências da doca que afetam o IQF (não dispensadas;
// "OTHER" não atinge critério e fica de fora).
const sqlDivergencias = `
WITH fuso AS (
  SELECT COALESCE((SELECT timezone FROM enterprise_notification_settings WHERE enterprise_id = $1), 'America/Sao_Paulo') AS tz
)
SELECT d.id, d.supplier_code, COALESCE(d.purchase_order_code, 0), (d.created_at AT TIME ZONE fuso.tz)::date,
       d.divergence_type, COALESCE(n.notice_number::text, '')
  FROM receiving_divergences d
  CROSS JOIN fuso
  JOIN enterprise e ON e.code = d.enterprise_code AND e.id = $1
  LEFT JOIN receiving_notices n ON n.id = d.notice_id AND n.enterprise_code = d.enterprise_code
 WHERE d.supplier_code = ANY($2) AND d.affects_supplier_score AND d.resolution <> 'WAIVED'
   AND d.divergence_type <> 'OTHER'
   AND (d.created_at AT TIME ZONE fuso.tz)::date BETWEEN $3::date AND $4::date`

func (r *IQFRepository) Recebimentos(ctx context.Context, fornecedores []int64, de, ate time.Time) ([]iqf.Fatos, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	if len(fornecedores) == 0 {
		return nil, nil
	}
	args := []any{empresa, fornecedores, de.Format("2006-01-02"), ate.Format("2006-01-02")}
	var out []iqf.Fatos

	rows, err := r.pool.Query(ctx, sqlNotas, args...)
	if err != nil {
		return nil, fmt.Errorf("lendo as notas de entrada do IQF: %w", err)
	}
	for rows.Next() {
		f := iqf.Fatos{Tipo: iqf.TipoNota}
		var numero *int64
		var decididos, reprovados, abertos int64
		if err := rows.Scan(&f.FiscalEntryID, &f.SupplierCode, &numero, &f.Serie, &f.DataEntrada, &f.PedidoCode, &f.TemPedido,
			&f.Prometida, &f.Itens, &f.DivergenciasQuantidade, &f.DivergenciasFiscais,
			&f.PrecoBase, &f.PrecoAcima, &f.SemCertificado, &f.Valor, &f.RecebidoPeloPedido, &f.NFeSemXML,
			&f.QtdInspecionada, &f.QtdNaoConforme, &decididos, &reprovados, &abertos); err != nil {
			rows.Close()
			return nil, err
		}
		if numero != nil {
			f.NumeroNF = *numero
		}
		f.LotesDecididos, f.LotesReprovados, f.LotesAbertos = int(decididos), int(reprovados), int(abertos)
		f.Chave = fmt.Sprintf("NF:%d", f.FiscalEntryID)
		f.Documento = fmt.Sprintf("NF %d", f.NumeroNF)
		if f.Serie != "" {
			f.Documento += "/" + f.Serie
		}
		out = append(out, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = r.pool.Query(ctx, sqlFisicos, args...)
	if err != nil {
		return nil, fmt.Errorf("lendo os recebimentos físicos do IQF: %w", err)
	}
	for rows.Next() {
		f := iqf.Fatos{Tipo: iqf.TipoRecebimento, TemPedido: true}
		var decididos, reprovados, abertos int64
		if err := rows.Scan(&f.Chave, &f.SupplierCode, &f.PedidoCode, &f.DataEntrada, &f.Prometida, &f.Itens, &f.DivergenciasQuantidade, &f.Valor,
			&f.QtdInspecionada, &f.QtdNaoConforme, &decididos, &reprovados, &abertos); err != nil {
			rows.Close()
			return nil, err
		}
		f.LotesDecididos, f.LotesReprovados, f.LotesAbertos = int(decididos), int(reprovados), int(abertos)
		f.Documento = fmt.Sprintf("recebimento do pedido %d", f.PedidoCode)
		out = append(out, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = r.pool.Query(ctx, sqlDivergencias, args...)
	if err != nil {
		return nil, fmt.Errorf("lendo as divergências do recebimento do IQF: %w", err)
	}
	for rows.Next() {
		f := iqf.Fatos{Tipo: iqf.TipoDivergencia}
		var id int64
		var aviso string
		if err := rows.Scan(&id, &f.SupplierCode, &f.PedidoCode, &f.DataEntrada, &f.Divergencia, &aviso); err != nil {
			rows.Close()
			return nil, err
		}
		f.Chave = fmt.Sprintf("DV:%d", id)
		_, rotulo := iqf.CriterioDaDivergencia(f.Divergencia)
		f.Documento = "divergência no recebimento: " + rotulo
		if aviso != "" {
			f.Documento = "aviso " + aviso + " — " + rotulo
		}
		out = append(out, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].DataEntrada.Equal(out[j].DataEntrada) {
			return out[i].DataEntrada.Before(out[j].DataEntrada)
		}
		return out[i].Chave < out[j].Chave
	})
	if len(out) == 0 {
		return out, nil
	}
	porChave := make(map[string]int, len(out))
	chaves := make([]string, 0, len(out))
	for i, f := range out {
		porChave[f.Chave] = i
		chaves = append(chaves, f.Chave)
	}
	cr, err := r.pool.Query(ctx, `
		SELECT recebimento, criterio, nota, motivo FROM supplier_receipt_evaluation_overrides
		 WHERE enterprise_id = $1 AND recebimento = ANY($2)`, empresa, chaves)
	if err != nil {
		return nil, fmt.Errorf("lendo as correções do IQF: %w", err)
	}
	defer cr.Close()
	for cr.Next() {
		var chave, crit string
		var c iqf.Correcao
		if err := cr.Scan(&chave, &crit, &c.Nota, &c.Motivo); err != nil {
			return nil, err
		}
		f := &out[porChave[chave]]
		if f.Correcoes == nil {
			f.Correcoes = map[iqf.Criterio]iqf.Correcao{}
		}
		f.Correcoes[iqf.Criterio(crit)] = c
	}
	if err := cr.Err(); err != nil {
		return nil, err
	}
	cr.Close()
	ck, err := r.pool.Query(ctx, `
		SELECT recebimento, embalagem, identificacao, agendamento, COALESCE(observacao, '')
		  FROM supplier_receipt_checklists WHERE enterprise_id = $1 AND recebimento = ANY($2)`, empresa, chaves)
	if err != nil {
		return nil, fmt.Errorf("lendo os checklists do IQF: %w", err)
	}
	defer ck.Close()
	for ck.Next() {
		var chave string
		var c iqf.Checklist
		if err := ck.Scan(&chave, &c.Embalagem, &c.Identificacao, &c.Agendamento, &c.Observacao); err != nil {
			return nil, err
		}
		out[porChave[chave]].Checklist = &c
	}
	return out, ck.Err()
}

func (r *IQFRepository) RNCPorMes(ctx context.Context, fornecedores []int64, de, ate time.Time) (map[int64]map[string]int, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]map[string]int{}
	if len(fornecedores) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `
		WITH fuso AS (SELECT COALESCE((SELECT timezone FROM enterprise_notification_settings WHERE enterprise_id = $1),
		                              'America/Sao_Paulo') AS tz)
		SELECT c.supplier_code, to_char(c.created_at AT TIME ZONE fuso.tz, 'YYYY-MM'), count(*)
		  FROM quality_capas c, fuso
		 WHERE c.enterprise_id = $1 AND c.supplier_code = ANY($2) AND c.origem = 'FORNECEDOR' AND c.status <> 'CANCELADA'
		   AND (c.created_at AT TIME ZONE fuso.tz)::date BETWEEN $3::date AND $4::date
		 GROUP BY 1, 2`, empresa, fornecedores, de.Format("2006-01-02"), ate.Format("2006-01-02"))
	if err != nil {
		return nil, fmt.Errorf("contando as RNC de fornecedor: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var code int64
		var mes string
		var n int
		if err := rows.Scan(&code, &mes, &n); err != nil {
			return nil, err
		}
		if out[code] == nil {
			out[code] = map[string]int{}
		}
		out[code][mes] = n
	}
	return out, rows.Err()
}

// chaveDoRecebimento valida a chave ("NF:<id>", "PC:<pedido>:<µs>", "DV:<id>").
func chaveDoRecebimento(chave string) (tipo string, a, b int64, ok bool) {
	partes := strings.Split(chave, ":")
	num := func(s string) (int64, bool) {
		v, err := strconv.ParseInt(s, 10, 64)
		return v, err == nil && v > 0
	}
	switch {
	case len(partes) == 2 && (partes[0] == "NF" || partes[0] == "DV"):
		v, ok := num(partes[1])
		return partes[0], v, 0, ok
	case len(partes) == 3 && partes[0] == "PC":
		p, ok1 := num(partes[1])
		t, ok2 := num(partes[2])
		return "PC", p, t, ok1 && ok2
	}
	return "", 0, 0, false
}

// sqlRecebimentoDaEmpresa: o recebimento existe, é avaliável e é da empresa.
const sqlRecebimentoDaEmpresa = `
SELECT CASE $2::text
  WHEN 'NF' THEN EXISTS (SELECT 1 FROM fiscal_entries fe WHERE fe.id = $3 AND fe.enterprise_id = $1
                          AND fe.supplier_code IS NOT NULL AND fe.status IN ('APPROVED', 'WRITTEN_OFF'))
  WHEN 'PC' THEN EXISTS (SELECT 1 FROM stock_movements sm
                           JOIN enterprise e ON e.id = sm.enterprise_id
                           JOIN purchase_orders po ON po.code = sm.reference_code AND po.enterprise_code = e.code
                          WHERE sm.enterprise_id = $1 AND sm.reference_type = 'PURCHASE_ORDER' AND sm.movement_type = 'IN'
                            AND sm.reversed_by_movement_id IS NULL
                            AND po.code = $3 AND (extract(epoch FROM sm.created_at) * 1000000)::bigint = $4)
  WHEN 'DV' THEN EXISTS (SELECT 1 FROM receiving_divergences d JOIN enterprise e ON e.code = d.enterprise_code AND e.id = $1
                          WHERE d.id = $3 AND d.affects_supplier_score)
  ELSE FALSE END`

func (r *IQFRepository) Corrigir(ctx context.Context, recebimento string, c iqf.Criterio, nota decimal.Decimal, motivo string, ator uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tipo, a, b, ok := chaveDoRecebimento(recebimento)
	if !ok {
		return iqf.ErrRecebimentoNaoEncontrado
	}
	var nf *int64
	if tipo == "NF" {
		nf = &a
	}
	// INSERT ... SELECT: o recebimento tem de ser desta empresa. A trilha
	// (000569) recebe o registro no mesmo comando.
	tag, err := r.pool.Exec(ctx, `
		WITH gravada AS (
		INSERT INTO supplier_receipt_evaluation_overrides (enterprise_id, recebimento, fiscal_entry_id, criterio, nota, motivo, created_by)
		SELECT $1, $5, $6, $7, $8, $9, $10 WHERE (`+sqlRecebimentoDaEmpresa+`)
		ON CONFLICT (enterprise_id, recebimento, criterio) DO UPDATE SET
		       nota = EXCLUDED.nota, motivo = EXCLUDED.motivo, created_by = EXCLUDED.created_by, created_at = NOW()
		RETURNING enterprise_id, recebimento, criterio, nota, motivo, created_by)
		INSERT INTO supplier_receipt_evaluation_log (enterprise_id, recebimento, acao, criterio, nota, motivo, created_by)
		SELECT enterprise_id, recebimento, 'CORRECAO', criterio, nota, motivo, created_by FROM gravada`,
		empresa, tipo, a, b, recebimento, nf, string(c), nota, motivo, ator)
	if err != nil {
		return fmt.Errorf("gravando a correção do IQF: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return iqf.ErrRecebimentoNaoEncontrado
	}
	return nil
}

func (r *IQFRepository) RemoverCorrecao(ctx context.Context, recebimento string, c iqf.Criterio, ator uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	// A trilha guarda quem desfez e a nota que estava corrigida.
	_, err = r.pool.Exec(ctx, `
		WITH desfeita AS (
		DELETE FROM supplier_receipt_evaluation_overrides
		 WHERE enterprise_id = $1 AND recebimento = $2 AND criterio = $3
		RETURNING enterprise_id, recebimento, criterio, nota)
		INSERT INTO supplier_receipt_evaluation_log (enterprise_id, recebimento, acao, criterio, nota, created_by)
		SELECT enterprise_id, recebimento, 'CORRECAO_DESFEITA', criterio, nota, $4 FROM desfeita`,
		empresa, recebimento, string(c), ator)
	return err
}

func (r *IQFRepository) SalvarChecklist(ctx context.Context, recebimento string, c iqf.Checklist, ator uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tipo, a, b, ok := chaveDoRecebimento(recebimento)
	if !ok || tipo == "DV" {
		return iqf.ErrRecebimentoNaoEncontrado
	}
	var nf *int64
	if tipo == "NF" {
		nf = &a
	}
	obs := strings.TrimSpace(c.Observacao)
	tag, err := r.pool.Exec(ctx, `
		WITH respondido AS (
		INSERT INTO supplier_receipt_checklists (enterprise_id, recebimento, fiscal_entry_id, embalagem, identificacao,
		       agendamento, observacao, created_by)
		SELECT $1, $5, $6, $7, $8, $9, NULLIF($10, ''), $11 WHERE (`+sqlRecebimentoDaEmpresa+`)
		ON CONFLICT (enterprise_id, recebimento) DO UPDATE SET
		       embalagem = EXCLUDED.embalagem, identificacao = EXCLUDED.identificacao, agendamento = EXCLUDED.agendamento,
		       observacao = EXCLUDED.observacao, created_by = EXCLUDED.created_by, created_at = NOW()
		RETURNING enterprise_id, recebimento, embalagem, identificacao, agendamento, observacao, created_by)
		INSERT INTO supplier_receipt_evaluation_log (enterprise_id, recebimento, acao, motivo, embalagem, identificacao, agendamento, created_by)
		SELECT enterprise_id, recebimento, 'CHECKLIST', observacao, embalagem, identificacao, agendamento, created_by FROM respondido`,
		empresa, tipo, a, b, recebimento, nf, c.Embalagem, c.Identificacao, c.Agendamento, obs, ator)
	if err != nil {
		return fmt.Errorf("gravando o checklist do recebimento: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return iqf.ErrRecebimentoNaoEncontrado
	}
	return nil
}

// FornecedoresAvaliados: os fornecedores da empresa com nota aprovada,
// recebimento pelo pedido ou divergência da doca no período.
func (r *IQFRepository) FornecedoresAvaliados(ctx context.Context, de, ate time.Time) ([]iqf.FornecedorAvaliado, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		WITH fuso AS (SELECT COALESCE((SELECT timezone FROM enterprise_notification_settings WHERE enterprise_id = $1),
		                              'America/Sao_Paulo') AS tz),
		codigos AS (
		  SELECT fe.supplier_code AS code FROM fiscal_entries fe
		   WHERE fe.enterprise_id = $1 AND fe.supplier_code IS NOT NULL AND fe.status IN ('APPROVED', 'WRITTEN_OFF')
		     AND COALESCE(fe.is_active, TRUE) AND fe.data_entrada BETWEEN $2::date AND $3::date
		  UNION
		  SELECT po.supplier_code FROM stock_movements sm
		    CROSS JOIN fuso
		    JOIN enterprise e ON e.id = sm.enterprise_id
		    JOIN purchase_orders po ON po.code = sm.reference_code AND po.enterprise_code = e.code
		   WHERE sm.enterprise_id = $1 AND sm.reference_type = 'PURCHASE_ORDER' AND sm.movement_type = 'IN'
		     AND sm.reversed_by_movement_id IS NULL AND po.supplier_code IS NOT NULL
		     AND COALESCE(sm.movement_date, (sm.created_at AT TIME ZONE fuso.tz)::date) BETWEEN $2::date AND $3::date
		  UNION
		  SELECT d.supplier_code FROM receiving_divergences d
		    CROSS JOIN fuso
		    JOIN enterprise e ON e.code = d.enterprise_code AND e.id = $1
		   WHERE d.supplier_code IS NOT NULL AND d.affects_supplier_score AND d.resolution <> 'WAIVED' AND d.divergence_type <> 'OTHER'
		     AND (d.created_at AT TIME ZONE fuso.tz)::date BETWEEN $2::date AND $3::date)
		SELECT s.code, s.name FROM codigos c JOIN suppliers s ON s.code = c.code AND s.enterprise_id = $1
		 ORDER BY s.code`, empresa, de.Format("2006-01-02"), ate.Format("2006-01-02"))
	if err != nil {
		return nil, fmt.Errorf("listando os fornecedores avaliados: %w", err)
	}
	defer rows.Close()
	var out []iqf.FornecedorAvaliado
	for rows.Next() {
		var f iqf.FornecedorAvaliado
		if err := rows.Scan(&f.Code, &f.Nome); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *IQFRepository) LiberadoPorHomologacao(ctx context.Context, supplierCode int64, hoje time.Time) (bool, error) {
	codigo, err := tenant.Code(ctx)
	if err != nil {
		return false, err
	}
	var liberado bool
	err = r.pool.QueryRow(ctx, `
		SELECT h.iqf_score IS NULL AND h.status IN ('HOMOLOGATED', 'CONDITIONAL')
		       AND COALESCE(btrim(h.notes), '') <> '' AND (h.valid_until IS NULL OR h.valid_until >= $3::date)
		  FROM supplier_homologations h
		 WHERE h.enterprise_code = $1 AND h.supplier_code = $2
		 ORDER BY h.decided_at DESC, h.id DESC LIMIT 1`, codigo, supplierCode, hoje.Format("2006-01-02")).Scan(&liberado)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lendo a homologação do fornecedor %d: %w", supplierCode, err)
	}
	return liberado, nil
}

func (r *IQFRepository) NomeDoFornecedor(ctx context.Context, supplierCode int64) (string, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return "", err
	}
	var nome string
	err = r.pool.QueryRow(ctx, `SELECT name FROM suppliers WHERE enterprise_id = $1 AND code = $2`, empresa, supplierCode).Scan(&nome)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return nome, err
}

// Empresas: todas as empresas, para a foto mensal automática do IQF (roda
// fora de sessão; cada uma é fotografada na própria sessão).
func (r *IQFRepository) Empresas(ctx context.Context) ([]iqffoto.Empresa, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, code FROM enterprise ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("listando as empresas: %w", err)
	}
	defer rows.Close()
	var out []iqffoto.Empresa
	for rows.Next() {
		var e iqffoto.Empresa
		if err := rows.Scan(&e.ID, &e.Code); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
