-- QA-112: lacunas de isolamento que o banco não conferia.

-- 1) Inspetor da inspeção de qualidade é funcionário da empresa do item.
CREATE OR REPLACE FUNCTION erp_confere_empresa_quality_records() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT erp_empresas_concordam(
         erp_empresa_do_item(NEW.item_code),
         erp_empresa_da_of(NEW.production_order_id),
         (SELECT erp_empresa_do_item(p.item_code) FROM inspection_plans p WHERE p.id = NEW.plan_id),
         (SELECT e.enterprise_id FROM employees e WHERE e.id = NEW.inspector_id)) THEN
        PERFORM erp_recusa_empresa('quality_records', 'referencias',
            concat_ws('/', NEW.item_code, NEW.production_order_id, NEW.plan_id, NEW.inspector_id));
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON quality_records;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF item_code, production_order_id, plan_id, inspector_id ON quality_records
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_quality_records();

-- 2) Toda conta dos parâmetros contábeis é de um plano da própria empresa
--    (qualquer coluna *_account_id, inclusive as que vierem depois).
CREATE OR REPLACE FUNCTION erp_confere_contas_parametros_contabeis() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    c RECORD;
BEGIN
    FOR c IN SELECT key, value FROM jsonb_each_text(to_jsonb(NEW))
              WHERE key LIKE '%\_account\_id' AND value IS NOT NULL LOOP
        IF NOT EXISTS (SELECT 1 FROM accounting_accounts a JOIN accounting_plans p ON p.id = a.plan_id
                        WHERE a.id = c.value::bigint AND p.enterprise_id = NEW.enterprise_id) THEN
            PERFORM erp_recusa_empresa('accounting_posting_params', c.key, c.value);
        END IF;
    END LOOP;
    RETURN NEW;
END $$;
CREATE TRIGGER zz_conferir_contas_da_empresa
    BEFORE INSERT OR UPDATE ON accounting_posting_params
    FOR EACH ROW EXECUTE FUNCTION erp_confere_contas_parametros_contabeis();

-- 3) Centro de custo da linha da provisão é da empresa da provisão.
CREATE OR REPLACE FUNCTION erp_confere_empresa_payroll_provision_lines() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.cost_center_id IS NOT NULL AND NOT EXISTS (
         SELECT 1 FROM cost_centers cc WHERE cc.id = NEW.cost_center_id AND cc.enterprise_id = NEW.enterprise_id) THEN
        PERFORM erp_recusa_empresa('payroll_provision_lines', 'cost_center_id', NEW.cost_center_id::text);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF cost_center_id, enterprise_id ON payroll_provision_lines
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_payroll_provision_lines();

-- 4) Regime travado também no INSERT: apagar fiscal_configs e gravar de novo
--    não troca o regime de quem já tem movimento. A referência é a última troca
--    registrada ou, sem ela, o regime da última provisão.
CREATE OR REPLACE FUNCTION erp_trava_regime_no_primeiro_registro() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE
    v_ref TEXT;
BEGIN
    IF COALESCE(current_setting('erp.troca_de_regime', true), '') = 'autorizada'
       OR NOT erp_empresa_tem_movimento_fiscal(NEW.enterprise_id) THEN
        RETURN NEW;
    END IF;
    v_ref := COALESCE(
        (SELECT new_regime FROM fiscal_regime_changes WHERE enterprise_id = NEW.enterprise_id ORDER BY changed_at DESC, id DESC LIMIT 1),
        (SELECT regime FROM payroll_provisions WHERE enterprise_id = NEW.enterprise_id ORDER BY created_at DESC, id DESC LIMIT 1));
    IF v_ref IS NOT NULL AND erp_regime_normalizado(v_ref) <> erp_regime_normalizado(NEW.regime_tributario) THEN
        RAISE EXCEPTION 'o regime tributário não pode ser alterado: a empresa já tem movimento (notas, entradas, folha ou provisão) calculado com ele. Uma troca real de regime é feita pelo suporte';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER trg_fiscal_configs_regime_no_insert
    BEFORE INSERT ON fiscal_configs
    FOR EACH ROW EXECUTE FUNCTION erp_trava_regime_no_primeiro_registro();

SELECT instalar_conferencia_de_empresa();
