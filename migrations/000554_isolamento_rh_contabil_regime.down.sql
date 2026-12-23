DROP TRIGGER IF EXISTS trg_fiscal_configs_regime_no_insert ON fiscal_configs;
DROP FUNCTION IF EXISTS erp_trava_regime_no_primeiro_registro();
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON payroll_provision_lines;
DROP FUNCTION IF EXISTS erp_confere_empresa_payroll_provision_lines();
DROP TRIGGER IF EXISTS zz_conferir_contas_da_empresa ON accounting_posting_params;
DROP FUNCTION IF EXISTS erp_confere_contas_parametros_contabeis();

CREATE OR REPLACE FUNCTION erp_confere_empresa_quality_records() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT erp_empresas_concordam(
         erp_empresa_do_item(NEW.item_code),
         erp_empresa_da_of(NEW.production_order_id),
         (SELECT erp_empresa_do_item(p.item_code) FROM inspection_plans p WHERE p.id = NEW.plan_id)) THEN
        PERFORM erp_recusa_empresa('quality_records', 'referencias',
            concat_ws('/', NEW.item_code, NEW.production_order_id, NEW.plan_id));
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON quality_records;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF item_code, production_order_id, plan_id ON quality_records
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_quality_records();
