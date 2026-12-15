ALTER TABLE shipments DROP COLUMN IF EXISTS checker_employee_id;
ALTER TABLE shipments DROP COLUMN IF EXISTS separator_employee_id;
SELECT instalar_conferencia_de_empresa();
