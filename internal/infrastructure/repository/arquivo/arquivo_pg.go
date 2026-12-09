// Package arquivo grava os metadados dos arquivos e dos envios em andamento.
// Todo acesso é na empresa do contexto; o id do arquivo nunca basta.
package arquivo

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dom "github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

type PG struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *PG { return &PG{pool: pool} }

var _ dom.Repository = (*PG)(nil)

// EmpresaDoContexto expõe a empresa ao use case, que a passa ao armazenamento
// (a pasta da empresa vem do servidor, nunca do cliente).
func (r *PG) EmpresaDoContexto(ctx context.Context) (int64, error) { return tenant.ID(ctx) }

func (r *PG) Parametros(ctx context.Context) (dom.Parametros, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return dom.Parametros{}, err
	}
	return parametros(ctx, r.pool, empresa)
}

type consulta interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func parametros(ctx context.Context, q consulta, empresa int64) (dom.Parametros, error) {
	p := dom.Parametros{CotaBytes: dom.CotaPadrao, TamanhoMaximo: dom.TamanhoMaximoPadrao}
	err := q.QueryRow(ctx, `SELECT cota_bytes, tamanho_maximo, updated_at, updated_by, alterado_por, observacao
		  FROM arquivo_parametros WHERE enterprise_id=$1`, empresa).
		Scan(&p.CotaBytes, &p.TamanhoMaximo, &p.AtualizadoEm, &p.AtualizadoPor, &p.AlteradoPor, &p.Observacao)
	switch {
	case err == nil:
		p.Personalizado = true
	case !errors.Is(err, pgx.ErrNoRows):
		return p, err
	}
	// Uso: cada conteúdo distinto uma vez, mais o que está reservado por envios
	// em andamento (senão dez envios simultâneos furam a cota).
	err = q.QueryRow(ctx, `
		SELECT COALESCE((SELECT sum(tamanho) FROM (SELECT DISTINCT ON (sha256) tamanho FROM arquivos
		                  WHERE enterprise_id=$1 AND conteudo_removido_em IS NULL) d), 0)
		     + COALESCE((SELECT sum(tamanho) FROM arquivo_envios WHERE enterprise_id=$1 AND expira_em > now()), 0),
		       (SELECT count(DISTINCT sha256) FROM arquivos WHERE enterprise_id=$1 AND conteudo_removido_em IS NULL)`, empresa).
		Scan(&p.UsadoBytes, &p.Arquivos)
	return p, err
}

func (r *PG) CriarEnvio(ctx context.Context, e *dom.Envio) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var sha *string
	if e.SHA256Informado != "" {
		sha = &e.SHA256Informado
	}
	// Um envio aberto por vez na empresa: a cota é reconferida dentro da
	// trava, senão envios simultâneos liam o mesmo uso e furavam a cota.
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('arquivo-cota:' || $1::bigint, 0))`, empresa); err != nil {
		return err
	}
	p, err := parametros(ctx, tx, empresa)
	if err != nil {
		return err
	}
	if err := dom.ConferirCota(p, e.Tamanho); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO arquivo_envios(id, enterprise_id, nome, tamanho, sha256_informado, created_by, expira_em)
		VALUES($1,$2,$3,$4,$5,$6,$7)`, e.ID, empresa, e.Nome, e.Tamanho, sha, e.CriadoPor, e.ExpiraEm); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *PG) Envio(ctx context.Context, id uuid.UUID) (*dom.Envio, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	e := dom.Envio{TamanhoDaParte: dom.TamanhoDaParte}
	var sha *string
	err = r.pool.QueryRow(ctx, `SELECT id, nome, tamanho, recebido, sha256_informado, created_by, expira_em
		FROM arquivo_envios WHERE id=$1 AND enterprise_id=$2`, id, empresa).
		Scan(&e.ID, &e.Nome, &e.Tamanho, &e.Recebido, &sha, &e.CriadoPor, &e.ExpiraEm)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainerr.NewNotFound("envio de arquivo não encontrado")
	}
	if err != nil {
		return nil, err
	}
	if sha != nil {
		e.SHA256Informado = *sha
	}
	return &e, nil
}

