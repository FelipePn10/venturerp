package fiscal

import (
	"time"

	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// ReformaPG implementa a parametrização da reforma tributária. A tabela
// oficial de cClassTrib é nacional (sem empresa); alíquotas, CFOP e notas são
// sempre filtrados pela empresa da sessão.
type ReformaPG struct {
	pool *pgxpool.Pool
}

func NewReformaPG(pool *pgxpool.Pool) *ReformaPG { return &ReformaPG{pool: pool} }

var _ repository.ReformaTributariaRepository = (*ReformaPG)(nil)

// ─── alíquotas ────────────────────────────────────────────────────────────────

func (r *ReformaPG) AliquotasDoAno(ctx context.Context, ano int) (*reforma.Aliquotas, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var a reforma.Aliquotas
	err = r.pool.QueryRow(ctx,
		`SELECT ibs_uf, ibs_mun, cbs FROM ibscbs_aliquotas WHERE enterprise_id = $1 AND ano = $2`,
		empresa, ano).Scan(&a.IBSUF, &a.IBSMun, &a.CBS)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lendo as alíquotas de IBS/CBS de %d: %w", ano, err)
	}
	a.Fonte = reforma.FonteEmpresa
	return &a, nil
}

func (r *ReformaPG) ListarAliquotas(ctx context.Context) ([]reforma.AliquotasCadastradas, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx,
		`SELECT ano, ibs_uf, ibs_mun, cbs, fundamento, updated_at, updated_by
		   FROM ibscbs_aliquotas WHERE enterprise_id = $1 ORDER BY ano`, empresa)
	if err != nil {
		return nil, fmt.Errorf("listando as alíquotas de IBS/CBS: %w", err)
	}
	defer rows.Close()
	out := []reforma.AliquotasCadastradas{}
	for rows.Next() {
		var c reforma.AliquotasCadastradas
		if err := rows.Scan(&c.Ano, &c.Aliquotas.IBSUF, &c.Aliquotas.IBSMun, &c.Aliquotas.CBS, &c.Fundamento, &c.UpdatedAt, &c.UpdatedBy); err != nil {
			return nil, err
		}
		c.Aliquotas.Fonte = reforma.FonteEmpresa
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *ReformaPG) SalvarAliquotas(ctx context.Context, ano int, a reforma.Aliquotas, fundamento string, actor uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO ibscbs_aliquotas (enterprise_id, ano, ibs_uf, ibs_mun, cbs, fundamento, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (enterprise_id, ano) DO UPDATE
		   SET ibs_uf = EXCLUDED.ibs_uf, ibs_mun = EXCLUDED.ibs_mun, cbs = EXCLUDED.cbs,
		       fundamento = EXCLUDED.fundamento, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		empresa, ano, a.IBSUF, a.IBSMun, a.CBS, fundamento, actor)
	if err != nil {
		return fmt.Errorf("gravando as alíquotas de IBS/CBS de %d: %w", ano, err)
	}
	return nil
}

