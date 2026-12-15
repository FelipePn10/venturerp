-- Fase 1 do RH "nível SAP/TOTVS":
--  1. Ausências (férias, atestado, licenças, afastamentos): tiram a pessoa da
--     capacidade do posto em que opera.
--  2. ASO (exame médico ocupacional) com validade e alerta.
--  3. Equipe do posto: quantos operadores cada máquina do centro de trabalho
--     precisa e quem opera ali. Sem equipe cadastrada, a capacidade não muda.
--  4. Encargos sobre a folha: percentual apurado das folhas importadas (ou o
--     padrão do regime, ou o ajuste do RH) que carrega o custo-hora.

-- 1. Ausências ---------------------------------------------------------------
CREATE TABLE employee_absences (
    id            BIGSERIAL   PRIMARY KEY,
    enterprise_id BIGINT      NOT NULL REFERENCES enterprise (id),
    employee_id   BIGINT      NOT NULL,
    kind          VARCHAR(25) NOT NULL CHECK (kind IN ('FERIAS', 'ATESTADO', 'LICENCA_MATERNIDADE', 'LICENCA_PATERNIDADE',
                                                       'AFASTAMENTO_INSS', 'ACIDENTE_TRABALHO', 'FALTA', 'FOLGA', 'OUTRO')),
    starts_on     DATE        NOT NULL,
    ends_on       DATE        NOT NULL,
    notes         TEXT,
    -- Atestado, aviso de férias ou laudo.
    arquivo_id    UUID,
    created_by    UUID        NOT NULL REFERENCES users (id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (ends_on >= starts_on),
    CHECK (kind <> 'OUTRO' OR NULLIF(btrim(notes), '') IS NOT NULL),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, arquivo_id) REFERENCES arquivos (enterprise_id, id)
);
CREATE INDEX idx_employee_absences_periodo ON employee_absences (enterprise_id, employee_id, starts_on, ends_on);
CREATE INDEX idx_employee_absences_arquivo ON employee_absences (arquivo_id) WHERE arquivo_id IS NOT NULL;

-- 2. ASO -----------------------------------------------------------------------
CREATE TABLE occupational_exams (
    id            BIGSERIAL   PRIMARY KEY,
    enterprise_id BIGINT      NOT NULL REFERENCES enterprise (id),
    employee_id   BIGINT      NOT NULL,
    kind          VARCHAR(20) NOT NULL CHECK (kind IN ('ADMISSIONAL', 'PERIODICO', 'RETORNO', 'MUDANCA_FUNCAO', 'DEMISSIONAL', 'MONITORACAO')),
    exam_date     DATE        NOT NULL,
    valid_until   DATE,
    result        VARCHAR(15) NOT NULL CHECK (result IN ('APTO', 'APTO_RESTRICAO', 'INAPTO')),
    restrictions  TEXT,
    physician     VARCHAR(120),
    crm           VARCHAR(20),
    notes         TEXT,
    arquivo_id    UUID,
    created_by    UUID        NOT NULL REFERENCES users (id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (valid_until IS NULL OR valid_until >= exam_date),
    CHECK (result <> 'APTO_RESTRICAO' OR NULLIF(btrim(restrictions), '') IS NOT NULL),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, arquivo_id) REFERENCES arquivos (enterprise_id, id)
);
CREATE INDEX idx_occupational_exams_employee ON occupational_exams (enterprise_id, employee_id, exam_date DESC);
CREATE INDEX idx_occupational_exams_arquivo ON occupational_exams (arquivo_id) WHERE arquivo_id IS NOT NULL;

CREATE OR REPLACE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM training_records WHERE certificate_file_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM payroll_run_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM employee_absences WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM occupational_exams WHERE arquivo_id = p_arquivo)
$$;
CREATE OR REPLACE FUNCTION arquivo_conteudo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files
                   WHERE arquivo_id = p_arquivo AND conteudo_removido_em IS NULL)
        OR EXISTS (SELECT 1 FROM training_records WHERE certificate_file_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM payroll_run_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM employee_absences WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM occupational_exams WHERE arquivo_id = p_arquivo)
$$;

-- 3. Equipe do posto -----------------------------------------------------------
CREATE TABLE work_center_crews (
    enterprise_id         BIGINT       NOT NULL REFERENCES enterprise (id),
    machine_type_id       BIGINT       NOT NULL REFERENCES machine_types (id) ON DELETE CASCADE,
    operators_per_machine NUMERIC(6,2) NOT NULL DEFAULT 1 CHECK (operators_per_machine > 0),
    updated_by            UUID         NOT NULL REFERENCES users (id),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (enterprise_id, machine_type_id)
);
CREATE TABLE work_center_operators (
    enterprise_id   BIGINT NOT NULL REFERENCES enterprise (id),
    machine_type_id BIGINT NOT NULL,
    employee_id     BIGINT NOT NULL,
    PRIMARY KEY (enterprise_id, machine_type_id, employee_id),
    FOREIGN KEY (enterprise_id, machine_type_id) REFERENCES work_center_crews (enterprise_id, machine_type_id) ON DELETE CASCADE,
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id) ON DELETE CASCADE
);

