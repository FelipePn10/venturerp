-- O encerramento e o cancelamento do contrato (VCON0200) entram no histórico,
-- com o saldo dos pedidos que foi cancelado junto.
ALTER TABLE supplier_contract_events DROP CONSTRAINT supplier_contract_events_event_check;
ALTER TABLE supplier_contract_events ADD CONSTRAINT supplier_contract_events_event_check
    CHECK (event IN ('REAJUSTE', 'RENOVACAO', 'AGUARDANDO_INDICE', 'NAO_RENOVAR', 'RENOVAR_DE_NOVO', 'VENCIDO', 'ENCERRADO', 'CANCELADO'));
