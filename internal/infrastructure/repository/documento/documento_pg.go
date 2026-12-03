// Package documento grava documentos controlados e suas revisões.
package documento

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	dom "github.com/FelipePn10/panossoerp/internal/domain/quality/documento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

type PG struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *PG { return &PG{pool: pool} }

var _ dom.Repository = (*PG)(nil)

const colunasRev = `id, document_id, revisao, status, descricao_mudanca, conteudo, arquivo_nome, arquivo_tipo, arquivo IS NOT NULL,
	elaborado_por, elaborado_em, aprovado_por, vigente_desde, obsoleta_em`

func scanRev(row pgx.Row) (*dom.Revisao, error) {
	var r dom.Revisao
	if err := row.Scan(&r.ID, &r.DocumentoID, &r.Revisao, &r.Status, &r.DescricaoMudanca, &r.Conteudo, &r.ArquivoNome, &r.ArquivoTipo,
		&r.TemArquivo, &r.ElaboradoPor, &r.ElaboradoEm, &r.AprovadoPor, &r.VigenteDesde, &r.ObsoletaEm); err != nil {
		return nil, err
	}
	return &r, nil
}

func traduzirVinculo(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return errorsuc.NewValidationError("o vínculo do documento aponta para um cadastro que não existe nesta empresa")
	}
	return err
}

func (r *PG) Salvar(ctx context.Context, d *dom.Documento, ator uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if d.ID == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO quality_documents (enterprise_id, codigo, titulo, tipo, area, ativo, created_by,
				mostrar_no_posto, imprimir_com_of, exige_ciencia, exige_vigente_para_of)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id, created_at`, empresa, d.Codigo, d.Titulo, d.Tipo, d.Area, d.Ativo, ator,
			d.MostrarNoPosto, d.ImprimirComOF, d.ExigeCiencia, d.ExigeVigenteParaOF).
			Scan(&d.ID, &d.CreatedAt)
	} else {
		var tag pgconn.CommandTag
		tag, err = tx.Exec(ctx, `UPDATE quality_documents SET codigo=$3, titulo=$4, tipo=$5, area=$6, ativo=$7,
				mostrar_no_posto=$8, imprimir_com_of=$9, exige_ciencia=$10, exige_vigente_para_of=$11, updated_at=now()
			 WHERE enterprise_id=$1 AND id=$2`, empresa, d.ID, d.Codigo, d.Titulo, d.Tipo, d.Area, d.Ativo,
			d.MostrarNoPosto, d.ImprimirComOF, d.ExigeCiencia, d.ExigeVigenteParaOF)
		if err == nil && tag.RowsAffected() == 0 {
			return errorsuc.NewNotFoundError(fmt.Sprintf("documento %d", d.ID))
		}
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return errorsuc.NewValidationError(fmt.Sprintf("já existe um documento com o código %s", d.Codigo))
	}
	if err != nil {
		return fmt.Errorf("gravando o documento: %w", err)
	}
	// Vínculos nil: a gravação não mexe neles (cliente antigo que não os conhece).
	if d.Vinculos != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM quality_document_links WHERE enterprise_id=$1 AND document_id=$2`, empresa, d.ID); err != nil {
			return err
		}
		for _, v := range d.Vinculos {
			if _, err := tx.Exec(ctx, `INSERT INTO quality_document_links
					(enterprise_id, document_id, alvo, item_code, route_operation_id, operation_id, inspection_plan_id, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, empresa, d.ID, v.Alvo, v.ItemCode, v.RouteOperationID, v.OperationID, v.InspectionPlanID, ator); err != nil {
				return traduzirVinculo(err)
			}
		}
	}
	return tx.Commit(ctx)
}

const colunasDoc = `d.id, d.codigo, d.titulo, d.tipo, d.area, d.ativo, d.created_at,
	d.mostrar_no_posto, d.imprimir_com_of, d.exige_ciencia, d.exige_vigente_para_of`

func scanDoc(row pgx.Row, extra ...any) (*dom.Documento, error) {
	var d dom.Documento
	dest := append([]any{&d.ID, &d.Codigo, &d.Titulo, &d.Tipo, &d.Area, &d.Ativo, &d.CreatedAt,
		&d.MostrarNoPosto, &d.ImprimirComOF, &d.ExigeCiencia, &d.ExigeVigenteParaOF}, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	d.Vinculos = []dom.Vinculo{}
	return &d, nil
}

// vinculos carrega os vínculos dos documentos, com a descrição do alvo.
func (r *PG) vinculos(ctx context.Context, empresa int64, ids []int64) (map[int64][]dom.Vinculo, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT l.document_id, l.id, l.alvo, l.item_code, l.route_operation_id, l.operation_id, l.inspection_plan_id,
		       CASE l.alvo
		         WHEN 'ITEM' THEN COALESCE(i.business_code, i.code::text) || ' — ' || COALESCE(NULLIF(btrim(i.pdm_description_technique), ''), i.name)
		         WHEN 'ETAPA' THEN 'Roteiro ' || mr.code || ' alt. ' || mr.alternative || ' · etapa ' || ro.sequence || COALESCE(' — ' || ro_op.name, '')
		         WHEN 'OPERACAO' THEN o.code || ' — ' || o.name
		         ELSE 'Plano ' || p.id || COALESCE(' — ' || p.description, '')
		       END
		  FROM quality_document_links l
		  LEFT JOIN items i ON i.code = l.item_code
		  LEFT JOIN route_operations ro ON ro.id = l.route_operation_id
		  LEFT JOIN manufacturing_routes mr ON mr.id = ro.route_id
		  LEFT JOIN operations ro_op ON ro_op.id = ro.operation_id
		  LEFT JOIN operations o ON o.id = l.operation_id
		  LEFT JOIN inspection_plans p ON p.id = l.inspection_plan_id
		 WHERE l.enterprise_id = $1 AND l.document_id = ANY($2)
		 ORDER BY l.alvo, l.id`, empresa, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]dom.Vinculo{}
	for rows.Next() {
		var doc int64
		var v dom.Vinculo
		var desc *string
		if err := rows.Scan(&doc, &v.ID, &v.Alvo, &v.ItemCode, &v.RouteOperationID, &v.OperationID, &v.InspectionPlanID, &desc); err != nil {
			return nil, err
		}
		if desc != nil {
			v.Descricao = *desc
		}
		out[doc] = append(out[doc], v)
	}
	return out, rows.Err()
}

