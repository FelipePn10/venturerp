DROP INDEX IF EXISTS idx_production_order_documents_revisao;
DROP FUNCTION IF EXISTS arquivo_conteudo_em_uso(UUID);
DROP TRIGGER IF EXISTS trg_quality_doc_rev_files_conteudo_presente ON quality_document_revision_files;
DROP FUNCTION IF EXISTS quality_doc_rev_files_conteudo_presente();
DROP TRIGGER IF EXISTS trg_arquivos_conteudo_removido_definitivo ON arquivos;
DROP FUNCTION IF EXISTS arquivos_conteudo_removido_definitivo();

CREATE OR REPLACE FUNCTION quality_document_revision_files_congelados() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_rev    BIGINT := COALESCE(NEW.revision_id, OLD.revision_id);
    v_status TEXT;
BEGIN
    SELECT status INTO v_status FROM quality_document_revisions WHERE id = v_rev;
    IF v_status IS NULL OR v_status = 'RASCUNHO' THEN
        RETURN COALESCE(NEW, OLD);
    END IF;
    RAISE EXCEPTION 'os arquivos de uma revisão aprovada não mudam: crie uma nova revisão';
END $$;

ALTER TABLE arquivos DROP COLUMN conteudo_removido_por, DROP COLUMN conteudo_removido_em;
ALTER TABLE quality_document_revision_files
    DROP CONSTRAINT quality_doc_rev_files_remocao,
    DROP COLUMN conteudo_removido_motivo,
    DROP COLUMN conteudo_removido_por,
    DROP COLUMN conteudo_removido_em;

ALTER TABLE arquivo_parametros DROP CONSTRAINT arquivo_parametros_autor;
ALTER TABLE arquivo_parametros DROP CONSTRAINT arquivo_parametros_faixas;
ALTER TABLE arquivo_parametros DROP COLUMN observacao, DROP COLUMN alterado_por;
-- Linhas gravadas pelo script (sem usuário) não cabem no NOT NULL antigo.
DELETE FROM arquivo_parametros WHERE updated_by IS NULL;
ALTER TABLE arquivo_parametros ALTER COLUMN updated_by SET NOT NULL;
