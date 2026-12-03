-- Contratos de financiamento, empréstimo, leasing, consórcio e parcelamento.
--
-- O contrato gera de uma vez todos os títulos a pagar das parcelas (um contrato
-- de 140 parcelas não é lançado à mão 140 vezes). Cada parcela guarda quanto é
-- principal (amortiza a dívida) e quanto é juros (despesa financeira); o título
-- leva esse rateio para o plano de contas.
--
-- fornecedor_id segue contas_pagar: é o CÓDIGO do fornecedor (suppliers.code)
-- da mesma empresa, conferido pela aplicação.

CREATE TABLE financiamentos (
    id                         BIGSERIAL     PRIMARY KEY,
    enterprise_id              BIGINT        NOT NULL REFERENCES enterprise(id),
    numero_contrato            VARCHAR(60)   NOT NULL CHECK (length(btrim(numero_contrato)) > 0),
    descricao                  VARCHAR(200)  NOT NULL CHECK (length(btrim(descricao)) > 0),
    tipo                       VARCHAR(20)   NOT NULL CHECK (tipo IN ('FINANCIAMENTO', 'EMPRESTIMO', 'LEASING', 'CONSORCIO', 'PARCELAMENTO')),
    sistema                    VARCHAR(20)   NOT NULL CHECK (sistema IN ('PRICE', 'SAC', 'PARCELA_FIXA', 'SEM_JUROS')),
    fornecedor_id              BIGINT,
    credor                     VARCHAR(200),
    conta_bancaria_id          BIGINT        REFERENCES contas_bancarias(id),
    forma_pagamento            VARCHAR(40),
    data_contratacao           DATE          NOT NULL,
    primeiro_vencimento        DATE          NOT NULL CHECK (primeiro_vencimento >= data_contratacao),
    quantidade_parcelas        INTEGER       NOT NULL CHECK (quantidade_parcelas BETWEEN 1 AND 600),
    valor_financiado           NUMERIC(15,2) NOT NULL CHECK (valor_financiado > 0),
    taxa_mensal                NUMERIC(12,8) NOT NULL DEFAULT 0 CHECK (taxa_mensal >= 0),
    valor_parcela              NUMERIC(15,2) NOT NULL CHECK (valor_parcela > 0),
    total_juros                NUMERIC(15,2) NOT NULL DEFAULT 0 CHECK (total_juros >= 0),
    total_pagar                NUMERIC(15,2) NOT NULL CHECK (total_pagar > 0),
    plano_contas_principal_id  BIGINT        NOT NULL REFERENCES plano_contas(id),
    plano_contas_juros_id      BIGINT        REFERENCES plano_contas(id),
    centro_custo_id            BIGINT        REFERENCES cost_centers(id),
    status                     VARCHAR(12)   NOT NULL DEFAULT 'ATIVO' CHECK (status IN ('ATIVO', 'QUITADO', 'CANCELADO')),
    observacao                 TEXT,
    criado_por                 UUID          NOT NULL REFERENCES users(id),
    created_at                 TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at                 TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CHECK (fornecedor_id IS NOT NULL OR length(btrim(coalesce(credor, ''))) > 0),
    UNIQUE (enterprise_id, id)
);
-- O mesmo número de contrato não entra duas vezes na empresa (cancelado libera).
CREATE UNIQUE INDEX uq_financiamentos_contrato
    ON financiamentos (enterprise_id, upper(btrim(numero_contrato))) WHERE status <> 'CANCELADO';
CREATE INDEX idx_financiamentos_empresa ON financiamentos (enterprise_id, status);

CREATE TABLE financiamento_parcelas (
    id                BIGSERIAL     PRIMARY KEY,
    enterprise_id     BIGINT        NOT NULL,
    financiamento_id  BIGINT        NOT NULL,
    numero            INTEGER       NOT NULL CHECK (numero > 0),
    data_vencimento   DATE          NOT NULL,
    valor             NUMERIC(15,2) NOT NULL CHECK (valor > 0),
    principal         NUMERIC(15,2) NOT NULL CHECK (principal >= 0),
    juros             NUMERIC(15,2) NOT NULL CHECK (juros >= 0),
    saldo_devedor     NUMERIC(15,2) NOT NULL CHECK (saldo_devedor >= 0),
    conta_pagar_id    BIGINT        REFERENCES contas_pagar(id),
    CHECK (valor = principal + juros),
    -- A parcela é da empresa do contrato: a FK composta impede misturar.
    FOREIGN KEY (enterprise_id, financiamento_id) REFERENCES financiamentos (enterprise_id, id) ON DELETE CASCADE,
    UNIQUE (financiamento_id, numero)
);
CREATE INDEX idx_financiamento_parcelas_titulo ON financiamento_parcelas (conta_pagar_id);

COMMENT ON TABLE financiamentos IS
    'Contrato de financiamento/empréstimo: gera os títulos a pagar de todas as parcelas, com principal e juros separados no rateio.';
COMMENT ON COLUMN financiamentos.taxa_mensal IS
    'Percentual ao mês (1.25 = 1,25% a.m.). Em PARCELA_FIXA é a taxa implícita calculada do valor financiado e da parcela.';

SELECT instalar_conferencia_de_empresa();
