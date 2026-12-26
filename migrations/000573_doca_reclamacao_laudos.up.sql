-- Doca × nota, reclamação ao fornecedor e origem dos laudos.
--
-- 1. Conferência depois da nota. A nota de entrada aprovada antes da doca já
--    lança no estoque e soma no recebido da linha do pedido; a doca não sabia
--    disso e acusava tudo como excesso. conferred_qty é o que a doca (ou o
--    recebimento físico pelo pedido) conferiu: recebido − conferido é o que a
--    nota lançou e ninguém olhou. O histórico conta como conferido.
-- 2. Cada conferência fica registrada (quem, quando, com qual chave): a chave
--    gerada pela tela recusa o mesmo envio duas vezes; as divergências e as
--    fotos ficam presas a ela.
-- 3. A reclamação ao fornecedor (VATC0320) deixa de ser só da garantia: nasce
--    também na doca e na inspeção, com o pedido, as divergências, as fotos, o
--    que a empresa exige e o prazo de resposta.
-- 4. O laudo do fornecedor nasce na entrega (conferência) ou na inspeção e
--    guarda o próprio item e fornecedor; o vínculo da VSUP0130 fica opcional.

-- 1 ──────────────────────────────────────────────────────────────────────────
ALTER TABLE purchase_order_items
    ADD COLUMN conferred_qty NUMERIC(18,6) NOT NULL DEFAULT 0 CHECK (conferred_qty >= 0);
UPDATE purchase_order_items SET conferred_qty = received_qty WHERE received_qty > 0;
COMMENT ON COLUMN purchase_order_items.conferred_qty IS
    'Quanto a doca conferiu fisicamente. received_qty − conferred_qty = lançado pela nota e ainda não conferido.';

-- 2 ──────────────────────────────────────────────────────────────────────────
CREATE TABLE conferencias_da_doca (
    id                  BIGSERIAL   PRIMARY KEY,
    enterprise_code     BIGINT      NOT NULL,
    chave               UUID        NOT NULL,
    purchase_order_code BIGINT      NOT NULL,
    notice_id           BIGINT      REFERENCES receiving_notices(id),
    notes               TEXT,
    created_by          UUID        NOT NULL REFERENCES users(id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (enterprise_code, chave)
);
CREATE INDEX idx_conferencias_da_doca_pedido ON conferencias_da_doca (enterprise_code, purchase_order_code, created_at DESC);

CREATE OR REPLACE FUNCTION erp_confere_conferencia_da_doca() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code = NEW.purchase_order_code AND po.enterprise_code = NEW.enterprise_code) THEN
        RAISE EXCEPTION 'o pedido % não é desta empresa', NEW.purchase_order_code USING ERRCODE = '23503';
    END IF;
    IF NEW.notice_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM receiving_notices n WHERE n.id = NEW.notice_id AND n.enterprise_code = NEW.enterprise_code) THEN
        RAISE EXCEPTION 'o aviso % não é desta empresa', NEW.notice_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$f$;
CREATE TRIGGER trg_confere_conferencia_da_doca BEFORE INSERT OR UPDATE ON conferencias_da_doca
    FOR EACH ROW EXECUTE FUNCTION erp_confere_conferencia_da_doca();

ALTER TABLE receiving_divergences ADD COLUMN conferencia_id BIGINT REFERENCES conferencias_da_doca(id);
CREATE INDEX idx_receiving_divergences_conferencia ON receiving_divergences (conferencia_id) WHERE conferencia_id IS NOT NULL;

