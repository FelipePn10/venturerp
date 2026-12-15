-- Cadastro de funcionário enterprise — fase A (.ai/tasks/cadastro-funcionario.md).
--
-- O cadastro tinha código, nome, situação, um `role` em texto livre e duas
-- marcações. Não dizia onde a pessoa trabalha, a quem responde, quanto custa a
-- hora dela, qual login é dela, nem o que ela pode fazer no sistema. E guardava
-- limite de crédito, que é de cliente.
--
-- Aqui entram: cargo (catálogo por empresa, com CBO), contrato e lotação no
-- próprio `employees`; dados pessoais, bancários e dependentes em tabelas à
-- parte (acesso restrito, LGPD); o histórico da lotação; os papéis com
-- vigência; o vínculo com o usuário. Sai o limite de crédito.
--
-- `employees.role` e `employees.technical_assistant` ficam no banco (o código
-- gerado pelo sqlc ainda os lista), mas a aplicação deixa de lê-los: os papéis
-- vêm de `employee_roles`, preenchida abaixo a partir deles e do que cada
-- funcionário já faz nos outros módulos.

-- ── Cargos ───────────────────────────────────────────────────────────────────
CREATE TABLE employee_job_positions (
    id            BIGSERIAL    PRIMARY KEY,
    enterprise_id BIGINT       NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
    code          VARCHAR(20)  NOT NULL,
    name          VARCHAR(120) NOT NULL,
    cbo           VARCHAR(6)   CHECK (cbo IS NULL OR cbo ~ '^[0-9]{6}$'),
    description   TEXT,
    active        BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (enterprise_id, code),
    UNIQUE (enterprise_id, id)
);

-- ── Contrato e lotação ───────────────────────────────────────────────────────
ALTER TABLE employees ADD CONSTRAINT uq_employees_enterprise_id UNIQUE (enterprise_id, id);

ALTER TABLE employees
    ADD COLUMN social_name         VARCHAR(200),
    ADD COLUMN admission_date      DATE,
    ADD COLUMN termination_date    DATE,
    ADD COLUMN termination_reason  VARCHAR(30)
        CHECK (termination_reason IN ('PEDIDO_DEMISSAO', 'SEM_JUSTA_CAUSA', 'JUSTA_CAUSA', 'ACORDO',
                                      'FIM_CONTRATO', 'APOSENTADORIA', 'FALECIMENTO', 'OUTRO')),
    ADD COLUMN termination_notes   TEXT,
    ADD COLUMN contract_type       VARCHAR(20) NOT NULL DEFAULT 'CLT'
        CHECK (contract_type IN ('CLT', 'APRENDIZ', 'ESTAGIO', 'TEMPORARIO', 'TERCEIRO', 'AUTONOMO', 'PJ', 'SOCIO')),
    ADD COLUMN job_position_id     BIGINT,
    ADD COLUMN department_id       UUID,
    ADD COLUMN cost_center_id      BIGINT REFERENCES cost_centers(id),
    ADD COLUMN manager_employee_id BIGINT,
    ADD COLUMN work_shift          VARCHAR(20)
        CHECK (work_shift IN ('DIURNO', 'NOTURNO', 'MISTO', 'REVEZAMENTO')),
    ADD COLUMN weekly_hours        NUMERIC(5,2) CHECK (weekly_hours > 0 AND weekly_hours <= 168),
    -- Custo da hora (salário + encargos ÷ horas): base do custo real de mão de obra.
    ADD COLUMN hourly_cost         NUMERIC(18,4) NOT NULL DEFAULT 0 CHECK (hourly_cost >= 0),
    ADD COLUMN user_id             UUID,
    ADD COLUMN work_email          VARCHAR(254),
    ADD COLUMN work_phone          VARCHAR(30),
    ADD COLUMN notes               TEXT,
    ADD COLUMN updated_by          UUID REFERENCES users(id),
    ADD CONSTRAINT fk_employees_job_position FOREIGN KEY (enterprise_id, job_position_id)
        REFERENCES employee_job_positions (enterprise_id, id),
    ADD CONSTRAINT fk_employees_department FOREIGN KEY (enterprise_id, department_id)
        REFERENCES enterprise_departments (enterprise_id, id),
    ADD CONSTRAINT fk_employees_manager FOREIGN KEY (enterprise_id, manager_employee_id)
        REFERENCES employees (enterprise_id, id),
    ADD CONSTRAINT fk_employees_user FOREIGN KEY (user_id, enterprise_id)
        REFERENCES user_enterprises (user_id, enterprise_id),
    ADD CONSTRAINT ck_employees_manager_not_self CHECK (manager_employee_id IS DISTINCT FROM id),
    ADD CONSTRAINT ck_employees_termination_after_admission
        CHECK (termination_date IS NULL OR admission_date IS NULL OR termination_date >= admission_date),
    ADD CONSTRAINT ck_employees_termination_reason
        CHECK (termination_reason IS NULL OR termination_date IS NOT NULL);

