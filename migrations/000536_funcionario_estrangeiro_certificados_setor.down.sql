DELETE FROM notification_alerts WHERE event_key = 'RH_HABILITACAO_EXIGIDA_IRREGULAR';
DELETE FROM notification_outbox WHERE event_key = 'RH_HABILITACAO_EXIGIDA_IRREGULAR';
DELETE FROM enterprise_notification_subscriptions WHERE event_key = 'RH_HABILITACAO_EXIGIDA_IRREGULAR';
DELETE FROM notification_event_catalog WHERE event_key = 'RH_HABILITACAO_EXIGIDA_IRREGULAR';

CREATE OR REPLACE FUNCTION erp_employee_assignment_history() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT'
       OR NEW.contract_type       IS DISTINCT FROM OLD.contract_type
       OR NEW.job_position_id     IS DISTINCT FROM OLD.job_position_id
       OR NEW.department_id       IS DISTINCT FROM OLD.department_id
       OR NEW.cost_center_id      IS DISTINCT FROM OLD.cost_center_id
       OR NEW.manager_employee_id IS DISTINCT FROM OLD.manager_employee_id
       OR NEW.hourly_cost         IS DISTINCT FROM OLD.hourly_cost
       OR NEW.situation           IS DISTINCT FROM OLD.situation THEN
        INSERT INTO employee_assignment_history (enterprise_id, employee_id, changed_by, contract_type, job_position_id,
                                                 department_id, cost_center_id, manager_employee_id, hourly_cost, situation)
        VALUES (NEW.enterprise_id, NEW.id, COALESCE(NEW.updated_by, NEW.created_by), NEW.contract_type, NEW.job_position_id,
                NEW.department_id, NEW.cost_center_id, NEW.manager_employee_id, NEW.hourly_cost, NEW.situation::text);
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_employee_department_users ON employees;
DROP FUNCTION IF EXISTS erp_employee_department_users();

ALTER TABLE payroll_lines DROP COLUMN IF EXISTS barcode;

CREATE OR REPLACE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files WHERE arquivo_id = p_arquivo)
$$;
CREATE OR REPLACE FUNCTION arquivo_conteudo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files
                   WHERE arquivo_id = p_arquivo AND conteudo_removido_em IS NULL)
$$;
DROP TABLE IF EXISTS payroll_run_files;
ALTER TABLE training_records DROP COLUMN IF EXISTS certificate_file_id;

ALTER TABLE employee_personal_data
    DROP CONSTRAINT IF EXISTS employee_personal_birth_uf_brasil,
    DROP COLUMN IF EXISTS nationality_country,
    DROP COLUMN IF EXISTS birth_country,
    DROP COLUMN IF EXISTS passport,
    DROP COLUMN IF EXISTS rnm,
    DROP COLUMN IF EXISTS arrival_date;

SELECT instalar_conferencia_de_empresa();
