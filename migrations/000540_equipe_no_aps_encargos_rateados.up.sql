-- Revisão da fase 1 (migração 539):
-- 1. A ausência do operador passa a valer também no agendamento finito do MRP
--    e no sequenciamento do APS, não só no CRP: uma função única diz se a
--    máquina fica sem operador no dia. As máquinas do posto recebem operador
--    pela ordem preferida primeiro, depois pelo id — a mesma nos três.
-- 2. Desligado: conta até o dia da saída (inclusive), mesmo antes de a
--    situação virar inativo; depois da saída, não conta nem se ainda ativo.
-- 3. Encargos: a folha do mês corrente entra (o contador fecha antes do fim do
--    mês) e as guias são rateadas pelos líquidos de quem tem salário
--    cadastrado — o líquido de quem não tem salário inflava o percentual.

CREATE OR REPLACE FUNCTION erp_operadores_no_dia(p_enterprise BIGINT, p_machine_type BIGINT, p_dia DATE)
RETURNS TABLE (presentes INT, por_maquina NUMERIC) LANGUAGE sql STABLE AS $$
    SELECT (SELECT count(*)::int FROM work_center_operators o
              JOIN employees e ON e.id = o.employee_id AND e.enterprise_id = o.enterprise_id
             WHERE o.enterprise_id = c.enterprise_id AND o.machine_type_id = c.machine_type_id
               AND CASE WHEN e.termination_date IS NOT NULL THEN e.termination_date >= p_dia ELSE e.situation = 'ACTIVE' END
               AND (e.admission_date IS NULL OR e.admission_date <= p_dia)
               AND NOT EXISTS (SELECT 1 FROM employee_absences a
                                WHERE a.enterprise_id = o.enterprise_id AND a.employee_id = o.employee_id
                                  AND p_dia BETWEEN a.starts_on AND a.ends_on)),
           c.operators_per_machine
      FROM work_center_crews c
     WHERE c.enterprise_id = p_enterprise AND c.machine_type_id = p_machine_type
$$;

-- TRUE quando o posto tem equipe, exige operador e esta máquina fica sem gente
-- no dia: com N presentes e K por máquina, trabalham as floor(N/K) primeiras.
CREATE OR REPLACE FUNCTION erp_maquina_sem_operador(p_enterprise BIGINT, p_machine BIGINT, p_dia DATE)
RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
    SELECT COALESCE((
        SELECT (SELECT count(*) FROM machines x
                 WHERE x.enterprise_id = m.enterprise_id AND x.machine_type_code = m.machine_type_code AND x.is_active
                   AND (x.is_preferred, -x.id) > (m.is_preferred, -m.id)) + 1 > floor(o.presentes / o.por_maquina)
          FROM machines m
          JOIN machine_types mt ON mt.code = m.machine_type_code AND mt.enterprise_id = m.enterprise_id AND mt.requires_operator
          CROSS JOIN LATERAL erp_operadores_no_dia(p_enterprise, mt.id, p_dia) o
         WHERE m.id = p_machine AND m.enterprise_id = p_enterprise), FALSE)
$$;

CREATE OR REPLACE FUNCTION erp_encargos_folha(p_enterprise BIGINT)
RETURNS TABLE (pct NUMERIC, origem TEXT, meses INT, custo NUMERIC, salarios NUMERIC) LANGUAGE sql STABLE AS $$
    WITH par AS (
        SELECT COALESCE((SELECT regime FROM enterprise_labor_charges WHERE enterprise_id = p_enterprise), 'PRESUMIDO') AS regime,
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

SELECT instalar_conferencia_de_empresa();
