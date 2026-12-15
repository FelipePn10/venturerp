-- LGPD (fase 4): a leitura de dado pessoal do RH entra na trilha de auditoria
-- com o funcionário (código) a que se refere; o ex-funcionário pode ser
-- anonimizado depois do prazo legal de guarda.

ALTER TABLE audit_log ADD COLUMN subject_employee_code BIGINT;
CREATE INDEX ix_audit_log_titular ON audit_log (enterprise_id, subject_employee_code, occurred_at DESC)
    WHERE subject_employee_code IS NOT NULL;
-- leitura de listagens com dados de todos (folha, banco de horas): relatório do titular
CREATE INDEX ix_audit_log_leitura_rh ON audit_log (enterprise_id, occurred_at DESC)
    WHERE method = 'GET' AND subject_employee_code IS NULL;

ALTER TABLE employees ADD COLUMN anonymized_at TIMESTAMPTZ;
ALTER TABLE employees ADD COLUMN anonymized_by UUID REFERENCES users(id);
ALTER TABLE employees ADD COLUMN anonymization_reason VARCHAR(200);
ALTER TABLE employees ADD CONSTRAINT ck_employees_anonimizado
    CHECK (anonymized_at IS NULL OR (anonymized_by IS NOT NULL AND COALESCE(anonymization_reason, '') <> ''));

SELECT instalar_conferencia_de_empresa();