func (r *ReformaPG) ExcluirAliquotas(ctx context.Context, ano int) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM ibscbs_aliquotas WHERE enterprise_id = $1 AND ano = $2`, empresa, ano)
	if err != nil {
		return fmt.Errorf("excluindo as alíquotas de IBS/CBS de %d: %w", ano, err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("não há alíquotas cadastradas para %d", ano))
	}
	return nil
}

// ─── tabela oficial ───────────────────────────────────────────────────────────

const colunasClassificacao = `cclass_trib, cst, cst_descricao, descricao, exige_tributacao, reducao_aliquota, diferimento,
	perc_reducao_ibs, perc_reducao_cbs, tipo_aliquota, tributacao_regular, aceita_nfe,
	vigencia_inicio, vigencia_fim, url_legislacao, versao_tabela`

func scanClassificacao(row pgx.Row) (reforma.ClassificacaoOficial, error) {
	var c reforma.ClassificacaoOficial
	err := row.Scan(&c.ClassTrib, &c.CST, &c.CSTDescricao, &c.Descricao, &c.ExigeTributacao, &c.ReducaoAliquota, &c.Diferimento,
		&c.PercReducaoIBS, &c.PercReducaoCBS, &c.TipoAliquota, &c.TributacaoRegular, &c.AceitaNFe,
		&c.VigenciaInicio, &c.VigenciaFim, &c.URLLegislacao, &c.VersaoTabela)
	return c, err
}

func (r *ReformaPG) ListarClassificacoes(ctx context.Context, cst, busca string, somenteNFe bool) ([]reforma.ClassificacaoOficial, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+colunasClassificacao+`
		  FROM ibscbs_classificacoes
		 WHERE ($1 = '' OR cst = $1)
		   AND ($2 = '' OR cclass_trib LIKE $2 || '%' OR descricao ILIKE '%' || $2 || '%' OR cst_descricao ILIKE '%' || $2 || '%')
		   AND (NOT $3 OR aceita_nfe)
		 ORDER BY cclass_trib`, strings.TrimSpace(cst), strings.TrimSpace(busca), somenteNFe)
	if err != nil {
		return nil, fmt.Errorf("listando a tabela de classificação tributária: %w", err)
	}
	defer rows.Close()
	out := []reforma.ClassificacaoOficial{}
	for rows.Next() {
		c, err := scanClassificacao(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *ReformaPG) BuscarClassificacoes(ctx context.Context, codigos []string) (map[string]reforma.ClassificacaoOficial, error) {
	out := map[string]reforma.ClassificacaoOficial{}
	if len(codigos) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT `+colunasClassificacao+` FROM ibscbs_classificacoes WHERE cclass_trib = ANY($1)`, codigos)
	if err != nil {
		return nil, fmt.Errorf("lendo a tabela de classificação tributária: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		c, err := scanClassificacao(rows)
		if err != nil {
			return nil, err
		}
		out[c.ClassTrib] = c
	}
	return out, rows.Err()
}

// ─── CFOP ─────────────────────────────────────────────────────────────────────

func (r *ReformaPG) ListarCFOP(ctx context.Context) ([]reforma.CFOPClassificacao, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT m.cfop, m.cclass_trib, c.descricao, m.observacao, m.updated_at, m.updated_by
		  FROM ibscbs_cfop_classificacoes m
		  JOIN ibscbs_classificacoes c ON c.cclass_trib = m.cclass_trib
		 WHERE m.enterprise_id = $1 ORDER BY m.cfop`, empresa)
	if err != nil {
		return nil, fmt.Errorf("listando o cClassTrib por CFOP: %w", err)
	}
	defer rows.Close()
	out := []reforma.CFOPClassificacao{}
	for rows.Next() {
		var m reforma.CFOPClassificacao
		if err := rows.Scan(&m.CFOP, &m.ClassTrib, &m.Descricao, &m.Observacao, &m.UpdatedAt, &m.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *ReformaPG) SalvarCFOP(ctx context.Context, cfop, classTrib string, observacao *string, actor uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO ibscbs_cfop_classificacoes (enterprise_id, cfop, cclass_trib, observacao, updated_by)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (enterprise_id, cfop) DO UPDATE
		   SET cclass_trib = EXCLUDED.cclass_trib, observacao = EXCLUDED.observacao,
		       updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		empresa, cfop, classTrib, observacao, actor)
	if err != nil {
		return fmt.Errorf("gravando o cClassTrib do CFOP %s: %w", cfop, err)
	}
	return nil
}

func (r *ReformaPG) ExcluirCFOP(ctx context.Context, cfop string) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM ibscbs_cfop_classificacoes WHERE enterprise_id = $1 AND cfop = $2`, empresa, cfop)
	if err != nil {
		return fmt.Errorf("excluindo o cClassTrib do CFOP %s: %w", cfop, err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("o CFOP %s não tem cClassTrib padrão cadastrado", cfop))
	}
	return nil
}

// ─── nota de saída ────────────────────────────────────────────────────────────

