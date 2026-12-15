ALTER TABLE employees DROP CONSTRAINT IF EXISTS ck_employees_anonimizado;
ALTER TABLE employees DROP COLUMN IF EXISTS anonymization_reason;
ALTER TABLE employees DROP COLUMN IF EXISTS anonymized_by;
ALTER TABLE employees DROP COLUMN IF EXISTS anonymized_at;
DROP INDEX IF EXISTS ix_audit_log_leitura_rh;
DROP INDEX IF EXISTS ix_audit_log_titular;
ALTER TABLE audit_log DROP COLUMN IF EXISTS subject_employee_code;
