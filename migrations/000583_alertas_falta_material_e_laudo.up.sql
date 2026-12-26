-- Liga os dois alertas que fecham a cadeia do recebimento para a produção e
-- para a compra: OF liberada sem material e lote recebido sem o laudo exigido.
BEGIN;

UPDATE notification_event_catalog
   SET producer_status = 'ATIVO',
       producer_description = 'Agendador de alertas: linha de material de OF liberada (ou em andamento) que começa no horizonte (parâmetro "dias", padrão 7) sem cobertura da reserva da OF mais o estoque livre. Resolve quando o material é coberto, a OF encerra ou sai do horizonte.',
       description_pt_br = 'OF liberada sem o material: informa quanto falta, o que está em inspeção e o próximo pedido a caminho.',
       suggested_recipient_roles = ARRAY['PRODUCAO', 'COMPRAS']
 WHERE event_key = 'PRODUCAO_FALTA_MATERIAL_OF_LIBERADA';

UPDATE notification_event_catalog
   SET producer_status = 'ATIVO',
       producer_description = 'Agendador de alertas: lote de inspeção do recebimento aberto, de item que exige certificado, sem laudo do fornecedor (pendente ou aprovado) ligado ao lote ou à linha do pedido. Resolve quando o laudo é juntado ou o lote é decidido.',
       description_pt_br = 'Material chegou sem o laudo do fornecedor que o item exige: peça o laudo antes da decisão da inspeção.',
       suggested_recipient_roles = ARRAY['COMPRAS', 'QUALIDADE']
 WHERE event_key = 'COMPRAS_LAUDO_AUSENTE_RECEBIMENTO';

COMMIT;
