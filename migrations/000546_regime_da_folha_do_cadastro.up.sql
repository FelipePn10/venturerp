-- O regime tributário da folha (padrão dos encargos e da provisão de férias e
-- 13º) passa a vir do cadastro da empresa (fiscal_configs.regime_tributario),
-- o mesmo que a nota fiscal usa: um só lugar para mudar. O campo próprio da
-- folha sai; o ajuste manual do RH continua.

-- Mesma leitura de engine.RegimeDoCadastro: "1"/simples, "2"/presumido, o resto real.
CREATE OR REPLACE FUNCTION erp_regime_da_empresa(p_enterprise BIGINT) RETURNS TEXT LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN r IS NULL THEN 'PRESUMIDO'
                WHEN r = '1' OR r LIKE '%simples%' THEN 'SIMPLES'
                WHEN r = '2' OR r LIKE '%presumido%' THEN 'PRESUMIDO'
                ELSE 'REAL' END
      FROM (SELECT (SELECT lower(trim(regime_tributario)) FROM fiscal_configs WHERE enterprise_id = p_enterprise) AS r) x
$$;

CREATE OR REPLACE FUNCTION erp_encargos_folha(p_enterprise BIGINT)
RETURNS TABLE (pct NUMERIC, origem TEXT, meses INT, custo NUMERIC, salarios NUMERIC) LANGUAGE sql STABLE AS $$
    WITH par AS (
        SELECT erp_regime_da_empresa(p_enterprise) AS regime,
               (SELECT manual_pct FROM enterprise_labor_charges WHERE enterprise_id = p_enterprise) AS manual
    ), folhas AS (
        SELECT r.id FROM payroll_runs r
         WHERE r.enterprise_id = p_enterprise AND r.status = 'LANCADA'
           AND r.competence >  date_trunc('month', CURRENT_DATE) - INTERVAL '12 months'
           AND r.competence <= date_trunc('month', CURRENT_DATE)
    ), por_folha AS (
        SELECT f.id,
               COALESCE((SELECT SUM(l.amount) FROM payroll_lines l WHERE l.run_id = f.id AND l.kind = 'LIQUIDO'), 0) AS liquidos,
               COALESCE((SELECT SUM(l.amount) FROM payroll_lines l WHERE l.run_id = f.id AND l.kind <> 'LIQUIDO'), 0) AS guias,
               COALESCE((SELECT SUM(l.amount) FROM payroll_lines l
                           JOIN employee_personal_data p ON p.employee_id = l.employee_id AND p.enterprise_id = p_enterprise
                          WHERE l.run_id = f.id AND l.kind = 'LIQUIDO' AND p.salary > 0), 0) AS liquidos_com_salario,
               COALESCE((SELECT SUM(CASE WHEN p.salary_type = 'HORISTA' THEN p.salary * COALESCE(e.weekly_hours, 0) * 5 ELSE p.salary END)
                           FROM payroll_lines l
                           JOIN employees e ON e.id = l.employee_id AND e.enterprise_id = p_enterprise
                           JOIN employee_personal_data p ON p.employee_id = e.id AND p.enterprise_id = e.enterprise_id
                          WHERE l.run_id = f.id AND l.kind = 'LIQUIDO' AND p.salary > 0), 0) AS salarios
          FROM folhas f
    ), totais AS (
        SELECT count(*) FILTER (WHERE salarios > 0)::int AS meses,
               COALESCE(SUM(liquidos_com_salario + CASE WHEN liquidos > 0 THEN guias * liquidos_com_salario / liquidos ELSE 0 END)
                        FILTER (WHERE salarios > 0), 0) AS custo,
               COALESCE(SUM(salarios), 0) AS salarios
          FROM por_folha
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
           a.meses, round(a.custo, 2), round(a.salarios, 2)
      FROM par, apurado a
$$;

ALTER TABLE enterprise_labor_charges DROP COLUMN regime;

SELECT instalar_conferencia_de_empresa();