-- Um login é de uma pessoa só, em cada empresa.
CREATE UNIQUE INDEX uq_employees_user ON employees (enterprise_id, user_id) WHERE user_id IS NOT NULL;
CREATE INDEX idx_employees_manager ON employees (manager_employee_id) WHERE manager_employee_id IS NOT NULL;

-- ── Dados pessoais e bancários (restritos) ───────────────────────────────────
CREATE TABLE employee_personal_data (
    employee_id          BIGINT       PRIMARY KEY,
    enterprise_id        BIGINT       NOT NULL,
    cpf                  VARCHAR(11)  CHECK (cpf ~ '^[0-9]{11}$'),
    rg                   VARCHAR(20),
    rg_issuer            VARCHAR(20),
    rg_uf                CHAR(2),
    rg_issue_date        DATE,
    birth_date           DATE,
    gender               CHAR(1)      CHECK (gender IN ('M', 'F', 'O')),
    marital_status       VARCHAR(15)
        CHECK (marital_status IN ('SOLTEIRO', 'CASADO', 'DIVORCIADO', 'SEPARADO', 'VIUVO', 'UNIAO_ESTAVEL')),
    nationality          VARCHAR(60),
    birth_city           VARCHAR(100),
    birth_uf             CHAR(2),
    mother_name          VARCHAR(200),
    father_name          VARCHAR(200),
    pis                  VARCHAR(11)  CHECK (pis ~ '^[0-9]{11}$'),
    ctps_number          VARCHAR(20),
    ctps_series          VARCHAR(10),
    ctps_uf              CHAR(2),
    voter_title          VARCHAR(20),
    military_certificate VARCHAR(30),
    cnh_number           VARCHAR(11)  CHECK (cnh_number ~ '^[0-9]{11}$'),
    cnh_category         VARCHAR(3)   CHECK (cnh_category ~ '^(ACC|A|B|C|D|E|AB|AC|AD|AE)$'),
    cnh_expiry           DATE,
    education_level      VARCHAR(25)
        CHECK (education_level IN ('FUNDAMENTAL_INCOMPLETO', 'FUNDAMENTAL', 'MEDIO_INCOMPLETO', 'MEDIO',
                                   'TECNICO', 'SUPERIOR_INCOMPLETO', 'SUPERIOR', 'POS_GRADUACAO', 'MESTRADO', 'DOUTORADO')),
    race                 VARCHAR(15)  CHECK (race IN ('BRANCA', 'PRETA', 'PARDA', 'AMARELA', 'INDIGENA', 'NAO_INFORMADO')),
    has_disability       BOOLEAN      NOT NULL DEFAULT FALSE,
    disability_notes     TEXT,
    zip_code             VARCHAR(8)   CHECK (zip_code ~ '^[0-9]{8}$'),
    street               VARCHAR(200),
    street_number        VARCHAR(20),
    complement           VARCHAR(100),
    district             VARCHAR(100),
    city                 VARCHAR(100),
    uf                   CHAR(2),
    personal_email       VARCHAR(254),
    personal_phone       VARCHAR(30),
    emergency_name       VARCHAR(200),
    emergency_phone      VARCHAR(30),
    salary               NUMERIC(18,2) CHECK (salary >= 0),
    salary_type          VARCHAR(10)  CHECK (salary_type IN ('MENSAL', 'HORISTA')),
    bank_code            VARCHAR(3)   CHECK (bank_code ~ '^[0-9]{3}$'),
    bank_agency          VARCHAR(10),
    bank_account         VARCHAR(20),
    bank_account_type    VARCHAR(10)  CHECK (bank_account_type IN ('CORRENTE', 'POUPANCA', 'SALARIO')),
    pix_key              VARCHAR(140),
    updated_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_by           UUID         REFERENCES users(id),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id) ON DELETE CASCADE
);
-- O mesmo CPF não pode ser duas pessoas na mesma empresa.
CREATE UNIQUE INDEX uq_employee_personal_cpf ON employee_personal_data (enterprise_id, cpf) WHERE cpf IS NOT NULL;

