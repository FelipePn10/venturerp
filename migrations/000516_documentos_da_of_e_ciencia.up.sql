-- Documentos da OF: na liberação a OF congela a revisão vigente de cada
-- documento que vale para ela (do item, das etapas, das operações de biblioteca
-- e dos planos de inspeção). O lote produzido fica rastreável até a revisão do
-- desenho e da instrução usada. Revisão nova depois da liberação não troca a
-- OF sozinha: o posto avisa e o PCP atualiza, com motivo registrado.

CREATE TABLE production_order_documents (
    id                             BIGSERIAL   PRIMARY KEY,
    enterprise_id                  BIGINT      NOT NULL REFERENCES enterprise(id),
    production_order_id            BIGINT      NOT NULL REFERENCES production_orders(id) ON DELETE CASCADE,
    -- Etapa da OF a que o documento se aplica; NULL = vale para a OF toda.
    production_order_operation_id  BIGINT      REFERENCES production_order_operations(id) ON DELETE CASCADE,
    document_id                    BIGINT      NOT NULL,
    revision_id                    BIGINT      NOT NULL,
    origem                         VARCHAR(16) NOT NULL CHECK (origem IN ('ITEM', 'ETAPA', 'OPERACAO', 'PLANO_INSPECAO')),
    congelado_em                   TIMESTAMPTZ NOT NULL DEFAULT now(),
    congelado_por                  UUID        NOT NULL REFERENCES users(id),
    created_at                     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                     TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (enterprise_id, document_id) REFERENCES quality_documents(enterprise_id, id),
    FOREIGN KEY (enterprise_id, revision_id) REFERENCES quality_document_revisions(enterprise_id, id)
);
CREATE UNIQUE INDEX uq_production_order_documents ON production_order_documents
    (production_order_id, document_id, COALESCE(production_order_operation_id, 0));
CREATE INDEX idx_production_order_documents_ordem ON production_order_documents (enterprise_id, production_order_id);
CREATE INDEX idx_production_order_documents_etapa ON production_order_documents (production_order_operation_id)
    WHERE production_order_operation_id IS NOT NULL;

COMMENT ON TABLE production_order_documents IS
    'Revisão de cada documento controlado congelada na liberação da OF (rastreabilidade do lote até o desenho/instrução).';

-- Ciência: o operador confirma que leu a revisão congelada. Revisão trocada
-- pelo PCP apaga a ciência (a pessoa precisa ler a nova).
CREATE TABLE production_order_document_acks (
    id                  BIGSERIAL   PRIMARY KEY,
    enterprise_id       BIGINT      NOT NULL REFERENCES enterprise(id),
    order_document_id   BIGINT      NOT NULL REFERENCES production_order_documents(id) ON DELETE CASCADE,
    user_id             UUID        NOT NULL REFERENCES users(id),
    revision_id         BIGINT      NOT NULL,
    acknowledged_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (enterprise_id, revision_id) REFERENCES quality_document_revisions(enterprise_id, id),
    UNIQUE (order_document_id, user_id, revision_id)
);

-- Trilha da atualização de revisão numa OF já liberada.
CREATE TABLE production_order_document_events (
    id                   BIGSERIAL   PRIMARY KEY,
    enterprise_id        BIGINT      NOT NULL REFERENCES enterprise(id),
    production_order_id  BIGINT      NOT NULL REFERENCES production_orders(id) ON DELETE CASCADE,
    document_id          BIGINT      NOT NULL,
    revisao_de           INTEGER,
    revisao_para         INTEGER     NOT NULL,
    motivo               TEXT        NOT NULL CHECK (length(btrim(motivo)) > 0),
    created_by           UUID        NOT NULL REFERENCES users(id),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (enterprise_id, document_id) REFERENCES quality_documents(enterprise_id, id)
);
CREATE INDEX idx_production_order_document_events_ordem ON production_order_document_events (production_order_id);

SELECT instalar_conferencia_de_empresa();
