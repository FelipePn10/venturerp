-- Fase D do cadastro de funcionário: EPI (NR-6), ferramentas em posse e
-- treinamentos com matriz de competências.

-- EPI: o item do estoque marcado como EPI, com o CA (Certificado de Aprovação)
-- e o prazo de troca. Tabela própria: o item não muda.
CREATE TABLE epi_items (
    id             BIGSERIAL    PRIMARY KEY,
    enterprise_id  BIGINT       NOT NULL REFERENCES enterprise (id),
    item_code      BIGINT       NOT NULL REFERENCES items (code),
    ca_number      VARCHAR(20)  NOT NULL CHECK (ca_number ~ '^[0-9]{1,20}$'),
    ca_valid_until DATE,
    -- Dias de uso até a troca (vazio = sem troca programada).
    replace_days   INT          CHECK (replace_days IS NULL OR replace_days > 0),
    notes          TEXT,
    active         BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (enterprise_id, item_code),
    UNIQUE (enterprise_id, id)
);

-- Entrega e devolução por funcionário. O CA vai copiado: a ficha NR-6 mostra o
-- CA do dia da entrega, mesmo que o cadastro mude depois.
CREATE TABLE epi_deliveries (
    id                BIGSERIAL     PRIMARY KEY,
    enterprise_id     BIGINT        NOT NULL REFERENCES enterprise (id),
    employee_id       BIGINT        NOT NULL,
    epi_item_id       BIGINT        NOT NULL,
    item_code         BIGINT        NOT NULL,
    quantity          NUMERIC(15,4) NOT NULL CHECK (quantity > 0),
    ca_number         VARCHAR(20)   NOT NULL,
    delivered_on      DATE          NOT NULL,
    replace_by        DATE,
    warehouse_id      BIGINT        NOT NULL REFERENCES warehouse (id),
    lot               VARCHAR(60),
    -- Saída do estoque; a devolução ao estoque entra pelo mesmo custo.
    stock_movement_id BIGINT        REFERENCES stock_movements (id),
    returned_on       DATE,
    return_reason     VARCHAR(20)   CHECK (return_reason IN ('TROCA', 'DANIFICADO', 'DESLIGAMENTO', 'OUTRO')),
    returned_to_stock BOOLEAN       NOT NULL DEFAULT FALSE,
    notes             TEXT,
    created_by        UUID          NOT NULL REFERENCES users (id),
    created_at        TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id),
    FOREIGN KEY (enterprise_id, epi_item_id) REFERENCES epi_items (enterprise_id, id),
    CHECK (returned_on IS NULL OR returned_on >= delivered_on),
    CHECK ((returned_on IS NULL) = (return_reason IS NULL)),
    CHECK (replace_by IS NULL OR replace_by >= delivered_on)
);
CREATE INDEX idx_epi_deliveries_employee ON epi_deliveries (enterprise_id, employee_id, delivered_on DESC);
CREATE INDEX idx_epi_deliveries_em_uso ON epi_deliveries (enterprise_id, replace_by) WHERE returned_on IS NULL;

-- Ferramenta (número de série) em posse de um funcionário. Uma posse aberta
-- por número de série.
CREATE TABLE tool_custody (
    id             BIGSERIAL    PRIMARY KEY,
    enterprise_id  BIGINT       NOT NULL REFERENCES enterprise (id),
    tool_serial_id BIGINT       NOT NULL REFERENCES tool_serials (id),
    employee_id    BIGINT       NOT NULL,
    checked_out_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    due_back_on    DATE,
    returned_at    TIMESTAMPTZ,
    return_notes   TEXT,
    notes          TEXT,
    created_by     UUID         NOT NULL REFERENCES users (id),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id),
    CHECK (returned_at IS NULL OR returned_at >= checked_out_at)
);
CREATE UNIQUE INDEX uq_tool_custody_aberta ON tool_custody (tool_serial_id) WHERE returned_at IS NULL;
CREATE INDEX idx_tool_custody_employee ON tool_custody (enterprise_id, employee_id) WHERE returned_at IS NULL;

-- O número de série não tem coluna de empresa: a ferramenta dele tem de ser
-- da empresa da posse.
CREATE OR REPLACE FUNCTION erp_confere_posse_ferramenta() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM tool_serials s JOIN tools t ON t.id = s.tool_id
                    WHERE s.id = NEW.tool_serial_id AND t.enterprise_id = NEW.enterprise_id) THEN
        RAISE EXCEPTION 'o número de série % não é de ferramenta desta empresa', NEW.tool_serial_id
            USING ERRCODE = '23503', CONSTRAINT = 'erp_confere_posse_ferramenta', TABLE = 'tool_custody';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER erp_confere_posse_ferramenta BEFORE INSERT OR UPDATE ON tool_custody
    FOR EACH ROW EXECUTE FUNCTION erp_confere_posse_ferramenta();

-- Treinamentos: o curso pode gerar/renovar uma habilitação (fase B).
CREATE TABLE training_courses (
    id               BIGSERIAL    PRIMARY KEY,
    enterprise_id    BIGINT       NOT NULL REFERENCES enterprise (id),
    code             VARCHAR(20)  NOT NULL,
    name             VARCHAR(120) NOT NULL,
    workload_hours   NUMERIC(6,2) CHECK (workload_hours IS NULL OR workload_hours > 0),
    validity_months  INT          CHECK (validity_months IS NULL OR validity_months > 0),
    qualification_id BIGINT,
    active           BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (enterprise_id, code),
    UNIQUE (enterprise_id, id),
    FOREIGN KEY (enterprise_id, qualification_id) REFERENCES qualifications (enterprise_id, id)
);

CREATE TABLE training_records (
    id            BIGSERIAL    PRIMARY KEY,
    enterprise_id BIGINT       NOT NULL REFERENCES enterprise (id),
    course_id     BIGINT       NOT NULL,
    employee_id   BIGINT       NOT NULL,
    completed_on  DATE         NOT NULL,
    valid_until   DATE,
    instructor    VARCHAR(120),
    notes         TEXT,
    created_by    UUID         NOT NULL REFERENCES users (id),
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    FOREIGN KEY (enterprise_id, course_id) REFERENCES training_courses (enterprise_id, id),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id) ON DELETE CASCADE,
    CHECK (valid_until IS NULL OR valid_until >= completed_on)
);
CREATE INDEX idx_training_records_employee ON training_records (enterprise_id, employee_id, completed_on DESC);

-- Matriz de competências: as habilitações que o setor exige.
CREATE TABLE department_qualifications (
    enterprise_id    BIGINT NOT NULL REFERENCES enterprise (id),
    department_id    UUID   NOT NULL,
    qualification_id BIGINT NOT NULL,
    PRIMARY KEY (enterprise_id, department_id, qualification_id),
    FOREIGN KEY (enterprise_id, department_id) REFERENCES enterprise_departments (enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, qualification_id) REFERENCES qualifications (enterprise_id, id) ON DELETE CASCADE
);

SELECT instalar_conferencia_de_empresa();