-- Fotos, vídeos e documentos tirados na conferência, por linha do pedido.
CREATE TABLE conferencia_arquivos (
    id                       BIGSERIAL    PRIMARY KEY,
    enterprise_id            BIGINT       NOT NULL REFERENCES enterprise(id),
    conferencia_id           BIGINT       NOT NULL REFERENCES conferencias_da_doca(id) ON DELETE CASCADE,
    purchase_order_item_code BIGINT       REFERENCES purchase_order_items(code),
    arquivo_id               UUID         NOT NULL,
    tipo                     VARCHAR(10)  NOT NULL DEFAULT 'FOTO' CHECK (tipo IN ('FOTO', 'LAUDO', 'DOCUMENTO')),
    legenda                  VARCHAR(200),
    created_at               TIMESTAMPTZ  NOT NULL DEFAULT now(),
    FOREIGN KEY (enterprise_id, arquivo_id) REFERENCES arquivos (enterprise_id, id),
    UNIQUE (conferencia_id, arquivo_id)
);
CREATE INDEX idx_conferencia_arquivos_linha ON conferencia_arquivos (conferencia_id, purchase_order_item_code);

CREATE OR REPLACE FUNCTION erp_confere_arquivo_da_conferencia() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM conferencias_da_doca c JOIN enterprise e ON e.code = c.enterprise_code
         WHERE c.id = NEW.conferencia_id AND e.id = NEW.enterprise_id
           AND (NEW.purchase_order_item_code IS NULL OR EXISTS (
                SELECT 1 FROM purchase_order_items poi
                 WHERE poi.code = NEW.purchase_order_item_code AND poi.purchase_order_code = c.purchase_order_code))) THEN
        RAISE EXCEPTION 'o arquivo não é da conferência % desta empresa', NEW.conferencia_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$f$;
CREATE TRIGGER trg_confere_arquivo_da_conferencia BEFORE INSERT OR UPDATE ON conferencia_arquivos
    FOR EACH ROW EXECUTE FUNCTION erp_confere_arquivo_da_conferencia();

-- 3 ──────────────────────────────────────────────────────────────────────────
ALTER TABLE recuperacoes_fornecedor
    ADD COLUMN origem              VARCHAR(10) NOT NULL DEFAULT 'GARANTIA' CHECK (origem IN ('GARANTIA', 'DOCA', 'INSPECAO')),
    ADD COLUMN purchase_order_code BIGINT,
    ADD COLUMN exigencia           VARCHAR(20) CHECK (exigencia IN ('TROCA', 'DEVOLUCAO_CREDITO', 'ABATIMENTO', 'RESSARCIMENTO')),
    ADD COLUMN prazo_resposta      DATE,
    ADD COLUMN enviada_em          TIMESTAMPTZ;
-- Na garantia o valor é o custo a recuperar; na doca a reclamação pode pedir só
-- a troca ou a retirada do excesso, e o valor em jogo pode ser zero.
ALTER TABLE recuperacoes_fornecedor DROP CONSTRAINT recuperacoes_fornecedor_valor_reclamado_check;
ALTER TABLE recuperacoes_fornecedor ADD CONSTRAINT recuperacoes_fornecedor_valor_reclamado_check
    CHECK (valor_reclamado >= 0 AND (valor_reclamado > 0 OR origem <> 'GARANTIA'));
-- Troca (reposição) resolve sem dinheiro.
ALTER TABLE recuperacoes_fornecedor DROP CONSTRAINT recuperacoes_fornecedor_check1;
ALTER TABLE recuperacoes_fornecedor ADD CONSTRAINT recuperacoes_fornecedor_check1
    CHECK (situacao <> 'RECUPERADA' OR (forma IS NOT NULL AND recuperado_em IS NOT NULL
           AND (valor_recuperado > 0 OR forma = 'REPOSICAO')));
CREATE INDEX idx_recuperacoes_fornecedor_pedido ON recuperacoes_fornecedor (enterprise_id, purchase_order_code) WHERE purchase_order_code IS NOT NULL;

CREATE OR REPLACE FUNCTION erp_confere_pedido_da_reclamacao() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.purchase_order_code IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM purchase_orders po JOIN enterprise e ON e.code = po.enterprise_code
         WHERE po.code = NEW.purchase_order_code AND e.id = NEW.enterprise_id
           AND po.supplier_code = NEW.supplier_code) THEN
        RAISE EXCEPTION 'o pedido % não é deste fornecedor nesta empresa', NEW.purchase_order_code USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$f$;
