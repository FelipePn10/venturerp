-- O controle de documentos da qualidade (000421) passa a ser o documento
-- controlado do ERP inteiro: desenho, modelo 3D, instrução de trabalho e de
-- inspeção, norma, FISPQ e certificado.
--
--   * vários arquivos por revisão (PDF + STEP + DXF da mesma revisão), guardados
--     pelo serviço de arquivos (000514) e congelados com a revisão aprovada;
--   * vínculo N:N com item, etapa de roteiro, operação de biblioteca e plano de
--     inspeção — um documento serve a vários cadastros, como no SAP DMS;
--   * parâmetros de distribuição: mostrar no posto, imprimir com a OF, ciência
--     obrigatória do operador e exigir revisão vigente para liberar a OF.

-- ─── 1. Tipos novos ──────────────────────────────────────────────────────────
ALTER TABLE quality_documents DROP CONSTRAINT quality_documents_tipo_check;
ALTER TABLE quality_documents ADD CONSTRAINT quality_documents_tipo_check CHECK (tipo IN (
    'IT', 'PROCEDIMENTO', 'FORMULARIO', 'PLANO_INSPECAO', 'ESPECIFICACAO', 'OUTRO',
    'DESENHO', 'MODELO_3D', 'NORMA', 'FISPQ', 'CERTIFICADO'));

-- ─── 2. Distribuição ─────────────────────────────────────────────────────────
-- Documento existente fica como estava (nada muda na OF até alguém ligar).
ALTER TABLE quality_documents
    ADD COLUMN mostrar_no_posto        BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN imprimir_com_of         BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN exige_ciencia           BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN exige_vigente_para_of   BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN updated_at              TIMESTAMPTZ NOT NULL DEFAULT now();

COMMENT ON COLUMN quality_documents.mostrar_no_posto IS 'O operador vê o documento na etapa (posto de trabalho).';
COMMENT ON COLUMN quality_documents.imprimir_com_of IS 'A revisão vigente sai impressa junto da ficha da OF, em folha à parte.';
COMMENT ON COLUMN quality_documents.exige_ciencia IS 'A etapa só inicia depois de o operador confirmar a leitura da revisão.';
COMMENT ON COLUMN quality_documents.exige_vigente_para_of IS 'A OF não é liberada enquanto o documento não tiver revisão vigente.';

-- ─── 3. Arquivos da revisão ──────────────────────────────────────────────────
ALTER TABLE quality_document_revisions ADD CONSTRAINT uq_quality_document_revisions_empresa UNIQUE (enterprise_id, id);

CREATE TABLE quality_document_revision_files (
    id             BIGSERIAL   PRIMARY KEY,
    enterprise_id  BIGINT      NOT NULL,
    revision_id    BIGINT      NOT NULL,
    arquivo_id     UUID        NOT NULL,
    ordem          SMALLINT    NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (enterprise_id, revision_id) REFERENCES quality_document_revisions(enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, arquivo_id)  REFERENCES arquivos(enterprise_id, id),
    UNIQUE (revision_id, arquivo_id)
);
CREATE INDEX idx_quality_doc_rev_files_arquivo ON quality_document_revision_files (arquivo_id);

COMMENT ON TABLE quality_document_revision_files IS
    'Arquivos de uma revisão (desenho em PDF, modelo STEP, DXF…). Só mudam enquanto a revisão é rascunho.';

-- Revisão aprovada não muda de arquivos (o mesmo princípio do conteúdo).
CREATE FUNCTION quality_document_revision_files_congelados() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_rev    BIGINT := COALESCE(NEW.revision_id, OLD.revision_id);
    v_status TEXT;
BEGIN
    SELECT status INTO v_status FROM quality_document_revisions WHERE id = v_rev;
    -- Revisão já apagada (rascunho descartado em cascata): deixa passar.
    IF v_status IS NULL OR v_status = 'RASCUNHO' THEN
        RETURN COALESCE(NEW, OLD);
    END IF;
    RAISE EXCEPTION 'os arquivos de uma revisão aprovada não mudam: crie uma nova revisão';
END $$;
CREATE TRIGGER trg_quality_document_revision_files_congelados
    BEFORE INSERT OR UPDATE OR DELETE ON quality_document_revision_files
    FOR EACH ROW EXECUTE FUNCTION quality_document_revision_files_congelados();

-- A revisão pode ter só arquivos: a exigência "texto ou arquivo" vai para a
-- aprovação (o rascunho é montado aos poucos; o que vira vigente não é vazio).
ALTER TABLE quality_document_revisions DROP CONSTRAINT quality_document_revisions_check;

CREATE FUNCTION quality_document_revisions_nao_vazia() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status <> 'RASCUNHO' AND NEW.conteudo IS NULL AND NEW.arquivo IS NULL
       AND NOT EXISTS (SELECT 1 FROM quality_document_revision_files f WHERE f.revision_id = NEW.id) THEN
        RAISE EXCEPTION 'a revisão precisa de texto ou de arquivo para ser aprovada';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER trg_quality_document_revisions_nao_vazia
    BEFORE INSERT OR UPDATE OF status ON quality_document_revisions
    FOR EACH ROW EXECUTE FUNCTION quality_document_revisions_nao_vazia();

