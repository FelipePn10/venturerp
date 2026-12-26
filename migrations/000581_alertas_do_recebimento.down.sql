BEGIN;

UPDATE notification_event_catalog
   SET producer_status = 'FUTURO',
       producer_description = 'Produtor ainda não conectado ao processo operacional.'
 WHERE event_key IN ('COMPRAS_DOCUMENTO_FORNECEDOR_VENCIMENTO', 'COMPRAS_PEDIDO_ATRASADO', 'COMPRAS_RECEBIMENTO_DIVERGENCIA',
                     'QUALIDADE_INSPECAO_RECEBIMENTO_PENDENTE', 'QUALIDADE_LOTE_BLOQUEADO_REPROVADO');

UPDATE notification_event_catalog SET description_pt_br = 'Pedido de compra atrasado.', suggested_recipient_roles = ARRAY['COMPRAS'] WHERE event_key = 'COMPRAS_PEDIDO_ATRASADO';
UPDATE notification_event_catalog SET description_pt_br = 'Divergência no recebimento.', suggested_recipient_roles = ARRAY['COMPRAS'] WHERE event_key = 'COMPRAS_RECEBIMENTO_DIVERGENCIA';
UPDATE notification_event_catalog SET description_pt_br = 'Inspeção de recebimento pendente.', suggested_recipient_roles = ARRAY['QUALIDADE'] WHERE event_key = 'QUALIDADE_INSPECAO_RECEBIMENTO_PENDENTE';
UPDATE notification_event_catalog SET description_pt_br = 'Lote bloqueado ou reprovado.', suggested_recipient_roles = ARRAY['QUALIDADE'] WHERE event_key = 'QUALIDADE_LOTE_BLOQUEADO_REPROVADO';

COMMIT;
