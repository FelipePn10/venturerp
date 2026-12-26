-- Tratamento da reclamação recusada pelo fornecedor (VATC0320).
--
-- Recusada, a reclamação pede um desfecho:
--   FORNECEDOR_COM_RAZAO  o erro foi nosso (causa); as divergências são
--                         dispensadas e saem do IQF do fornecedor;
--   PERDA_ASSUMIDA        a empresa fica com o prejuízo; as divergências ficam
--                         aceitas e CONTINUAM no IQF;
--   TRANSPORTADORA        a avaria foi no transporte: abre a reclamação contra
--                         a transportadora (origem TRANSPORTE), as divergências
--                         passam para ela e saem do IQF do fornecedor.
-- Ou é CONTESTADA: volta a RECLAMADA com nova justificativa e prazo (até 2).
-- Cada tratamento fica registrado em recuperacao_tratativas.

ALTER TABLE recuperacoes_fornecedor
    ADD COLUMN desfecho VARCHAR(30),
    ADD COLUMN contestacoes SMALLINT NOT NULL DEFAULT 0,
    ADD COLUMN origem_recuperacao_id BIGINT REFERENCES recuperacoes_fornecedor(id),
    ADD COLUMN shipping_carrier_id BIGINT REFERENCES shipping_carriers(id);
ALTER TABLE recuperacoes_fornecedor
    ADD CONSTRAINT recuperacoes_fornecedor_desfecho_check
        CHECK (desfecho IN ('FORNECEDOR_COM_RAZAO', 'PERDA_ASSUMIDA', 'TRANSPORTADORA')),
    ADD CONSTRAINT recuperacoes_fornecedor_desfecho_so_na_recusa
        CHECK (desfecho IS NULL OR situacao = 'RECUSADA'),
    ADD CONSTRAINT recuperacoes_fornecedor_contestacoes_check
        CHECK (contestacoes BETWEEN 0 AND 2);
ALTER TABLE recuperacoes_fornecedor DROP CONSTRAINT recuperacoes_fornecedor_origem_check;
ALTER TABLE recuperacoes_fornecedor
    ADD CONSTRAINT recuperacoes_fornecedor_origem_check
        CHECK (origem IN ('GARANTIA', 'DOCA', 'INSPECAO', 'TRANSPORTE')),
    -- A reclamação da transportadora nasce de outra e aponta a transportadora.
    ADD CONSTRAINT recuperacoes_fornecedor_transporte_check
        CHECK ((origem = 'TRANSPORTE') = (origem_recuperacao_id IS NOT NULL AND shipping_carrier_id IS NOT NULL));

-- Uma divergência fica em UMA reclamação ativa; ao passar para a
-- transportadora, o vínculo com a do fornecedor fica inativo (histórico).
ALTER TABLE recuperacao_divergencias ADD COLUMN ativa BOOLEAN NOT NULL DEFAULT TRUE;
ALTER TABLE recuperacao_divergencias DROP CONSTRAINT recuperacao_divergencias_divergence_id_key;
CREATE UNIQUE INDEX uq_recuperacao_divergencia_ativa ON recuperacao_divergencias (divergence_id) WHERE ativa;

-- A divergência é do fornecedor da reclamação — ou, na da transportadora, do
-- fornecedor da reclamação de origem.
CREATE OR REPLACE FUNCTION erp_confere_divergencia_da_reclamacao() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM recuperacoes_fornecedor r
          JOIN enterprise e ON e.id = r.enterprise_id
          LEFT JOIN recuperacoes_fornecedor o ON o.id = r.origem_recuperacao_id AND o.enterprise_id = r.enterprise_id
          JOIN receiving_divergences d ON d.id = NEW.divergence_id AND d.enterprise_code = e.code
         WHERE r.id = NEW.recuperacao_id
           AND d.supplier_code = CASE WHEN r.origem = 'TRANSPORTE' THEN o.supplier_code ELSE r.supplier_code END) THEN
        RAISE EXCEPTION 'a divergência % não é deste fornecedor nesta empresa', NEW.divergence_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$f$;

CREATE TABLE recuperacao_tratativas (
    id                     BIGSERIAL   PRIMARY KEY,
    enterprise_id          BIGINT      NOT NULL REFERENCES enterprise(id),
    recuperacao_id         BIGINT      NOT NULL REFERENCES recuperacoes_fornecedor(id) ON DELETE CASCADE,
    tipo                   VARCHAR(30) NOT NULL CHECK (tipo IN ('CONTESTACAO', 'FORNECEDOR_COM_RAZAO', 'PERDA_ASSUMIDA', 'TRANSPORTADORA')),
    causa                  VARCHAR(20) CHECK (causa IN ('CONFERENCIA', 'TRANSPORTE', 'PEDIDO', 'CADASTRO', 'OUTRO')),
    texto                  TEXT        NOT NULL CHECK (btrim(texto) <> ''),
    resposta_anterior      TEXT,
    prazo                  DATE,
    valor                  NUMERIC(15, 2),
    reclamacao_gerada_id   BIGINT      REFERENCES recuperacoes_fornecedor(id),
    created_by             UUID        REFERENCES users(id),
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (tipo <> 'FORNECEDOR_COM_RAZAO' OR causa IS NOT NULL),
    CHECK (tipo <> 'CONTESTACAO' OR prazo IS NOT NULL)
);
CREATE INDEX idx_recuperacao_tratativas ON recuperacao_tratativas (enterprise_id, recuperacao_id);

SELECT instalar_conferencia_de_empresa();
