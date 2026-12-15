-- Folha do mês: o resumo que vem do contador (líquido de cada funcionário e as
-- guias) vira títulos no contas a pagar. O ERP não calcula folha.
CREATE TABLE payroll_runs (
    id                 BIGSERIAL PRIMARY KEY,
    enterprise_id      BIGINT NOT NULL REFERENCES enterprise(id),
    competence         DATE NOT NULL CHECK (EXTRACT(DAY FROM competence) = 1),
    status             VARCHAR(12) NOT NULL DEFAULT 'LANCADA' CHECK (status IN ('LANCADA','CANCELADA')),
    salary_account_id  BIGINT REFERENCES plano_contas(id),
    charges_account_id BIGINT REFERENCES plano_contas(id),
    notes              TEXT,
    created_by         UUID NOT NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    canceled_by        UUID,
    canceled_at        TIMESTAMPTZ,
    UNIQUE (enterprise_id, id)
);
-- Uma folha valendo por competência; a cancelada não conta.
CREATE UNIQUE INDEX uq_payroll_runs_competencia ON payroll_runs (enterprise_id, competence) WHERE status = 'LANCADA';

CREATE TABLE payroll_lines (
    id             BIGSERIAL PRIMARY KEY,
    enterprise_id  BIGINT NOT NULL REFERENCES enterprise(id),
    run_id         BIGINT NOT NULL,
    kind           VARCHAR(10) NOT NULL CHECK (kind IN ('LIQUIDO','FGTS','INSS','IRRF','OUTRO')),
    employee_id    BIGINT,
    description    VARCHAR(120),
    amount         NUMERIC(15,2) NOT NULL CHECK (amount > 0),
    due_date       DATE NOT NULL,
    cost_center_id BIGINT REFERENCES cost_centers(id),
    conta_pagar_id BIGINT REFERENCES contas_pagar(id),
    FOREIGN KEY (enterprise_id, run_id) REFERENCES payroll_runs(enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees(enterprise_id, id),
    CHECK ((kind = 'LIQUIDO') = (employee_id IS NOT NULL))
);
CREATE UNIQUE INDEX uq_payroll_lines_liquido ON payroll_lines (run_id, employee_id) WHERE kind = 'LIQUIDO';
CREATE INDEX idx_payroll_lines_run ON payroll_lines (run_id);
CREATE INDEX idx_payroll_lines_conta ON payroll_lines (conta_pagar_id);

-- Planejador do item passa a ser escolhido na tela: sem chave, aceitaria
-- código de funcionário inexistente ou de outra empresa.
ALTER TABLE items ADD CONSTRAINT fk_items_planner_employee
    FOREIGN KEY (planner_employee_code) REFERENCES employees(code) NOT VALID;

-- Inspetor do lote de inspeção: quem inspecionou (funcionário), não só o login.
ALTER TABLE quality_inspection_lots ADD COLUMN inspector_employee_id BIGINT,
    ADD CONSTRAINT fk_quality_lots_inspector FOREIGN KEY (enterprise_id, inspector_employee_id) REFERENCES employees(enterprise_id, id);

SELECT instalar_conferencia_de_empresa();
