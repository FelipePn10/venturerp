DROP TRIGGER IF EXISTS trg_fiscal_configs_regime_travado ON fiscal_configs;
DROP FUNCTION IF EXISTS erp_trava_regime_tributario();
DROP TABLE IF EXISTS fiscal_regime_changes;
DROP FUNCTION IF EXISTS erp_empresa_tem_movimento_fiscal(BIGINT);
CREATE OR REPLACE FUNCTION erp_regime_da_empresa(p_enterprise BIGINT) RETURNS TEXT LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN r IS NULL THEN 'PRESUMIDO'
                WHEN r = '1' OR r LIKE '%simples%' THEN 'SIMPLES'
                WHEN r = '2' OR r LIKE '%presumido%' THEN 'PRESUMIDO'
                ELSE 'REAL' END
      FROM (SELECT (SELECT lower(trim(regime_tributario)) FROM fiscal_configs WHERE enterprise_id = p_enterprise) AS r) x
$$;
DROP FUNCTION IF EXISTS erp_regime_normalizado(TEXT);
