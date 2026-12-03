CREATE OR REPLACE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$ SELECT false $$;

ALTER TABLE quality_documents ADD COLUMN item_code BIGINT, ADD COLUMN route_operation_id BIGINT;
UPDATE quality_documents d SET
    item_code = (SELECT l.item_code FROM quality_document_links l WHERE l.document_id = d.id AND l.alvo = 'ITEM' ORDER BY l.id LIMIT 1),
    route_operation_id = (SELECT l.route_operation_id FROM quality_document_links l WHERE l.document_id = d.id AND l.alvo = 'ETAPA' ORDER BY l.id LIMIT 1);
CREATE INDEX idx_quality_documents_item ON quality_documents(enterprise_id, item_code) WHERE item_code IS NOT NULL;

DROP TABLE quality_document_links;
DROP FUNCTION quality_document_links_conferir();

DROP TRIGGER trg_quality_document_revisions_nao_vazia ON quality_document_revisions;
DROP FUNCTION quality_document_revisions_nao_vazia();

-- Revisão que só tinha arquivos volta a ter texto (a coluna antiga exige texto
-- ou bytea); o gatilho de congelamento é suspenso só nesta transação.
ALTER TABLE quality_document_revisions DISABLE TRIGGER trg_quality_document_revisions_congeladas;
UPDATE quality_document_revisions SET conteudo = 'Revisão com arquivos anexados (desfeito pela migração 000515).'
 WHERE conteudo IS NULL AND arquivo IS NULL;
ALTER TABLE quality_document_revisions ENABLE TRIGGER trg_quality_document_revisions_congeladas;
ALTER TABLE quality_document_revisions ADD CONSTRAINT quality_document_revisions_check CHECK (conteudo IS NOT NULL OR arquivo IS NOT NULL);

DROP TABLE quality_document_revision_files;
DROP FUNCTION quality_document_revision_files_congelados();
ALTER TABLE quality_document_revisions DROP CONSTRAINT uq_quality_document_revisions_empresa;

ALTER TABLE quality_documents
    DROP COLUMN mostrar_no_posto, DROP COLUMN imprimir_com_of, DROP COLUMN exige_ciencia,
    DROP COLUMN exige_vigente_para_of, DROP COLUMN updated_at;

ALTER TABLE quality_documents DROP CONSTRAINT quality_documents_tipo_check;
UPDATE quality_documents SET tipo = 'OUTRO' WHERE tipo IN ('DESENHO', 'MODELO_3D', 'NORMA', 'FISPQ', 'CERTIFICADO');
ALTER TABLE quality_documents ADD CONSTRAINT quality_documents_tipo_check CHECK (tipo IN ('IT', 'PROCEDIMENTO', 'FORMULARIO', 'PLANO_INSPECAO', 'ESPECIFICACAO', 'OUTRO'));

SELECT instalar_conferencia_de_empresa();
