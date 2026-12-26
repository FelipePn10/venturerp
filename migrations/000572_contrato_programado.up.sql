-- Contrato de fornecedor programado (VCON0200): índices de reajuste com os
-- valores do Banco Central (e manuais por empresa), a programação de cada
-- contrato (liberação no dia útil, reajuste pelo índice, renovação sozinha),
-- as liberações geradas e o histórico de reajustes e renovações.

-- Catálogo dos índices: público, igual para todas as empresas.
CREATE TABLE economic_indices (
    code        TEXT PRIMARY KEY CHECK (code ~ '^[A-Z0-9_-]{2,20}$'),
    name        TEXT NOT NULL,
    -- Série do Banco Central (SGS) com a variação mensal em %; sem série, só manual.
    bcb_series  INTEGER,
    description TEXT,
    sort_order  INTEGER NOT NULL DEFAULT 0,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE
);

INSERT INTO economic_indices (code, name, bcb_series, description, sort_order) VALUES
    ('IPCA',    'IPCA (IBGE)',              433,  'Inflação oficial ao consumidor; o mais usado em contratos de serviço.', 1),
    ('IGPM',    'IGP-M (FGV)',              189,  'Índice Geral de Preços do Mercado; comum em aluguel e contratos de longo prazo.', 2),
    ('INPC',    'INPC (IBGE)',              188,  'Inflação das famílias de menor renda; comum em contratos com mão de obra.', 3),
    ('IGPDI',   'IGP-DI (FGV)',             190,  'Índice Geral de Preços — Disponibilidade Interna.', 4),
    ('INCC',    'INCC (FGV)',               192,  'Custo da construção civil.', 5),
    ('IPCFIPE', 'IPC-Fipe',                 193,  'Inflação ao consumidor da cidade de São Paulo.', 6),
    ('IPCA15',  'IPCA-15 (IBGE)',           7478, 'Prévia do IPCA.', 7),
    ('SELIC',   'Selic acumulada no mês',   4390, 'Taxa básica de juros, acumulada no mês.', 8),
    ('CDI',     'CDI acumulado no mês',     4391, 'Taxa dos depósitos interbancários, acumulada no mês.', 9);

-- Variação mensal (%) de cada índice. Sem empresa: oficial, do Banco Central.
-- Com empresa: lançada à mão e vale só para ela (corrige ou antecipa o oficial).
CREATE TABLE economic_index_values (
    id            BIGSERIAL PRIMARY KEY,
    index_code    TEXT NOT NULL REFERENCES economic_indices(code),
    enterprise_id BIGINT REFERENCES enterprise(id),
    competence    DATE NOT NULL CHECK (EXTRACT(DAY FROM competence) = 1),
    percent       NUMERIC(12,6) NOT NULL CHECK (percent > -100),
    source        TEXT NOT NULL CHECK (source IN ('BCB', 'MANUAL')),
    created_by    UUID REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((enterprise_id IS NULL) = (source = 'BCB'))
);
CREATE UNIQUE INDEX ux_economic_index_values ON economic_index_values (index_code, COALESCE(enterprise_id, 0), competence);

-- Programação do contrato (1 para 1). A empresa é a do contrato.
CREATE TABLE supplier_contract_terms (
    contract_id                 BIGINT PRIMARY KEY REFERENCES supplier_contracts(id) ON DELETE CASCADE,
    enterprise_code             BIGINT NOT NULL,
    contract_kind               TEXT NOT NULL DEFAULT 'MATERIAL' CHECK (contract_kind IN ('MATERIAL', 'SERVICO')),
    term_months                 INTEGER CHECK (term_months BETWEEN 1 AND 120),
    auto_renew                  BOOLEAN NOT NULL DEFAULT FALSE,
    -- Denúncia: alguém avisou que o contrato não continua no fim do período.
    renewal_cancelled_at        TIMESTAMPTZ,
    renewal_cancelled_by        UUID REFERENCES users(id),
    adjustment_index            TEXT REFERENCES economic_indices(code),
    adjustment_fixed_pct        NUMERIC(9,4),
    adjustment_every_months     INTEGER NOT NULL DEFAULT 12 CHECK (adjustment_every_months BETWEEN 1 AND 60),
    adjustment_allows_reduction BOOLEAN NOT NULL DEFAULT FALSE,
    next_adjustment_date        DATE,
    release_every_months        INTEGER CHECK (release_every_months IN (1, 2, 3, 6, 12)),
    release_rule                TEXT CHECK (release_rule IN ('DIA_DO_MES', 'DIA_UTIL')),
    release_day                 INTEGER CHECK (release_day BETWEEN 1 AND 31),
    next_release_competence     DATE CHECK (EXTRACT(DAY FROM next_release_competence) = 1),
    payment_days                INTEGER NOT NULL DEFAULT 0 CHECK (payment_days BETWEEN 0 AND 365),
    warehouse_id                BIGINT REFERENCES warehouse(id),
    updated_by                  UUID REFERENCES users(id),
    updated_at                  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (NOT auto_renew OR term_months IS NOT NULL),
    CHECK (release_every_months IS NULL OR (release_rule IS NOT NULL AND release_day IS NOT NULL))
);

