-- Fase 5: holerite por pessoa, assinatura eletrônica do EPI e layout do contador.

-- Holerite: as páginas de cada pessoa dentro do PDF da folha (o corte é feito na
-- hora do download; o arquivo inteiro continua sendo o da folha).
CREATE TABLE payroll_payslips (
    enterprise_id BIGINT NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
    run_id        BIGINT NOT NULL,
    arquivo_id    UUID   NOT NULL,
    employee_id   BIGINT NOT NULL,
    pages         INT[]  NOT NULL CHECK (cardinality(pages) BETWEEN 1 AND 20 AND 0 < ALL (pages)),
    PRIMARY KEY (run_id, employee_id),
    FOREIGN KEY (run_id, arquivo_id) REFERENCES payroll_run_files (run_id, arquivo_id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, run_id) REFERENCES payroll_runs (enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id)
);
CREATE INDEX ix_payroll_payslips_employee ON payroll_payslips (enterprise_id, employee_id);

-- EPI: recebimento assinado pelo funcionário com o PIN (NR-6, 6.6.1 "h": ficha ou sistema eletrônico).
ALTER TABLE epi_deliveries ADD COLUMN signed_at TIMESTAMPTZ;
ALTER TABLE epi_deliveries ADD COLUMN signature_method VARCHAR(10) CHECK (signature_method IN ('PIN'));
ALTER TABLE epi_deliveries ADD COLUMN signature_code CHAR(64);
ALTER TABLE epi_deliveries ADD COLUMN signed_by UUID REFERENCES users(id);
ALTER TABLE epi_deliveries ADD CONSTRAINT ck_epi_deliveries_assinatura CHECK (
    (signed_at IS NULL AND signature_method IS NULL AND signature_code IS NULL AND signed_by IS NULL)
 OR (signed_at IS NOT NULL AND signature_method IS NOT NULL AND signature_code IS NOT NULL AND signed_by IS NOT NULL));

-- Layout do arquivo de variáveis para o sistema de folha do contador.
CREATE TABLE enterprise_accountant_layouts (
    enterprise_id         BIGINT PRIMARY KEY REFERENCES enterprise(id) ON DELETE CASCADE,
    office_company_code   VARCHAR(20),
    separator             CHAR(1)     NOT NULL DEFAULT ';' CHECK (separator IN (';', '|', ',')),
    hours_format          VARCHAR(7)  NOT NULL DEFAULT 'DECIMAL' CHECK (hours_format IN ('DECIMAL', 'HHMM')),
    with_header           BOOLEAN     NOT NULL DEFAULT FALSE,
    event_overtime        VARCHAR(10),
    event_hours_discount  VARCHAR(10),
    event_absence         VARCHAR(10),
    updated_by            UUID        NOT NULL REFERENCES users(id),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Matrícula da pessoa no sistema de folha do contador (padrão: o código do funcionário).
ALTER TABLE employee_personal_data ADD COLUMN payroll_registration VARCHAR(20);
CREATE UNIQUE INDEX uq_employee_personal_data_matricula ON employee_personal_data (enterprise_id, payroll_registration)
    WHERE payroll_registration IS NOT NULL;

SELECT instalar_conferencia_de_empresa();
