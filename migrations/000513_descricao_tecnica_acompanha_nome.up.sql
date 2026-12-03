-- A descrição técnica (PDM) só é gravada quando é diferente do nome: a gerada
-- pelo padrão descritivo ou a digitada de propósito. Vazia = "use o nome".
--
-- O cadastro gravava uma cópia do nome quando o campo vinha vazio, e a
-- estrutura, as buscas e o romaneio mostram a descrição técnica antes do nome:
-- trocar o nome de X para Y deixava "X" congelado nesses lugares.

-- ─── 1. Saneamento: a cópia do nome volta a ser vazia ────────────────────────
-- O motivo vai ao histórico do item (item_historico), e é por ele que o down
-- devolve exatamente o valor anterior.
SELECT set_config('venture.item_reason', 'Descrição técnica era cópia do nome (migração 000513)', true);

UPDATE items i
   SET pdm_description_technique = ''
 WHERE i.pdm_signature IS NULL
   AND btrim(i.pdm_description_technique) <> ''
   AND (
        -- cópia do nome atual
        btrim(i.pdm_description_technique) = btrim(i.name)
        -- cópia de um nome anterior: o item já foi renomeado e a descrição
        -- ficou com o nome antigo (o histórico guarda cada troca de nome)
     OR EXISTS (SELECT 1
                  FROM item_historico h
                 WHERE h.enterprise_id = i.enterprise_id
                   AND h.item_code = i.code
                   AND h.campo = 'name'
                   AND btrim(h.antes #>> '{}') = btrim(i.pdm_description_technique))
   );

SELECT set_config('venture.item_reason', '', true);

-- ─── 2. Alerta de item configurado: descrição com o nome como reserva ───────
CREATE OR REPLACE FUNCTION notification_sync_configured_item(p_item_code bigint)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE item_row RECORD; has_active_question BOOLEAN; next_cycle INTEGER;
BEGIN
    SELECT id,enterprise_id,business_code,pdm_description_technique,name,engineering_item_base_code,nature,is_configured,created_by
      INTO item_row FROM items WHERE code=p_item_code;
    IF NOT FOUND OR NOT COALESCE(item_row.is_configured, item_row.nature = 1) THEN RETURN; END IF;
    SELECT EXISTS(SELECT 1 FROM cfg_item_characteristics ic JOIN cfg_characteristics c ON c.id=ic.characteristic_id WHERE ic.item_code=p_item_code AND c.is_active) INTO has_active_question;
    IF has_active_question THEN
        UPDATE notification_alerts SET state='RESOLVIDO',resolved_at=NOW(),resolution_reason='Primeira característica ativa associada' WHERE enterprise_id=item_row.enterprise_id AND event_key='CADASTRO_ITEM_CONFIGURADO_SEM_PERGUNTAS' AND aggregate_internal_id=item_row.id::text AND state='ABERTO';
        UPDATE notification_outbox SET state='CANCELADO',processed_at=NOW(),lease_owner=NULL,lease_until=NULL WHERE enterprise_id=item_row.enterprise_id AND event_key='CADASTRO_ITEM_CONFIGURADO_SEM_PERGUNTAS' AND aggregate_internal_id=item_row.id::text AND state IN ('PENDENTE','FALHOU');
        RETURN;
    END IF;
    IF EXISTS(SELECT 1 FROM notification_alerts WHERE enterprise_id=item_row.enterprise_id AND event_key='CADASTRO_ITEM_CONFIGURADO_SEM_PERGUNTAS' AND aggregate_internal_id=item_row.id::text AND state='ABERTO') THEN RETURN; END IF;
    SELECT COALESCE(MAX(cycle),0)+1 INTO next_cycle FROM notification_alerts WHERE enterprise_id=item_row.enterprise_id AND event_key='CADASTRO_ITEM_CONFIGURADO_SEM_PERGUNTAS' AND aggregate_internal_id=item_row.id::text;
    INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,aggregate_public_id,payload,deduplication_key,originator_user_id)
    VALUES(item_row.enterprise_id,'CADASTRO_ITEM_CONFIGURADO_SEM_PERGUNTAS',1,'ITEM',item_row.id::text,item_row.business_code,jsonb_build_object('codigo',item_row.business_code,'descricao',COALESCE(NULLIF(btrim(item_row.pdm_description_technique),''),item_row.name),'item_base',item_row.engineering_item_base_code,'criador_usuario_id',item_row.created_by,'data',NOW(),'link','/items/'||item_row.business_code),'item:'||item_row.id::text||':ciclo:'||next_cycle::text,item_row.created_by)
    ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING;
END;
$$;
