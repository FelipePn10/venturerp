-- Ponto e banco de horas (fase 3): AFD do relógio (Portaria 671/1510), jornada
-- por ciclo, marcação original imutável (tratar = desconsiderar com motivo ou
-- incluir com motivo), banco com validade e fechamento mensal para o contador.

CREATE TABLE enterprise_time_bank_settings (
    enterprise_id     BIGINT PRIMARY KEY REFERENCES enterprise(id) ON DELETE CASCADE,
    validity_months   INT NOT NULL DEFAULT 6 CHECK (validity_months IN (6, 12)),
    tolerance_minutes INT NOT NULL DEFAULT 10 CHECK (tolerance_minutes BETWEEN 0 AND 10),
    start_date        DATE NOT NULL,
    updated_by        UUID REFERENCES users(id),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE work_schedules (
    id            BIGSERIAL PRIMARY KEY,
    enterprise_id BIGINT NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
    name          VARCHAR(60) NOT NULL,
    cycle_minutes INT[] NOT NULL CHECK (cardinality(cycle_minutes) BETWEEN 1 AND 62),
    anchor        DATE NOT NULL,
    created_by    UUID NOT NULL REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (enterprise_id, id),
    UNIQUE (enterprise_id, name)
);

ALTER TABLE employees ADD COLUMN work_schedule_id BIGINT;
ALTER TABLE employees ADD CONSTRAINT fk_employees_work_schedule
    FOREIGN KEY (enterprise_id, work_schedule_id) REFERENCES work_schedules(enterprise_id, id);

CREATE TABLE time_clock_imports (
    id            BIGSERIAL PRIMARY KEY,
    enterprise_id BIGINT NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
    file_name     VARCHAR(200) NOT NULL,
    sha256        CHAR(64) NOT NULL,
    format        VARCHAR(4) NOT NULL CHECK (format IN ('671', '1510')),
    punches       INT NOT NULL,
    imported      INT NOT NULL,
    duplicated    INT NOT NULL,
    unmatched     INT NOT NULL,
    closed_period INT NOT NULL,
    first_at      TIMESTAMPTZ,
    last_at       TIMESTAMPTZ,
    created_by    UUID NOT NULL REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (enterprise_id, id),
    UNIQUE (enterprise_id, sha256)
);

CREATE TABLE time_punches (
    id            BIGSERIAL PRIMARY KEY,
    enterprise_id BIGINT NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
    employee_id   BIGINT NOT NULL,
    punched_at    TIMESTAMPTZ NOT NULL,
    source        VARCHAR(6) NOT NULL CHECK (source IN ('AFD', 'MANUAL')),
    nsr           BIGINT,
    import_id     BIGINT,
    status        VARCHAR(14) NOT NULL DEFAULT 'ATIVA' CHECK (status IN ('ATIVA', 'DESCONSIDERADA')),
    reason        VARCHAR(200),
    created_by    UUID NOT NULL REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by    UUID REFERENCES users(id),
    updated_at    TIMESTAMPTZ,
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees(enterprise_id, id),
    FOREIGN KEY (enterprise_id, import_id) REFERENCES time_clock_imports(enterprise_id, id),
    -- tratamento sempre tem motivo (a marcação do relógio nunca se apaga)
    CHECK (source = 'AFD' OR COALESCE(reason, '') <> ''),
    CHECK (status = 'ATIVA' OR COALESCE(reason, '') <> '')
);
-- O AFD é acumulado (cada exportação traz tudo desde a instalação): a batida do
-- relógio é única por pessoa e horário, desconsiderada ou não.
CREATE UNIQUE INDEX uq_time_punches_afd ON time_punches (enterprise_id, employee_id, punched_at) WHERE source = 'AFD';
CREATE UNIQUE INDEX uq_time_punches_manual ON time_punches (enterprise_id, employee_id, punched_at) WHERE source = 'MANUAL' AND status = 'ATIVA';
CREATE INDEX ix_time_punches_emp_data ON time_punches (enterprise_id, employee_id, punched_at);

CREATE TABLE time_bank_closings (
    id            BIGSERIAL PRIMARY KEY,
    enterprise_id BIGINT NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
    month         DATE NOT NULL CHECK (EXTRACT(DAY FROM month) = 1),
    status        VARCHAR(10) NOT NULL DEFAULT 'FECHADO' CHECK (status IN ('FECHADO', 'REABERTO')),
    created_by    UUID NOT NULL REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reopened_by   UUID REFERENCES users(id),
    reopened_at   TIMESTAMPTZ,
    UNIQUE (enterprise_id, id)
);
CREATE UNIQUE INDEX uq_time_bank_closings_mes ON time_bank_closings (enterprise_id, month) WHERE status = 'FECHADO';

CREATE TABLE time_bank_closing_lines (
    id            BIGSERIAL PRIMARY KEY,
    enterprise_id BIGINT NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
    closing_id    BIGINT NOT NULL,
    employee_id   BIGINT NOT NULL,
    prior_balance INT NOT NULL,
    credits       INT NOT NULL,
    debits        INT NOT NULL,
    to_pay        INT NOT NULL,
    to_discount   INT NOT NULL,
    final_balance INT NOT NULL,
    absences      INT NOT NULL,
    FOREIGN KEY (enterprise_id, closing_id) REFERENCES time_bank_closings(enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees(enterprise_id, id),
    UNIQUE (closing_id, employee_id)
);

SELECT instalar_conferencia_de_empresa();