-- ─── 4. Vínculos ─────────────────────────────────────────────────────────────
CREATE TABLE quality_document_links (
    id                  BIGSERIAL   PRIMARY KEY,
    enterprise_id       BIGINT      NOT NULL,
    document_id         BIGINT      NOT NULL,
    alvo                VARCHAR(16) NOT NULL CHECK (alvo IN ('ITEM', 'ETAPA', 'OPERACAO', 'PLANO_INSPECAO')),
    item_code           BIGINT,
    route_operation_id  BIGINT      REFERENCES route_operations(id) ON DELETE CASCADE,
    operation_id        BIGINT      REFERENCES operations(id) ON DELETE CASCADE,
    inspection_plan_id  BIGINT      REFERENCES inspection_plans(id) ON DELETE CASCADE,
    created_by          UUID        NOT NULL REFERENCES users(id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (enterprise_id, document_id) REFERENCES quality_documents(enterprise_id, id) ON DELETE CASCADE,
    CHECK (num_nonnulls(item_code, route_operation_id, operation_id, inspection_plan_id) = 1),
    CHECK ((alvo = 'ITEM') = (item_code IS NOT NULL)),
    CHECK ((alvo = 'ETAPA') = (route_operation_id IS NOT NULL)),
    CHECK ((alvo = 'OPERACAO') = (operation_id IS NOT NULL)),
    CHECK ((alvo = 'PLANO_INSPECAO') = (inspection_plan_id IS NOT NULL))
);
CREATE UNIQUE INDEX uq_quality_document_links ON quality_document_links
    (document_id, alvo, COALESCE(item_code, route_operation_id, operation_id, inspection_plan_id));
CREATE INDEX idx_quality_document_links_item  ON quality_document_links (enterprise_id, item_code)  WHERE item_code IS NOT NULL;
CREATE INDEX idx_quality_document_links_etapa ON quality_document_links (route_operation_id)       WHERE route_operation_id IS NOT NULL;
CREATE INDEX idx_quality_document_links_op    ON quality_document_links (operation_id)             WHERE operation_id IS NOT NULL;
CREATE INDEX idx_quality_document_links_plano ON quality_document_links (inspection_plan_id)       WHERE inspection_plan_id IS NOT NULL;

COMMENT ON TABLE quality_document_links IS
    'Onde o documento vale: item (todas as OFs do item), etapa de roteiro, operação de biblioteca (todo roteiro que a usa) ou plano de inspeção.';

-- O alvo é da mesma empresa do documento: item e plano pelo item, etapa pelo
-- roteiro, operação pela própria empresa. Erro 23503 como a conferência geral.
CREATE FUNCTION quality_document_links_conferir() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE ok boolean;
BEGIN
    ok := CASE NEW.alvo
        WHEN 'ITEM' THEN EXISTS (SELECT 1 FROM items i WHERE i.code = NEW.item_code AND i.enterprise_id = NEW.enterprise_id)
        WHEN 'ETAPA' THEN EXISTS (SELECT 1 FROM route_operations ro JOIN manufacturing_routes mr ON mr.id = ro.route_id
                                   WHERE ro.id = NEW.route_operation_id AND mr.enterprise_id = NEW.enterprise_id)
        WHEN 'OPERACAO' THEN EXISTS (SELECT 1 FROM operations o WHERE o.id = NEW.operation_id AND o.enterprise_id = NEW.enterprise_id)
        WHEN 'PLANO_INSPECAO' THEN EXISTS (SELECT 1 FROM inspection_plans p JOIN items i ON i.code = p.item_code
                                            WHERE p.id = NEW.inspection_plan_id AND i.enterprise_id = NEW.enterprise_id)
    END;
    IF NOT ok THEN
        RAISE EXCEPTION 'o vínculo do documento aponta para % de outra empresa ou inexistente', lower(NEW.alvo)
            USING ERRCODE = '23503', CONSTRAINT = 'conferencia_empresa_quality_document_links';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER trg_quality_document_links_conferir BEFORE INSERT OR UPDATE ON quality_document_links
    FOR EACH ROW EXECUTE FUNCTION quality_document_links_conferir();

-- Os vínculos de antes (um item e/ou uma etapa no próprio documento) viram
-- linhas de vínculo; dado legado que aponte para outra empresa fica de fora.
INSERT INTO quality_document_links (enterprise_id, document_id, alvo, item_code, created_by)
SELECT d.enterprise_id, d.id, 'ITEM', d.item_code, COALESCE(d.created_by, (SELECT id FROM users ORDER BY created_at NULLS LAST, id LIMIT 1))
  FROM quality_documents d
 WHERE d.item_code IS NOT NULL
   AND EXISTS (SELECT 1 FROM items i WHERE i.code = d.item_code AND i.enterprise_id = d.enterprise_id);
INSERT INTO quality_document_links (enterprise_id, document_id, alvo, route_operation_id, created_by)
SELECT d.enterprise_id, d.id, 'ETAPA', d.route_operation_id, COALESCE(d.created_by, (SELECT id FROM users ORDER BY created_at NULLS LAST, id LIMIT 1))
  FROM quality_documents d
 WHERE d.route_operation_id IS NOT NULL
   AND EXISTS (SELECT 1 FROM route_operations ro JOIN manufacturing_routes mr ON mr.id = ro.route_id
                WHERE ro.id = d.route_operation_id AND mr.enterprise_id = d.enterprise_id);

DROP INDEX IF EXISTS idx_quality_documents_item;
ALTER TABLE quality_documents DROP COLUMN item_code, DROP COLUMN route_operation_id;

-- ─── 5. Arquivo em uso ───────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files WHERE arquivo_id = p_arquivo)
$$;

SELECT instalar_conferencia_de_empresa();
