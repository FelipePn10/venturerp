-- Provisão mensal de férias e 13º (fase 2 do "nível SAP/TOTVS").
-- Contas nos parâmetros contábeis; a provisão do mês guarda o cálculo por
-- pessoa (auditoria) e é contabilizada por centro de custo; a folha lançada
-- informa quanto dela foi de férias e 13º, e isso baixa a provisão.

ALTER TABLE accounting_posting_params
    ADD COLUMN despesa_ferias_account_id  BIGINT REFERENCES accounting_accounts(id),
    ADD COLUMN provisao_ferias_account_id BIGINT REFERENCES accounting_accounts(id),
    ADD COLUMN despesa_13_account_id      BIGINT REFERENCES accounting_accounts(id),
    ADD COLUMN provisao_13_account_id     BIGINT REFERENCES accounting_accounts(id);

CREATE TABLE payroll_provisions (
    id            BIGSERIAL PRIMARY KEY,
    enterprise_id BIGINT NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
    competence    DATE NOT NULL CHECK (EXTRACT(DAY FROM competence) = 1),
    status        VARCHAR(12) NOT NULL DEFAULT 'ATIVA' CHECK (status IN ('ATIVA', 'ESTORNADA')),
    regime        VARCHAR(10) NOT NULL CHECK (regime IN ('SIMPLES', 'PRESUMIDO', 'REAL')),
    charges_pct   NUMERIC(6,2) NOT NULL,
    vacation      NUMERIC(15,2) NOT NULL DEFAULT 0,
    thirteenth    NUMERIC(15,2) NOT NULL DEFAULT 0,
    people        INT NOT NULL DEFAULT 0,
    created_by    UUID NOT NULL REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    canceled_by   UUID REFERENCES users(id),
    canceled_at   TIMESTAMPTZ,
    UNIQUE (enterprise_id, id)
);
-- Um mês só tem uma provisão valendo; estornar libera para refazer.
CREATE UNIQUE INDEX uq_payroll_provisions_mes ON payroll_provisions (enterprise_id, competence) WHERE status = 'ATIVA';

CREATE TABLE payroll_provision_lines (
    id             BIGSERIAL PRIMARY KEY,
    enterprise_id  BIGINT NOT NULL,
    provision_id   BIGINT NOT NULL,
    employee_id    BIGINT NOT NULL,
    cost_center_id BIGINT,
    salary         NUMERIC(15,2) NOT NULL,
    vacation       NUMERIC(15,2) NOT NULL,
    thirteenth     NUMERIC(15,2) NOT NULL,
    FOREIGN KEY (enterprise_id, provision_id) REFERENCES payroll_provisions(enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees(enterprise_id, id),
    UNIQUE (provision_id, employee_id)
);
CREATE INDEX ix_payroll_provision_lines_prov ON payroll_provision_lines (provision_id);

-- Quanto da folha foi de férias e 13º (vem do resumo do contador): baixa a provisão.
ALTER TABLE payroll_runs
    ADD COLUMN vacation_paid   NUMERIC(15,2) NOT NULL DEFAULT 0 CHECK (vacation_paid >= 0),
    ADD COLUMN thirteenth_paid NUMERIC(15,2) NOT NULL DEFAULT 0 CHECK (thirteenth_paid >= 0);

SELECT instalar_conferencia_de_empresa();
