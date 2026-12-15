ALTER TABLE payroll_runs DROP COLUMN IF EXISTS thirteenth_paid, DROP COLUMN IF EXISTS vacation_paid;
DROP TABLE IF EXISTS payroll_provision_lines;
DROP TABLE IF EXISTS payroll_provisions;
ALTER TABLE accounting_posting_params
    DROP COLUMN IF EXISTS provisao_13_account_id, DROP COLUMN IF EXISTS despesa_13_account_id,
    DROP COLUMN IF EXISTS provisao_ferias_account_id, DROP COLUMN IF EXISTS despesa_ferias_account_id;
