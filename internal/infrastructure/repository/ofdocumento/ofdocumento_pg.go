// Package ofdocumento grava os documentos congelados da OF e a ciência.
package ofdocumento

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/FelipePn10/panossoerp/internal/domain/ofdocumento"
	"github.com/FelipePn10/panossoerp/internal/domain/quality/documento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

type PG struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *PG { return &PG{pool: pool} }

var _ ofdocumento.Repository = (*PG)(nil)

// db: pool ou transação (o leitor do posto inicia OF e etapa na própria tx).
type db interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// candidatos: documentos ativos vinculados ao item da OF (vale para a OF
// toda), às etapas (pela etapa do roteiro e pela operação de biblioteca) e aos
// planos de inspeção do item (da etapa ou do item todo).
const sqlCandidatos = `
WITH ordem AS (
    SELECT id, item_code FROM production_orders WHERE id = $1 AND enterprise_id = $2
), etapas AS (
    SELECT poo.id AS etapa_id, poo.route_operation_id, ro.operation_id
      FROM production_order_operations poo
      JOIN ordem o ON o.id = poo.production_order_id
      LEFT JOIN route_operations ro ON ro.id = poo.route_operation_id
), cand AS (
    SELECT l.document_id, NULL::bigint AS etapa_id, 'ITEM' AS origem
      FROM quality_document_links l JOIN ordem o ON l.item_code = o.item_code
     WHERE l.enterprise_id = $2 AND l.alvo = 'ITEM'
    UNION ALL
    SELECT l.document_id, e.etapa_id, 'ETAPA'
      FROM quality_document_links l JOIN etapas e ON l.route_operation_id = e.route_operation_id
     WHERE l.enterprise_id = $2 AND l.alvo = 'ETAPA'
    UNION ALL
    SELECT l.document_id, e.etapa_id, 'OPERACAO'
      FROM quality_document_links l JOIN etapas e ON l.operation_id = e.operation_id
     WHERE l.enterprise_id = $2 AND l.alvo = 'OPERACAO'
    UNION ALL
    SELECT l.document_id, e.etapa_id, 'PLANO_INSPECAO'
      FROM quality_document_links l
      JOIN inspection_plans p ON p.id = l.inspection_plan_id
      JOIN ordem o ON o.item_code = p.item_code
      LEFT JOIN etapas e ON e.route_operation_id = p.route_operation_id
     WHERE l.enterprise_id = $2 AND l.alvo = 'PLANO_INSPECAO' AND p.is_active
       AND (p.route_operation_id IS NULL OR e.etapa_id IS NOT NULL)
)
SELECT c.document_id, c.etapa_id, c.origem, d.codigo,
       EXISTS (SELECT 1 FROM quality_document_revisions v WHERE v.document_id = d.id AND v.status = 'VIGENTE'),
       d.exige_vigente_para_of
  FROM cand c JOIN quality_documents d ON d.id = c.document_id AND d.enterprise_id = $2 AND d.ativo`

func (r *PG) Candidatos(ctx context.Context, ordem int64) ([]ofdocumento.Candidato, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	return candidatos(ctx, r.pool, empresa, ordem)
}