// CandidatosDaNota: a classificação fiscal é a de venda do item (código ou
// NCM), vigente na data de emissão; sem item cadastrado, a do NCM da linha. A
// classificação encontrada sem cClassTrib não procura outra: devolve vazio e a
// precedência cai para o padrão.
func (r *ReformaPG) CandidatosDaNota(ctx context.Context, exitID int64) (map[int64]reforma.Candidatos, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT it.id,
		       COALESCE(btrim(it.ibscbs_cclass_trib), ''),
		       COALESCE(btrim(m.cclass_trib), ''),
		       COALESCE((
		           SELECT NULLIF(btrim(f.cod_clas_trib), '')
		             FROM fiscal_classifications f
		             LEFT JOIN items i ON i.code = it.item_code AND i.enterprise_id = e.enterprise_id
		            WHERE f.enterprise_id = e.enterprise_id AND f.is_active
		              AND f.valid_from <= e.data_emissao AND (f.valid_until IS NULL OR f.valid_until >= e.data_emissao)
		              AND ((NULLIF(i.accounting_sale_fiscal_classification_code, '') IS NOT NULL
		                    AND (f.code::text = i.accounting_sale_fiscal_classification_code OR f.ncm = i.accounting_sale_fiscal_classification_code))
		                   OR (COALESCE(it.ncm, '') <> ''
		                    AND regexp_replace(COALESCE(f.ncm, ''), '[^0-9]', '', 'g') = regexp_replace(it.ncm, '[^0-9]', '', 'g')))
		            ORDER BY (f.code::text = COALESCE(i.accounting_sale_fiscal_classification_code, '')) DESC,
		                     (f.ncm = COALESCE(i.accounting_sale_fiscal_classification_code, '')) DESC,
		                     f.valid_from DESC, f.id DESC
		            LIMIT 1), ''),
		       -- Devolução: a linha devolvida (venda da empresa ou nota do fornecedor), da mesma empresa.
		       COALESCE(btrim(o.ibscbs_cclass_enviado), (SELECT k.cclass_trib FROM ibscbs_classificacoes k WHERE k.cclass_trib = btrim(ei.cclass_trib)), ''),
		       -- Ano das alíquotas da origem: antes do início da cobrança, as de 2026.
		       COALESCE(CASE WHEN COALESCE(oe.data_emissao, en.data_emissao)::date < DATE '`+reforma.InicioCobrancaSQL+`'
		                      AND EXTRACT(YEAR FROM COALESCE(oe.data_emissao, en.data_emissao)) >= 2027 THEN 2026
		                     ELSE EXTRACT(YEAR FROM COALESCE(oe.data_emissao, en.data_emissao))::int END, 0),
		       CASE WHEN en.id IS NULL THEN NULL
		            WHEN NOT COALESCE(ei.gera_credito_ibscbs, FALSE) OR COALESCE(ei.quantity, 0) <= 0 THEN 0
		            ELSE ROUND((COALESCE(ei.valor_ibs, 0) + COALESCE(ei.valor_cbs, 0)) * it.quantity / ei.quantity, 2) END
		  FROM fiscal_exit_items it
		  JOIN fiscal_exits e ON e.id = it.fiscal_exit_id
		  LEFT JOIN ibscbs_cfop_classificacoes m ON m.enterprise_id = e.enterprise_id AND m.cfop = it.cfop
		  LEFT JOIN fiscal_exit_items o ON e.finalidade IN (4, 5, 6) AND o.id = it.fiscal_exit_item_origem_id
		  LEFT JOIN fiscal_exits oe ON oe.id = o.fiscal_exit_id AND oe.enterprise_id = e.enterprise_id
		  LEFT JOIN fiscal_entry_items ei ON e.finalidade = 4 AND ei.id = it.fiscal_entry_item_id
		  LEFT JOIN fiscal_entries en ON en.id = ei.fiscal_entry_id AND en.enterprise_id = e.enterprise_id
		 WHERE it.fiscal_exit_id = $1 AND e.enterprise_id = $2`, exitID, empresa)
	if err != nil {
		return nil, fmt.Errorf("resolvendo o cClassTrib dos itens da nota %d: %w", exitID, err)
	}
	defer rows.Close()
	out := map[int64]reforma.Candidatos{}
	for rows.Next() {
		var id int64
		var c reforma.Candidatos
		var espelho string
		var ano int
		var credito *decimal.Decimal
		if err := rows.Scan(&id, &c.DoItem, &c.DoCFOP, &c.DaClassificacao, &espelho, &ano, &credito); err != nil {
			return nil, err
		}
		if ano > 0 { // a nota devolvida é desta empresa
			c.Espelho, c.AnoOrigem, c.CreditoOrigem = strings.TrimSpace(espelho), ano, credito
		}
		out[id] = c
	}
	return out, rows.Err()
}

func (r *ReformaPG) CompraGovDaNota(ctx context.Context, exitID int64) (reforma.CompraGov, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return reforma.CompraGov{}, err
	}
	var cg reforma.CompraGov
	var ente *int16
	var redutor *decimal.Decimal
	err = r.pool.QueryRow(ctx,
		`SELECT c.ente_governamental,
		        (SELECT g.redutor FROM ibscbs_redutor_compra_gov g WHERE g.ano = EXTRACT(YEAR FROM e.data_emissao)::int)
		   FROM fiscal_exits e
		   LEFT JOIN customers c ON c.code = e.customer_code AND c.enterprise_id = e.enterprise_id
		  WHERE e.id = $1 AND e.enterprise_id = $2`, exitID, empresa).Scan(&ente, &redutor)
	if errors.Is(err, pgx.ErrNoRows) {
		return cg, nil
	}
	if err != nil {
		return cg, fmt.Errorf("lendo a compra governamental da nota %d: %w", exitID, err)
	}
	if ente != nil {
		cg.Ente = int(*ente)
	}
	if redutor != nil {
		cg.Redutor = *redutor
	}
	return cg, nil
}

func (r *ReformaPG) ClientesEntesGovernamentais(ctx context.Context) ([]reforma.ClienteEnte, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT code, name, ente_governamental FROM customers
		WHERE enterprise_id = $1 AND ente_governamental IS NOT NULL ORDER BY name, code`, empresa)
	if err != nil {
		return nil, fmt.Errorf("listando os clientes entes governamentais: %w", err)
	}
	defer rows.Close()
	out := []reforma.ClienteEnte{}
	for rows.Next() {
		var c reforma.ClienteEnte
		var ente int16
		if err := rows.Scan(&c.Code, &c.Nome, &ente); err != nil {
			return nil, err
		}
		c.Ente = int(ente)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *ReformaPG) DefinirEnteDoCliente(ctx context.Context, code int64, ente *int) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE customers SET ente_governamental = $3 WHERE enterprise_id = $1 AND code = $2`, empresa, code, ente)
	if err != nil {
		return fmt.Errorf("gravando o ente governamental do cliente %d: %w", code, err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("cliente %d não encontrado", code))
	}
	return nil
}

func (r *ReformaPG) ListarRedutoresCompraGov(ctx context.Context) ([]reforma.RedutorDoAno, error) {
	rows, err := r.pool.Query(ctx, `SELECT ano, redutor, observacao, atualizado_em FROM ibscbs_redutor_compra_gov ORDER BY ano`)
	if err != nil {
		return nil, fmt.Errorf("listando o redutor das compras governamentais: %w", err)
	}
	defer rows.Close()
	out := []reforma.RedutorDoAno{}
	for rows.Next() {
		var x reforma.RedutorDoAno
		if err := rows.Scan(&x.Ano, &x.Redutor, &x.Observacao, &x.AtualizadoEm); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SalvarRedutorCompraGov: o redutor é nacional (art. 370) — global, como a
// agenda do ICMS interno.
func (r *ReformaPG) SalvarRedutorCompraGov(ctx context.Context, ano int, redutor decimal.Decimal, observacao *string, actor uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO ibscbs_redutor_compra_gov (ano, redutor, observacao, atualizado_por)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (ano) DO UPDATE SET redutor = EXCLUDED.redutor, observacao = EXCLUDED.observacao,
		    atualizado_por = EXCLUDED.atualizado_por, atualizado_em = now()`, ano, redutor, observacao, actor)
	if err != nil {
		return fmt.Errorf("gravando o redutor das compras governamentais de %d: %w", ano, err)
	}
	return nil
}

