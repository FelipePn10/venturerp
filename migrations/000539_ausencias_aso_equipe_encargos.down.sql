DELETE FROM notification_alerts WHERE event_key = 'RH_ASO_VENCENDO';
DELETE FROM notification_outbox WHERE event_key = 'RH_ASO_VENCENDO';
DELETE FROM enterprise_notification_subscriptions WHERE event_key = 'RH_ASO_VENCENDO';
DELETE FROM notification_event_catalog WHERE event_key = 'RH_ASO_VENCENDO';
DROP FUNCTION IF EXISTS erp_encargos_folha(BIGINT);
DROP TABLE IF EXISTS enterprise_labor_charges;
DROP FUNCTION IF EXISTS erp_operadores_no_dia(BIGINT, BIGINT, DATE);
DROP TABLE IF EXISTS work_center_operators;
DROP TABLE IF EXISTS work_center_crews;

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
DROP TABLE IF EXISTS occupational_exams;
DROP TABLE IF EXISTS employee_absences;
SELECT instalar_conferencia_de_empresa();
