DROP TRIGGER IF EXISTS zz_conferir_empresa_ordem ON machine_downtimes;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON maintenance_orders;
DROP INDEX IF EXISTS uq_maintenance_orders_plano_data_planejada;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON non_conformances;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON quality_records;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON inspection_plans;
DROP TRIGGER IF EXISTS zz_conferir_empresa_of ON quality_inspection_lots;
DROP TRIGGER IF EXISTS zz_conferir_empresa_deposito ON receiving_inspection_routes;
DROP TRIGGER IF EXISTS zz_conferir_empresa_cadastros ON contas_receber;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON shipment_load_shipments;
DROP TRIGGER IF EXISTS zz_conferir_empresa_cliente ON shipment_delivery_instructions;
DROP TRIGGER IF EXISTS zz_conferir_empresa_deposito ON shipment_dispatch_boxes;
DROP TRIGGER IF EXISTS zz_conferir_empresa_grupo ON sales_goal_items;
DROP FUNCTION IF EXISTS erp_confere_empresa_machine_downtimes_ordem(), erp_confere_empresa_maintenance_orders(),
    erp_confere_empresa_non_conformances(), erp_confere_empresa_quality_records(), erp_confere_empresa_inspection_plans(),
    erp_confere_empresa_quality_inspection_lots_of(), erp_confere_empresa_receiving_routes_deposito(),
    erp_confere_empresa_contas_receber_cadastros(), erp_confere_empresa_shipment_load_shipments(),
    erp_confere_empresa_delivery_instructions_cliente(), erp_confere_empresa_dispatch_boxes_deposito(),
    erp_confere_empresa_sales_goal_items_grupo();
DROP FUNCTION IF EXISTS erp_empresas_concordam(bigint[]), erp_empresa_da_ordem_manutencao(bigint),
    erp_empresa_da_operacao(bigint), erp_empresa_da_of(bigint), erp_empresa_do_item(bigint);
