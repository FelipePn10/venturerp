CREATE OR REPLACE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM training_records WHERE certificate_file_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM payroll_run_files WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM employee_absences WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM occupational_exams WHERE arquivo_id = p_arquivo)
        OR EXISTS (SELECT 1 FROM supplier_documents WHERE arquivo_id = p_arquivo)
$$;

CREATE OR REPLACE FUNCTION validate_receiving_inspection_quality_report() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM receiving_inspection_orders o
        JOIN items i ON i.code=o.item_code AND i.enterprise_id=NEW.enterprise_id
        JOIN item_supplier_quality_reports q
          ON q.id=NEW.quality_report_id AND q.enterprise_id=NEW.enterprise_id
        JOIN item_preferred_suppliers s
          ON s.id=q.item_supplier_id
         AND s.enterprise_id=NEW.enterprise_id
         AND s.item_code=o.item_code
         AND (o.supplier_code IS NULL OR s.supplier_code=o.supplier_code)
        WHERE o.id=NEW.inspection_order_id
    ) THEN
        RAISE EXCEPTION 'laudo incompatível com a empresa, o item ou o fornecedor da inspeção'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$f$;

DROP TRIGGER IF EXISTS trg_confere_laudo_do_fornecedor ON item_supplier_quality_reports;
DROP FUNCTION IF EXISTS erp_confere_laudo_do_fornecedor();
-- Laudos sem vínculo (nascidos na entrega ou na inspeção) não cabem no modelo antigo.
DELETE FROM receiving_inspection_quality_reports r USING item_supplier_quality_reports q
 WHERE q.id = r.quality_report_id AND q.item_supplier_id IS NULL;
DELETE FROM quality_lot_supplier_reports r USING item_supplier_quality_reports q
 WHERE q.id = r.quality_report_id AND q.item_supplier_id IS NULL;
DELETE FROM item_supplier_quality_reports WHERE item_supplier_id IS NULL;
DROP INDEX IF EXISTS ix_item_supplier_quality_item_fornecedor;
ALTER TABLE item_supplier_quality_reports
    DROP CONSTRAINT IF EXISTS item_supplier_quality_reports_arquivo_fk,
    DROP COLUMN conferencia_id,
    DROP COLUMN lot,
    DROP COLUMN purchase_order_item_code,
    DROP COLUMN purchase_order_code,
    DROP COLUMN arquivo_id,
    DROP COLUMN origem,
    DROP COLUMN mask,
    DROP COLUMN item_code,
    DROP COLUMN supplier_code,
    ALTER COLUMN item_supplier_id SET NOT NULL;

DROP TABLE IF EXISTS recuperacao_arquivos;
DROP FUNCTION IF EXISTS erp_confere_arquivo_da_reclamacao();
DROP TABLE IF EXISTS recuperacao_divergencias;
DROP FUNCTION IF EXISTS erp_confere_divergencia_da_reclamacao();
DROP TRIGGER IF EXISTS trg_confere_pedido_da_reclamacao ON recuperacoes_fornecedor;
DROP FUNCTION IF EXISTS erp_confere_pedido_da_reclamacao();
DROP INDEX IF EXISTS idx_recuperacoes_fornecedor_pedido;
DELETE FROM recuperacoes_fornecedor WHERE origem <> 'GARANTIA' OR valor_reclamado = 0
    OR (situacao = 'RECUPERADA' AND valor_recuperado = 0);
ALTER TABLE recuperacoes_fornecedor DROP CONSTRAINT recuperacoes_fornecedor_check1;
ALTER TABLE recuperacoes_fornecedor ADD CONSTRAINT recuperacoes_fornecedor_check1
    CHECK (situacao <> 'RECUPERADA' OR (valor_recuperado > 0 AND forma IS NOT NULL AND recuperado_em IS NOT NULL));
ALTER TABLE recuperacoes_fornecedor DROP CONSTRAINT recuperacoes_fornecedor_valor_reclamado_check;
ALTER TABLE recuperacoes_fornecedor ADD CONSTRAINT recuperacoes_fornecedor_valor_reclamado_check CHECK (valor_reclamado > 0);
ALTER TABLE recuperacoes_fornecedor
    DROP COLUMN enviada_em,
    DROP COLUMN prazo_resposta,
    DROP COLUMN exigencia,
    DROP COLUMN purchase_order_code,
    DROP COLUMN origem;

DROP TABLE IF EXISTS conferencia_arquivos;
DROP FUNCTION IF EXISTS erp_confere_arquivo_da_conferencia();
DROP INDEX IF EXISTS idx_receiving_divergences_conferencia;
ALTER TABLE receiving_divergences DROP COLUMN IF EXISTS conferencia_id;
DROP TABLE IF EXISTS conferencias_da_doca;
DROP FUNCTION IF EXISTS erp_confere_conferencia_da_doca();

ALTER TABLE purchase_order_items DROP COLUMN conferred_qty;