func (r *PG) ReservarEnvio(ctx context.Context, id uuid.UUID, recebido int64, ate time.Time) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE arquivo_envios SET gravando_ate=$3
		WHERE id=$1 AND enterprise_id=$4 AND recebido=$2 AND (gravando_ate IS NULL OR gravando_ate < now())`, id, recebido, ate, empresa)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (r *PG) LiberarEnvio(ctx context.Context, id uuid.UUID, de, para int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `UPDATE arquivo_envios SET recebido=$3, gravando_ate=NULL, updated_at=now()
		WHERE id=$1 AND enterprise_id=$4 AND recebido=$2`, id, de, para, empresa)
	return err
}

func (r *PG) ApagarEnvio(ctx context.Context, id uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `DELETE FROM arquivo_envios WHERE id=$1 AND enterprise_id=$2`, id, empresa)
	return err
}

const colunas = `id, nome, tipo_conteudo, formato, tamanho, sha256, created_by, created_at, conteudo_removido_em`

func scan(row pgx.Row) (*dom.Arquivo, error) {
	var a dom.Arquivo
	var formato string
	if err := row.Scan(&a.ID, &a.Nome, &a.MIME, &formato, &a.Tamanho, &a.SHA256, &a.CriadoPor, &a.CriadoEm, &a.ConteudoRemovidoEm); err != nil {
		return nil, err
	}
	a.Formato = dom.Formato(formato)
	return &a, nil
}

// trava serializa, por empresa e conteúdo, o upload que reaproveita o arquivo
// do disco e a varredura que o apaga.
const trava = `SELECT pg_advisory_xact_lock(hashtextextended(format('%s:%s', $1::bigint, $2::text), 0))`

// Criar move o conteúdo para o lugar definitivo e grava a linha, os dois dentro
// da trava do conteúdo: a varredura não apaga do disco o que acabou de entrar.
func (r *PG) Criar(ctx context.Context, a *dom.Arquivo, mover func() error) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, trava, empresa, a.SHA256); err != nil {
		return err
	}
	if err := mover(); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `INSERT INTO arquivos(enterprise_id, nome, tipo_conteudo, formato, tamanho, sha256, created_by)
		VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`, empresa, a.Nome, a.MIME, string(a.Formato), a.Tamanho, a.SHA256, a.CriadoPor).
		Scan(&a.ID, &a.CriadoEm); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *PG) Obter(ctx context.Context, id uuid.UUID) (*dom.Arquivo, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	a, err := scan(r.pool.QueryRow(ctx, `SELECT `+colunas+` FROM arquivos WHERE id=$1 AND enterprise_id=$2`, id, empresa))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domainerr.NewNotFound("arquivo não encontrado")
	}
	return a, err
}

func (r *PG) ObterVarios(ctx context.Context, ids []uuid.UUID) ([]dom.Arquivo, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT `+colunas+` FROM arquivos WHERE id = ANY($1) AND enterprise_id=$2`, ids, empresa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dom.Arquivo
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// ─── Varredura (sem contexto de empresa: roda para todas) ──────────────────

// Conteudo é o par empresa/sha256 cujos arquivos foram apagados pela varredura.
type Conteudo struct {
	Empresa int64
	SHA256  string
}

// EnviosVencidos apaga os envios abandonados e devolve os ids, para o disco.
func (r *PG) EnviosVencidos(ctx context.Context, agora time.Time, max int) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx, `DELETE FROM arquivo_envios WHERE id IN (
		SELECT id FROM arquivo_envios WHERE expira_em < $1 ORDER BY expira_em LIMIT $2) RETURNING id`, agora, max)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ApagarOrfaos apaga as linhas dos arquivos sem vínculo criados antes de
