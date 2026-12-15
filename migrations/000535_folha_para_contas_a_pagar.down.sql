ALTER TABLE items DROP CONSTRAINT IF EXISTS fk_items_planner_employee;
ALTER TABLE quality_inspection_lots DROP COLUMN IF EXISTS inspector_employee_id;
DROP TABLE IF EXISTS payroll_lines;
DROP TABLE IF EXISTS payroll_runs;
SELECT instalar_conferencia_de_empresa();
