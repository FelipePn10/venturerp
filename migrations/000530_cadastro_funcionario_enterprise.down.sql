DROP TRIGGER IF EXISTS erp_confere_funcionario ON purchase_order_items;
DROP FUNCTION IF EXISTS erp_confere_funcionario_item_pedido_compra();

ALTER TABLE shipment_loads         DROP COLUMN IF EXISTS driver_employee_id;
ALTER TABLE shipments              DROP COLUMN IF EXISTS driver_employee_id;

ALTER TABLE consumer_service_calls                    DROP CONSTRAINT IF EXISTS fk_consumer_service_calls_responsible;
ALTER TABLE technical_assistance_warranty_responsibles DROP CONSTRAINT IF EXISTS fk_warranty_responsibles_employee;
ALTER TABLE os_horas              DROP CONSTRAINT IF EXISTS fk_os_horas_tecnico;
ALTER TABLE ordens_servico        DROP CONSTRAINT IF EXISTS fk_ordens_servico_tecnico;
ALTER TABLE items                 DROP CONSTRAINT IF EXISTS fk_items_planning_buyer;
ALTER TABLE material_requisitions DROP CONSTRAINT IF EXISTS fk_material_requisitions_requester;
ALTER TABLE purchase_requisitions DROP CONSTRAINT IF EXISTS fk_purchase_requisitions_requester;
ALTER TABLE purchase_order_items  DROP CONSTRAINT IF EXISTS fk_purchase_order_items_requester;
ALTER TABLE purchase_orders       DROP CONSTRAINT IF EXISTS fk_purchase_orders_buyer;

CREATE TABLE employee_credit_limits (
 enterprise_id BIGINT NOT NULL REFERENCES enterprise(id) ON DELETE CASCADE,
 employee_id BIGINT PRIMARY KEY REFERENCES employees(id) ON DELETE CASCADE,
 credit_limit NUMERIC(18,4) NOT NULL DEFAULT 0 CHECK(credit_limit>=0), valid_until DATE, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

DROP TABLE IF EXISTS employee_roles;
DROP TRIGGER IF EXISTS trg_employee_assignment_history ON employees;
DROP FUNCTION IF EXISTS erp_employee_assignment_history();
DROP TABLE IF EXISTS employee_assignment_history;
DROP TABLE IF EXISTS employee_dependents;
DROP TABLE IF EXISTS employee_personal_data;

ALTER TABLE employees
    DROP COLUMN IF EXISTS social_name, DROP COLUMN IF EXISTS admission_date, DROP COLUMN IF EXISTS termination_date,
    DROP COLUMN IF EXISTS termination_reason, DROP COLUMN IF EXISTS termination_notes, DROP COLUMN IF EXISTS contract_type,
    DROP COLUMN IF EXISTS job_position_id, DROP COLUMN IF EXISTS department_id, DROP COLUMN IF EXISTS cost_center_id,
    DROP COLUMN IF EXISTS manager_employee_id, DROP COLUMN IF EXISTS work_shift, DROP COLUMN IF EXISTS weekly_hours,
    DROP COLUMN IF EXISTS hourly_cost, DROP COLUMN IF EXISTS user_id, DROP COLUMN IF EXISTS work_email,
    DROP COLUMN IF EXISTS work_phone, DROP COLUMN IF EXISTS notes, DROP COLUMN IF EXISTS updated_by;
ALTER TABLE employees DROP CONSTRAINT IF EXISTS uq_employees_enterprise_id;
DROP TABLE IF EXISTS employee_job_positions;

SELECT instalar_conferencia_de_empresa();