// CreditoPresumidoResiduos: NF-e de entrada própria autorizada (compra de
// pessoa física) pela emissão e NF-e recebida aprovada pela entrada, com linha
// 410016. Sucata de cobre (NCM 7404) não gera crédito (art. 170, § 3º).
func (r *ReformaPG) CreditoPresumidoResiduos(ctx context.Context, ano, mes int) ([]reforma.LinhaCreditoPresumido, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		WITH linhas AS (
		    SELECT 'PROPRIA' AS origem, e.id, e.numero_nf::bigint AS numero, e.data_emissao::date AS data,
		           COALESCE(e.razao_social_destinatario, '') AS fornecedor, COALESCE(it.ncm, '') AS ncm,
		           COALESCE(it.description, '') AS descricao, it.total_price AS valor
		      FROM fiscal_exit_items it
		      JOIN fiscal_exits e ON e.id = it.fiscal_exit_id
		     -- só a nota de entrada de compra (finalidade 1): devolução de venda e nota
		     -- de crédito também são entradas próprias e levam o cClassTrib da venda.
		     WHERE e.enterprise_id = $1 AND e.status = 'AUTHORIZED' AND e.tipo_documento = 0 AND e.is_active AND e.finalidade = 1
		       AND btrim(COALESCE(it.ibscbs_cclass_enviado, '')) = $4
		       AND EXTRACT(YEAR FROM e.data_emissao) = $2 AND EXTRACT(MONTH FROM e.data_emissao) = $3
		    UNION ALL
		    SELECT 'RECEBIDA', f.id, f.numero_nf::bigint, f.data_entrada::date, COALESCE(f.razao_social_emitente, ''),
		           COALESCE(fi.ncm, ''), COALESCE(fi.description, ''), fi.total_price
		      FROM fiscal_entry_items fi
		      JOIN fiscal_entries f ON f.id = fi.fiscal_entry_id
		     WHERE f.enterprise_id = $1 AND f.is_active AND f.status IN ('APPROVED','WRITTEN_OFF')
		       AND btrim(COALESCE(fi.cclass_trib, '')) = $4
		       -- a NF-e de entrada própria lançada também como recebida conta uma vez (pela própria).
		       AND NOT EXISTS (SELECT 1 FROM fiscal_exits px WHERE px.enterprise_id = f.enterprise_id AND px.is_active
		                          AND px.status = 'AUTHORIZED' AND px.chave_acesso = f.chave_acesso)
		       -- devolução/retorno do que a empresa vendeu não é compra de resíduo.
		       AND right(btrim(COALESCE(fi.cfop, '')), 3) NOT IN ('201','202','203','204','208','209','410','411','503','504','553','660','661','662','918','919')
		       AND EXTRACT(YEAR FROM f.data_entrada) = $2 AND EXTRACT(MONTH FROM f.data_entrada) = $3)
		SELECT l.origem, l.id, l.numero, l.data, l.fornecedor, l.ncm, l.descricao, l.valor,
		       COALESCE(p.perc_cbs, 0), COALESCE(p.perc_ibs, 0),
		       regexp_replace(l.ncm, '[^0-9]', '', 'g') LIKE '7404%' AS cobre
		  FROM linhas l
		  LEFT JOIN LATERAL (SELECT perc_cbs, perc_ibs FROM ibscbs_credito_presumido_residuos
		                      WHERE vigente_desde <= l.data ORDER BY vigente_desde DESC LIMIT 1) p ON TRUE
		 ORDER BY l.data, l.numero`, empresa, ano, mes, reforma.ClassTribResiduos)
	if err != nil {
		return nil, fmt.Errorf("levantando o crédito presumido de resíduos de %02d/%d: %w", mes, ano, err)
	}
	defer rows.Close()
	out := []reforma.LinhaCreditoPresumido{}
	cem := decimal.NewFromInt(100)
	for rows.Next() {
		var l reforma.LinhaCreditoPresumido
		var cobre bool
		if err := rows.Scan(&l.Origem, &l.NotaID, &l.Numero, &l.Data, &l.Fornecedor, &l.NCM, &l.Descricao, &l.Valor, &l.PercCBS, &l.PercIBS, &cobre); err != nil {
			return nil, err
		}
		if cobre {
			l.Excluida = "sucata de cobre (NCM 7404) não gera crédito presumido — LC 214/2025, art. 170, § 3º"
			l.PercCBS, l.PercIBS = decimal.Zero, decimal.Zero
		}
		l.CreditoCBS = l.Valor.Mul(l.PercCBS).Div(cem).Round(2)
		l.CreditoIBS = l.Valor.Mul(l.PercIBS).Div(cem).Round(2)
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *ReformaPG) CandidatosDasLinhas(ctx context.Context, data time.Time, linhas []reforma.LinhaCandidata) ([]reforma.Candidatos, error) {
	out := make([]reforma.Candidatos, len(linhas))
	if len(linhas) == 0 {
		return out, nil
	}
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	itens, ncms, cfops := make([]int64, len(linhas)), make([]string, len(linhas)), make([]string, len(linhas))
	for i, l := range linhas {
		if l.ItemCode != nil {
			itens[i] = *l.ItemCode
		}
		ncms[i], cfops[i] = l.NCM, l.CFOP
	}
	rows, err := r.pool.Query(ctx, `
		SELECT l.ord,
		       COALESCE(btrim(m.cclass_trib), ''),
		       COALESCE((
		           SELECT NULLIF(btrim(f.cod_clas_trib), '')
		             FROM fiscal_classifications f
		             LEFT JOIN items i ON i.code = NULLIF(l.item_code, 0) AND i.enterprise_id = $5
		            WHERE f.enterprise_id = $5 AND f.is_active
		              AND f.valid_from <= $4::date AND (f.valid_until IS NULL OR f.valid_until >= $4::date)
		              AND ((NULLIF(i.accounting_sale_fiscal_classification_code, '') IS NOT NULL
		                    AND (f.code::text = i.accounting_sale_fiscal_classification_code OR f.ncm = i.accounting_sale_fiscal_classification_code))
		                   OR (COALESCE(l.ncm, '') <> ''
		                    AND regexp_replace(COALESCE(f.ncm, ''), '[^0-9]', '', 'g') = regexp_replace(l.ncm, '[^0-9]', '', 'g')))
		            ORDER BY (f.code::text = COALESCE(i.accounting_sale_fiscal_classification_code, '')) DESC,
		                     (f.ncm = COALESCE(i.accounting_sale_fiscal_classification_code, '')) DESC,
		                     f.valid_from DESC, f.id DESC
		            LIMIT 1), '')
		  FROM unnest($1::bigint[], $2::text[], $3::text[]) WITH ORDINALITY AS l(item_code, ncm, cfop, ord)
		  LEFT JOIN ibscbs_cfop_classificacoes m ON m.enterprise_id = $5 AND m.cfop = l.cfop`,
		itens, ncms, cfops, data, empresa)
	if err != nil {
		return nil, fmt.Errorf("resolvendo o cClassTrib das linhas: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ord int
		var c reforma.Candidatos
		if err := rows.Scan(&ord, &c.DoCFOP, &c.DaClassificacao); err != nil {
			return nil, err
		}
		if ord >= 1 && ord <= len(out) {
			out[ord-1] = c
		}
	}
	return out, rows.Err()
}

func (r *ReformaPG) DefinirClassTribDoItem(ctx context.Context, exitID, itemID int64, classTrib *string) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var status string
	err = r.pool.QueryRow(ctx, `
		SELECT e.status FROM fiscal_exit_items it JOIN fiscal_exits e ON e.id = it.fiscal_exit_id
		 WHERE it.id = $1 AND it.fiscal_exit_id = $2 AND e.enterprise_id = $3`, itemID, exitID, empresa).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError(fmt.Sprintf("a linha %d não pertence à NF-e %d", itemID, exitID))
	}
	if err != nil {
		return fmt.Errorf("lendo a linha %d da NF-e %d: %w", itemID, exitID, err)
	}
	// Mesmos estados em que a nota ainda pode ser transmitida.
	if status != "DRAFT" && status != "REJECTED" {
		return errorsuc.NewValidationError("a classificação tributária só muda em nota em rascunho ou rejeitada")
	}
	_, err = r.pool.Exec(ctx, `UPDATE fiscal_exit_items SET ibscbs_cclass_trib = $1 WHERE id = $2 AND fiscal_exit_id = $3`, classTrib, itemID, exitID)
	if err != nil {
		return fmt.Errorf("gravando o cClassTrib da linha %d: %w", itemID, err)
	}
	return nil
}

func (r *ReformaPG) GravarRetrato(ctx context.Context, exitID int64, itens []reforma.RetratoItem, totalIBS, totalCBS decimal.Decimal) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE fiscal_exits SET valor_ibs = $1, valor_cbs = $2 WHERE id = $3 AND enterprise_id = $4`,
		totalIBS, totalCBS, exitID, empresa)
	if err != nil {
		return fmt.Errorf("gravando os totais de IBS/CBS da NF-e %d: %w", exitID, err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("NF-e %d não encontrada", exitID))
	}
	for _, it := range itens {
		g := it.Grupo
		var base, ufAliq, ufValor, munAliq, munValor, cbsAliq, cbsValor *decimal.Decimal
		if g.ComValores {
			base, ufAliq, ufValor = &g.Base, &g.IBSUF.AliquotaEfetiva, &g.IBSUF.Valor
			munAliq, munValor, cbsAliq, cbsValor = &g.IBSMun.AliquotaEfetiva, &g.IBSMun.Valor, &g.CBS.AliquotaEfetiva, &g.CBS.Valor
		}
		if _, err := tx.Exec(ctx, `
			UPDATE fiscal_exit_items
			   SET ibscbs_cst_enviado = $1, ibscbs_cclass_enviado = $2, ibscbs_origem = $3, ibscbs_base = $4,
			       ibs_uf_aliquota_efetiva = $5, ibs_uf_valor = $6, ibs_mun_aliquota_efetiva = $7, ibs_mun_valor = $8,
			       cbs_aliquota_efetiva = $9, cbs_valor = $10
			 WHERE id = $11 AND fiscal_exit_id = $12`,
			g.CST, g.ClassTrib, it.Origem, base, ufAliq, ufValor, munAliq, munValor, cbsAliq, cbsValor, it.ItemID, exitID); err != nil {
			return fmt.Errorf("gravando o IBS/CBS da linha %d: %w", it.ItemID, err)
		}
	}
	return tx.Commit(ctx)
}