// "antes" e devolve os conteúdos atingidos (o disco é decidido em Liberar).
func (r *PG) ApagarOrfaos(ctx context.Context, antes time.Time, max int) ([]Conteudo, error) {
	rows, err := r.pool.Query(ctx, `
		WITH apagados AS (
		    DELETE FROM arquivos WHERE id IN (
		        SELECT id FROM arquivos WHERE created_at < $1 AND NOT arquivo_em_uso(id) ORDER BY created_at LIMIT $2)
		    RETURNING enterprise_id, sha256)
		SELECT DISTINCT enterprise_id, sha256 FROM apagados`, antes, max)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Conteudo
	for rows.Next() {
		var c Conteudo
		if err := rows.Scan(&c.Empresa, &c.SHA256); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Liberar apaga o conteúdo do disco se, dentro da trava, nenhum arquivo da
// empresa o usa mais. Devolve se apagou.
func (r *PG) Liberar(ctx context.Context, c Conteudo, remover func() error) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, trava, c.Empresa, c.SHA256); err != nil {
		return false, err
	}
	var usado bool
	// Arquivo com o conteúdo removido é só histórico: não segura o disco.
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM arquivos WHERE enterprise_id=$1 AND sha256=$2 AND conteudo_removido_em IS NULL)`,
		c.Empresa, c.SHA256).Scan(&usado); err != nil {
		return false, err
	}
	if usado {
		return false, tx.Commit(ctx)
	}
	if err := remover(); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// ─── Espaço (VADM0300) ─────────────────────────────────────────────────────

const colunasDoVinculo = `f.id, a.id, a.sha256, a.nome, a.formato, a.tamanho, d.id, d.codigo, d.titulo, d.tipo,
	       r.id, r.revisao, r.status, r.obsoleta_em,
	       EXISTS (SELECT 1 FROM production_order_documents o WHERE o.revision_id = r.id)`

const juncaoDoVinculo = `
	  FROM quality_document_revision_files f
	  JOIN arquivos a                    ON a.id = f.arquivo_id AND a.enterprise_id = f.enterprise_id
	  JOIN quality_document_revisions r  ON r.id = f.revision_id AND r.enterprise_id = f.enterprise_id
	  JOIN quality_documents d           ON d.id = r.document_id AND d.enterprise_id = f.enterprise_id`

func scanVinculo(row pgx.Row) (dom.VinculoNoEspaco, error) {
	var v dom.VinculoNoEspaco
	var formato string
	err := row.Scan(&v.VinculoID, &v.ArquivoID, &v.SHA256, &v.Nome, &formato, &v.Tamanho, &v.DocumentoID, &v.DocumentoCodigo,
		&v.DocumentoTitulo, &v.DocumentoTipo, &v.RevisaoID, &v.Revisao, &v.StatusRevisao, &v.ObsoletaEm, &v.EmOF)
	v.Formato = dom.Formato(formato)
	return v, err
}

func (r *PG) Espaco(ctx context.Context) ([]dom.VinculoNoEspaco, []dom.ConteudoSolto, int64, int64, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, nil, 0, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT `+colunasDoVinculo+juncaoDoVinculo+`
		 WHERE f.enterprise_id = $1 AND f.conteudo_removido_em IS NULL
		 ORDER BY f.id`, empresa)
	if err != nil {
		return nil, nil, 0, 0, err
	}
	defer rows.Close()
	var vinculos []dom.VinculoNoEspaco
	for rows.Next() {
		v, err := scanVinculo(rows)
		if err != nil {
			return nil, nil, 0, 0, err
		}
		vinculos = append(vinculos, v)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, 0, 0, err
	}
	srows, err := r.pool.Query(ctx, `SELECT a.sha256, a.tamanho FROM arquivos a
		 WHERE a.enterprise_id = $1 AND a.conteudo_removido_em IS NULL AND NOT arquivo_conteudo_em_uso(a.id)`, empresa)
	if err != nil {
		return nil, nil, 0, 0, err
	}
	defer srows.Close()
	var soltos []dom.ConteudoSolto
	for srows.Next() {
		var c dom.ConteudoSolto
		if err := srows.Scan(&c.SHA256, &c.Tamanho); err != nil {
			return nil, nil, 0, 0, err
		}
		soltos = append(soltos, c)
	}
	if err := srows.Err(); err != nil {
		return nil, nil, 0, 0, err
	}
	var bytes, qtd int64
	err = r.pool.QueryRow(ctx, `SELECT COALESCE(sum(tamanho), 0), count(*) FROM arquivo_envios
		 WHERE enterprise_id = $1 AND expira_em > now()`, empresa).Scan(&bytes, &qtd)
	return vinculos, soltos, bytes, qtd, err
}