-- Quanto de cada item sai em cada liberação programada.
ALTER TABLE supplier_contract_items ADD COLUMN release_qty NUMERIC(18,6) NOT NULL DEFAULT 0 CHECK (release_qty >= 0);
-- Quantidade de um período: a renovação automática soma isto à contratada
-- (NULL até a primeira renovação, quando vale a contratada de então).
ALTER TABLE supplier_contract_items ADD COLUMN period_qty NUMERIC(18,6) CHECK (period_qty IS NULL OR period_qty > 0);

-- Uma liberação por contrato e competência: rodar de novo não duplica.
CREATE TABLE supplier_contract_releases (
    id                  BIGSERIAL PRIMARY KEY,
    enterprise_code     BIGINT NOT NULL,
    contract_id         BIGINT NOT NULL REFERENCES supplier_contracts(id) ON DELETE CASCADE,
    competence          DATE NOT NULL CHECK (EXTRACT(DAY FROM competence) = 1),
    release_date        DATE NOT NULL,
    kind                TEXT NOT NULL CHECK (kind IN ('PEDIDO', 'TITULO')),
    status              TEXT NOT NULL CHECK (status IN ('GERANDO', 'GERADA', 'FALHOU')),
    purchase_order_code BIGINT REFERENCES purchase_orders(code),
    payable_id          BIGINT REFERENCES contas_pagar(id),
    amount              NUMERIC(15,2),
    error               TEXT,
    attempts            INTEGER NOT NULL DEFAULT 1,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (contract_id, competence)
);
CREATE INDEX ix_supplier_contract_releases_empresa ON supplier_contract_releases (enterprise_code, release_date);

-- Histórico do contrato: reajustes (com o índice e a janela), renovações,
-- denúncia e o que ficou esperando (índice ainda não publicado).
CREATE TABLE supplier_contract_events (
    id              BIGSERIAL PRIMARY KEY,
    enterprise_code BIGINT NOT NULL,
    contract_id     BIGINT NOT NULL REFERENCES supplier_contracts(id) ON DELETE CASCADE,
    event           TEXT NOT NULL CHECK (event IN ('REAJUSTE', 'RENOVACAO', 'AGUARDANDO_INDICE', 'NAO_RENOVAR', 'RENOVAR_DE_NOVO', 'VENCIDO')),
    reference_date  DATE,
    index_code      TEXT REFERENCES economic_indices(code),
    window_from     DATE,
    window_to       DATE,
    percent         NUMERIC(12,4),
    old_valid_to    DATE,
    new_valid_to    DATE,
    -- Preço de cada item antes e depois do reajuste.
    prices          JSONB,
    message         TEXT NOT NULL,
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ix_supplier_contract_events_contrato ON supplier_contract_events (contract_id, created_at DESC);

-- O índice que já estava escrito no contrato (texto livre) vira o código.
INSERT INTO supplier_contract_terms (contract_id, enterprise_code, adjustment_index)
SELECT sc.id, sc.enterprise_code, i.code
  FROM supplier_contracts sc
  JOIN economic_indices i ON i.code = upper(regexp_replace(COALESCE(sc.price_index, ''), '[^A-Za-z0-9]', '', 'g'))
ON CONFLICT DO NOTHING;

SELECT instalar_conferencia_de_empresa();
