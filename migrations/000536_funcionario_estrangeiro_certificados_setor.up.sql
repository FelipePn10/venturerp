-- Cadastro de funcionário, revisão de 14/12/2026:
--  1. estrangeiro: país de nacionalidade e de nascimento, passaporte, RNM e chegada;
--  2. certificado (PDF) do treinamento e arquivos de origem da folha, no
--     armazenamento de arquivos da empresa (a varredura não os apaga);
--  3. linha digitável das guias da folha;
--  4. setor do funcionário sincroniza o login dele nos setores (avisos);
--  5. custo-hora deixa de ser digitado: o histórico de lotação não o registra mais;
--  6. alerta de habilitação exigida pelo setor faltando ou vencida.

-- 1. Estrangeiro ------------------------------------------------------------
ALTER TABLE employee_personal_data
    ADD COLUMN nationality_country VARCHAR(3) REFERENCES countries (sigla),
    ADD COLUMN birth_country       VARCHAR(3) REFERENCES countries (sigla),
    ADD COLUMN passport            VARCHAR(20),
    ADD COLUMN rnm                 VARCHAR(15),
    ADD COLUMN arrival_date        DATE,
    -- UF de nascimento só para quem nasceu no Brasil.
    ADD CONSTRAINT employee_personal_birth_uf_brasil
        CHECK (birth_uf IS NULL OR birth_country IS NULL OR birth_country = 'BRA');

-- 2. Arquivos ---------------------------------------------------------------
ALTER TABLE training_records
    ADD COLUMN certificate_file_id UUID,
    ADD CONSTRAINT fk_training_records_certificate
        FOREIGN KEY (enterprise_id, certificate_file_id) REFERENCES arquivos (enterprise_id, id);
CREATE INDEX idx_training_records_certificate ON training_records (certificate_file_id) WHERE certificate_file_id IS NOT NULL;

CREATE TABLE payroll_run_files (
    enterprise_id BIGINT NOT NULL,
    run_id        BIGINT NOT NULL,
    arquivo_id    UUID   NOT NULL,
    kind          VARCHAR(10) NOT NULL CHECK (kind IN ('LIQUIDOS', 'GUIA', 'CNAB', 'OUTRO')),
    PRIMARY KEY (run_id, arquivo_id),
    FOREIGN KEY (enterprise_id, run_id) REFERENCES payroll_runs (enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, arquivo_id) REFERENCES arquivos (enterprise_id, id)
);
CREATE INDEX idx_payroll_run_files_arquivo ON payroll_run_files (arquivo_id);

CREATE OR REPLACE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM training_records WHERE certificate_file_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM payroll_run_files WHERE arquivo_id = p_arquivo)
$$;
CREATE OR REPLACE FUNCTION arquivo_conteudo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files
                   WHERE arquivo_id = p_arquivo AND conteudo_removido_em IS NULL)
        OR EXISTS (SELECT 1 FROM training_records WHERE certificate_file_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM payroll_run_files WHERE arquivo_id = p_arquivo)
$$;

-- 3. Guias ------------------------------------------------------------------
ALTER TABLE payroll_lines ADD COLUMN barcode VARCHAR(48) CHECK (barcode IS NULL OR barcode ~ '^[0-9]{44,48}$');

-- 4. Setor do funcionário → login no setor ----------------------------------
-- Quem entra no setor por ser funcionário dele sai ao mudar de setor, perder o
-- login ou ser desligado. Quem foi posto à mão (sem ser funcionário) fica.
CREATE OR REPLACE FUNCTION erp_employee_department_users() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.user_id IS NOT NULL AND OLD.department_id IS NOT NULL
       AND (OLD.department_id IS DISTINCT FROM NEW.department_id OR OLD.user_id IS DISTINCT FROM NEW.user_id
            OR NEW.situation <> 'ACTIVE') THEN
        DELETE FROM enterprise_department_users
         WHERE enterprise_id = OLD.enterprise_id AND department_id = OLD.department_id AND user_id = OLD.user_id;
    END IF;
    IF NEW.user_id IS NOT NULL AND NEW.department_id IS NOT NULL AND NEW.situation = 'ACTIVE' THEN
        INSERT INTO enterprise_department_users (enterprise_id, department_id, user_id)
        SELECT NEW.enterprise_id, NEW.department_id, NEW.user_id
         WHERE EXISTS (SELECT 1 FROM user_enterprises ue WHERE ue.user_id = NEW.user_id AND ue.enterprise_id = NEW.enterprise_id)
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER trg_employee_department_users AFTER INSERT OR UPDATE OF department_id, user_id, situation ON employees
    FOR EACH ROW EXECUTE FUNCTION erp_employee_department_users();

