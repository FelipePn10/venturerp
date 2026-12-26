-- Documentos do fornecedor com validade: certidões (CND federal, CNDT, CRF do
-- FGTS), certificações (ISO 9001, IATF 16949, ISO 14001), licença ambiental e
-- alvará. O vencimento vira alerta e pendência do cadastro.

CREATE TABLE supplier_documents (
    id            BIGSERIAL    PRIMARY KEY,
    enterprise_id BIGINT       NOT NULL REFERENCES enterprise(id),
    supplier_id   BIGINT       NOT NULL REFERENCES suppliers(id) ON DELETE CASCADE,
    doc_type      VARCHAR(20)  NOT NULL CHECK (doc_type IN ('CND_FEDERAL', 'CNDT', 'CRF_FGTS', 'ISO9001', 'IATF16949',
                                                            'ISO14001', 'LICENCA_AMBIENTAL', 'ALVARA', 'OUTRO')),
    description   VARCHAR(200),
    number        VARCHAR(60),
    issued_at     DATE,
    valid_until   DATE,
    arquivo_id    UUID,
    is_active     BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    created_by    UUID,
    -- O anexo é da mesma empresa do documento.
    FOREIGN KEY (enterprise_id, arquivo_id) REFERENCES arquivos (enterprise_id, id),
    CHECK (valid_until IS NULL OR issued_at IS NULL OR valid_until >= issued_at),
    CHECK (doc_type <> 'OUTRO' OR description IS NOT NULL)
);
CREATE INDEX idx_supplier_documents_supplier ON supplier_documents (enterprise_id, supplier_id) WHERE is_active;
CREATE INDEX idx_supplier_documents_validade ON supplier_documents (enterprise_id, valid_until) WHERE is_active;

CREATE OR REPLACE FUNCTION supplier_documents_confere_empresa() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM suppliers s WHERE s.id = NEW.supplier_id AND s.enterprise_id = NEW.enterprise_id) THEN
        RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'o documento aponta para fornecedor de outra empresa ou inexistente';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_supplier_documents_empresa BEFORE INSERT OR UPDATE OF supplier_id, enterprise_id ON supplier_documents
    FOR EACH ROW EXECUTE FUNCTION supplier_documents_confere_empresa();

-- Antecedência do aviso de vencimento (dias).
ALTER TABLE supplier_parameters
    ADD COLUMN document_alert_days INT NOT NULL DEFAULT 30 CHECK (document_alert_days BETWEEN 0 AND 365);

-- O anexo do documento do fornecedor está em uso: a varredura não o apaga.
CREATE OR REPLACE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM training_records WHERE certificate_file_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM payroll_run_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM employee_absences WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM occupational_exams WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM supplier_documents WHERE arquivo_id = p_arquivo)
$$;

SELECT instalar_conferencia_de_empresa();
