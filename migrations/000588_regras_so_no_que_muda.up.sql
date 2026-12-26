-- Duas regras disparavam em UPDATE que não mudava nada do que elas conferem:
--
-- 1. A conferência da nota de entrada contra o pedido (000568) rodava também
--    quando a aprovação grava custo, movimento e rejeição no item — depois de
--    já somar a própria nota no faturado da linha. Toda nota que faturava
--    mais da metade do saldo virava divergência de QUANTIDADE e alerta.
-- 2. A conferência do contrato da linha do pedido (000570) é por coluna, e o
--    PostgreSQL dispara o gatilho por coluna sempre que ela aparece no SET,
--    mesmo sem mudar. Com o contrato suspenso ou vencido, nem eliminar o
--    saldo da linha passava.

CREATE OR REPLACE FUNCTION public.notification_fiscal_entry_item_event()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
DECLARE
  entry_row RECORD; po_item RECORD;
  v_fator NUMERIC; v_tol NUMERIC; v_qtd NUMERIC; v_saldo NUMERIC; v_unit NUMERIC; v_preco NUMERIC;
  v_qtd_div BOOLEAN; v_fis_div BOOLEAN;
BEGIN
  SELECT * INTO entry_row FROM fiscal_entries WHERE id = NEW.fiscal_entry_id;
  UPDATE notification_outbox SET payload = notification_fiscal_entry_payload(NEW.fiscal_entry_id)
   WHERE aggregate_type = 'NFE_ENTRADA' AND aggregate_internal_id = NEW.fiscal_entry_id::text AND state = 'PENDENTE';
  -- Só a mudança do que a regra compara reconfere a linha. A aprovação grava
  -- custo, movimento e rejeição no item DEPOIS de somar a própria nota no
  -- faturado da linha do pedido: reconferir ali acusava a nota como excesso.
  IF TG_OP = 'UPDATE' AND
     (NEW.item_code, NEW.quantity, NEW.quantidade_estoque, NEW.total_price, NEW.valor_desconto, NEW.ncm, NEW.purchase_order_item_code)
     IS NOT DISTINCT FROM
     (OLD.item_code, OLD.quantity, OLD.quantidade_estoque, OLD.total_price, OLD.valor_desconto, OLD.ncm, OLD.purchase_order_item_code) THEN
    RETURN NEW;
  END IF;
  IF NEW.item_code IS NULL THEN
    INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,aggregate_public_id,payload,deduplication_key,originator_user_id)
    VALUES(entry_row.enterprise_id,'FISCAL_NFE_ENTRADA_ITEM_NAO_IDENTIFICADO',1,'ITEM_NFE_ENTRADA',NEW.id::text,entry_row.numero_nf::text,
           jsonb_build_object('nfe_entrada_id',entry_row.id,'item_sequencia',NEW.sequence,'codigo_fornecedor',NEW.supplier_item_identifier,'descricao',NEW.description,'link','/fiscal/entries/'||entry_row.id::text),
           'item_nfe_entrada:'||NEW.id::text||':nao_identificado',entry_row.created_by)
    ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING;
    RETURN NEW;
  END IF;
  IF entry_row.status IN ('APPROVED','WRITTEN_OFF','CANCELLED') THEN
    RETURN NEW;
  END IF;

  SELECT poi.* INTO po_item
    FROM purchase_order_items poi
    JOIN purchase_orders po ON po.code = poi.purchase_order_code
    JOIN enterprise e ON e.code = po.enterprise_code AND e.id = entry_row.enterprise_id
   WHERE (NEW.purchase_order_item_code IS NOT NULL AND poi.code = NEW.purchase_order_item_code)
      OR (NEW.purchase_order_item_code IS NULL AND entry_row.purchase_order_code IS NOT NULL
          AND poi.purchase_order_code = entry_row.purchase_order_code AND poi.item_code = NEW.item_code AND poi.is_active)
   ORDER BY poi.sequence LIMIT 1;
  IF NOT FOUND THEN
    RETURN NEW;
  END IF;

  v_fator := CASE WHEN COALESCE(po_item.internal_qty,0) > 0 AND po_item.requested_qty > 0
                  THEN po_item.internal_qty / po_item.requested_qty ELSE 1 END;
  v_tol   := 1 + COALESCE(po_item.tolerance_pct,0) / 100;
  v_qtd   := COALESCE(NEW.quantidade_estoque, NEW.quantity, 0);
  v_saldo := (po_item.requested_qty - COALESCE(po_item.invoiced_qty,0) - COALESCE(po_item.cancelled_qty,0)) * v_fator;
  v_preco := CASE WHEN COALESCE(po_item.internal_price,0) > 0 THEN po_item.internal_price ELSE po_item.unit_price / v_fator END;
  v_unit  := CASE WHEN v_qtd > 0 THEN (COALESCE(NEW.total_price,0) - COALESCE(NEW.valor_desconto,0)) / v_qtd END;
  v_qtd_div := v_qtd - v_saldo * v_tol > 0.0001;
  v_fis_div := (v_unit IS NOT NULL AND v_unit - v_preco * v_tol > 0.0001) OR NULLIF(btrim(COALESCE(NEW.ncm,'')),'') IS NULL;

  IF v_qtd_div THEN
    INSERT INTO fiscal_entry_divergences(enterprise_id,fiscal_entry_id,fiscal_entry_item_id,divergence_type,expected_value,actual_value,description)
    VALUES(entry_row.enterprise_id,entry_row.id,NEW.id,'QUANTIDADE',round(v_saldo,6),v_qtd,'Quantidade da NF-e acima do saldo do pedido de compra')
    ON CONFLICT (enterprise_id,fiscal_entry_item_id,divergence_type) DO UPDATE
      SET expected_value = EXCLUDED.expected_value, actual_value = EXCLUDED.actual_value, description = EXCLUDED.description,
          state = CASE WHEN fiscal_entry_divergences.state = 'IGNORADO' THEN 'IGNORADO' ELSE 'ABERTO' END,
          resolved_at = CASE WHEN fiscal_entry_divergences.state = 'IGNORADO' THEN fiscal_entry_divergences.resolved_at END;
    INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,payload,deduplication_key,originator_user_id)
    VALUES(entry_row.enterprise_id,'FISCAL_NFE_ENTRADA_DIVERGENCIA_QUANTIDADE',1,'ITEM_NFE_ENTRADA',NEW.id::text,
           jsonb_build_object('nfe_entrada_id',entry_row.id,'item_codigo',NEW.item_code,'esperado',round(v_saldo,6),'recebido',v_qtd,'link','/fiscal/entries/'||entry_row.id::text),
           'item_nfe_entrada:'||NEW.id::text||':divergencia_quantidade',entry_row.created_by)
    ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING;
  ELSE
    UPDATE fiscal_entry_divergences SET state = 'RESOLVIDO', resolved_at = NOW()
     WHERE enterprise_id = entry_row.enterprise_id AND fiscal_entry_item_id = NEW.id AND divergence_type = 'QUANTIDADE' AND state = 'ABERTO';
  END IF;

  IF v_fis_div THEN
    INSERT INTO fiscal_entry_divergences(enterprise_id,fiscal_entry_id,fiscal_entry_item_id,divergence_type,expected_value,actual_value,description)
    VALUES(entry_row.enterprise_id,entry_row.id,NEW.id,'FISCAL',round(v_preco,6),round(v_unit,6),'Preço acima do pedido de compra ou item sem NCM')
    ON CONFLICT (enterprise_id,fiscal_entry_item_id,divergence_type) DO UPDATE
      SET expected_value = EXCLUDED.expected_value, actual_value = EXCLUDED.actual_value, description = EXCLUDED.description,
          state = CASE WHEN fiscal_entry_divergences.state = 'IGNORADO' THEN 'IGNORADO' ELSE 'ABERTO' END,
          resolved_at = CASE WHEN fiscal_entry_divergences.state = 'IGNORADO' THEN fiscal_entry_divergences.resolved_at END;
    INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,payload,deduplication_key,originator_user_id)
    VALUES(entry_row.enterprise_id,'FISCAL_NFE_ENTRADA_DIVERGENCIA_FISCAL',1,'ITEM_NFE_ENTRADA',NEW.id::text,
           jsonb_build_object('nfe_entrada_id',entry_row.id,'item_codigo',NEW.item_code,'preco_esperado',round(v_preco,6),'preco_recebido',round(v_unit,6),'ncm',NEW.ncm,'link','/fiscal/entries/'||entry_row.id::text),
           'item_nfe_entrada:'||NEW.id::text||':divergencia_fiscal',entry_row.created_by)
    ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING;
  ELSE
    UPDATE fiscal_entry_divergences SET state = 'RESOLVIDO', resolved_at = NOW()
     WHERE enterprise_id = entry_row.enterprise_id AND fiscal_entry_item_id = NEW.id AND divergence_type = 'FISCAL' AND state = 'ABERTO';
  END IF;
  RETURN NEW;
END $function$;

DROP TRIGGER IF EXISTS trg_contrato_da_linha ON purchase_order_items;
CREATE TRIGGER trg_contrato_da_linha
    BEFORE INSERT ON purchase_order_items
    FOR EACH ROW WHEN (NEW.contract_code IS NOT NULL)
    EXECUTE FUNCTION erp_confere_contrato_da_linha();
CREATE TRIGGER trg_contrato_da_linha_alterada
    BEFORE UPDATE OF contract_code, item_code, mask, purchase_uom ON purchase_order_items
    FOR EACH ROW WHEN (NEW.contract_code IS NOT NULL AND
        (NEW.contract_code, NEW.item_code, COALESCE(NEW.mask, ''), NEW.purchase_uom)
        IS DISTINCT FROM (OLD.contract_code, OLD.item_code, COALESCE(OLD.mask, ''), OLD.purchase_uom))
    EXECUTE FUNCTION erp_confere_contrato_da_linha();