-- Operadores do posto presentes no dia: ativos (ou com saída depois do dia) e
-- sem ausência cobrindo o dia. NULL quando o posto não tem equipe cadastrada.
CREATE OR REPLACE FUNCTION erp_operadores_no_dia(p_enterprise BIGINT, p_machine_type BIGINT, p_dia DATE)
RETURNS TABLE (presentes INT, por_maquina NUMERIC)
LANGUAGE sql STABLE AS $$
    SELECT (SELECT count(*)::int FROM work_center_operators o
              JOIN employees e ON e.id = o.employee_id AND e.enterprise_id = o.enterprise_id
             WHERE o.enterprise_id = c.enterprise_id AND o.machine_type_id = c.machine_type_id
               AND (e.situation = 'ACTIVE' OR e.termination_date > p_dia)
               AND (e.admission_date IS NULL OR e.admission_date <= p_dia)
               AND NOT EXISTS (SELECT 1 FROM employee_absences a
                                WHERE a.enterprise_id = o.enterprise_id AND a.employee_id = o.employee_id
                                  AND p_dia BETWEEN a.starts_on AND a.ends_on)),
           c.operators_per_machine
      FROM work_center_crews c
     WHERE c.enterprise_id = p_enterprise AND c.machine_type_id = p_machine_type
$$;

-- 4. Encargos sobre a folha -----------------------------------------------------
CREATE TABLE enterprise_labor_charges (
    enterprise_id BIGINT       PRIMARY KEY REFERENCES enterprise (id),
    -- Regime: dá o padrão enquanto não há folha importada.
    regime        VARCHAR(12)  NOT NULL DEFAULT 'PRESUMIDO' CHECK (regime IN ('SIMPLES', 'PRESUMIDO', 'REAL')),
    -- Ajuste do RH (percentual); vazio = apurado.
    manual_pct    NUMERIC(7,2) CHECK (manual_pct IS NULL OR manual_pct BETWEEN 0 AND 300),
    updated_by    UUID         NOT NULL REFERENCES users (id),
    updated_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- Percentual de encargos sobre o salário contratado e de onde ele veio.
--  * folha: (líquidos + guias) ÷ salários contratados das pessoas da folha, nas
--    folhas lançadas dos últimos 12 meses fechados. Líquido + guias = bruto +
--    encargos patronais + FGTS. Com menos de 12 meses as férias e o 13º ainda
--    não passaram pela folha: soma-se a provisão (1/12 de 13º + 1/12 de férias
--    com 1/3 = 19,44%) com os mesmos encargos sobre ela.
--  * padrão do regime: Simples (sem INSS patronal) 8% de FGTS; Presumido/Real
--    20% INSS + 3% RAT + 5,8% terceiros + 8% FGTS = 36,8%; mais a provisão.
--  * ajuste do RH vale por cima de tudo.
CREATE OR REPLACE FUNCTION erp_encargos_folha(p_enterprise BIGINT)
RETURNS TABLE (pct NUMERIC, origem TEXT, meses INT, custo NUMERIC, salarios NUMERIC)
LANGUAGE sql STABLE AS $$
    WITH par AS (
        SELECT COALESCE((SELECT regime FROM enterprise_labor_charges WHERE enterprise_id = p_enterprise), 'PRESUMIDO') AS regime,
               (SELECT manual_pct FROM enterprise_labor_charges WHERE enterprise_id = p_enterprise) AS manual
    ), folhas AS (
        SELECT r.id FROM payroll_runs r
         WHERE r.enterprise_id = p_enterprise AND r.status = 'LANCADA'
           AND r.competence >= date_trunc('month', CURRENT_DATE) - INTERVAL '12 months'
           AND r.competence <  date_trunc('month', CURRENT_DATE)
    ), totais AS (
        SELECT count(DISTINCT f.id)::int AS meses,
               COALESCE((SELECT SUM(l.amount) FROM payroll_lines l WHERE l.run_id IN (SELECT id FROM folhas)), 0) AS custo,
               COALESCE((SELECT SUM(CASE WHEN p.salary_type = 'HORISTA' THEN p.salary * COALESCE(e.weekly_hours, 0) * 5 ELSE p.salary END)
                           FROM payroll_lines l
                           JOIN employees e ON e.id = l.employee_id AND e.enterprise_id = p_enterprise
                           JOIN employee_personal_data p ON p.employee_id = e.id AND p.enterprise_id = e.enterprise_id
                          WHERE l.run_id IN (SELECT id FROM folhas) AND l.kind = 'LIQUIDO' AND p.salary > 0), 0) AS salarios
          FROM folhas f
    ), apurado AS (
        SELECT t.*, CASE WHEN t.salarios > 0 THEN t.custo / t.salarios - 1 END AS r FROM totais t
    )
    SELECT round(CASE
               WHEN par.manual IS NOT NULL THEN par.manual
               WHEN a.r IS NOT NULL AND a.meses >= 12 THEN GREATEST(a.r, 0) * 100
               WHEN a.r IS NOT NULL THEN (GREATEST(a.r, 0) + 0.1944 * (1 + GREATEST(a.r, 0))) * 100
               WHEN par.regime = 'SIMPLES' THEN (0.08 + 0.1944 * 1.08) * 100
               ELSE (0.368 + 0.1944 * 1.368) * 100 END, 2),
           CASE WHEN par.manual IS NOT NULL THEN 'AJUSTE_RH'
                WHEN a.r IS NOT NULL THEN 'FOLHA'
                ELSE 'PADRAO_' || par.regime END,
           a.meses, a.custo, a.salarios
      FROM par, apurado a
$$;

-- 5. Alerta de ASO ----------------------------------------------------------------
INSERT INTO notification_event_catalog (event_key, version, name_pt_br, description_pt_br, module, event_kind, severity, allowed_cadences,
    template_key, suggested_recipient_roles, producer_status, producer_description)
VALUES
    ('RH_ASO_VENCENDO', 1, 'ASO vencendo ou vencido', 'Funcionário ativo com o exame médico ocupacional vencido ou vencendo em 30 dias.',
     'RH', 'PENDENCIA', 'ATENCAO', ARRAY['IMEDIATO', 'RESUMO_DIARIO'], 'alerta_padrao', ARRAY['ADMIN'],
     'ATIVO', 'Produtor conectado e monitorado pelo backend.');

SELECT instalar_conferencia_de_empresa();
