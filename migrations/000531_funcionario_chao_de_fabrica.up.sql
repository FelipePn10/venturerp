-- Fase B do cadastro de funcionário: o chão de fábrica.
--
-- Crachá e PIN identificam quem aponta; habilitações com validade dizem quem
-- pode operar cada operação/máquina; as horas passam a ser por PESSOA (equipe),
-- com o custo-hora da pessoa congelado no lançamento, e o custo real de mão de
-- obra da OF sai delas.

-- Crachá: único por empresa (o mesmo número pode existir noutra). PIN guardado
-- só como hash (bcrypt); 5 erros seguidos travam o crachá por 15 minutos.
ALTER TABLE employees
    ADD COLUMN badge_code          VARCHAR(30),
    ADD COLUMN pin_hash            TEXT,
    ADD COLUMN pin_updated_at      TIMESTAMPTZ,
    ADD COLUMN pin_failed_attempts INT NOT NULL DEFAULT 0,
    ADD COLUMN pin_locked_until    TIMESTAMPTZ,
    ADD CONSTRAINT chk_employees_badge CHECK (badge_code IS NULL OR badge_code ~ '^[A-Za-z0-9._-]{1,30}$');
CREATE UNIQUE INDEX uq_employees_badge ON employees (enterprise_id, badge_code) WHERE badge_code IS NOT NULL;

-- Regras do chão de fábrica, por empresa. Sem linha = padrão (sem PIN; falta de
-- habilitação só avisa).
CREATE TABLE shop_floor_settings (
    enterprise_id        BIGINT PRIMARY KEY REFERENCES enterprise (id) ON DELETE CASCADE,
    require_pin          BOOLEAN     NOT NULL DEFAULT FALSE,
    qualification_policy VARCHAR(10) NOT NULL DEFAULT 'WARN'
        CHECK (qualification_policy IN ('NONE', 'WARN', 'BLOCK')),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by           UUID
);

-- Catálogo de habilitações (NR-12, operador de empilhadeira, soldador
-- qualificado...). validity_months sugere a validade ao conceder.
CREATE TABLE qualifications (
    id              BIGSERIAL PRIMARY KEY,
    enterprise_id   BIGINT       NOT NULL REFERENCES enterprise (id),
    code            VARCHAR(20)  NOT NULL,
    name            VARCHAR(120) NOT NULL,
    description     TEXT,
    validity_months INT CHECK (validity_months IS NULL OR validity_months BETWEEN 1 AND 600),
    active          BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_qualifications_code UNIQUE (enterprise_id, code),
    CONSTRAINT uq_qualifications_enterprise_id UNIQUE (enterprise_id, id)
);

CREATE TABLE employee_qualifications (
    id               BIGSERIAL PRIMARY KEY,
    enterprise_id    BIGINT      NOT NULL REFERENCES enterprise (id),
    employee_id      BIGINT      NOT NULL,
    qualification_id BIGINT      NOT NULL,
    obtained_on      DATE        NOT NULL,
    valid_until      DATE,
    notes            TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by       UUID,
    CONSTRAINT fk_employee_qualifications_employee FOREIGN KEY (enterprise_id, employee_id)
        REFERENCES employees (enterprise_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_employee_qualifications_qualification FOREIGN KEY (enterprise_id, qualification_id)
        REFERENCES qualifications (enterprise_id, id),
    CONSTRAINT uq_employee_qualification UNIQUE (employee_id, qualification_id),
    CONSTRAINT chk_employee_qualification_dates CHECK (valid_until IS NULL OR valid_until >= obtained_on)
);

-- O que exige a habilitação: uma operação do catálogo OU uma máquina.
CREATE TABLE qualification_requirements (
    id               BIGSERIAL PRIMARY KEY,
    enterprise_id    BIGINT NOT NULL REFERENCES enterprise (id),
    qualification_id BIGINT NOT NULL,
    operation_id     BIGINT REFERENCES operations (id) ON DELETE CASCADE,
    machine_id       BIGINT REFERENCES machines (id) ON DELETE CASCADE,
    CONSTRAINT fk_qualification_requirements_qualification FOREIGN KEY (enterprise_id, qualification_id)
        REFERENCES qualifications (enterprise_id, id) ON DELETE CASCADE,
    CONSTRAINT chk_qualification_requirement_target CHECK ((operation_id IS NULL) <> (machine_id IS NULL))
);
CREATE UNIQUE INDEX uq_qualification_requirement_operation ON qualification_requirements (qualification_id, operation_id) WHERE operation_id IS NOT NULL;
CREATE UNIQUE INDEX uq_qualification_requirement_machine ON qualification_requirements (qualification_id, machine_id) WHERE machine_id IS NOT NULL;

-- Horas por pessoa na OF. Uma linha por pessoa da equipe em cada apontamento,
-- leitura do posto ou trecho de etapa. hourly_cost é o custo-hora da pessoa no
-- momento do lançamento: aumento depois não muda o custo de OF passada.
CREATE TABLE production_labor_entries (
    id                    BIGSERIAL PRIMARY KEY,
    enterprise_id         BIGINT        NOT NULL REFERENCES enterprise (id),
    production_order_id   BIGINT        NOT NULL REFERENCES production_orders (id) ON DELETE CASCADE,
    order_operation_id    BIGINT        REFERENCES production_order_operations (id) ON DELETE CASCADE,
    appointment_id        BIGINT        REFERENCES production_appointments (id) ON DELETE CASCADE,
    employee_id           BIGINT        NOT NULL,
    work_date             DATE          NOT NULL,
    hours                 NUMERIC(10,4) NOT NULL CHECK (hours >= 0),
    hourly_cost           NUMERIC(18,4) NOT NULL DEFAULT 0 CHECK (hourly_cost >= 0),
    source                VARCHAR(12)   NOT NULL CHECK (source IN ('APONTAMENTO', 'LEITURA', 'ETAPA')),
    qualification_missing TEXT,
    created_at            TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    created_by            UUID          NOT NULL,
    CONSTRAINT fk_production_labor_employee FOREIGN KEY (enterprise_id, employee_id)
        REFERENCES employees (enterprise_id, id)
);
CREATE INDEX idx_production_labor_order ON production_labor_entries (production_order_id);
CREATE INDEX idx_production_labor_employee ON production_labor_entries (enterprise_id, employee_id, work_date);

-- O apontamento não tem coluna de empresa: a linha de horas confere pela OF.
CREATE OR REPLACE FUNCTION erp_confere_horas_por_pessoa() RETURNS trigger AS $$
BEGIN
    IF NEW.appointment_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM production_appointments a
         WHERE a.id = NEW.appointment_id AND a.production_order_id = NEW.production_order_id) THEN
        RAISE EXCEPTION 'o apontamento % não é da OF %', NEW.appointment_id, NEW.production_order_id
            USING ERRCODE = '23503', CONSTRAINT = 'erp_confere_horas_por_pessoa', TABLE = 'production_labor_entries';
    END IF;
    IF NEW.order_operation_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM production_order_operations o
         WHERE o.id = NEW.order_operation_id AND o.production_order_id = NEW.production_order_id) THEN
        RAISE EXCEPTION 'a etapa % não é da OF %', NEW.order_operation_id, NEW.production_order_id
            USING ERRCODE = '23503', CONSTRAINT = 'erp_confere_horas_por_pessoa', TABLE = 'production_labor_entries';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER erp_confere_horas_por_pessoa BEFORE INSERT OR UPDATE ON production_labor_entries
    FOR EACH ROW EXECUTE FUNCTION erp_confere_horas_por_pessoa();

SELECT instalar_conferencia_de_empresa();
