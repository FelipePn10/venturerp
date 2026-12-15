DROP INDEX IF EXISTS uq_employee_personal_data_matricula;
ALTER TABLE employee_personal_data DROP COLUMN IF EXISTS payroll_registration;
DROP TABLE IF EXISTS enterprise_accountant_layouts;
ALTER TABLE epi_deliveries DROP CONSTRAINT IF EXISTS ck_epi_deliveries_assinatura;
ALTER TABLE epi_deliveries DROP COLUMN IF EXISTS signed_by, DROP COLUMN IF EXISTS signature_code,
    DROP COLUMN IF EXISTS signature_method, DROP COLUMN IF EXISTS signed_at;
DROP TABLE IF EXISTS payroll_payslips;
