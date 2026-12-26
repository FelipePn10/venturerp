-- Liga os alertas da cadeia compra → recebimento → inspeção, que estavam no
-- catálogo sem produtor. O produtor é o agendador de alertas operacionais:
-- pedido atrasado e divergência vão ao comprador, inspeção parada e lote
-- reprovado à qualidade; os quatro dizem quais OFs esperam o material, por isso
-- a produção também é destinatária sugerida.
BEGIN;

UPDATE notification_event_catalog
   SET producer_status = 'ATIVO',
       producer_description = 'Produtor conectado e monitorado pelo backend.'
 WHERE event_key = 'COMPRAS_DOCUMENTO_FORNECEDOR_VENCIMENTO';

UPDATE notification_event_catalog
   SET producer_status = 'ATIVO',
       producer_description = 'Agendador de alertas: linha de pedido aprovado com saldo e previsão de entrega vencida. Resolve quando a linha é recebida, cancelada ou ganha nova previsão.',
       description_pt_br = 'Pedido de compra passou da data de entrega com saldo a receber. Informa o fornecedor, o saldo, os dias de atraso e as OFs que esperam o material.',
       suggested_recipient_roles = ARRAY['COMPRAS', 'PRODUCAO']
 WHERE event_key = 'COMPRAS_PEDIDO_ATRASADO';

UPDATE notification_event_catalog
   SET producer_status = 'ATIVO',
       producer_description = 'Agendador de alertas: divergência do recebimento ainda sem decisão. Resolve quando ela é devolvida, aceita, debitada ou dispensada.',
       description_pt_br = 'Divergência no recebimento (falta, sobra, avaria, preço, documento, atraso ou reprovação na inspeção) esperando a decisão do comprador.',
       suggested_recipient_roles = ARRAY['COMPRAS']
 WHERE event_key = 'COMPRAS_RECEBIMENTO_DIVERGENCIA';

UPDATE notification_event_catalog
   SET producer_status = 'ATIVO',
       producer_description = 'Agendador de alertas: lote de inspeção do recebimento aberto há mais que o limite (parâmetro "horas", padrão 24). Resolve quando o lote é decidido ou cancelado.',
       description_pt_br = 'Material recebido parado na inspeção, sem poder ser usado. Informa há quanto tempo e quais OFs esperam o item.',
       suggested_recipient_roles = ARRAY['QUALIDADE', 'PRODUCAO']
 WHERE event_key = 'QUALIDADE_INSPECAO_RECEBIMENTO_PENDENTE';

UPDATE notification_event_catalog
   SET producer_status = 'ATIVO',
       producer_description = 'Agendador de alertas: lote com quantidade rejeitada ou sucateada cuja divergência segue aberta (sem divergência, por 7 dias). Resolve quando o tratamento é decidido.',
       description_pt_br = 'Lote reprovado na inspeção: material fora de uso esperando tratamento (devolução, sucata, retrabalho) e reclamação ao fornecedor.',
       suggested_recipient_roles = ARRAY['QUALIDADE', 'COMPRAS']
 WHERE event_key = 'QUALIDADE_LOTE_BLOQUEADO_REPROVADO';

COMMIT;