// arquivosDasRevisoes carrega os arquivos de cada revisão, na ordem gravada.
func (r *PG) arquivosDasRevisoes(ctx context.Context, empresa int64, revisoes []int64) (map[int64][]dom.ArquivoDaRevisao, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT f.revision_id, f.ordem, a.id, a.nome, a.tipo_conteudo, a.formato, a.tamanho, a.sha256, a.created_by, a.created_at,
		       f.conteudo_removido_em, u.name, f.conteudo_removido_motivo
		  FROM quality_document_revision_files f JOIN arquivos a ON a.id = f.arquivo_id AND a.enterprise_id = f.enterprise_id
		  LEFT JOIN users u ON u.id = f.conteudo_removido_por
		 WHERE f.enterprise_id = $1 AND f.revision_id = ANY($2)
		 ORDER BY f.revision_id, f.ordem, f.id`, empresa, revisoes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]dom.ArquivoDaRevisao{}
	for rows.Next() {
		var rev int64
		var a dom.ArquivoDaRevisao
		var formato string
		if err := rows.Scan(&rev, &a.Ordem, &a.ID, &a.Nome, &a.MIME, &formato, &a.Tamanho, &a.SHA256, &a.CriadoPor, &a.CriadoEm,
			&a.RemovidoEm, &a.RemovidoPor, &a.RemovidoMotivo); err != nil {
			return nil, err
		}
		a.Formato = arquivo.Formato(formato)
		out[rev] = append(out[rev], a)
	}
	return out, rows.Err()
}

func (r *PG) Obter(ctx context.Context, id int64) (*dom.Documento, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	d, err := scanDoc(r.pool.QueryRow(ctx, `SELECT `+colunasDoc+` FROM quality_documents d WHERE d.enterprise_id=$1 AND d.id=$2`, empresa, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("documento %d", id))
	}
	if err != nil {
		return nil, err
	}
	vs, err := r.vinculos(ctx, empresa, []int64{id})
	if err != nil {
		return nil, err
	}
	if v := vs[id]; v != nil {
		d.Vinculos = v
	}
	rows, err := r.pool.Query(ctx, `SELECT `+colunasRev+` FROM quality_document_revisions WHERE document_id=$1 AND enterprise_id=$2 ORDER BY revisao DESC`, id, empresa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var revIDs []int64
	for rows.Next() {
		rev, err := scanRev(rows)
		if err != nil {
			return nil, err
		}
		rev.Arquivos = []dom.ArquivoDaRevisao{}
		d.Revisoes = append(d.Revisoes, *rev)
		revIDs = append(revIDs, rev.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	arqs, err := r.arquivosDasRevisoes(ctx, empresa, revIDs)
	if err != nil {
		return nil, err
	}
	for i := range d.Revisoes {
		if a := arqs[d.Revisoes[i].ID]; a != nil {
			d.Revisoes[i].Arquivos = a
		}
		switch d.Revisoes[i].Status {
		case "VIGENTE":
			v := d.Revisoes[i]
			d.Vigente = &v
		case "RASCUNHO":
			v := d.Revisoes[i]
			d.Rascunho = &v
		}
	}
	return d, nil
}

func (r *PG) Listar(ctx context.Context, f dom.Filtro) ([]dom.Documento, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	busca := "%" + strings.ToUpper(strings.TrimSpace(f.Busca)) + "%"
	rows, err := r.pool.Query(ctx, `SELECT `+colunasDoc+`
		  FROM quality_documents d
		 WHERE d.enterprise_id=$1 AND ($2 = '' OR d.tipo=$2) AND ($5 OR d.ativo)
		   AND (UPPER(d.codigo) LIKE $4 OR UPPER(d.titulo) LIKE $4)
		   AND ($3 = 0 OR EXISTS (SELECT 1 FROM quality_document_links l WHERE l.document_id = d.id AND l.item_code = $3))
		   AND ($6 = 0 OR EXISTS (SELECT 1 FROM quality_document_links l WHERE l.document_id = d.id AND l.route_operation_id = $6))
		   AND ($7 = 0 OR EXISTS (SELECT 1 FROM quality_document_links l WHERE l.document_id = d.id AND l.operation_id = $7))
		   AND ($8 = 0 OR EXISTS (SELECT 1 FROM quality_document_links l WHERE l.document_id = d.id AND l.inspection_plan_id = $8))
		 ORDER BY d.codigo LIMIT 500`, empresa, strings.ToUpper(f.Tipo), f.ItemCode, busca, f.Todos, f.RouteOperationID, f.OperationID, f.InspectionPlanID)
	if err != nil {
		return nil, fmt.Errorf("listando os documentos: %w", err)
	}
	defer rows.Close()
	out := []dom.Documento{}
	var ids []int64
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
		ids = append(ids, d.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := r.revisoesAtuais(ctx, empresa, ids, out); err != nil {
		return nil, err
	}
	vs, err := r.vinculos(ctx, empresa, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if v := vs[out[i].ID]; v != nil {
			out[i].Vinculos = v
		}
	}
	return out, nil
}

// revisoesAtuais completa a lista com a revisão vigente e a em rascunho de
// cada documento — com os arquivos —, para a tela abrir o arquivo e partir
// dele na revisão nova sem buscar documento por documento.
func (r *PG) revisoesAtuais(ctx context.Context, empresa int64, ids []int64, docs []dom.Documento) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := r.pool.Query(ctx, `SELECT `+colunasRev+` FROM quality_document_revisions
		 WHERE enterprise_id=$1 AND document_id = ANY($2) AND status IN ('VIGENTE','RASCUNHO')`, empresa, ids)
	if err != nil {
		return fmt.Errorf("listando as revisões atuais: %w", err)
	}
	defer rows.Close()
	revs := []dom.Revisao{}
	var revIDs []int64
	for rows.Next() {
		rev, err := scanRev(rows)
		if err != nil {
			return err
		}
		rev.Arquivos = []dom.ArquivoDaRevisao{}
		revs = append(revs, *rev)
		revIDs = append(revIDs, rev.ID)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	arqs, err := r.arquivosDasRevisoes(ctx, empresa, revIDs)
	if err != nil {
		return err
	}
	pos := make(map[int64]int, len(docs))
	for i := range docs {
		pos[docs[i].ID] = i
	}
	for _, rev := range revs {
		if a := arqs[rev.ID]; a != nil {
			rev.Arquivos = a
		}
		i, ok := pos[rev.DocumentoID]
		if !ok {
			continue
		}
		v := rev
		if rev.Status == "VIGENTE" {
			docs[i].Vigente = &v
		} else {
			docs[i].Rascunho = &v
		}
	}
	return nil
}

func (r *PG) GravarRascunho(ctx context.Context, docID int64, rev *dom.Revisao) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var ativo bool
	err = tx.QueryRow(ctx, `SELECT ativo FROM quality_documents WHERE enterprise_id=$1 AND id=$2 FOR UPDATE`, empresa, docID).Scan(&ativo)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError(fmt.Sprintf("documento %d", docID))
	}
	if err != nil {
		return err
	}
	if !ativo {
		return errorsuc.NewValidationError("documento inativo não recebe revisão")
	}
	var atual *int64
	var proxima int
	if err := tx.QueryRow(ctx, `SELECT (SELECT id FROM quality_document_revisions WHERE document_id=$1 AND status='RASCUNHO'),
			COALESCE((SELECT MAX(revisao) + 1 FROM quality_document_revisions WHERE document_id=$1 AND status <> 'RASCUNHO'), 0)`, docID).Scan(&atual, &proxima); err != nil {
		return err
	}
	var arquivo []byte
	if len(rev.Arquivo) > 0 {
		arquivo = rev.Arquivo
	}
	if atual == nil {
		err = tx.QueryRow(ctx, `INSERT INTO quality_document_revisions (document_id, enterprise_id, revisao, descricao_mudanca, conteudo, arquivo_nome, arquivo_tipo, arquivo, elaborado_por)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id, revisao, status, elaborado_em`,
			docID, empresa, proxima, rev.DescricaoMudanca, rev.Conteudo, rev.ArquivoNome, rev.ArquivoTipo, arquivo, rev.ElaboradoPor).
			Scan(&rev.ID, &rev.Revisao, &rev.Status, &rev.ElaboradoEm)
	} else {
		// Arquivo novo substitui; sem arquivo novo, mantém o anterior.
		err = tx.QueryRow(ctx, `UPDATE quality_document_revisions SET descricao_mudanca=$2, conteudo=$3,
				arquivo_nome=CASE WHEN $6::bytea IS NULL THEN arquivo_nome ELSE $4 END,
				arquivo_tipo=CASE WHEN $6::bytea IS NULL THEN arquivo_tipo ELSE $5 END,
				arquivo=COALESCE($6, arquivo), elaborado_por=$7, elaborado_em=NOW()
			 WHERE id=$1 RETURNING id, revisao, status, elaborado_em`,
			*atual, rev.DescricaoMudanca, rev.Conteudo, rev.ArquivoNome, rev.ArquivoTipo, arquivo, rev.ElaboradoPor).
			Scan(&rev.ID, &rev.Revisao, &rev.Status, &rev.ElaboradoEm)
	}
	if err != nil {
		return fmt.Errorf("gravando o rascunho: %w", err)
	}
	// Lista de arquivos informada: substitui a do rascunho, na ordem dada.
	if rev.ArquivoIDs != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM quality_document_revision_files WHERE enterprise_id=$1 AND revision_id=$2`, empresa, rev.ID); err != nil {
			return err
		}
		for i, a := range rev.ArquivoIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO quality_document_revision_files (enterprise_id, revision_id, arquivo_id, ordem) VALUES ($1,$2,$3,$4)`,
				empresa, rev.ID, a, i); err != nil {
				var pg *pgconn.PgError
				if errors.As(err, &pg) && pg.Code == "23503" {
					return errorsuc.NewValidationError("arquivo da revisão não encontrado nesta empresa: " + a.String())
				}
				return err
			}
		}
	}
	// O rascunho precisa terminar com texto ou arquivo (o legado em bytea conta).
	var vazio bool
	if err := tx.QueryRow(ctx, `SELECT conteudo IS NULL AND arquivo IS NULL
			AND NOT EXISTS (SELECT 1 FROM quality_document_revision_files f WHERE f.revision_id = r.id)
		  FROM quality_document_revisions r WHERE r.id = $1`, rev.ID).Scan(&vazio); err != nil {
		return err
	}
	if vazio {
		return errorsuc.NewValidationError("a revisão precisa de texto ou de arquivo")
	}
	return tx.Commit(ctx)
}

func (r *PG) Aprovar(ctx context.Context, docID int64, aprovador uuid.UUID) (*dom.Revisao, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rev, err := scanRev(tx.QueryRow(ctx, `SELECT `+colunasRev+` FROM quality_document_revisions
		 WHERE document_id=$1 AND enterprise_id=$2 AND status='RASCUNHO' FOR UPDATE`, docID, empresa))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewValidationError("o documento não tem revisão em rascunho para aprovar")
	}
	if err != nil {
		return nil, err
	}
	if err := rev.PodeAprovar(aprovador); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE quality_document_revisions SET status='OBSOLETA', obsoleta_em=NOW()
		 WHERE document_id=$1 AND enterprise_id=$2 AND status='VIGENTE'`, docID, empresa); err != nil {
		return nil, fmt.Errorf("tornando a revisão anterior obsoleta: %w", err)
	}
	if err := tx.QueryRow(ctx, `UPDATE quality_document_revisions SET status='VIGENTE', aprovado_por=$2, vigente_desde=NOW()
		 WHERE id=$1 RETURNING status, aprovado_por, vigente_desde`, rev.ID, aprovador).Scan(&rev.Status, &rev.AprovadoPor, &rev.VigenteDesde); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "P0001" {
			return nil, errorsuc.NewValidationError(pg.Message)
		}
		return nil, fmt.Errorf("aprovando a revisão: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return rev, nil
}