INSERT INTO enterprise_department_users (enterprise_id, department_id, user_id)
SELECT e.enterprise_id, e.department_id, e.user_id
  FROM employees e JOIN user_enterprises ue ON ue.user_id = e.user_id AND ue.enterprise_id = e.enterprise_id
 WHERE e.user_id IS NOT NULL AND e.department_id IS NOT NULL AND e.situation = 'ACTIVE'
ON CONFLICT DO NOTHING;

-- 5. Custo-hora calculado: some do histórico (deixava deduzir o salário) ------
CREATE OR REPLACE FUNCTION erp_employee_assignment_history() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT'
       OR NEW.contract_type       IS DISTINCT FROM OLD.contract_type
       OR NEW.job_position_id     IS DISTINCT FROM OLD.job_position_id
       OR NEW.department_id       IS DISTINCT FROM OLD.department_id
       OR NEW.cost_center_id      IS DISTINCT FROM OLD.cost_center_id
       OR NEW.manager_employee_id IS DISTINCT FROM OLD.manager_employee_id
       OR NEW.situation           IS DISTINCT FROM OLD.situation THEN
        INSERT INTO employee_assignment_history (enterprise_id, employee_id, changed_by, contract_type, job_position_id,
                                                 department_id, cost_center_id, manager_employee_id, situation)
        VALUES (NEW.enterprise_id, NEW.id, COALESCE(NEW.updated_by, NEW.created_by), NEW.contract_type, NEW.job_position_id,
                NEW.department_id, NEW.cost_center_id, NEW.manager_employee_id, NEW.situation::text);
    END IF;
    RETURN NEW;
END
$$;
UPDATE employee_assignment_history SET hourly_cost = NULL WHERE hourly_cost IS NOT NULL;

-- Recalcula com a regra da aplicação (entity.HourlyCostOf): horista = salário;
-- mensalista = salário ÷ (jornada semanal × 5); sem salário ou jornada = 0.
UPDATE employees e
   SET hourly_cost = COALESCE(CASE
         WHEN p.salary IS NULL OR p.salary <= 0 THEN 0
         WHEN p.salary_type = 'HORISTA' THEN round(p.salary, 4)
         WHEN e.weekly_hours IS NULL OR e.weekly_hours <= 0 THEN 0
         ELSE round(p.salary / (e.weekly_hours * 5), 4) END, 0)
  FROM employees x LEFT JOIN employee_personal_data p ON p.employee_id = x.id
 WHERE e.id = x.id;

-- 6. Alerta: habilitação exigida pelo setor faltando ou vencida ---------------
INSERT INTO notification_event_catalog (event_key, version, name_pt_br, description_pt_br, module, event_kind, severity, allowed_cadences,
    template_key, suggested_recipient_roles, producer_status, producer_description)
VALUES
    ('RH_HABILITACAO_EXIGIDA_IRREGULAR', 1, 'Habilitação exigida pelo setor em falta',
     'Funcionário ativo de um setor que exige uma habilitação (NR, curso) não a tem ou ela venceu.',
     'RH', 'PENDENCIA', 'ATENCAO', ARRAY['IMEDIATO', 'RESUMO_DIARIO'], 'alerta_padrao', ARRAY['ADMIN'],
     'ATIVO', 'Produtor conectado e monitorado pelo backend.');

SELECT instalar_conferencia_de_empresa();
