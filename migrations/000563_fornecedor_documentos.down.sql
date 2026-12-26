CREATE OR REPLACE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM training_records WHERE certificate_file_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM payroll_run_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM employee_absences WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM occupational_exams WHERE arquivo_id = p_arquivo)
$$;
ALTER TABLE supplier_parameters DROP COLUMN IF EXISTS document_alert_days;
DROP TABLE IF EXISTS supplier_documents;
DROP FUNCTION IF EXISTS supplier_documents_confere_empresa();