CREATE TABLE employee_dependents (
    id                BIGSERIAL    PRIMARY KEY,
    enterprise_id     BIGINT       NOT NULL,
    employee_id       BIGINT       NOT NULL,
    name              VARCHAR(200) NOT NULL,
    relationship      VARCHAR(15)  NOT NULL
        CHECK (relationship IN ('CONJUGE', 'COMPANHEIRO', 'FILHO', 'ENTEADO', 'PAI', 'MAE', 'TUTELADO', 'OUTRO')),
    birth_date        DATE,
    cpf               VARCHAR(11)  CHECK (cpf ~ '^[0-9]{11}$'),
    income_tax        BOOLEAN      NOT NULL DEFAULT FALSE,
    family_allowance  BOOLEAN      NOT NULL DEFAULT FALSE,
    health_plan       BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_employee_dependents_employee ON employee_dependents (employee_id);

-- ── Histórico de lotação ─────────────────────────────────────────────────────
-- Gravado pelo banco a cada mudança: nenhuma tela consegue esquecer de gravar.
CREATE TABLE employee_assignment_history (
    id                  BIGSERIAL     PRIMARY KEY,
    enterprise_id       BIGINT        NOT NULL,
    employee_id         BIGINT        NOT NULL,
    changed_at          TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    changed_by          UUID,
    contract_type       VARCHAR(20),
    job_position_id     BIGINT,
    department_id       UUID,
    cost_center_id      BIGINT,
    manager_employee_id BIGINT,
    hourly_cost         NUMERIC(18,4),
    situation           VARCHAR(10),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_employee_assignment_history ON employee_assignment_history (employee_id, changed_at DESC);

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
CREATE TRIGGER trg_employee_assignment_history AFTER INSERT OR UPDATE ON employees
    FOR EACH ROW EXECUTE FUNCTION erp_employee_assignment_history();

-- Ponto de partida do histórico de quem já existe.
INSERT INTO employee_assignment_history (enterprise_id, employee_id, changed_at, changed_by, contract_type, hourly_cost, situation)
SELECT enterprise_id, id, created_at, created_by, contract_type, hourly_cost, situation::text FROM employees;

-- ── Papéis ───────────────────────────────────────────────────────────────────
-- O que a pessoa faz no sistema; cada tela oferece só quem tem o papel.
CREATE TABLE employee_roles (
    id            BIGSERIAL   PRIMARY KEY,
    enterprise_id BIGINT      NOT NULL,
    employee_id   BIGINT      NOT NULL,
    role          VARCHAR(20) NOT NULL
        CHECK (role IN ('OPERADOR', 'PLANEJADOR', 'COMPRADOR', 'TECNICO', 'INSPETOR', 'MANUTENTOR', 'MOTORISTA', 'CONFERENTE')),
    valid_from    DATE        NOT NULL DEFAULT CURRENT_DATE,
    valid_until   DATE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (employee_id, role),
    CHECK (valid_until IS NULL OR valid_until >= valid_from),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_employee_roles_lookup ON employee_roles (enterprise_id, role);

-- Papel deduzido do `role` antigo. Ele guardava de tudo: o papel em inglês
-- ('OPERATOR', 'MECANICO') e o cargo escrito à mão ('Operador CNC',
-- 'Compradora', 'Planejadora (PCP)'). Vale o início da primeira palavra.
-- 'PLANNER' sozinho era o padrão de todo cadastro e não diz nada.
INSERT INTO employee_roles (enterprise_id, employee_id, role, valid_from)
SELECT DISTINCT e.enterprise_id, e.id, m.role, COALESCE(e.created_at::date, CURRENT_DATE)
  FROM employees e
  JOIN (VALUES ('^(operador|operator)', 'OPERADOR'), ('^planejador', 'PLANEJADOR'),
               ('^(comprador|buyer)', 'COMPRADOR'), ('^(t[eé]cnico|technician)', 'TECNICO'),
               ('^(inspetor|inspector)', 'INSPETOR'),
               ('^(mec[aâ]nico|manuten|eletricista|electrician)', 'MANUTENTOR'),
               ('^(motorista|driver)', 'MOTORISTA'), ('^(conferente|separador)', 'CONFERENTE')) AS m(padrao, role)
    ON lower(trim(e.role)) ~ m.padrao
 WHERE e.enterprise_id IS NOT NULL
ON CONFLICT (employee_id, role) DO NOTHING;

INSERT INTO employee_roles (enterprise_id, employee_id, role, valid_from)
SELECT e.enterprise_id, e.id, 'TECNICO', COALESCE(e.created_at::date, CURRENT_DATE)
  FROM employees e WHERE e.technical_assistant AND e.enterprise_id IS NOT NULL
ON CONFLICT (employee_id, role) DO NOTHING;

-- Papel de quem já faz o serviço em outro módulo — sem isto as buscas por papel
-- nasceriam vazias e travariam quem usa o sistema hoje.
INSERT INTO employee_roles (enterprise_id, employee_id, role, valid_from)
SELECT DISTINCT e.enterprise_id, e.id, x.role, COALESCE(e.created_at::date, CURRENT_DATE)
  FROM (
        SELECT employee_id AS id, NULL::bigint AS code, 'OPERADOR' AS role FROM production_appointments WHERE employee_id IS NOT NULL
  UNION SELECT employee_id, NULL, 'OPERADOR' FROM production_orders WHERE employee_id IS NOT NULL
  UNION SELECT NULL, employee_code, 'PLANEJADOR' FROM planned_orders WHERE employee_code IS NOT NULL
  UNION SELECT NULL, planning_buyer_employee_code, 'COMPRADOR' FROM items WHERE planning_buyer_employee_code IS NOT NULL
  UNION SELECT NULL, buyer_employee_code, 'COMPRADOR' FROM purchase_orders WHERE buyer_employee_code IS NOT NULL
  UNION SELECT NULL, tecnico_code, 'TECNICO' FROM ordens_servico WHERE tecnico_code IS NOT NULL
  UNION SELECT NULL, tecnico_code, 'TECNICO' FROM os_horas WHERE tecnico_code IS NOT NULL
  UNION SELECT inspector_id, NULL, 'INSPETOR' FROM quality_records WHERE inspector_id IS NOT NULL
  UNION SELECT maintenance_responsible_employee_id, NULL, 'MANUTENTOR' FROM machines WHERE maintenance_responsible_employee_id IS NOT NULL
  UNION SELECT employee_id, NULL, 'MANUTENTOR' FROM machine_service_responsibles
  ) x
  JOIN employees e ON (x.id IS NOT NULL AND e.id = x.id) OR (x.code IS NOT NULL AND e.code = x.code)
 WHERE e.enterprise_id IS NOT NULL
ON CONFLICT (employee_id, role) DO NOTHING;

-- O texto do `role` antigo vira cargo do catálogo ("Soldador", "Operador CNC"…)
-- — a informação não se perde. Fica de fora só o código de papel em inglês,
-- que nunca foi cargo de ninguém.
INSERT INTO employee_job_positions (enterprise_id, code, name)
SELECT d.enterprise_id, 'C' || lpad(row_number() OVER (PARTITION BY d.enterprise_id ORDER BY d.nome)::text, 4, '0'), d.nome
  FROM (SELECT DISTINCT enterprise_id, trim(role) AS nome
          FROM employees
         WHERE enterprise_id IS NOT NULL AND trim(COALESCE(role, '')) <> ''
           AND upper(trim(role)) NOT IN ('PLANNER', 'OPERATOR', 'BUYER', 'MANAGER', 'INSPECTOR', 'DRIVER', 'TECHNICIAN')) d;

UPDATE employees e SET job_position_id = jp.id
  FROM employee_job_positions jp
 WHERE jp.enterprise_id = e.enterprise_id AND jp.name = trim(e.role);

-- ── Limite de crédito sai ────────────────────────────────────────────────────
-- Crédito é de cliente. Se um dia houver venda a funcionário, a pessoa ganha um
-- cadastro de cliente e usa o crédito de lá.
DO $$
DECLARE n integer;
BEGIN
    SELECT count(*) INTO n FROM employee_credit_limits WHERE credit_limit > 0;
    IF n > 0 THEN
        RAISE NOTICE 'removendo limite de crédito de % funcionário(s): %', n,
            (SELECT string_agg(e.code || '=' || l.credit_limit, ', ' ORDER BY e.code)
               FROM employee_credit_limits l JOIN employees e ON e.id = l.employee_id WHERE l.credit_limit > 0);
    END IF;
END
$$;
DROP TABLE employee_credit_limits;

-- ── Referências soltas passam a ser chave ────────────────────────────────────
-- NOT VALID: o que já está gravado não é conferido (pode haver código de
-- funcionário apagado); tudo o que for gravado daqui para frente é.
ALTER TABLE purchase_orders ADD CONSTRAINT fk_purchase_orders_buyer
    FOREIGN KEY (buyer_employee_code) REFERENCES employees (code) NOT VALID;
ALTER TABLE purchase_order_items ADD CONSTRAINT fk_purchase_order_items_requester
    FOREIGN KEY (requester_employee_code) REFERENCES employees (code) NOT VALID;
ALTER TABLE purchase_requisitions ADD CONSTRAINT fk_purchase_requisitions_requester
    FOREIGN KEY (requester_employee_code) REFERENCES employees (code) NOT VALID;
ALTER TABLE material_requisitions ADD CONSTRAINT fk_material_requisitions_requester
    FOREIGN KEY (requester_employee_code) REFERENCES employees (code) NOT VALID;
ALTER TABLE items ADD CONSTRAINT fk_items_planning_buyer
    FOREIGN KEY (planning_buyer_employee_code) REFERENCES employees (code) NOT VALID;
ALTER TABLE ordens_servico ADD CONSTRAINT fk_ordens_servico_tecnico
    FOREIGN KEY (tecnico_code) REFERENCES employees (code) NOT VALID;
ALTER TABLE os_horas ADD CONSTRAINT fk_os_horas_tecnico
    FOREIGN KEY (tecnico_code) REFERENCES employees (code) NOT VALID;
ALTER TABLE technical_assistance_warranty_responsibles ADD CONSTRAINT fk_warranty_responsibles_employee
    FOREIGN KEY (employee_code) REFERENCES employees (code) NOT VALID;
ALTER TABLE consumer_service_calls ADD CONSTRAINT fk_consumer_service_calls_responsible
    FOREIGN KEY (responsible_user_code) REFERENCES employees (code) NOT VALID;

-- Motorista: só havia texto livre; o da casa passa a ser o funcionário. O texto
-- continua para o motorista da transportadora.
ALTER TABLE shipments              ADD COLUMN driver_employee_id      BIGINT REFERENCES employees (id);
ALTER TABLE shipment_loads         ADD COLUMN driver_employee_id      BIGINT REFERENCES employees (id);

SELECT instalar_conferencia_de_empresa();

-- O item do pedido de compra não tem coluna de empresa (a conferência
-- automática não o alcança): o solicitante tem de ser da empresa do PEDIDO.
CREATE OR REPLACE FUNCTION erp_confere_funcionario_item_pedido_compra() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.requester_employee_code IS NOT NULL
       AND (TG_OP = 'INSERT' OR NEW.requester_employee_code IS DISTINCT FROM OLD.requester_employee_code
            OR NEW.purchase_order_code IS DISTINCT FROM OLD.purchase_order_code)
       AND NOT EXISTS (SELECT 1 FROM purchase_orders po
                         JOIN enterprise en ON en.code = po.enterprise_code
                         JOIN employees e ON e.enterprise_id = en.id
                        WHERE po.code = NEW.purchase_order_code AND e.code = NEW.requester_employee_code) THEN
        RAISE EXCEPTION 'o solicitante % não é funcionário da empresa do pedido de compra %',
            NEW.requester_employee_code, NEW.purchase_order_code
            USING ERRCODE = '23503', CONSTRAINT = 'erp_confere_funcionario_item_pedido_compra', TABLE = 'purchase_order_items';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER erp_confere_funcionario BEFORE INSERT OR UPDATE ON purchase_order_items
    FOR EACH ROW EXECUTE FUNCTION erp_confere_funcionario_item_pedido_compra();

