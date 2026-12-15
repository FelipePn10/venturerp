DROP TABLE IF EXISTS production_labor_entries;
DROP FUNCTION IF EXISTS erp_confere_horas_por_pessoa();
DROP TABLE IF EXISTS qualification_requirements;
DROP TABLE IF EXISTS employee_qualifications;
DROP TABLE IF EXISTS qualifications;
DROP TABLE IF EXISTS shop_floor_settings;
DROP INDEX IF EXISTS uq_employees_badge;
ALTER TABLE employees
    DROP CONSTRAINT IF EXISTS chk_employees_badge,
    DROP COLUMN IF EXISTS badge_code,
    DROP COLUMN IF EXISTS pin_hash,
    DROP COLUMN IF EXISTS pin_updated_at,
    DROP COLUMN IF EXISTS pin_failed_attempts,
    DROP COLUMN IF EXISTS pin_locked_until;