func candidatos(ctx context.Context, q db, empresa, ordem int64) ([]ofdocumento.Candidato, error) {
	rows, err := q.Query(ctx, sqlCandidatos, ordem, empresa)
	if err != nil {
		return nil, fmt.Errorf("documentos da OF: %w", err)
	}
	defer rows.Close()
	var out []ofdocumento.Candidato
	for rows.Next() {
		var c ofdocumento.Candidato
		if err := rows.Scan(&c.DocumentoID, &c.EtapaID, &c.Origem, &c.Codigo, &c.TemVigente, &c.ExigeVigente); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// travarOrdem confere a OF na empresa e devolve a situação, travando a linha.
func travarOrdem(ctx context.Context, tx pgx.Tx, ordem, empresa int64) (string, error) {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM production_orders WHERE id=$1 AND enterprise_id=$2 FOR UPDATE`, ordem, empresa).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domainerr.NewNotFound(fmt.Sprintf("OF %d não encontrada", ordem))
	}
	return status, err
}

const sqlInserirCongelado = `
INSERT INTO production_order_documents (enterprise_id, production_order_id, production_order_operation_id, document_id, revision_id, origem, congelado_por)
SELECT $1, $2, $3, $4, v.id, $5, $6 FROM quality_document_revisions v
 WHERE v.document_id = $4 AND v.enterprise_id = $1 AND v.status = 'VIGENTE'`

func (r *PG) Congelar(ctx context.Context, ordem int64, cs []ofdocumento.Candidato, ator uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	status, err := travarOrdem(ctx, tx, ordem, empresa)
	if err != nil {
		return err
	}
	// OF em andamento já tem o seu congelado: só o PCP troca (Atualizar).
	if status != "OPEN" {
		return tx.Commit(ctx)
	}
	if err := gravarCongelado(ctx, tx, empresa, ordem, cs, ator); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func gravarCongelado(ctx context.Context, q db, empresa, ordem int64, cs []ofdocumento.Candidato, ator uuid.UUID) error {
	if _, err := q.Exec(ctx, `DELETE FROM production_order_documents WHERE enterprise_id=$1 AND production_order_id=$2`, empresa, ordem); err != nil {
		return err
	}
	for _, c := range cs {
		if _, err := q.Exec(ctx, sqlInserirCongelado, empresa, ordem, c.EtapaID, c.DocumentoID, c.Origem, ator); err != nil {
			return fmt.Errorf("congelando o documento %s: %w", c.Codigo, err)
		}
	}
	return nil
}

// LiberarNaTx confere e congela os documentos dentro da transação de quem
// inicia a OF (o leitor do posto, que não passa pelo use case).
func LiberarNaTx(ctx context.Context, tx pgx.Tx, empresa, ordem int64, ator uuid.UUID) error {
	cs, err := candidatos(ctx, tx, empresa, ordem)
	if err != nil {
		return err
	}
	if err := ofdocumento.ConferirLiberacao(cs); err != nil {
		return err
	}
	return gravarCongelado(ctx, tx, empresa, ordem, ofdocumento.Consolidar(cs), ator)
}

// ConferirCienciaNaTx: a mesma trava de ciência do início da etapa pela tela,
// para a etapa que o leitor do posto põe em andamento.
func ConferirCienciaNaTx(ctx context.Context, tx pgx.Tx, empresa, etapa int64, usuario uuid.UUID) error {
	docs, err := congelados(ctx, tx, empresa, filtroDaEtapa, etapa, usuario)
	if err != nil {
		return err
	}
	return ofdocumento.ConferirInicioDaEtapa(docs, etapa)
}

// sqlListar: congelados quando a OF já saiu de OPEN; senão, a prévia (a
// vigente de cada candidato), montada pelo use case com Candidatos.
const sqlCongelados = `
SELECT pod.id, d.id, d.codigo, d.titulo, d.tipo, d.mostrar_no_posto, d.imprimir_com_of, d.exige_ciencia, d.exige_vigente_para_of,
       pod.origem, pod.production_order_operation_id, poo.sequence, COALESCE(poo.operation_name, ''),
       rv.id, rv.revisao, rv.conteudo,
       (SELECT v.revisao FROM quality_document_revisions v WHERE v.document_id = d.id AND v.status = 'VIGENTE'),
       pod.congelado_em,
       (SELECT max(a.acknowledged_at) FROM production_order_document_acks a
         WHERE a.order_document_id = pod.id AND a.user_id = $3 AND a.revision_id = pod.revision_id)
  FROM production_order_documents pod
  JOIN quality_documents d ON d.id = pod.document_id
  JOIN quality_document_revisions rv ON rv.id = pod.revision_id
  LEFT JOIN production_order_operations poo ON poo.id = pod.production_order_operation_id
 WHERE pod.enterprise_id = $1 AND %s
 ORDER BY poo.sequence NULLS FIRST, d.codigo`

func congelados(ctx context.Context, q db, empresa int64, filtro string, arg int64, usuario uuid.UUID) ([]ofdocumento.Documento, error) {
	rows, err := q.Query(ctx, fmt.Sprintf(sqlCongelados, filtro), empresa, arg, usuario)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ofdocumento.Documento{}
	for rows.Next() {
		var d ofdocumento.Documento
		if err := rows.Scan(&d.ID, &d.DocumentoID, &d.Codigo, &d.Titulo, &d.Tipo, &d.MostrarNoPosto, &d.ImprimirComOF, &d.ExigeCiencia, &d.ExigeVigenteParaOF,
			&d.Origem, &d.EtapaID, &d.Sequencia, &d.EtapaNome, &d.RevisaoID, &d.Revisao, &d.Conteudo, &d.RevisaoVigente, &d.CongeladoEm, &d.CienciaEm); err != nil {
			return nil, err
		}
		d.Arquivos = []documento.ArquivoDaRevisao{}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, carregarArquivos(ctx, q, empresa, out)
}

func carregarArquivos(ctx context.Context, q db, empresa int64, docs []ofdocumento.Documento) error {
	if len(docs) == 0 {
		return nil
	}
	revs := make([]int64, 0, len(docs))
	for _, d := range docs {
		revs = append(revs, d.RevisaoID)
	}
	rows, err := q.Query(ctx, `
		SELECT f.revision_id, f.ordem, a.id, a.nome, a.tipo_conteudo, a.formato, a.tamanho, a.sha256, a.created_by, a.created_at
		  FROM quality_document_revision_files f JOIN arquivos a ON a.id = f.arquivo_id AND a.enterprise_id = f.enterprise_id
		 WHERE f.enterprise_id = $1 AND f.revision_id = ANY($2) ORDER BY f.revision_id, f.ordem, f.id`, empresa, revs)
	if err != nil {
		return err
	}
	defer rows.Close()
	porRev := map[int64][]documento.ArquivoDaRevisao{}
	for rows.Next() {
		var rev int64
		var a documento.ArquivoDaRevisao
		var formato string
		if err := rows.Scan(&rev, &a.Ordem, &a.ID, &a.Nome, &a.MIME, &formato, &a.Tamanho, &a.SHA256, &a.CriadoPor, &a.CriadoEm); err != nil {
			return err
		}
		a.Formato = arquivo.Formato(formato)
		porRev[rev] = append(porRev[rev], a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range docs {
		if a := porRev[docs[i].RevisaoID]; a != nil {
			docs[i].Arquivos = a
		}
	}
	return nil
}

func (r *PG) Listar(ctx context.Context, ordem int64, usuario uuid.UUID) ([]ofdocumento.Documento, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var status string
	err = r.pool.QueryRow(ctx, `SELECT status FROM production_orders WHERE id=$1 AND enterprise_id=$2`, ordem, empresa).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainerr.NewNotFound(fmt.Sprintf("OF %d não encontrada", ordem))
	}
	if err != nil {
		return nil, err
	}
	if status != "OPEN" {
		return congelados(ctx, r.pool, empresa, "pod.production_order_id = $2", ordem, usuario)
	}
	return r.previa(ctx, empresa, ordem)
}

// previa: a OF ainda aberta mostra o que será congelado (revisão vigente de
// hoje). Documento sem vigente aparece sem revisão.
func (r *PG) previa(ctx context.Context, empresa, ordem int64) ([]ofdocumento.Documento, error) {
	cands, err := r.Candidatos(ctx, ordem)
	if err != nil {
		return nil, err
	}
	cands = ofdocumento.Consolidar(cands)
	out := []ofdocumento.Documento{}
	for _, c := range cands {
		var d ofdocumento.Documento
		var revID *int64
		var rev *int
		err := r.pool.QueryRow(ctx, `
			SELECT d.id, d.codigo, d.titulo, d.tipo, d.mostrar_no_posto, d.imprimir_com_of, d.exige_ciencia, d.exige_vigente_para_of,
			       v.id, v.revisao, v.conteudo,
			       (SELECT poo.sequence FROM production_order_operations poo WHERE poo.id = $3),
			       COALESCE((SELECT poo.operation_name FROM production_order_operations poo WHERE poo.id = $3), '')
			  FROM quality_documents d
			  LEFT JOIN quality_document_revisions v ON v.document_id = d.id AND v.status = 'VIGENTE'
			 WHERE d.id = $1 AND d.enterprise_id = $2`, c.DocumentoID, empresa, c.EtapaID).
			Scan(&d.DocumentoID, &d.Codigo, &d.Titulo, &d.Tipo, &d.MostrarNoPosto, &d.ImprimirComOF, &d.ExigeCiencia, &d.ExigeVigenteParaOF,
				&revID, &rev, &d.Conteudo, &d.Sequencia, &d.EtapaNome)
		if err != nil {
			return nil, err
		}
		d.Origem, d.EtapaID, d.Arquivos = c.Origem, c.EtapaID, []documento.ArquivoDaRevisao{}
		if revID != nil {
			d.RevisaoID, d.Revisao, d.RevisaoVigente = *revID, *rev, rev
		}
		out = append(out, d)
	}
	return out, carregarArquivos(ctx, r.pool, empresa, out)
}

const filtroDaEtapa = `pod.production_order_id = (SELECT production_order_id FROM production_order_operations WHERE id = $2)
	AND (pod.production_order_operation_id IS NULL OR pod.production_order_operation_id = $2)`

func (r *PG) DaEtapa(ctx context.Context, etapa int64, usuario uuid.UUID) ([]ofdocumento.Documento, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	return congelados(ctx, r.pool, empresa, filtroDaEtapa, etapa, usuario)
}

func (r *PG) Ciencia(ctx context.Context, ordem, linha int64, usuario uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO production_order_document_acks (enterprise_id, order_document_id, user_id, revision_id)
		SELECT pod.enterprise_id, pod.id, $4, pod.revision_id
		  FROM production_order_documents pod JOIN production_orders po ON po.id = pod.production_order_id
		 WHERE pod.id = $1 AND pod.production_order_id = $2 AND pod.enterprise_id = $3 AND po.status = 'IN_PROGRESS'
		ON CONFLICT (order_document_id, user_id, revision_id) DO NOTHING`, linha, ordem, empresa, usuario)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		// Já tinha ciência (conflito) ou a linha não é desta OF em andamento.
		var existe bool
		if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM production_order_document_acks a JOIN production_order_documents pod ON pod.id = a.order_document_id
			WHERE a.order_document_id=$1 AND pod.production_order_id=$2 AND a.enterprise_id=$3 AND a.user_id=$4 AND a.revision_id = pod.revision_id)`,
			linha, ordem, empresa, usuario).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return domainerr.NewValidation("documento não encontrado nesta OF em andamento")
		}
	}
	return nil
}

func (r *PG) Atualizar(ctx context.Context, ordem int64, cs []ofdocumento.Candidato, motivo string, ator uuid.UUID) (int, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	status, err := travarOrdem(ctx, tx, ordem, empresa)
	if err != nil {
		return 0, err
	}
	if status != "IN_PROGRESS" {
		return 0, domainerr.NewValidation("só a OF em andamento tem documentos congelados para atualizar")
	}
	mudou := 0
	for _, c := range cs {
		var linha *int64
		var revAtual *int
		var vigenteID *int64
		var vigente *int
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT pod.id FROM production_order_documents pod WHERE pod.production_order_id=$1 AND pod.document_id=$2
			          AND pod.production_order_operation_id IS NOT DISTINCT FROM $3),
			       (SELECT rv.revisao FROM production_order_documents pod JOIN quality_document_revisions rv ON rv.id = pod.revision_id
			         WHERE pod.production_order_id=$1 AND pod.document_id=$2 AND pod.production_order_operation_id IS NOT DISTINCT FROM $3),
			       v.id, v.revisao
			  FROM (SELECT 1) x LEFT JOIN quality_document_revisions v ON v.document_id=$2 AND v.enterprise_id=$4 AND v.status='VIGENTE'`,
			ordem, c.DocumentoID, c.EtapaID, empresa).Scan(&linha, &revAtual, &vigenteID, &vigente); err != nil {
			return 0, err
		}
		if vigenteID == nil || (revAtual != nil && *revAtual == *vigente) {
			continue
		}
		if linha == nil {
			if _, err := tx.Exec(ctx, sqlInserirCongelado, empresa, ordem, c.EtapaID, c.DocumentoID, c.Origem, ator); err != nil {
				return 0, err
			}
		} else {
			// A ciência fica no histórico (é da revisão antiga); a nova pede outra.
			if _, err := tx.Exec(ctx, `UPDATE production_order_documents SET revision_id=$2, congelado_em=now(), congelado_por=$3, updated_at=now()
				WHERE id=$1`, *linha, *vigenteID, ator); err != nil {
				return 0, err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO production_order_document_events (enterprise_id, production_order_id, document_id, revisao_de, revisao_para, motivo, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, empresa, ordem, c.DocumentoID, revAtual, *vigente, motivo, ator); err != nil {
			return 0, err
		}
		mudou++
	}
	return mudou, tx.Commit(ctx)
}

func (r *PG) Eventos(ctx context.Context, ordem int64) ([]ofdocumento.Evento, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT d.codigo, e.revisao_de, e.revisao_para, e.motivo, COALESCE(u.name, ''), e.created_at
		  FROM production_order_document_events e
		  JOIN quality_documents d ON d.id = e.document_id
		  LEFT JOIN users u ON u.id = e.created_by
		 WHERE e.enterprise_id = $1 AND e.production_order_id = $2 ORDER BY e.created_at DESC, e.id DESC`, empresa, ordem)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ofdocumento.Evento{}
	for rows.Next() {
		var e ofdocumento.Evento
		if err := rows.Scan(&e.Codigo, &e.RevisaoDe, &e.RevisaoPara, &e.Motivo, &e.Usuario, &e.Em); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