// RemoverConteudo é tudo ou nada: um vínculo que não pode sair (vigente, em
// OF, de outra empresa, já removido) cancela o pedido inteiro. Ordem das
// travas: vínculos → arquivos → conteúdo (sha), sempre na mesma ordem.
func (r *PG) RemoverConteudo(ctx context.Context, ids []int64, motivo string, ator uuid.UUID, remover func(string) error) (int, int64, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, 0, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `SELECT `+colunasDoVinculo+`, f.conteudo_removido_em IS NOT NULL`+juncaoDoVinculo+`
		 WHERE f.enterprise_id = $1 AND f.id = ANY($2)
		 ORDER BY f.id
		 FOR UPDATE OF f, r`, empresa, ids)
	if err != nil {
		return 0, 0, err
	}
	var alvos []dom.VinculoNoEspaco
	for rows.Next() {
		var v dom.VinculoNoEspaco
		var formato string
		var removido bool
		if err := rows.Scan(&v.VinculoID, &v.ArquivoID, &v.SHA256, &v.Nome, &formato, &v.Tamanho, &v.DocumentoID, &v.DocumentoCodigo,
			&v.DocumentoTitulo, &v.DocumentoTipo, &v.RevisaoID, &v.Revisao, &v.StatusRevisao, &v.ObsoletaEm, &v.EmOF, &removido); err != nil {
			rows.Close()
			return 0, 0, err
		}
		if err := dom.ConferirRemocao(v, removido); err != nil {
			rows.Close()
			return 0, 0, err
		}
		alvos = append(alvos, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	if len(alvos) != len(ids) {
		return 0, 0, domainerr.NewNotFound("arquivo de revisão não encontrado")
	}

	if _, err := tx.Exec(ctx, `UPDATE quality_document_revision_files
		   SET conteudo_removido_em = now(), conteudo_removido_por = $3, conteudo_removido_motivo = $4, updated_at = now()
		 WHERE enterprise_id = $1 AND id = ANY($2)`, empresa, ids, ator, motivo); err != nil {
		return 0, 0, err
	}

	// O arquivo fica sem conteúdo quando nenhum vínculo vivo o usa. A trava da
	// linha (FOR UPDATE) segura um rascunho que tente vinculá-lo agora.
	arquivos := map[uuid.UUID]bool{}
	var listaArq []uuid.UUID
	for _, v := range alvos {
		if !arquivos[v.ArquivoID] {
			arquivos[v.ArquivoID] = true
			listaArq = append(listaArq, v.ArquivoID)
		}
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM arquivos WHERE enterprise_id = $1 AND id = ANY($2) ORDER BY id FOR UPDATE`, empresa, listaArq); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE arquivos SET conteudo_removido_em = now(), conteudo_removido_por = $3, updated_at = now()
		 WHERE enterprise_id = $1 AND id = ANY($2) AND conteudo_removido_em IS NULL AND NOT arquivo_conteudo_em_uso(id)`,
		empresa, listaArq, ator); err != nil {
		return 0, 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, 0, err
	}

	// O disco sai DEPOIS do commit (antes, um commit que falhasse deixava o
	// banco apontando para conteúdo já apagado). Liberar reconfere, sob a
	// trava do conteúdo, que nenhum arquivo vivo usa o mesmo sha.
	tamanhos := map[string]int64{}
	var shas []string
	for _, v := range alvos {
		if _, ok := tamanhos[v.SHA256]; !ok {
			tamanhos[v.SHA256] = v.Tamanho
			shas = append(shas, v.SHA256)
		}
	}
	sort.Strings(shas)
	var liberado int64
	for _, sha := range shas {
		apagou, err := r.Liberar(ctx, Conteudo{Empresa: empresa, SHA256: sha}, func() error { return remover(sha) })
		if err != nil {
			return len(alvos), liberado, fmt.Errorf("conteúdo removido dos documentos, mas o espaço em disco não foi liberado: %w", err)
		}
		if apagou {
			liberado += tamanhos[sha]
		}
	}
	return len(alvos), liberado, nil
}
