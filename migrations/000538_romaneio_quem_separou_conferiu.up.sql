-- Quem separou e quem conferiu o romaneio (função "Conferente / separador").
-- Opcional: a etapa continua sem exigir o nome, só registra quando informado.
ALTER TABLE shipments ADD COLUMN separator_employee_id BIGINT REFERENCES employees (id);
ALTER TABLE shipments ADD COLUMN checker_employee_id   BIGINT REFERENCES employees (id);

SELECT instalar_conferencia_de_empresa();