CREATE TRIGGER trg_confere_pedido_da_reclamacao BEFORE INSERT OR UPDATE ON recuperacoes_fornecedor
    FOR EACH ROW EXECUTE FUNCTION erp_confere_pedido_da_reclamacao();

-- Uma divergência entra em uma reclamação só.
CREATE TABLE recuperacao_divergencias (
    recuperacao_id BIGINT NOT NULL REFERENCES recuperacoes_fornecedor(id) ON DELETE CASCADE,
    divergence_id  BIGINT NOT NULL UNIQUE REFERENCES receiving_divergences(id),
    PRIMARY KEY (recuperacao_id, divergence_id)
);
CREATE OR REPLACE FUNCTION erp_confere_divergencia_da_reclamacao() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM recuperacoes_fornecedor r
          JOIN enterprise e ON e.id = r.enterprise_id
          JOIN receiving_divergences d ON d.id = NEW.divergence_id AND d.enterprise_code = e.code
         WHERE r.id = NEW.recuperacao_id AND d.supplier_code = r.supplier_code) THEN
        RAISE EXCEPTION 'a divergência % não é deste fornecedor nesta empresa', NEW.divergence_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$f$;
CREATE TRIGGER trg_confere_divergencia_da_reclamacao BEFORE INSERT OR UPDATE ON recuperacao_divergencias
    FOR EACH ROW EXECUTE FUNCTION erp_confere_divergencia_da_reclamacao();

-- Fotos e documentos juntados à reclamação (além dos da conferência).
CREATE TABLE recuperacao_arquivos (
    id             BIGSERIAL    PRIMARY KEY,
    enterprise_id  BIGINT       NOT NULL REFERENCES enterprise(id),
    recuperacao_id BIGINT       NOT NULL REFERENCES recuperacoes_fornecedor(id) ON DELETE CASCADE,
    arquivo_id     UUID         NOT NULL,
    legenda        VARCHAR(200),
    created_by     UUID         REFERENCES users(id),
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    FOREIGN KEY (enterprise_id, arquivo_id) REFERENCES arquivos (enterprise_id, id),
    UNIQUE (recuperacao_id, arquivo_id)
);
CREATE OR REPLACE FUNCTION erp_confere_arquivo_da_reclamacao() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM recuperacoes_fornecedor r WHERE r.id = NEW.recuperacao_id AND r.enterprise_id = NEW.enterprise_id) THEN
        RAISE EXCEPTION 'a reclamação % não é desta empresa', NEW.recuperacao_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$f$;
CREATE TRIGGER trg_confere_arquivo_da_reclamacao BEFORE INSERT OR UPDATE ON recuperacao_arquivos
    FOR EACH ROW EXECUTE FUNCTION erp_confere_arquivo_da_reclamacao();

-- 4 ──────────────────────────────────────────────────────────────────────────
ALTER TABLE item_supplier_quality_reports
    ADD COLUMN supplier_code            BIGINT,
    ADD COLUMN item_code                BIGINT,
    ADD COLUMN mask                     TEXT NOT NULL DEFAULT '',
    ADD COLUMN origem                   VARCHAR(12) NOT NULL DEFAULT 'CADASTRO' CHECK (origem IN ('CADASTRO', 'RECEBIMENTO', 'INSPECAO')),
    ADD COLUMN arquivo_id               UUID,
    ADD COLUMN purchase_order_code      BIGINT,
    ADD COLUMN purchase_order_item_code BIGINT REFERENCES purchase_order_items(code),
    ADD COLUMN lot                      TEXT,
    ADD COLUMN conferencia_id           BIGINT REFERENCES conferencias_da_doca(id),
    ADD CONSTRAINT item_supplier_quality_reports_arquivo_fk FOREIGN KEY (enterprise_id, arquivo_id) REFERENCES arquivos (enterprise_id, id);
