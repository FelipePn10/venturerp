-- Volta às funções da migração 539.
DROP FUNCTION IF EXISTS erp_maquina_sem_operador(BIGINT, BIGINT, DATE);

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
