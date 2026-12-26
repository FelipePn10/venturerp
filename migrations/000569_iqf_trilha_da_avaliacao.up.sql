-- Trilha da avaliação do recebimento (VAVF0300): quem corrigiu uma nota, quem
-- desfez a correção e quem respondeu o checklist, quando e com que motivo. As
-- tabelas de correção e de checklist guardam só o estado atual (a resposta nova
-- substitui a anterior e "Voltar à calculada" apaga a linha); o registro da
-- qualificação do fornecedor (ISO 9001 8.4) pede o histórico. Só se insere:
-- não muda nem apaga.
CREATE TABLE supplier_receipt_evaluation_log (
    id            BIGSERIAL PRIMARY KEY,
    enterprise_id BIGINT       NOT NULL REFERENCES enterprise(id),
    recebimento   VARCHAR(60)  NOT NULL CHECK (recebimento ~ '^(NF:[0-9]+|PC:[0-9]+:[0-9]+|DV:[0-9]+)$'),
    acao          VARCHAR(20)  NOT NULL CHECK (acao IN ('CORRECAO', 'CORRECAO_DESFEITA', 'CHECKLIST')),
    criterio      VARCHAR(12)  CHECK (criterio IN ('PRAZO', 'QUANTIDADE', 'QUALIDADE', 'PRECO', 'DOCUMENTACAO')),
    nota          NUMERIC(5,2) CHECK (nota >= 0 AND nota <= 100),
    motivo        TEXT,
    embalagem     BOOLEAN,
    identificacao BOOLEAN,
    agendamento   BOOLEAN,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    created_by    UUID         NOT NULL REFERENCES users(id),
    CHECK ((acao = 'CHECKLIST') = (criterio IS NULL)),
    CHECK (acao <> 'CORRECAO' OR (nota IS NOT NULL AND btrim(COALESCE(motivo, '')) <> '')),
    CHECK (acao <> 'CHECKLIST' OR (embalagem IS NOT NULL AND identificacao IS NOT NULL AND agendamento IS NOT NULL))
);
CREATE INDEX idx_supplier_receipt_evaluation_log ON supplier_receipt_evaluation_log (enterprise_id, recebimento, created_at);

CREATE OR REPLACE FUNCTION supplier_receipt_evaluation_log_imutavel() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION USING ERRCODE = '55000', MESSAGE = 'a trilha da avaliação do recebimento não pode ser alterada nem apagada';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_supplier_receipt_evaluation_log_imutavel
    BEFORE UPDATE OR DELETE ON supplier_receipt_evaluation_log
    FOR EACH ROW EXECUTE FUNCTION supplier_receipt_evaluation_log_imutavel();

-- O que já existe entra na trilha como o primeiro registro.
INSERT INTO supplier_receipt_evaluation_log (enterprise_id, recebimento, acao, criterio, nota, motivo, created_at, created_by)
SELECT enterprise_id, recebimento, 'CORRECAO', criterio, nota, motivo, created_at, created_by
  FROM supplier_receipt_evaluation_overrides;
INSERT INTO supplier_receipt_evaluation_log (enterprise_id, recebimento, acao, motivo, embalagem, identificacao, agendamento, created_at, created_by)
SELECT enterprise_id, recebimento, 'CHECKLIST', observacao, embalagem, identificacao, agendamento, created_at, created_by
  FROM supplier_receipt_checklists;

SELECT instalar_conferencia_de_empresa();