UPDATE item_supplier_quality_reports q
   SET supplier_code = s.supplier_code, item_code = s.item_code, mask = COALESCE(s.mask, '')
  FROM item_preferred_suppliers s
 WHERE s.id = q.item_supplier_id;
ALTER TABLE item_supplier_quality_reports
    ALTER COLUMN supplier_code SET NOT NULL,
    ALTER COLUMN item_code SET NOT NULL,
    ALTER COLUMN item_supplier_id DROP NOT NULL;
CREATE INDEX ix_item_supplier_quality_item_fornecedor ON item_supplier_quality_reports (enterprise_id, item_code, supplier_code, registered_on DESC);

-- Item e fornecedor do laudo são da empresa do laudo; o vínculo da VSUP0130,
-- quando houver, é do mesmo item e fornecedor; o pedido é desse fornecedor.
CREATE OR REPLACE FUNCTION erp_confere_laudo_do_fornecedor() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM items i WHERE i.code = NEW.item_code AND i.enterprise_id = NEW.enterprise_id)
       OR NOT EXISTS (SELECT 1 FROM suppliers s WHERE s.code = NEW.supplier_code AND s.enterprise_id = NEW.enterprise_id) THEN
        RAISE EXCEPTION 'item % ou fornecedor % não é desta empresa', NEW.item_code, NEW.supplier_code USING ERRCODE = '23503';
    END IF;
    IF NEW.item_supplier_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM item_preferred_suppliers s
         WHERE s.id = NEW.item_supplier_id AND s.enterprise_id = NEW.enterprise_id
           AND s.item_code = NEW.item_code AND s.supplier_code = NEW.supplier_code) THEN
        RAISE EXCEPTION 'o vínculo % não é deste item e fornecedor', NEW.item_supplier_id USING ERRCODE = '23503';
    END IF;
    IF NEW.purchase_order_code IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM purchase_orders po JOIN enterprise e ON e.code = po.enterprise_code
         WHERE po.code = NEW.purchase_order_code AND e.id = NEW.enterprise_id AND po.supplier_code = NEW.supplier_code) THEN
        RAISE EXCEPTION 'o pedido % não é deste fornecedor nesta empresa', NEW.purchase_order_code USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$f$;
CREATE TRIGGER trg_confere_laudo_do_fornecedor BEFORE INSERT OR UPDATE ON item_supplier_quality_reports
    FOR EACH ROW EXECUTE FUNCTION erp_confere_laudo_do_fornecedor();

-- A inspeção confere o laudo pelo item e fornecedor do próprio laudo.
CREATE OR REPLACE FUNCTION validate_receiving_inspection_quality_report() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM receiving_inspection_orders o
        JOIN items i ON i.code = o.item_code AND i.enterprise_id = NEW.enterprise_id
        JOIN item_supplier_quality_reports q
          ON q.id = NEW.quality_report_id AND q.enterprise_id = NEW.enterprise_id
         AND q.item_code = o.item_code
         AND (o.supplier_code IS NULL OR q.supplier_code = o.supplier_code)
        WHERE o.id = NEW.inspection_order_id
    ) THEN
        RAISE EXCEPTION 'laudo incompatível com a empresa, o item ou o fornecedor da inspeção'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$f$;

-- Arquivos em uso ───────────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM training_records WHERE certificate_file_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM payroll_run_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM employee_absences WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM occupational_exams WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM supplier_documents WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM conferencia_arquivos WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM recuperacao_arquivos WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM item_supplier_quality_reports WHERE arquivo_id = p_arquivo)
$$;

-- Parâmetro da empresa (padrão: não exige) — procurement_parameters,
-- domínio NF_ENTRY, chave EXIGE_CONFERENCIA_ANTES_DA_NOTA.

SELECT instalar_conferencia_de_empresa();