func (r *PG) DescartarRascunho(ctx context.Context, docID int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM quality_document_revisions WHERE document_id=$1 AND enterprise_id=$2 AND status='RASCUNHO'`, docID, empresa)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewValidationError("não há rascunho para descartar")
	}
	return nil
}

func (r *PG) Arquivo(ctx context.Context, revID int64) (*dom.Revisao, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var rev dom.Revisao
	err = r.pool.QueryRow(ctx, `SELECT id, document_id, revisao, status, arquivo_nome, arquivo_tipo, arquivo FROM quality_document_revisions
		 WHERE id=$1 AND enterprise_id=$2 AND arquivo IS NOT NULL`, revID, empresa).
		Scan(&rev.ID, &rev.DocumentoID, &rev.Revisao, &rev.Status, &rev.ArquivoNome, &rev.ArquivoTipo, &rev.Arquivo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("arquivo da revisão")
	}
	return &rev, err
}

func (r *PG) ArquivoPertence(ctx context.Context, revID int64, arquivoID uuid.UUID) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var removidoEm *time.Time
	var motivo *string
	err = r.pool.QueryRow(ctx, `SELECT conteudo_removido_em, conteudo_removido_motivo FROM quality_document_revision_files
		 WHERE enterprise_id=$1 AND revision_id=$2 AND arquivo_id=$3`, empresa, revID, arquivoID).Scan(&removidoEm, &motivo)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if removidoEm != nil {
		m := ""
		if motivo != nil {
			m = ": " + *motivo
		}
		return false, domainerr.NewNotFound("o conteúdo deste arquivo foi removido em " + removidoEm.Format("02/01/2006") + " para liberar espaço" + m)
	}
	return true, nil
}
