-- Pagamento pelo banco (fase 2b): remessa CNAB 240 de pagamento gerada do contas
-- a pagar e baixa automática pelo retorno. Cada título vai numa remessa por vez;
-- o "seu número" do arquivo é o id do item, e é por ele que o retorno volta.

-- Linha digitável de boleto/guia, já convertida para os 44 dígitos do código.
ALTER TABLE contas_pagar ADD COLUMN codigo_barras VARCHAR(44) CHECK (codigo_barras ~ '^[0-9]{44}$');

-- Chaves compostas para as filhas conferirem a empresa no banco.
CREATE UNIQUE INDEX IF NOT EXISTS uq_contas_pagar_empresa_id ON contas_pagar (enterprise_id, id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_contas_bancarias_empresa_id ON contas_bancarias (enterprise_id, id);
ALTER TABLE contas_pagar ADD CONSTRAINT uq_contas_pagar_empresa UNIQUE USING INDEX uq_contas_pagar_empresa_id;
ALTER TABLE contas_bancarias ADD CONSTRAINT uq_contas_bancarias_empresa UNIQUE USING INDEX uq_contas_bancarias_empresa_id;

CREATE TABLE payment_remittances (
    id                BIGSERIAL PRIMARY KEY,
    enterprise_id     BIGINT NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
    conta_bancaria_id BIGINT NOT NULL,
    nsa               INT NOT NULL CHECK (nsa > 0),
    convenio          VARCHAR(20) NOT NULL DEFAULT '',
    agencia_dv        VARCHAR(1) NOT NULL DEFAULT '',
    payment_date      DATE NOT NULL,
    status            VARCHAR(12) NOT NULL DEFAULT 'GERADA' CHECK (status IN ('GERADA', 'CANCELADA')),
    total             NUMERIC(15,2) NOT NULL,
    content           TEXT NOT NULL,
    created_by        UUID NOT NULL REFERENCES users(id),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    canceled_by       UUID REFERENCES users(id),
    canceled_at       TIMESTAMPTZ,
    FOREIGN KEY (enterprise_id, conta_bancaria_id) REFERENCES contas_bancarias(enterprise_id, id),
    UNIQUE (enterprise_id, id),
    UNIQUE (enterprise_id, conta_bancaria_id, nsa)
);

CREATE TABLE payment_remittance_items (
    id              BIGSERIAL PRIMARY KEY,
    enterprise_id   BIGINT NOT NULL,
    remittance_id   BIGINT NOT NULL,
    conta_pagar_id  BIGINT NOT NULL,
    method          VARCHAR(14) NOT NULL CHECK (method IN ('CREDITO_CONTA', 'TED', 'PIX', 'BOLETO', 'TRIBUTO')),
    payee           VARCHAR(120) NOT NULL,
    amount          NUMERIC(15,2) NOT NULL CHECK (amount > 0),
    status          VARCHAR(12) NOT NULL DEFAULT 'ENVIADO' CHECK (status IN ('ENVIADO', 'AGENDADO', 'PAGO', 'REJEITADO', 'CANCELADO')),
    occurrence      VARCHAR(200),
    paid_at         DATE,
    paid_amount     NUMERIC(15,2),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (enterprise_id, remittance_id) REFERENCES payment_remittances(enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, conta_pagar_id) REFERENCES contas_pagar(enterprise_id, id)
);
CREATE INDEX ix_payment_remittance_items_rem ON payment_remittance_items (remittance_id);
-- Um título não vai a duas remessas ao mesmo tempo: só volta a ser enviado
-- depois de rejeitado ou com a remessa cancelada.
CREATE UNIQUE INDEX uq_payment_remittance_items_titulo ON payment_remittance_items (conta_pagar_id)
    WHERE status IN ('ENVIADO', 'AGENDADO', 'PAGO');

SELECT instalar_conferencia_de_empresa();
