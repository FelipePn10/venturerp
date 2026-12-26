DELETE FROM supplier_contract_events WHERE event IN ('ENCERRADO', 'CANCELADO');
ALTER TABLE supplier_contract_events DROP CONSTRAINT supplier_contract_events_event_check;
ALTER TABLE supplier_contract_events ADD CONSTRAINT supplier_contract_events_event_check
    CHECK (event IN ('REAJUSTE', 'RENOVACAO', 'AGUARDANDO_INDICE', 'NAO_RENOVAR', 'RENOVAR_DE_NOVO', 'VENCIDO'));