// ─── modo ─────────────────────────────────────────────────────────────────────

func (r *ReformaPG) Parametros(ctx context.Context) (reforma.Parametros, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return reforma.Parametros{}, err
	}
	p := reforma.Parametros{Modo: reforma.ModoAutomatico, Cobranca: reforma.CobrancaPorFora}
	var modo, cobranca string
	err = r.pool.QueryRow(ctx, `SELECT modo, cobranca, motivo, updated_at, updated_by,
	        simples_aliq_ibs, simples_aliq_cbs, simples_atividade, simples_regime_regular
	   FROM ibscbs_parametros WHERE enterprise_id = $1`, empresa).
		Scan(&modo, &cobranca, &p.Motivo, &p.UpdatedAt, &p.UpdatedBy,
			&p.Simples.AliqIBS, &p.Simples.AliqCBS, &p.Simples.Atividade, &p.Simples.RegimeRegular)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("lendo o modo da reforma tributária: %w", err)
	}
	p.Modo, p.Cobranca = reforma.Modo(modo), reforma.Cobranca(cobranca)
	return p, nil
}

func (r *ReformaPG) SalvarParametros(ctx context.Context, p reforma.Parametros, actor uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO ibscbs_parametros (enterprise_id, modo, cobranca, motivo, updated_by,
		       simples_aliq_ibs, simples_aliq_cbs, simples_atividade, simples_regime_regular)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (enterprise_id) DO UPDATE SET modo = EXCLUDED.modo, cobranca = EXCLUDED.cobranca, motivo = EXCLUDED.motivo,
		       simples_aliq_ibs = EXCLUDED.simples_aliq_ibs, simples_aliq_cbs = EXCLUDED.simples_aliq_cbs,
		       simples_atividade = EXCLUDED.simples_atividade, simples_regime_regular = EXCLUDED.simples_regime_regular,
		       updated_by = EXCLUDED.updated_by, updated_at = NOW()`, empresa, string(p.Modo), string(cobrancaOuPadrao(p.Cobranca)), p.Motivo, actor,
		p.Simples.AliqIBS, p.Simples.AliqCBS, atividadeOuPadrao(p.Simples.Atividade), p.Simples.RegimeRegular)
	if err != nil {
		return fmt.Errorf("gravando o modo da reforma tributária: %w", err)
	}
	return nil
}

func atividadeOuPadrao(a string) string {
	if a == "" {
		return reforma.AtividadePadrao
	}
	return a
}

func cobrancaOuPadrao(c reforma.Cobranca) reforma.Cobranca {
	if c == "" {
		return reforma.CobrancaPorFora
	}
	return c
}

// contasDaProntidao: coluna de accounting_posting_params × nome na tela.
// contasDaProntidao: as contas de IBS/CBS e a chave que liga o lançamento que
// as usa — a saída (vendas e a recolher) e a entrada (a recuperar).
var contasDaProntidao = []struct{ coluna, nome, chave string }{
	{"ibs_vendas_account_id", "IBS sobre vendas", "contabilizar_saidas"}, {"ibs_recolher_account_id", "IBS a recolher", "contabilizar_saidas"},
	{"cbs_vendas_account_id", "CBS sobre vendas", "contabilizar_saidas"}, {"cbs_recolher_account_id", "CBS a recolher", "contabilizar_saidas"},
	{"ibs_recuperar_account_id", "IBS a recuperar", "contabilizar_entrada"}, {"cbs_recuperar_account_id", "CBS a recuperar", "contabilizar_entrada"},
}

// FatosDaProntidao levanta, da empresa da sessão, o que a prontidão de 2027 avalia.
func (r *ReformaPG) FatosDaProntidao(ctx context.Context, desde time.Time) (reforma.FatosDaEmpresa, error) {
	var f reforma.FatosDaEmpresa
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return f, err
	}
	var regime *string
	err = r.pool.QueryRow(ctx, `SELECT regime_tributario FROM fiscal_configs WHERE enterprise_id = $1`, empresa).Scan(&regime)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return f, fmt.Errorf("lendo o regime da empresa: %w", err)
	}
	if regime != nil {
		f.Regime = *regime
	}

	var modo *string
	err = r.pool.QueryRow(ctx, `SELECT modo, simples_regime_regular OR (simples_aliq_ibs IS NOT NULL AND simples_aliq_cbs IS NOT NULL)
	   FROM ibscbs_parametros WHERE enterprise_id = $1`, empresa).Scan(&modo, &f.SimplesPronto)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		f.Modo = reforma.ModoAutomatico
	case err != nil:
		return f, fmt.Errorf("lendo os parâmetros da reforma: %w", err)
	default:
		f.ParametrosGravados, f.Modo = true, reforma.Modo(*modo)
	}

	sel := make([]string, len(contasDaProntidao))
	for i, c := range contasDaProntidao {
		sel[i] = "(" + c.chave + " AND " + c.coluna + " IS NULL)"
	}
	faltam := make([]bool, len(contasDaProntidao))
	dest := make([]any, len(faltam))
	for i := range faltam {
		dest[i] = &faltam[i]
	}
	err = r.pool.QueryRow(ctx, `SELECT `+strings.Join(sel, ", ")+` FROM accounting_posting_params WHERE enterprise_id = $1`, empresa).Scan(dest...)
	// Sem parâmetros a empresa não contabiliza nada automaticamente: nenhuma conta falta.
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return f, fmt.Errorf("lendo as contas de IBS/CBS: %w", err)
	}
	for i, falta := range faltam {
		if falta {
			f.ContasFaltando = append(f.ContasFaltando, contasDaProntidao[i].nome)
		}
	}

	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT i.cfop
		  FROM fiscal_exit_items i
		  JOIN fiscal_exits x ON x.id = i.fiscal_exit_id
		 WHERE x.enterprise_id = $1 AND x.status = 'AUTHORIZED' AND x.data_emissao >= $2
		   AND NOT EXISTS (SELECT 1 FROM ibscbs_cfop_classificacoes m WHERE m.enterprise_id = $1 AND m.cfop = i.cfop)
		 ORDER BY i.cfop`, empresa, desde)
	if err != nil {
		return f, fmt.Errorf("listando os CFOPs usados: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cfop string
		if err := rows.Scan(&cfop); err != nil {
			return f, err
		}
		if reforma.CFOPEspecial(cfop) {
			f.CFOPsSemClassTrib = append(f.CFOPsSemClassTrib, cfop)
		}
	}
	if err := rows.Err(); err != nil {
		return f, err
	}
	rows.Close()

	if err := r.pool.QueryRow(ctx, `
		SELECT count(*) FROM nfse
		 WHERE enterprise_id = $1 AND is_active AND data_emissao >= $2
		   AND COALESCE(btrim(codigo_nbs), '') = ''
		   AND COALESCE(status, '') <> 'CANCELADA'`, empresa, desde).Scan(&f.NFSeSemNBS); err != nil {
		return f, fmt.Errorf("contando as NFS-e sem NBS: %w", err)
	}

	// O NCM é tabela global; a empresa entra pela nota.
	ncms, err := r.pool.Query(ctx, `
		SELECT DISTINCT i.ncm
		  FROM fiscal_exit_items i
		  JOIN fiscal_exits x ON x.id = i.fiscal_exit_id
		  LEFT JOIN ncm_tax_table n ON n.ncm = i.ncm AND n.is_active
		 WHERE x.enterprise_id = $1 AND x.status = 'AUTHORIZED' AND x.data_emissao >= $2
		   AND i.valor_ipi > 0 AND COALESCE(i.ncm, '') <> '' AND NOT COALESCE(n.ipi_mantido_zfm, FALSE)
		 ORDER BY i.ncm`, empresa, desde)
	if err != nil {
		return f, fmt.Errorf("listando os NCMs com IPI: %w", err)
	}
	defer ncms.Close()
	for ncms.Next() {
		var ncm string
		if err := ncms.Scan(&ncm); err != nil {
			return f, err
		}
		f.NCMsComIPI = append(f.NCMsComIPI, ncm)
	}
	return f, ncms.Err()
}
