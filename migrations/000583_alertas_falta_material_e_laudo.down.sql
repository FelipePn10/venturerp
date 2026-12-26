BEGIN;

UPDATE notification_event_catalog
   SET producer_status = 'FUTURO',
       producer_description = 'Produtor ainda não conectado ao processo operacional.',
       description_pt_br = 'Falta de material para OF liberada.',
       suggested_recipient_roles = ARRAY['PRODUCAO']
 WHERE event_key = 'PRODUCAO_FALTA_MATERIAL_OF_LIBERADA';

UPDATE notification_event_catalog
   SET producer_status = 'FUTURO',
       producer_description = 'Produtor ainda não conectado ao processo operacional.',
       description_pt_br = 'Laudo obrigatório ausente.',
       suggested_recipient_roles = ARRAY['COMPRAS']
 WHERE event_key = 'COMPRAS_LAUDO_AUSENTE_RECEBIMENTO';

COMMIT;
