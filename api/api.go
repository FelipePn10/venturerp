package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/margin_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/planning_policy_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/portal_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/project_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/setor_uc"
	productionentity "github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/custoof"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/export/pdfcorte"
	pedidocompraExport "github.com/FelipePn10/panossoerp/internal/infrastructure/export/pedidocompra"
	freteRapidoAdapter "github.com/FelipePn10/panossoerp/internal/infrastructure/integracoes/freterapido"
	interAdapter "github.com/FelipePn10/panossoerp/internal/infrastructure/integracoes/inter"
	whatsappAdapter "github.com/FelipePn10/panossoerp/internal/infrastructure/integracoes/whatsapp"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/materiaisof"
	marginRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/margin"
	planningPolicyRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/planning_policy"
	portalRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/portal"
	setorRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/setor"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	appversion "github.com/FelipePn10/panossoerp/internal/version"

	accounting_uc "github.com/FelipePn10/panossoerp/internal/application/usecase/accounting_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/acesso_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/allocation_base_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/amostragem_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/aprovacao_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/aps_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/arquivo_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/bom_header_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/capa_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/certificado_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/cnpj_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/commercial_commission_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/configurator_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/consumer_service_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/contrato_venda_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/cost_center_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/cost_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/crp_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/custo_industrial_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/customer_material_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/customer_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/cutting_plan_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/delivery_promise_params_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/delivery_promise_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/delivery_reschedule_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/devolucao_venda_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/documento_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/drawing_uc"
	employeeUC "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/enterprise_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/entry_operation_uc"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/estoque_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/financial_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/fiscal_classification_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/fiscal_params_uc"
	fiscalUC "github.com/FelipePn10/panossoerp/internal/application/usecase/fiscal_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/group_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/ibpt_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/implantacao_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/impressao_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/independent_demand_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/indicadores_pv_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/indicadores_uc"
	industrial_calendar_uc "github.com/FelipePn10/panossoerp/internal/application/usecase/industrial_calendar"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_calendar_promise_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_classification_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_conversion_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_governanca_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/location_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/lot_mask_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/lote_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/machine_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/maintenance_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/metrologia_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/modifier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/mrp_calculation_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/mrp_report_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/mrp_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/nfse_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/notification_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/of_documento_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/ordem_servico_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/order_priority_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/overhead_allocation_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/parametros_comerciais_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/pdm_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/pendencias_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/planned_order_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/planning_params_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/planning_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/preferencias_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	productionOrderUc "github.com/FelipePn10/panossoerp/internal/application/usecase/production_order_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/production_plan_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_price_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_quotation_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_requisition_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_tolerance_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/quality_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/recuperacao_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/recurring_sales_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/representative_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/restriction_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/routing_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/sales_commission_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/sales_division_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/sales_forecast_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/sales_goal_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/sales_order_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/sales_quotation_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/serie_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/shipment_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/shipping_carrier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/sla_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/stock_movement_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/stock_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/structure_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/system_update_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/technical_assistance_uc"
	thirdPartyServiceUC "github.com/FelipePn10/panossoerp/internal/application/usecase/third_party_service_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/tool_sheet_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/tool_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/unit_of_measure_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/user_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/warehouse_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/aprovacao"
	devolucaoVendaDom "github.com/FelipePn10/panossoerp/internal/domain/devolucaovenda"
	fiscalDomainRepo "github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	mrpservice "github.com/FelipePn10/panossoerp/internal/domain/mrp_calculation/service"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/armazenamento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/audit"
	infraauth "github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/clientereceita"
	cnpjinfra "github.com/FelipePn10/panossoerp/internal/infrastructure/cnpj"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/config"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/contratoprogramado"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/creditorevisao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	dfesched "github.com/FelipePn10/panossoerp/internal/infrastructure/dfe"
	documentosExport "github.com/FelipePn10/panossoerp/internal/infrastructure/export/documentos"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/fiscalefeitos"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/integracoes"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/iqffoto"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/itemrevisoes"
	applogger "github.com/FelipePn10/panossoerp/internal/infrastructure/logger"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/nesting"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/notification"
	planningsched "github.com/FelipePn10/panossoerp/internal/infrastructure/planning"
	accountingRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/accounting"
	acessoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/acesso"
	allocation "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/allocation_base"
	amostragemRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/amostragem"
	aprovacaoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/aprovacao"
	apsRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/aps"
	arquivoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/arquivo"
	bomHeaderRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/bom_header"
	capaRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/capa"
	certificadoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/certificado"
	commercialCommissionRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/commercial_commission"
	consumerServiceRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/consumer_service"
	contratoVendaRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/contratovenda"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/cost_center"
	crpRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/crp"
	custoIndustrialRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/custo_industrial"
	customerRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/customer"
	customerMaterialRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/customer_material"
	cuttingPlanRepository "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/cutting_plan"
	deliveryPromiseRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/delivery_promise"
	deliveryPromiseParams "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/delivery_promise_params"
	deliveryReschedule "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/delivery_reschedule"
	devolucaoVendaRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/devolucaovenda"
	documentoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/documento"
	employee "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	enterprise "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/enterprise"
	entryOperationRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/entry_operation"
	financialRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	fiscalParamsRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	fiscalRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	fiscalClassRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal_classification"
	group "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/group"
	ibptRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/ibpt"
	implantacaoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/implantacao"
	impressaoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/impressao"
	independentDemand "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/independent_demand"
	indicadoresRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/indicadores"
	indicadoresPVRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/indicadorespv"
	industrialCalendar "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/industrial_calendar"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item"
	itemCalendarPromise "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_calendar_promise"
	itemClassificationRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_classification"
	itemConversionRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_conversion"
	itemSupplierRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_supplier"
	itemGovernancaRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/itemgovernanca"
	locationRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/location"
	loteRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/lote"
	machine "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/machine"
	maintenanceRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/maintenance"
	metrologiaRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/metrologia"
	modifier "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/modifier"
	mrpCalculation "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/mrp_calculation"
	mrpReportRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/mrp_report"
	nfseRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/nfse"
	notificationRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/notification"
	ofDocumentoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/ofdocumento"
	ordemServicoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/ordemservico"
	op "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/order_priority"
	over "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/overhead_allocation"
	parametrosComerciaisRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/parametroscomerciais"
	pdmRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/pdm"
	pendenciasRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/pendencias"
	planned "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/planned_order"
	planningParams "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/planning_params"
	planningrunrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/planning_run"
	planningscenariorepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/planning_scenario"
	preferenciasRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/preferencias"
	procurementRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	productionOrderRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/production_order"
	productionPlan "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/production_plan"
	projectRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/project"
	purchaseOrderRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	purchasePriceRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_price"
	purchaseQuotationRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_quotation"
	purchaseReqRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_requisition"
	purchaseToleranceRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_tolerance"
	qualityRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/quality"
	recuperacaoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/recuperacao"
	recurringSalesRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/recurring_sales"
	representativeRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/representative"
	restrictionRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/restriction"
	routingRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/routing"
	salesCommissionRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_commission"
	salesDivisionRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_division"
	salesForecastRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_forecast"
	salesGoalRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_goal"
	salesOrderRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_order"
	salesQuotationRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_quotation"
	serieRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/serie"
	shipmentRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/shipment"
	shippingCarrierRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/shipping_carrier"
	slaRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/slaassistencia"
	standardCostRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/standard_cost"
	stockRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	stockMovementRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock_movement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/structure"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/structure_query"
	supplierRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	technicalAssistanceRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/technical_assistance"
	thirdPartyServiceRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/third_party_service"
	toolRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/tool"
	transportadoraRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/transportadora"
	unitOfMeasureRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/unit_of_measure"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/user"
	warehouse "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/warehouse"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/xmlnotas"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
	httpmw "github.com/FelipePn10/panossoerp/internal/interfaces/middleware"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type application struct {
	config             *config.Config
	logger             *applogger.Logger
	db                 *database.DB
	authDB             *database.DB
	metrics            *httpmw.Metrics
	auditSink          *audit.PgSink
	notificationWorker *notification.Worker
	planningScheduler  *planningsched.Scheduler
	// materiaisOFRotina completa a lista de materiais das OFs abertas que estão sem ela.
	materiaisOFRotina *materiaisof.Rotina
	// custoOFRotina apura o custo das OFs que se moveram e nunca tiveram custo.
	custoOFRotina       *custoof.Rotina
	dfeScheduler        *dfesched.Scheduler
	efeitosNFeScheduler *fiscalefeitos.Scheduler
	revisoesScheduler   *itemrevisoes.Scheduler
	// clienteReceitaScheduler reconsulta a situação cadastral dos clientes.
	clienteReceitaScheduler *clientereceita.Scheduler
	// xmlNotasScheduler guarda o XML das notas emitidas que ainda não o têm.
	xmlNotasScheduler *xmlnotas.Scheduler
	// arquivosVarredura apaga envios abandonados e arquivos sem vínculo.
	arquivosVarredura *armazenamento.Varredura
	// creditoRevisaoScheduler revê o limite de crédito no intervalo da política.
	creditoRevisaoScheduler *creditorevisao.Scheduler
	// iqfFotoScheduler grava a foto mensal do IQF de cada fornecedor.
	iqfFotoScheduler *iqffoto.Scheduler
	// contratoProgramadoScheduler roda os contratos de fornecedor programados
	// e atualiza os índices de reajuste do Banco Central.
	contratoProgramadoScheduler *contratoprogramado.Scheduler
}

func (app *application) mount() chi.Router {
	r := chi.NewRouter()

	// O 404/405 padrão do chi responde em inglês e em texto puro. Como qualquer
	// resposta pode chegar à tela, os dois passam a falar português no mesmo
	// formato JSON das demais respostas de erro.
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		security.RespondErrorCode(w, http.StatusNotFound, "ROTA_NAO_ENCONTRADA",
			"o endereço solicitado não existe nesta versão do sistema")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		security.RespondErrorCode(w, http.StatusMethodNotAllowed, "OPERACAO_NAO_PERMITIDA",
			"esta operação não é permitida para o endereço solicitado")
	})

	r.Use(otelhttp.NewMiddleware("panossoerp-api", otelhttp.WithFilter(httpmw.RastrearRequisicao)))

	r.Use(httpmw.CorrelationMiddleware)
	trustedProxies, _ := app.config.TrustedProxyPrefixes() // validated during config load
	r.Use(httpmw.TrustedProxy(trustedProxies))
	r.Use(middleware.Recoverer)
	r.Use(httpmw.SecurityHeaders)
	r.Use(httpmw.CORS(app.corsOrigins(), app.config.IsDevelopment() && app.config.CORSAllowedOrigins == ""))
	r.Use(httpmw.ClientVersionCompatibility(appversion.Current().MinClient))
	r.Use(httpmw.MaxBodyBytes(app.config.MaxBodyBytes))
	r.Use(middleware.Timeout(60 * time.Second))
	r.Use(middleware.StripSlashes)
	if app.metrics != nil {
		r.Use(app.metrics.Middleware)
	}
	r.Use(httpmw.RequestLoggerMiddleware(app.logger))
	r.Use(httpmw.NewRateLimiter(float64(app.config.RateLimitRPS), float64(app.config.RateLimitBurst)).Middleware)
	// Precisa ser de raiz: traduz o código público do item no caminho antes de o
	// chi escolher a rota. Ver ItemPathTranslation.
	r.Use(httpmw.ItemPathTranslation(app.db.Pool, app.config.JWTSecret))

	// Auth endpoints get a stricter, separate bucket to blunt credential
	// stuffing / brute force, independent of the global API budget.
	authLimiter := httpmw.NewRateLimiter(float64(app.config.AuthRateLimitRPM)/60.0, float64(app.config.AuthRateLimitBurst))

	queries := app.db.Queries()
	authService := &infraauth.AuthService{}

	authDB := app.authDB
	if authDB == nil {
		authDB = app.db
	}
	userRepo := user.NewRepositoryUserSQLC(authDB.Queries(), authDB.Pool)

	registerUserUC := user_uc.NewRegisterUserUseCase(userRepo, authService)
	loginUserUC := user_uc.NewLoginUserUseCase(userRepo)
	if app.config.IsTraining() {
		loginUserUC.Mirror = user.NewIdentityMirror(authDB.Pool, app.db.Pool)
	}

	userHandler := handler.NewUserHandler(
		registerUserUC,
		loginUserUC,
		app.config.JWTSecret,
		app.config.DataEnvironment,
	)
	passwordChangeUC := user_uc.NewPasswordChangeUseCase(userRepo, authService)
	passwordChangeHandler := handler.NewPasswordChangeHandler(passwordChangeUC)

	r.Route("/users", func(r chi.Router) {
		r.Use(authLimiter.Middleware)
		r.With(
			httpmw.JWTForEnvironment(app.config.JWTSecret, app.config.DataEnvironment, app.logger, userRepo),
			httpmw.RequireRole("ADMIN"),
		).Post("/register", userHandler.RegisterUserHandler)
		r.Post("/login", userHandler.LoginHandler)
		// Renovação da sessão: é o que faz o "manter conectado" existir. Passa
		// pelo middleware de sempre, então o token é conferido contra o banco
		// antes de ganhar prazo novo.
		r.With(
			httpmw.JWTForEnvironment(app.config.JWTSecret, app.config.DataEnvironment, app.logger, userRepo),
		).Post("/session/renew", userHandler.RenewSessionHandler)
	})

	// Item
	// Com o pool, a alteração do item leva o autor ao histórico do cadastro.
	itemRepo := item.NewRepositoryItemSQLC(queries).ComPool(app.db.Pool)

	// Catálogo canônico de classificações fiscais usado para validar o cadastro
	// de item (VENT0200) — os códigos de venda/compra saem daqui.
	fiscalClassificationCatalog := fiscalClassRepo.New(queries, app.db.Pool)
	createItemUc := item_uc.NewCreateItemUseCase(itemRepo, authService, fiscalClassificationCatalog)
	updateItemUc := item_uc.NewUpdateItemUseCase(itemRepo, authService, fiscalClassificationCatalog)
	findItemByCodeUc := item_uc.NewFindItemByCode(itemRepo, authService)
	findItemByCodeUc.Descricao = item.NewBuscaPorDescricaoPG(app.db.Pool)
	listItemsUC := item_uc.NewListItemsUseCase(itemRepo, authService)
	listItemsWithMasksUC := item_uc.NewListItemsWithMasksUseCase(itemRepo, authService)
	itemHandler := handler.NewCreateItemHandler(createItemUc, updateItemUc, findItemByCodeUc, listItemsUC, listItemsWithMasksUC)
	pdmUC := &pdm_uc.UseCase{Repo: pdmRepo.New(app.db.Pool), Auth: authService}
	createItemUc.PDM = pdmUC
	updateItemUc.PDM = pdmUC
	createItemUc.Unidades = unitOfMeasureRepo.NewCatalogo(app.db.Pool)
	updateItemUc.Unidades = createItemUc.Unidades
	pdmPadraoHandler := handler.NewPDMPadraoHandler(pdmUC)

	// Item Structure
	// Conversões por item (Cadastro de Conversões por Item). Criado antes da
	// estrutura porque é ela quem valida a unidade da linha contra a unidade de
	// estoque do componente.
	itemConversionUC := item_conversion_uc.NewItemConversionUseCase(itemConversionRepo.New(queries, app.db.Pool), authService, itemRepo)
	// Quantidade da estrutura na unidade de estoque ATUAL do componente: quem
	// muda unidade de estoque ou conversão recalcula as linhas, e o MRP confere
	// antes de cada cálculo.
	recalculoDeFatores := &structure_uc.RecalcularFatores{Repo: structure.NewFatoresDaEstrutura(app.db.Pool), Conv: itemConversionUC}
	itemConversionUC.Estruturas = recalculoDeFatores
	updateItemUc.Estruturas = recalculoDeFatores

	itemRepoStructure := structure.NewItemStructureRepository(queries).WithHistory(app.db.Pool)
	createStructureUc := structure_uc.NewCreateStructureComponentUseCase(itemRepoStructure, authService, itemRepo, itemConversionUC)
	updateStructureUc := structure_uc.NewUpdateStructureComponentUseCase(itemRepoStructure, authService, itemRepo, itemConversionUC)
	getAllStructureUc := structure_uc.NewGetAllDirectChildrenUseCase(itemRepoStructure, authService, itemRepo)
	treeStructureUc := structure_uc.NewGetStructureTreeUseCase(itemRepoStructure, authService, itemRepo)
	deleteStructureUc := structure_uc.NewDeleteStructureComponentUseCase(itemRepoStructure, authService, itemRepo)
	structureHandler := handler.NewItemStructureHandler(createStructureUc, updateStructureUc, getAllStructureUc, treeStructureUc, deleteStructureUc)

	// Item Structure Query
	itemRepoStructureQuery := structure_query.NewStructureQueryRepository(queries)
	queryStructureUc := structure_uc.NewResolveStructureQueryUseCase(itemRepoStructureQuery, authService, itemRepo)
	consultStructureUc := structure_uc.NewConsultStructureUseCase(itemRepoStructureQuery, itemRepo)
	whereUsedUc := structure_uc.NewWhereUsedUseCase(itemRepoStructureQuery, itemRepo)
	queryStructureHandler := handler.NewQueryStructureHandler(queryStructureUc, consultStructureUc, whereUsedUc)
	// BOM header (version/status/type) — item_structures holds the lines.
	bomHeaderHandler := handler.NewBomHeaderHandler(bom_header_uc.New(bomHeaderRepo.New(queries, app.db.Pool), itemRepo, authService))

	// warehouse
	warehouseRepo := warehouse.NewRepositoryQuestionSQLC(app.db.Pool)
	createWarehouseUc := warehouse_uc.NewCreateWarehouseUseCase(warehouseRepo, authService)
	listWarehousesUc := warehouse_uc.NewListWarehousesUseCase(warehouseRepo, authService)
	getWarehouseUc := warehouse_uc.NewGetWarehouseUseCase(warehouseRepo, authService)
	warehouseHandler := handler.NewCreateWarehouseHandler(createWarehouseUc, listWarehousesUc, getWarehouseUc)
	warehouseHandler.UpdateWarehouseUC = &warehouse_uc.UpdateWarehouseUseCase{Repo: warehouseRepo, Auth: authService}

	// group
	groupRepo := group.NewRepositoryGroupSQLC(queries)
	createGroupUc := group_uc.NewCreateGroupUseCase(groupRepo, authService)
	groupHandler := handler.NewCreateGroupHandler(
		createGroupUc,
		group_uc.NewGetGroupUseCase(groupRepo, authService),
		group_uc.NewListGroupsUseCase(groupRepo, authService),
		group_uc.NewUpdateGroupUseCase(groupRepo, authService),
	)

	// enterprise
	enterpriseRepo := enterprise.NewRepositoryEnterpriseSQLC(queries).ComPool(app.db.Pool)
	createEnterpriseUc := enterprise_uc.NewCreateEnterpriseUseCase(enterpriseRepo, authService)
	enterpriseHandler := handler.NewCreateEnterpriseHandler(
		createEnterpriseUc,
		&enterprise_uc.GetEnterpriseUseCase{Repo: enterpriseRepo, Auth: authService},
		&enterprise_uc.ListEnterprisesUseCase{Repo: enterpriseRepo, Auth: authService},
	).ComIdentificacao(&enterprise_uc.IdentificacaoUseCase{Repo: enterpriseRepo, Auth: authService})
	cnpjProvider := cnpjinfra.New(cnpjinfra.Config{})
	cnpjHandler := handler.NewCNPJHandler(cnpj_uc.NewLookupCNPJUseCase(cnpjProvider))

	// The generic report export brands its output with the company's fiscal data.
	reportExportHandler := handler.NewReportExportHandler(fiscalRepo.NewFiscalRepositoryPG(app.db.Pool))

	// modifier
	modifierRepo := modifier.NewRepositoryModifierSQLC(queries)
	createModifierUc := modifier_uc.NewCreateModifierUseCase(modifierRepo, authService)
	modifierHandler := handler.NewCreateModifierHandler(
		createModifierUc,
		modifier_uc.NewGetModifierUseCase(modifierRepo, authService),
		modifier_uc.NewListModifiersUseCase(modifierRepo, authService),
		modifier_uc.NewUpdateModifierUseCase(modifierRepo, authService),
	)

	// employee
	employeeRepo := employee.NewRepository(app.db.Pool)
	createEmployeeUc := &employeeUC.CreateEmployeeUseCase{Repo: employeeRepo, Auth: authService}
	listEmployeesUC := &employeeUC.ListEmployeesUseCase{Repo: employeeRepo, Auth: authService}
	getEmployeeUC := &employeeUC.GetEmployeeUseCase{Repo: employeeRepo, Auth: authService}
	updateEmployeeUC := &employeeUC.UpdateEmployeeUseCase{Repo: employeeRepo, Auth: authService}
	deactivateEmployeeUC := &employeeUC.DeactivateEmployeeUseCase{Repo: employeeRepo, Auth: authService}
	listEmployeesByRoleUC := &employeeUC.ListEmployeesByRoleUseCase{Repo: employeeRepo, Auth: authService}
	employeePersonalUC := &employeeUC.PersonalDataUseCase{Repo: employeeRepo, Auth: authService} // Acesso: ligado com o controle de acesso, abaixo
	employeeHandler := handler.NewEmployeeHandler(createEmployeeUc, listEmployeesUC, listEmployeesByRoleUC, getEmployeeUC, updateEmployeeUC, deactivateEmployeeUC).
		ComExtras(&employeeUC.MyEmployeeUseCase{Repo: employeeRepo, Auth: authService},
			&employeeUC.EmployeeHistoryUseCase{Repo: employeeRepo, Auth: authService},
			employeePersonalUC, &employeeUC.JobPositionUseCase{Repo: employeeRepo, Auth: authService})
	// Chão de fábrica: crachá/PIN, habilitações e horas por pessoa (apontamento,
	// leitura do posto e etapa da OF).
	shopFloorUC := &employeeUC.ShopFloorUseCase{Repo: employee.NewShopFloor(app.db.Pool), Employees: employeeRepo, Auth: authService}
	employeeHandler.ComChaoDeFabrica(shopFloorUC)
	employeeHandler.ComDesligamento(&employeeUC.HandoverUseCase{Store: employee.NewHandover(app.db.Pool), Employees: employeeRepo, Auth: authService})
	employeeSafetyUC := &employeeUC.SafetyUseCase{Store: employee.NewSafety(app.db.Pool), Employees: employeeRepo, Auth: authService, PIN: employee.NewShopFloor(app.db.Pool)} // Arquivos: ligado com o arquivoUC, abaixo
	employeeHandler.ComSeguranca(employeeSafetyUC)
	employeeHandler.ComFoto(&employeeUC.PhotoUseCase{Store: employeeRepo, Employees: employeeRepo, Auth: authService})
	employeeHealthUC := &employeeUC.HealthUseCase{Store: employee.NewHealth(app.db.Pool), Employees: employeeRepo, Auth: authService} // Acesso e Arquivos: ligados abaixo
	employeeHealthHandler := &handler.EmployeeHealthHandler{UC: employeeHealthUC}
	employeeProvisionUC := &employeeUC.ProvisionUseCase{Store: employee.NewProvisions(app.db.Pool), Auth: authService} // Acesso: ligado abaixo
	employeeProvisionHandler := &handler.EmployeeProvisionHandler{UC: employeeProvisionUC}
	employeePontoUC := &employeeUC.PontoUseCase{Store: employee.NewPonto(app.db.Pool), Auth: authService} // Acesso: ligado abaixo
	employeePontoHandler := &handler.EmployeePontoHandler{UC: employeePontoUC}
	employeeLGPDUC := &employeeUC.LGPDUseCase{Store: employee.NewLGPD(app.db.Pool), Auth: authService} // Acesso: ligado abaixo
	employeeLGPDHandler := &handler.EmployeeLGPDHandler{UC: employeeLGPDUC}
	employeePayrollUC := &employeeUC.PayrollUseCase{Store: employee.NewSafety(app.db.Pool), Auth: authService, Employees: employeeRepo, PDF: pdfcorte.Cortador{}} // Acesso: ligado com o controle de acesso, abaixo
	employeeHandler.ComFolha(employeePayrollUC)

	// planning params
	planningParamsRepo := planningParams.NewPlanningParamRepositorySQLC(queries)
	getPlanningParamUC := &planning_params_uc.GetPlanningParamUseCase{Repo: planningParamsRepo, Auth: authService}
	listPlanningParamsUC := &planning_params_uc.ListPlanningParamsUseCase{Repo: planningParamsRepo, Auth: authService}
	updatePlanningParamUC := &planning_params_uc.UpdatePlanningParamUseCase{Repo: planningParamsRepo, Auth: authService}
	planningParamsHandler := handler.NewPlanningParamsHandler(getPlanningParamUC, listPlanningParamsUC, updatePlanningParamUC)

	// production plan
	productionPlanRepo := productionPlan.NewProductionPlanRepositorySQLC(queries)
	createProductionPlanUC := &production_plan_uc.CreateProductionPlanUseCase{Repo: productionPlanRepo, Auth: authService}
	getProductionPlanUC := &production_plan_uc.GetProductionPlanUseCase{Repo: productionPlanRepo, Auth: authService}
	listProductionPlansUC := &production_plan_uc.ListProductionPlansUseCase{Repo: productionPlanRepo, Auth: authService}
	updateProductionPlanUC := &production_plan_uc.UpdateProductionPlanUseCase{Repo: productionPlanRepo, Auth: authService}
	deleteProductionPlanUC := &production_plan_uc.DeleteProductionPlanUseCase{Repo: productionPlanRepo, Auth: authService}
	interFactoryPlanUC := &production_plan_uc.ManageProductionPlanInterFactoriesUseCase{Repo: productionPlanRepo, Auth: authService}
	productionPlanHandler := handler.NewProductionPlanHandler(createProductionPlanUC, getProductionPlanUC, listProductionPlansUC, updateProductionPlanUC, deleteProductionPlanUC, interFactoryPlanUC)

	// restriction
	restrictionR := restrictionRepo.NewRestrictionRepositorySQLC(queries)
	restrictionReasonR := restrictionRepo.NewRestrictionReasonRepositorySQLC(queries)
	createRestrictionUC := &restriction_uc.CreateRestrictionUseCase{Repo: restrictionR, Auth: authService, Items: itemRepo}
	getRestrictionUC := &restriction_uc.GetRestrictionUseCase{Repo: restrictionR, Auth: authService}
	listRestrictionsUC := &restriction_uc.ListRestrictionsUseCase{Repo: restrictionR, Auth: authService}
	getRestrictionsByItemUC := &restriction_uc.GetRestrictionsByItemUseCase{Repo: restrictionR, Auth: authService, Items: itemRepo}
	getRestrictionsByCustomerUC := &restriction_uc.GetRestrictionsByCustomerUseCase{Repo: restrictionR, Auth: authService}
	updateRestrictionUC := &restriction_uc.UpdateRestrictionUseCase{Repo: restrictionR, Auth: authService}
	deactivateRestrictionUC := &restriction_uc.DeactivateRestrictionUseCase{Repo: restrictionR, Auth: authService}
	evaluateRestrictionsUC := &restriction_uc.EvaluateRestrictionsUseCase{Repo: restrictionR, Items: itemRepo}
	restrictionHandler := handler.NewRestrictionHandler(
		createRestrictionUC, getRestrictionUC, listRestrictionsUC,
		getRestrictionsByItemUC, getRestrictionsByCustomerUC,
		updateRestrictionUC, deactivateRestrictionUC, evaluateRestrictionsUC,
	)
	restrictionReasonHandler := handler.NewRestrictionReasonHandler(
		&restriction_uc.CreateRestrictionReasonUseCase{Repo: restrictionReasonR, Auth: authService},
		&restriction_uc.GetRestrictionReasonUseCase{Repo: restrictionReasonR, Auth: authService},
		&restriction_uc.ListRestrictionReasonsUseCase{Repo: restrictionReasonR, Auth: authService},
		&restriction_uc.UpdateRestrictionReasonUseCase{Repo: restrictionReasonR, Auth: authService},
		&restriction_uc.DeleteRestrictionReasonUseCase{Repo: restrictionReasonR, Auth: authService},
	)

	// sales division
	sdRepo := salesDivisionRepo.NewSalesDivisionRepositorySQLC(queries, app.db.Pool)
	salesDivisionHandler := handler.NewSalesDivisionHandler(
		&sales_division_uc.CreateSalesDivisionUseCase{Repo: sdRepo, Auth: authService},
		&sales_division_uc.ListSalesDivisionsUseCase{Repo: sdRepo, Auth: authService},
		&sales_division_uc.GetSalesDivisionUseCase{Repo: sdRepo, Auth: authService},
		&sales_division_uc.UpdateSalesDivisionUseCase{Repo: sdRepo, Auth: authService},
		&sales_division_uc.DeleteSalesDivisionUseCase{Repo: sdRepo, Auth: authService},
		&sales_division_uc.SetSalesDivisionStatusUseCase{Repo: sdRepo, Auth: authService},
	)

	// sales forecast
	sfRepo := salesForecastRepo.NewSalesForecastRepositorySQLC(queries, app.db.Pool)
	sfCalendarRepo := industrialCalendar.NewIndustrialCalendarRepositorySQLC(queries)
	salesForecastHandler := handler.NewSalesForecastHandler(
		&sales_forecast_uc.CreateSalesForecastUseCase{Repo: sfRepo, Auth: authService},
		&sales_forecast_uc.CreateMonthlySalesForecastUseCase{Repo: sfRepo, Calendar: sfCalendarRepo, Auth: authService},
		&sales_forecast_uc.ListSalesForecastsUseCase{Repo: sfRepo, Auth: authService},
		&sales_forecast_uc.GetForecastByItemUseCase{Repo: sfRepo, Auth: authService},
		&sales_forecast_uc.GenerateSalesForecastUseCase{Repo: sfRepo, Calendar: sfCalendarRepo, Auth: authService},
		&sales_forecast_uc.CreateForecastBlockUseCase{Repo: sfRepo, Auth: authService},
		&sales_forecast_uc.ListForecastBlocksUseCase{Repo: sfRepo, Auth: authService},
		&sales_forecast_uc.CreateAppropriationTableUseCase{Repo: sfRepo, Auth: authService},
		&sales_forecast_uc.ListAppropriationTablesUseCase{Repo: sfRepo, Auth: authService},
		&sales_forecast_uc.SetDefaultAppropriationUseCase{Repo: sfRepo, Auth: authService},
		&sales_forecast_uc.ListActualDemandUseCase{Repo: sfRepo, Auth: authService},
	)

	// allocation base
	allocationBaseRepo := allocation.NewAllocationBaseRepositorySQLC(queries).ComPool(app.db.Pool)
	createAllocationBaseUC := &allocation_base_uc.CreateAllocationBaseUseCase{Repo: allocationBaseRepo, Auth: authService}
	listAllocationBaseUC := &allocation_base_uc.ListAllocationBasesUseCase{Repo: allocationBaseRepo, Auth: authService}
	allocationBaseHandler := handler.NewAllocationBaseHandler(createAllocationBaseUC, listAllocationBaseUC)

	// cost center
	costCenterRepo := cost_center.NewCostCenterRepositorySQLC(queries)
	createCostCenterUC := &cost_center_uc.CreateCostCenterUseCase{Repo: costCenterRepo, Auth: authService,
		Proximo: cost_center.NewManutencaoPG(app.db.Pool).ProximoCodigo}
	listCostCenterUC := &cost_center_uc.ListCostCentersUseCase{Repo: costCenterRepo, Auth: authService}
	getCostCenterUC := &cost_center_uc.GetCostCenterUseCase{Repo: costCenterRepo, Auth: authService}
	costCenterHandler := handler.NewCostCenterHandler(createCostCenterUC, listCostCenterUC, getCostCenterUC)
	costCenterManut := cost_center.NewManutencaoPG(app.db.Pool)
	costCenterManutHandler := &handler.CostCenterManutencaoHandler{
		List:   &cost_center_uc.ListCostCentersCadastroUseCase{Manut: costCenterManut, Auth: authService},
		Uso:    &cost_center_uc.UsoCostCenterUseCase{Repo: costCenterRepo, Manut: costCenterManut, Auth: authService},
		Update: &cost_center_uc.UpdateCostCenterUseCase{Repo: costCenterRepo, Manut: costCenterManut, Auth: authService},
		Delete: &cost_center_uc.DeleteCostCenterUseCase{Repo: costCenterRepo, Manut: costCenterManut, Auth: authService},
	}
	costCenterGestaoRepo := cost_center.NewGestaoPG(app.db.Pool)
	costCenterGestaoHandler := &handler.CostCenterGestaoHandler{UC: &cost_center_uc.GestaoUseCase{Repo: costCenterGestaoRepo, Auth: authService}}

	// delivery promise params
	deliveryPromiseParamsRepo := deliveryPromiseParams.NewDeliveryPromiseParamsRepositorySQLC(queries)
	manageDeliveryPromiseParamsUC := &delivery_promise_params_uc.ManageDeliveryPromiseParamsUseCase{Repo: deliveryPromiseParamsRepo, Auth: authService}
	deliveryPromiseParamsHandler := handler.NewDeliveryPromiseParamsHandler(manageDeliveryPromiseParamsUC)
	representativeRepository := representativeRepo.New(app.db.Pool)

	// delivery promise / tank commitment
	deliveryPromiseReservationRepo := deliveryPromiseRepo.New(app.db.Pool)
	deliveryPromiseUC := &delivery_promise_uc.DeliveryPromiseUseCase{
		Reservations:    deliveryPromiseReservationRepo,
		Reschedules:     deliveryReschedule.NewDeliveryRescheduleRepositorySQLC(queries, app.db.Pool),
		Orders:          salesOrderRepo.NewSalesOrderRepositorySQLC(queries),
		Items:           itemRepo,
		Stock:           stockRepo.NewStockRepositorySQLC(app.db.Pool),
		Calendar:        itemCalendarPromise.NewItemCalendarPromiseRepositorySQLC(queries),
		Auth:            authService,
		Representatives: representativeRepository,
		Linhas:          deliveryPromiseReservationRepo,
	}
	deliveryPromiseHandler := handler.NewDeliveryPromiseHandler(deliveryPromiseUC)
	promessaUC := &delivery_promise_uc.PromessaUseCase{Repo: deliveryPromiseReservationRepo, Items: itemRepo}
	deliveryPromiseHandler.Promessa = promessaUC

	// delivery reschedule
	deliveryRescheduleRepo := deliveryReschedule.NewDeliveryRescheduleRepositorySQLC(queries, app.db.Pool)
	createDeliveryRescheduleUC := &delivery_reschedule_uc.CreateDeliveryRescheduleUseCase{Repo: deliveryRescheduleRepo, Auth: authService}
	listDeliveryRescheduleUC := &delivery_reschedule_uc.ListDeliveryReschedulesUseCase{Repo: deliveryRescheduleRepo, Auth: authService}
	deliveryReschedulePlanningUC := &delivery_reschedule_uc.PlanningUseCase{Repo: deliveryRescheduleRepo, Auth: authService}
	deliveryRescheduleHandler := handler.NewDeliveryRescheduleHandler(createDeliveryRescheduleUC, listDeliveryRescheduleUC, deliveryReschedulePlanningUC)

	// independent demand
	// O repositório lê o atendido (saídas para a finalidade), as ordens
	// vinculadas e as vendas que consomem a demanda.
	independentDemandRepo := independentDemand.NewIndependentDemandRepositorySQLC(queries).ComDB(app.db.Pool)
	// Saida (lançamento de estoque) e OF (abertura de OF) entram mais abaixo,
	// quando os casos de uso deles existem.
	demandaUC := &independent_demand_uc.DemandaUseCase{Repo: independentDemandRepo, Acomp: independentDemandRepo, Auth: authService,
		Items: itemRepo, Previsoes: sfRepo}
	independentDemandHandler := handler.NewIndependentDemandHandler(demandaUC)

	// industrial calendar
	industrialCalendarRepo := industrialCalendar.NewIndustrialCalendarRepositorySQLC(queries)
	manageIndustrialCalendarRepoUC := &industrial_calendar_uc.ManageCalendarUseCase{Repo: industrialCalendarRepo, Auth: authService}
	industrialCalendarHandler := handler.NewIndustrialCalendarHandler(manageIndustrialCalendarRepoUC)
	projetosRepo := projectRepo.New(app.db.Pool)
	projectHandler := handler.NewProjectHandler(&project_uc.UseCase{Repo: projetosRepo, Auth: authService})

	// item calendar promise
	itemCalendarPromise := itemCalendarPromise.NewItemCalendarPromiseRepositorySQLC(queries)
	itemCalendarPromiseUC := &item_calendar_promise_uc.ManageItemCalendarPromiseUseCase{Repo: itemCalendarPromise, Auth: authService}
	itemCalendarPromiseHandler := handler.NewItemCalendarPromiseHandler(itemCalendarPromiseUC)

	// machine
	machineRepo := machine.NewMachineRepositorySQLC(queries, app.db.Pool)
	machineUC := &machine_uc.CreateMachineUseCase{Repo: machineRepo, Auth: authService}
	machineListUC := &machine_uc.ListMachinesUseCase{Repo: machineRepo, Auth: authService}
	machineGetByCodeUC := &machine_uc.GetMachineUseCase{Repo: machineRepo, Auth: authService}
	machineUpdateUC := &machine_uc.UpdateMachineUseCase{Repo: machineRepo, Auth: authService}
	machineTypeUpdateUC := &machine_uc.UpdateMachineTypeUseCase{Repo: machineRepo, Auth: authService}
	machineDeleteUC := &machine_uc.DeleteMachineUseCase{Repo: machineRepo, Auth: authService}
	machineTypeDeleteUC := &machine_uc.DeleteMachineTypeUseCase{Repo: machineRepo, Auth: authService}
	machineListByTypeUC := &machine_uc.ListMachinesByTypeUseCase{Repo: machineRepo, Auth: authService}
	//type
	machineTypeCreateUC := &machine_uc.CreateMachineTypeUseCase{Repo: machineRepo, Auth: authService}
	machineListTypesUC := &machine_uc.ListMachineTypesUseCase{Repo: machineRepo, Auth: authService}
	machineTypeGetByCodeUC := &machine_uc.GetMachineTypeUseCase{Repo: machineRepo, Auth: authService}
	//item times
	machineItemTimeUC := &machine_uc.CreateItemMachineTimeUseCase{Repo: machineRepo, ItemRepo: itemRepo, Auth: authService}
	machineListItemTimeUC := &machine_uc.ListItemMachineTimesUseCase{Repo: machineRepo, ItemRepo: itemRepo, Auth: authService}
	//machineGetItemTimeUC := &machine_uc.GetItemMachineTimeUseCase{Repo: machineRepo, Auth: authService}
	machineCalcProductionUC := &machine_uc.CalculateProductionTimeUseCase{Repo: machineRepo, ItemRepo: itemRepo, Auth: authService}
	// schedule
	scheduleUC := &machine_uc.ScheduleMachineUseCase{Repo: machineRepo, Auth: authService}
	// consumíveis (gás de corte, eletrodo, arame): autonomia e tempo de troca
	machineConsumableHandler := handler.NewMachineConsumableHandler(&machine_uc.ConsumableUseCase{Repo: machineRepo})

	machineHandler := handler.NewMachineHandler(
		machineUC,
		machineListUC,
		machineGetByCodeUC,
		machineUpdateUC,
		machineDeleteUC,
		machineListByTypeUC,
		machineTypeCreateUC,
		machineListTypesUC,
		machineTypeGetByCodeUC,
		machineTypeUpdateUC,
		machineTypeDeleteUC,
		machineItemTimeUC,
		machineListItemTimeUC,
		//machineGetItemTimeUC,
		machineCalcProductionUC,
		scheduleUC,
	)

	marginHandler := handler.NewMarginHandler(margin_uc.New(marginRepo.New(app.db.Pool)))

	// routing (manufacturing routes)
	rRepo := routingRepo.New(queries)
	routingOperationUC := routing_uc.NewOperationUseCase(rRepo, itemRepo, authService)
	routingRouteUC := routing_uc.NewRouteUseCase(rRepo, itemRepo, authService)
	routingLeadTimeUC := routing_uc.NewLeadTimeUseCase(rRepo)
	// Conferência de prontidão: o roteiro é conferido contra o que o
	// planejamento vai exigir dele (máquina apta no centro, tarifa/hora, prazo
	// de terceiro), na tela onde isso se conserta.
	routingReadinessAdapters := routingRepo.NewReadinessAdapters(app.db.Pool)
	routingReadinessUC := &routing_uc.RouteReadinessUseCase{
		Routes:     rRepo,
		Machines:   machineRepo,
		Rates:      routingReadinessAdapters,
		Centers:    routingReadinessAdapters,
		Inspection: routingReadinessAdapters,
		Auth:       authService,
	}
	routingHandler := handler.NewRoutingHandler(routingOperationUC, routingRouteUC, routingLeadTimeUC, routingReadinessUC).
		WithMateriaisEDesempenho(&routing_uc.MateriaisEDesempenhoUseCase{Repo: rRepo.(*routingRepo.RoutingRepositorySQLC)})
	thirdPartyServiceRepository := thirdPartyServiceRepo.New(app.db.Pool)
	implantacaoHandler := &handler.ImplantacaoHandler{Painel: &implantacao_uc.PainelUseCase{Repo: implantacaoRepo.New(app.db.Pool)}}
	thirdPartyUC := thirdPartyServiceUC.New(thirdPartyServiceRepository, itemRepo)
	thirdPartyServiceHandler := handler.NewThirdPartyServiceHandler(thirdPartyUC)

	// tooling with useful-life tracking (R3)
	toolRepository := toolRepo.New(queries)
	toolUC := tool_uc.New(toolRepository)
	toolHandler := handler.NewToolHandler(toolUC)

	// Ficha de Produção da Ferramenta (tool production sheet)
	toolSheetHandler := handler.NewToolSheetHandler(tool_sheet_uc.New(queries))

	// Configurador de Produto (Fase 1)
	configuratorUC := configurator_uc.New(queries).WithRestrictions(evaluateRestrictionsUC).WithItems(itemRepo)
	configuratorHandler := handler.NewConfiguratorHandler(configuratorUC)

	// Configurador embutido na Estrutura de Produto (VENT0210): sem tela própria,
	// é um botão da estrutura que abre o painel e aplica a configuração.
	structureExtrasHandler := handler.NewStructureExtrasHandler(
		&structure_uc.SimulateQuantityFormulaUseCase{},
		&structure_uc.ListStructureHistoryUseCase{Repo: itemRepoStructure, Items: itemRepo},
	)
	structureConfiguratorHandler := handler.NewStructureConfiguratorHandler(
		structure_uc.NewStructureConfiguratorUseCase(configuratorUC, queryStructureUc, authService, itemRepo))

	// Cadastro de Desenhos + Máscara de Lotes/Séries (Configurador Fase 3)
	drawingHandler := handler.NewDrawingHandler(drawing_uc.New(queries))
	lotMaskHandler := handler.NewLotMaskHandler(lot_mask_uc.New(queries, app.db.Pool, itemRepo))

	// cutting plan repo (handler wired after the stock repository is built — fase 2)
	cuttingPlanRepo := cuttingPlanRepository.New(queries, app.db.Pool)

	// quality
	qRepo := qualityRepo.New(queries)
	qualityUC := quality_uc.New(qRepo)
	// Lote de inspeção (migração 000418): recebimento, processo e final num só
	// objeto; as rotas antigas de procurement e de quality/records são
	// adaptadores sobre ele.
	metrologiaRepository := metrologiaRepo.New(app.db.Pool)
	// Pós-venda 3.1: número de série e base instalada.
	serieRepository := serieRepo.New(app.db.Pool)
	serieUC := &serie_uc.UseCase{Repo: serieRepository, Auth: authService, Items: itemRepo}
	serieHandler := handler.NewSerieHandler(serieUC)
	// Pós-venda 3.4: SLA da assistência (prazos do chamado).
	slaUC := &sla_uc.UseCase{Repo: slaRepo.New(app.db.Pool), Auth: authService}
	slaHandler := handler.NewSLAHandler(slaUC)
	// Pós-venda 3.3: ordem de serviço da assistência.
	osHandler := handler.NewOrdemServicoHandler(&ordem_servico_uc.UseCase{Repo: ordemServicoRepo.New(app.db.Pool), Auth: authService,
		SalesOrders: salesOrderRepo.NewSalesOrderRepositorySQLC(queries), Items: itemRepo, SLA: slaUC})
	metrologiaHandler := handler.NewMetrologiaHandler(&metrologia_uc.UseCase{Repo: metrologiaRepository, Auth: authService})
	loteUC := &lote_uc.UseCase{Repo: loteRepo.New(app.db.Pool), Fontes: loteRepo.NewFontes(app.db.Pool), Amostragem: amostragemRepo.New(app.db.Pool), Auth: authService,
		Metrologia: metrologiaRepository, Fonte: loteRepo.NewConsultas(app.db.Pool)}
	qualityUC.Lotes = loteUC
	loteHandler := handler.NewLoteHandler(loteUC)
	// Arquivos (desenho, 3D, instrução): disco do servidor, sem custo. Sem
	// ARQUIVOS_DIR o envio responde que não está configurado.
	arquivoRepository := arquivoRepo.New(app.db.Pool)
	arquivoUC := &arquivo_uc.UseCase{Repo: arquivoRepository, Auth: authService}
	employeeSafetyUC.Arquivos = arquivoUC
	employeePayrollUC.Arquivos = arquivoUC
	employeeHealthUC.Arquivos = arquivoUC
	loteUC.Arquivos = arquivoUC
	if app.config.ArquivosDir != "" {
		if disco, err := armazenamento.NovoDisco(app.config.ArquivosDir); err != nil {
			app.logger.Error("armazenamento de arquivos indisponível", "error", err)
		} else {
			arquivoUC.Disco = disco
			app.arquivosVarredura = armazenamento.NovaVarredura(arquivoRepository, disco, app.logger)
		}
	}
	arquivoHandler := handler.NewArquivoHandler(arquivoUC)
	qualidadeDocsHandler := handler.NewQualidadeDocsHandler(
		&certificado_uc.UseCase{Repo: certificadoRepo.New(app.db.Pool), Fontes: certificadoRepo.New(app.db.Pool), Lotes: loteRepo.New(app.db.Pool), Auth: authService},
		&documento_uc.UseCase{Repo: documentoRepo.New(app.db.Pool), Auth: authService, Arquivos: arquivoUC}).
		WithLogo(func(ctx context.Context) []byte {
			if cfg, err := fiscalRepo.NewFiscalRepositoryPG(app.db.Pool).GetFiscalConfig(ctx); err == nil && cfg != nil {
				return cfg.Logo
			}
			return nil
		})
	capaUC := &capa_uc.UseCase{Repo: capaRepo.New(app.db.Pool), Auth: authService}
	capaHandler := handler.NewCapaHandler(capaUC)
	// Pós-venda 3.5: indicadores, chamado → CAPA e recuperação junto ao fornecedor.
	// Reclamação ao fornecedor (VATC0320): o timbre da empresa é ligado abaixo, com a impressão.
	reclamacaoUC := &recuperacao_uc.UseCase{Repo: recuperacaoRepo.New(app.db.Pool), Auth: authService, CAPA: capaUC,
		Desenho: documentosExport.ReclamacaoFornecedor{}, Arquivos: arquivoUC}
	posVendaQualidadeHandler := handler.NewPosVendaQualidadeHandler(&indicadores_pv_uc.UseCase{Repo: indicadoresPVRepo.New(app.db.Pool)}, reclamacaoUC)
	qualityHandler := handler.NewQualityHandler(qualityUC)

	// standard cost
	scRepo := standardCostRepo.New(queries, app.db.Pool)
	standardCostUC := cost_uc.New(scRepo).WithRouting(rRepo).WithThirdPartyPrices(thirdPartyServiceUC.New(thirdPartyServiceRepository, itemRepo)).WithWorkCenters(machineRepo)
	standardCostHandler := handler.NewStandardCostHandler(standardCostUC)
	custoIndustrialHandler := &handler.CustoIndustrialHandler{UC: &custo_industrial_uc.UseCase{Repo: custoIndustrialRepo.New(app.db.Pool), Apurador: standardCostUC, Auth: authService}}

	// CRP
	crpRepository := crpRepo.New(queries, app.db.Pool)
	crpUC := crp_uc.New(crpRepository).WithRouting(rRepo).WithPlanCatalog(queries)
	crpHandler := handler.NewCRPHandler(crpUC)
	// maintenance repo wired after it is created (see below)

	// APS
	apsRepository := apsRepo.New(queries, app.db.Pool)
	apsUC := aps_uc.New(apsRepository).WithCalendar(industrialCalendarRepo)
	apsHandler := handler.NewAPSHandler(apsUC, fiscalRepo.NewFiscalRepositoryPG(app.db.Pool))

	// mrp_calculation
	mrpRepo := mrpCalculation.NewMRPCalculationRepositorySQLC(queries, app.db.Pool)
	// O custo-padrão usa a mesma fórmula de perdas (parâmetro 20) do MRP e da OF.
	standardCostUC.WithPerdas(mrpRepo)
	consultStructureUc.Perdas = mrpRepo // mesma fórmula de perda do custo
	supplyPort := planned.NewPlannedOrderSupplyAdapter(queries)
	mrpService := mrpservice.NewMRPService(mrpRepo, itemRepoStructure, independentDemandRepo, industrialCalendarRepo, itemRepo, supplyPort, productionPlanRepo, sfRepo, restrictionR, rRepo, itemRepoStructureQuery)
	// Cenários de simulação: o motor lê os ajustes do cenário dono do plano.
	scenarioRepo := planningscenariorepo.New(app.db.Pool)
	// A promessa de entrega usa o prazo de fabricação do MRP.
	if impl, ok := mrpService.(*mrpservice.MRPServiceImpl); ok {
		promessaUC.Prazos = impl
	}
	if impl, ok := mrpService.(*mrpservice.MRPServiceImpl); ok {
		impl.Scenarios = scenarioRepo
		// Os pedidos de venda consomem a previsão e a demanda de estoque.
		impl.Vendas = independentDemandRepo
	}
	demandaUC.Params = mrpRepo
	// Política de planejamento por item/classificação (VPLA0310): o MRP e a
	// demanda independente leem a mesma.
	politicaRepo := planningPolicyRepo.New(app.db.Pool)
	demandaUC.Politicas = politicaRepo
	if impl, ok := mrpService.(*mrpservice.MRPServiceImpl); ok {
		impl.Politicas = politicaRepo
		impl.PontosDePedido = stockRepo.NewStockRepositorySQLC(app.db.Pool)
	}
	// Depois de configurar o motor (as asserções acima precisam do tipo
	// concreto): toda chamada ao cálculo confere as unidades da estrutura antes.
	mrpService = &mrp_calculation_uc.MRPComEstruturaEmDia{MRPService: mrpService, Estruturas: recalculoDeFatores, Log: mrpRepo}
	planningPolicyHandler := handler.NewPlanningPolicyHandler(&planning_policy_uc.UseCase{Repo: politicaRepo, Params: mrpRepo, Auth: authService, Items: itemRepo})
	mrpRunUC := &mrp_calculation_uc.RunMRPCalculationUseCase{Service: mrpService, Auth: authService, Plans: productionPlanRepo}
	mrpGetProfileUC := &mrp_calculation_uc.GetItemProfileUseCase{Repo: mrpRepo, Auth: authService}
	mrpCreateConfiguredRule := &mrp_calculation_uc.ManageConfiguredItemRulesUseCase{Repo: mrpRepo, Auth: authService, Items: itemRepo}
	peggingUC := &mrp_calculation_uc.PeggingUseCase{Store: mrpRepo, Auth: authService}
	mrpListExceptionsUC := &mrp_calculation_uc.ListMRPExceptionsUseCase{Repo: mrpRepo, Auth: authService, Pegging: peggingUC}

	// planning pipeline (MRP → CRP → APS in one shot)
	planningPipelineUC := &planning_uc.RunPlanningPipelineUseCase{MRP: mrpRunUC, CRP: crpUC, APS: apsUC}

	// Execução automática do planejamento na janela noturna. O cadeado por
	// empresa vive no banco, então vários processos da API podem subir sem
	// disputar o mesmo ciclo.
	planningRunRepo := planningrunrepo.New(app.db.Pool)
	planningAutoRunUC := &planning_uc.AutoRunPlanningUseCase{
		Pipeline: planningPipelineUC, Repo: planningRunRepo, Auth: authService,
		Session: planningsched.SessaoDaEmpresa,
		AoFalhar: func(s planning_uc.AutoRunSettings, err error) {
			app.logger.Error("planejamento automático falhou", "empresa", s.EnterpriseCode, "plano", s.PlanCode, "error", err)
		},
	}
	planningHandler := handler.NewPlanningHandler(planningPipelineUC, planningAutoRunUC)
	app.planningScheduler = planningsched.NewScheduler(planningAutoRunUC, app.logger)

	//order priority
	opRepo := op.NewOrderPriorityRepositorySQLC(queries)
	opCreateUC := &order_priority_uc.CreateOrderPriorityUseCase{Repo: opRepo, Auth: authService}
	opListUC := &order_priority_uc.ListOrderPrioritiesUseCase{Repo: opRepo, Auth: authService}
	opFindUC := &order_priority_uc.FindPriorityByValueUseCase{Repo: opRepo, Auth: authService}
	opHandler := handler.NewOrderPriorityHandler(opCreateUC, opListUC, opFindUC)

	// overhead allocation
	overRepo := over.NewOverheadAllocationRepositorySQLC(queries)
	overCreateUC := &overhead_allocation_uc.CreateOverheadAllocationUseCase{Repo: overRepo, Auth: authService}
	overListUC := &overhead_allocation_uc.ListOverheadAllocationsUseCase{Repo: overRepo, Auth: authService}
	overHandler := handler.NewOverheadAllocationHandler(overCreateUC, overListUC)

	// planned order
	plannedRepo := planned.NewPlannedOrderRepositorySQLC(queries)
	plannedCreateUC := &planned_order_uc.CreatePlannedOrderUseCase{Repo: plannedRepo, Auth: authService}
	plannedListUC := &planned_order_uc.ListPlannedOrdersUseCase{Repo: plannedRepo, Auth: authService}
	plannedFirmUC := &planned_order_uc.FirmPlannedOrderUseCase{Perdas: mrpRepo, Repo: plannedRepo, Auth: authService, Params: planningParamsRepo, Items: itemRepo,
		Centros: independentDemandRepo}
	plannedHandler := handler.NewPlannedOrderHandler(plannedCreateUC, plannedListUC, plannedFirmUC)

	// Firmer=plannedFirmUC: accepting an MRP suggestion also fires the firm step,
	// generating the OF (production) / service requisition — one-step conversion.
	mrpFirmarSugestaoUC := &mrp_uc.FirmarSugestaoMRPUseCase{MRPRepo: mrpRepo, PlannedRepo: plannedRepo, Auth: authService, Firmer: plannedFirmUC,
		Demandas: independentDemandRepo}
	mrpRunUC.AutoReleaser = mrpFirmarSugestaoUC
	peggingHandler := handler.NewPeggingHandler(peggingUC)
	mrpHandler := handler.NewMRPCalculationHandler(mrpRunUC, mrpGetProfileUC, mrpCreateConfiguredRule, mrpListExceptionsUC, mrpFirmarSugestaoUC)
	mrpReportUC := &mrp_report_uc.UseCase{Reader: mrpReportRepo.New(app.db.Pool), Auth: authService}
	mrpReportHandler := handler.NewMRPReportHandler(mrpReportUC)
	scenarioHandler := handler.NewScenarioHandler(&planning_uc.ScenarioUseCase{
		Repo: scenarioRepo, MRP: mrpService, CRP: crpUC, Coverage: mrpReportUC, Results: mrpRepo,
		Pegging: peggingUC,
		Lock:    planningRunRepo, Plans: scenarioRepo, Auth: authService,
		Politicas: politicaRepo,
	})

	// production order
	prodOrderRepo := productionOrderRepo.NewProductionOrderRepositoryPGX(app.db.Pool)
	// Firming a PRODUCTION planned order auto-creates its OF.
	plannedFirmUC.ProdOrderRepo = prodOrderRepo
	plannedFirmUC.ServiceLinker = prodOrderRepo
	plannedFirmUC.ReleaseValidator = prodOrderRepo
	prodOrderCreateUC := &productionOrderUc.CreateProductionOrderUseCase{Perdas: mrpRepo, Repo: prodOrderRepo, Auth: authService, Items: itemRepo, Employees: employeeRepo, Projetos: projetosRepo}
	prodOrderCreateUC.Structure = itemRepoStructure
	// Item sob controle de versão da estrutura só gera OF com MBOM aprovada.
	bomVersionGate := bomHeaderRepo.New(queries, app.db.Pool).(productionOrderUc.VersaoDaEstrutura)
	prodOrderCreateUC.BomVersions = bomVersionGate
	plannedFirmUC.BomVersions = bomVersionGate
	prodOrderCreateUC.MaskVars = itemRepoStructureQuery
	// A OF copia a estrutura na unidade de estoque atual (OF manual antes do MRP).
	prodOrderCreateUC.Fatores = recalculoDeFatores
	// OF aberta sem lista de materiais (carga antiga) ganha a da estrutura, uma vez, ao subir.
	app.materiaisOFRotina = materiaisof.NewRotina(prodOrderRepo, &productionOrderUc.CompletarMateriaisDaOFUseCase{Montador: prodOrderCreateUC, Repo: prodOrderRepo}, app.logger)
	prodOrderGetByCodeUC := &productionOrderUc.GetProductionOrderUseCase{Repo: prodOrderRepo, Auth: authService}
	prodOrderListUC := &productionOrderUc.ListProductionOrdersUseCase{Repo: prodOrderRepo, Auth: authService}
	// Documentos controlados da OF: congelados na liberação, ciência antes da
	// etapa e atualização de revisão pelo PCP.
	ofDocumentoUC := &of_documento_uc.UseCase{Repo: ofDocumentoRepo.New(app.db.Pool), Auth: authService, Arquivos: arquivoUC}
	ofDocumentoHandler := handler.NewOFDocumentoHandler(ofDocumentoUC)
	prodOrderStartUC := &productionOrderUc.StartProductionOrderUseCase{Repo: prodOrderRepo, Auth: authService, Documentos: ofDocumentoUC}
	prodOrderAddAppointmentUC := &productionOrderUc.AddAppointmentUseCase{Repo: prodOrderRepo, Auth: authService, Employees: employeeRepo,
		Equipe: shopFloorUC, Pessoas: employee.NewShopFloor(app.db.Pool)}
	prodOrderAddConsumptionUC := &productionOrderUc.AddConsumptionUseCase{Repo: prodOrderRepo, Auth: authService}
	prodOrderCompleteUC := &productionOrderUc.CompleteProductionOrderUseCase{Perdas: mrpRepo, Repo: prodOrderRepo, Auth: authService}
	prodOrderCloseUC := &productionOrderUc.CloseProductionOrderUseCase{Repo: prodOrderRepo, Auth: authService}
	prodOrderCancelUC := &productionOrderUc.CancelProductionOrderUseCase{Repo: prodOrderRepo, Auth: authService}
	prodOrderGetAppointmentsUC := &productionOrderUc.GetAppointmentsUseCase{Repo: prodOrderRepo, Auth: authService}
	prodOrderGetConsumptionsUC := &productionOrderUc.GetConsumptionsUseCase{Repo: prodOrderRepo, Auth: authService}
	// Custo real da OF: apuração (material a custo médio + conversão por horas
	// apontadas × custo/hora do CT) e consulta. Fechar a OF apura automaticamente.
	prodOrderSettleCostUC := &productionOrderUc.SettleProductionCostUseCase{Repo: prodOrderRepo, Auth: authService, StdCostRepo: scRepo}
	prodOrderGetCostUC := &productionOrderUc.GetProductionCostUseCase{Repo: prodOrderRepo, Auth: authService}
	prodOrderCloseUC.SettleUC = prodOrderSettleCostUC
	// Custo real sempre em dia: cada movimento da OF reapura (sem botão).
	prodOrderAddAppointmentUC.CustoAutomatico = prodOrderSettleCostUC
	// OF antiga (ou de carga direta) que se moveu sem custo: apura uma vez, ao subir.
	app.custoOFRotina = custoof.NewRotina(prodOrderRepo, prodOrderSettleCostUC, app.logger)
	prodOrderAddConsumptionUC.CustoAutomatico = prodOrderSettleCostUC
	prodOrderCompleteUC.CustoAutomatico = prodOrderSettleCostUC
	// Scrap return (sucata valorizada). StockRepo is wired below once available.
	prodOrderReturnScrapUC := &productionOrderUc.ReturnScrapUseCase{Repo: prodOrderRepo, Auth: authService}
	orderOpsUC := &productionOrderUc.OrderOperationsUseCase{Q: queries, MachinePlanning: mrpRepo, Auth: authService, Routing: rRepo, Lotes: loteUC, CustoAutomatico: prodOrderSettleCostUC, Documentos: ofDocumentoUC,
		Equipe: shopFloorUC,
		Pessoas: func(q *sqlc.Queries) productionOrderUc.LaborRecorder {
			return employee.NewShopFloor(q.Executor())
		},
		WithinTransaction: func(ctx context.Context, fn func(*sqlc.Queries) error) error {
			tx, err := app.db.Pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx)
			if err := fn(queries.WithTx(tx)); err != nil {
				return err
			}
			return tx.Commit(ctx)
		},
	}
	prodOrderCreateUC.Routing = rRepo
	prodOrderCreateUC.OrderOps = orderOpsUC
	demandaUC.OF = prodOrderCreateUC
	prodOrderCreateUC.CreateAtomically = func(ctx context.Context, order *productionentity.ProductionOrder, materials []*productionentity.ProductionOrderMaterial, routeID int64) (*productionentity.ProductionOrder, error) {
		return prodOrderRepo.CreateWithMaterialsAndCallback(ctx, order, materials, func(ctx context.Context, tx pgx.Tx, created *productionentity.ProductionOrder) error {
			inner := *orderOpsUC
			inner.Q = queries.WithTx(tx)
			inner.Routing = routingRepo.New(inner.Q)
			inner.WithinTransaction = nil
			inner.MachinePlanning = mrpCalculation.NewMRPCalculationRepositorySQLC(queries.WithTx(tx), tx)
			_, err := inner.ExplodeRoute(ctx, created.ID, routeID)
			return err
		})
	}
	plannedFirmUC.CreateAtomically = prodOrderCreateUC.CreateAtomically
	plannedFirmUC.Routing = rRepo
	plannedFirmUC.OrderOps = orderOpsUC
	plannedFirmUC.Structure = itemRepoStructure
	prodOrderOperationalUC := &productionOrderUc.OperationalConsultationUseCase{Repo: prodOrderRepo, Auth: authService}
	prodOrderMaterialControlUC := &productionOrderUc.ProductionMaterialControlUseCase{Repo: prodOrderRepo, Auth: authService, Items: itemRepo}
	prodOrderMaintainUC := &productionOrderUc.MaintainProductionOrderUseCase{Repo: prodOrderRepo, Auth: authService}
	prodOrderDeliveryCandidatesUC := &productionOrderUc.ListDeliveryCandidatesUseCase{Reader: prodOrderRepo, Auth: authService}
	prodOrderScannerUC := &productionOrderUc.ProductionScannerUseCase{Repo: prodOrderRepo, Auth: authService, CustoAutomatico: prodOrderSettleCostUC, Equipe: shopFloorUC}
	prodOrderHandler := handler.NewProductionOrderHandler(
		prodOrderCreateUC, prodOrderGetByCodeUC, prodOrderListUC,
		prodOrderStartUC, prodOrderAddAppointmentUC, prodOrderAddConsumptionUC,
		prodOrderCompleteUC, prodOrderCloseUC, prodOrderCancelUC,
		prodOrderGetAppointmentsUC, prodOrderGetConsumptionsUC,
	).WithOrderOps(orderOpsUC).WithScanner(prodOrderScannerUC).WithOperational(prodOrderOperationalUC).WithMaterialControl(prodOrderMaterialControlUC).WithMaintenance(prodOrderMaintainUC).WithDeliveryCandidates(prodOrderDeliveryCandidatesUC).WithCost(prodOrderSettleCostUC, prodOrderGetCostUC).WithScrap(prodOrderReturnScrapUC).
		WithOrigin(&productionOrderUc.DefinirOrigemDaOFUseCase{Repo: prodOrderRepo, Auth: authService, Projetos: projetosRepo})
	// Iniciar OF sem etapas aplica o roteiro vigente (OF antiga).
	prodOrderStartUC.Etapas = orderOpsUC

	// supplier (created before purchase order so it can provide purchasing defaults)
	suppRepo := supplierRepo.New(queries, app.db.Pool)
	supplierUC := supplier_uc.NewSupplierUseCase(suppRepo, authService).WithReceita(cnpjProvider)
	supplierUC.TransportadoraAtiva = func(ctx context.Context, supplierCode int64) (bool, error) {
		t, err := shippingCarrierRepo.New(app.db.Pool).ObterPorFornecedor(ctx, supplierCode)
		if err != nil {
			if _, naoTem := errorsuc.AsNotFound(err); naoTem {
				return false, nil
			}
			return false, err
		}
		return t.IsActive, nil
	}
	if p, ok := suppRepo.(interface {
		PendenciasParaInativar(context.Context, int64) ([]string, []string, error)
	}); ok {
		supplierUC.PendenciasParaInativar = p.PendenciasParaInativar
	}
	supplierUC.Arquivos = arquivoUC
	// A OS de terceiro não é liberada para fornecedor bloqueado para compras.
	thirdPartyUC.SupplierDefaults = supplierUC
	supplierHandler := handler.NewSupplierHandler(supplierUC)

	// fiscal classifications (Cadastro de Classificações Fiscais)
	fiscalClassUC := fiscal_classification_uc.NewFiscalClassificationUseCase(fiscalClassRepo.New(queries, app.db.Pool), authService)
	if tabela, ok := fiscalRepo.NewFiscalRepositoryPG(app.db.Pool).(fiscal_classification_uc.TabelaIPI); ok {
		fiscalClassUC.TabelaNCM = tabela
	}
	reformaRepo := fiscalRepo.NewReformaPG(app.db.Pool)
	reformaTributariaUC := &fiscalUC.ReformaTributariaUseCase{Repo: reformaRepo, Auth: authService}
	fiscalClassUC.ClassTrib = reformaTributariaUC
	fiscalClassHandler := handler.NewFiscalClassificationHandler(fiscalClassUC)

	// entry operation types + state groups (Cadastro de Tipos de Operação de Entrada)
	entryOperationUC := entry_operation_uc.NewEntryOperationUseCase(entryOperationRepo.New(queries, app.db.Pool)).
		ComCFOPs(fiscalParamsRepo.NewFiscalParamsRepository(queries, app.db.Pool))
	entryOperationHandler := handler.NewEntryOperationHandler(entryOperationUC)

	itemConversionHandler := handler.NewItemConversionHandler(itemConversionUC)
	unitOfMeasureUC := unit_of_measure_uc.New(unitOfMeasureRepo.New(app.db.Pool), authService)
	unitOfMeasureUC.Estruturas = recalculoDeFatores
	unitOfMeasureHandler := handler.NewUnitOfMeasureHandler(unitOfMeasureUC)

	// purchase price tables (Tabela de Preço de Compra)
	purchasePriceUC := purchase_price_uc.NewPurchasePriceUseCase(purchasePriceRepo.New(queries, app.db.Pool), authService, itemRepo)
	// O vínculo fornecedor×empresa guarda o id da tabela; o pedido usa o código.
	supplierUC.TabelasDeCompra = purchasePriceUC
	purchasePriceUC.Unidades = unitOfMeasureRepo.NewCatalogo(app.db.Pool)
	purchasePriceHandler := handler.NewPurchasePriceHandler(purchasePriceUC)

	// preferred supplier per item (Fornecedor preferencial / Descrição por fornecedor)
	itemSupplierUC := item_supplier_uc.NewItemSupplierUseCase(itemSupplierRepo.New(queries, app.db.Pool), authService)
	itemSupplierUC.UsarArquivos(arquivoUC)
	itemSupplierHandler := handler.NewItemSupplierHandler(itemSupplierUC)

	purchaseToleranceUC := &purchase_tolerance_uc.UseCase{Repo: purchaseToleranceRepo.New(app.db.Pool), Auth: authService}
	purchaseToleranceHandler := handler.NewPurchaseToleranceHandler(purchaseToleranceUC)

	// item activation readiness (cross-validation BOM/routing/supplier/UOM)
	itemActivationUC := &item_uc.ValidateItemActivationUseCase{
		ItemRepo:      itemRepo,
		StructureRepo: itemRepoStructure,
		RoutingRepo:   rRepo,
		Suppliers:     itemSupplierUC,
		Conversions:   itemConversionRepo.New(queries, app.db.Pool),
		Auth:          authService,
		Fatores:       recalculoDeFatores,
		// Mesma conferência de unidade de compra da governança do item.
		UnidadesDeCompra: itemGovernancaRepo.New(app.db.Pool),
	}
	itemActivationHandler := handler.NewItemActivationHandler(itemActivationUC)

	// stock repository is shared by purchase receiving, production, cutting and stock APIs.
	stockRepository := stockRepo.NewStockRepositorySQLC(app.db.Pool)
	procurementRepository := procurementRepo.New(app.db.Pool)
	procurementUC := &procurement_uc.UseCase{
		Repo:           procurementRepository,
		StockRepo:      stockRepository,
		Auth:           authService,
		Transferencias: stockRepository,
		Lotes:          loteUC,
	}
	iqfRepository := procurementRepo.NewIQF(app.db.Pool)
	iqfUC := &procurement_uc.IQFUseCase{Repo: iqfRepository, Auth: authService}
	// A classe do IQF vale nas compras (aviso, autorização, bloqueio da D).
	supplierUC.ClasseIQF = iqfUC
	procurementUC.IQF = iqfUC
	app.iqfFotoScheduler = iqffoto.NewScheduler(iqfRepository, procurementUC, app.logger)
	iqfHandler := handler.NewIQFHandler(iqfUC, fiscalRepo.NewFiscalRepositoryPG(app.db.Pool))
	procurementHandler := handler.NewProcurementHandler(procurementUC)

	// purchase order
	poRepo := purchaseOrderRepo.NewPurchaseOrderRepositorySQLC(app.db.Pool)
	// O fornecedor escolhido pelo MRP sobrevive ao recálculo do plano.
	mrpFirmarSugestaoUC.Fornecedores = poRepo
	// Preço da linha de pedido que aponta para um contrato de fornecedor (VCON0200).
	precoDeContrato, _ := procurementRepository.(purchase_order_uc.PrecoDeContrato)
	poApproveUC := &purchase_order_uc.ApprovePurchaseOrderUseCase{Repo: poRepo, Auth: authService, Policy: procurementUC, SupplierDefaults: supplierUC}
	// Unidade interna: toda linha de pedido guarda quantidade e preço na unidade
	// de estoque do cadastro (e recusa unidade de compra sem conversão).
	poUnidade := &purchase_order_uc.UnidadeInterna{Unidades: poRepo, Conversor: itemConversionUC, Catalogo: unitOfMeasureRepo.NewCatalogo(app.db.Pool)}
	poGeracao := &purchase_order_uc.Geracao{Repo: poRepo, Almoxarifados: poRepo, Aprovacao: poApproveUC, Unidade: poUnidade}
	poCreateUC := &purchase_order_uc.CreatePurchaseOrderUseCase{Repo: poRepo, Auth: authService, SupplierDefaults: supplierUC, Almoxarifados: poRepo, Unidade: poUnidade, Contratos: precoDeContrato}
	// O saldo da requisição volta quando o pedido é cancelado ou a linha sai do
	// pedido em digitação (o repositório é o mesmo da requisição, sem estado).
	poCancelUC := &purchase_order_uc.CancelPurchaseOrderUseCase{Repo: poRepo, Auth: authService}
	purchaseOrderHandler := handler.NewPurchaseOrderHandler(
		poCreateUC,
		&purchase_order_uc.UpdatePurchaseOrderUseCase{Repo: poRepo, Auth: authService, SupplierDefaults: supplierUC},
		&purchase_order_uc.GetPurchaseOrderUseCase{Repo: poRepo, Auth: authService},
		&purchase_order_uc.ListPurchaseOrdersUseCase{Repo: poRepo, Auth: authService},
		&purchase_order_uc.ListPurchaseOrdersBySupplierUseCase{Repo: poRepo, Auth: authService},
		&purchase_order_uc.ListPurchaseOrdersByStatusUseCase{Repo: poRepo, Auth: authService},
		poCancelUC,
		// Inspection gate wires FINS0212: material with an active inspection route is
		// received into the inspection warehouse and an inspection order is opened.
		&purchase_order_uc.ReceivePurchaseOrderUseCase{SupplierDefaults: supplierUC, Regras: poRepo, Repo: poRepo, StockRepo: stockRepository, Auth: authService, Inspection: loteUC, Tolerances: purchaseToleranceUC, Unidade: poUnidade,
			Transacao: func(ctx context.Context, fn func(purchase_order_uc.RecebimentoRepos) error) error {
				tx, err := app.db.Pool.Begin(ctx)
				if err != nil {
					return err
				}
				defer tx.Rollback(ctx)
				if err := fn(purchase_order_uc.RecebimentoRepos{
					Pedidos: purchaseOrderRepo.NewPurchaseOrderRepositoryTx(tx),
					Estoque: stockRepo.NewStockRepositoryTx(tx),
				}); err != nil {
					return err
				}
				return tx.Commit(ctx)
			}},
		// Alçada de valores: procurementUC resolves the approval limit rule.
		poApproveUC,
		&purchase_order_uc.ConsultPurchaseOrdersUseCase{Reader: poRepo, Auth: authService},
	)

	// purchase order item with cross-module resolution (price table / UOM / IPI).
	// Providers are wired after their use cases are created below.
	poAddItemUC := &purchase_order_uc.AddPurchaseOrderItemUseCase{
		Repo:           poRepo,
		Auth:           authService,
		PriceProvider:  purchasePriceUC,
		UOMConverter:   itemConversionUC,
		FiscalClass:    fiscalClassUC,
		Classificacoes: poRepo,
		Almoxarifados:  poRepo,
		Unidade:        poUnidade,
		Contratos:      precoDeContrato,
	}
	purchaseOrderItemHandler := handler.NewPurchaseOrderItemHandler(
		poAddItemUC,
		&purchase_order_uc.UpdatePurchaseOrderItemUseCase{Repo: poRepo, Auth: authService},
		&purchase_order_uc.CancelPurchaseOrderItemUseCase{Repo: poRepo, Auth: authService},
	)

	// MRP purchase suggestions (PURCHASE planned orders → purchase order)
	purchaseSuggestionHandler := handler.NewPurchaseSuggestionHandler(
		&purchase_order_uc.ListPurchaseSuggestionsUseCase{Planned: plannedRepo, Auth: authService, Sugeridos: poRepo},
		&purchase_order_uc.ApprovePurchaseSuggestionUseCase{Planned: plannedRepo, Repo: poRepo, Auth: authService, SupplierDefaults: supplierUC, Almoxarifados: poRepo, Aprovacao: poApproveUC, Unidade: poUnidade, Sugeridos: poRepo, Condicoes: poRepo},
		&purchase_order_uc.RejectPurchaseSuggestionUseCase{Planned: plannedRepo, Auth: authService},
	)

	// purchase requisitions + generation of purchase orders from requisitions
	purchaseReqRepository := purchaseReqRepo.New(queries, app.db.Pool)
	// Wire the subcontracting hook: firming a production order raises a service
	// requisition for its external operations (R4).
	plannedFirmUC.ReqRepo = purchaseReqRepository
	plannedFirmUC.AprovacoesDoCentro = costCenterGestaoRepo
	plannedFirmUC.ExternalOps = rRepo
	plannedFirmUC.UnidadesDeServico = poRepo
	plannedFirmUC.ServiceOrders = thirdPartyServiceRepository
	wireAtomicPlannedRelease(app.db.Pool, queries, plannedFirmUC, orderOpsUC)
	purchaseRequisitionHandler := handler.NewPurchaseRequisitionHandler(
		purchase_requisition_uc.NewPurchaseRequisitionUseCase(purchaseReqRepository, authService).ComAprovacoesDoCentro(costCenterGestaoRepo).ComCatalogoDeUnidades(unitOfMeasureRepo.NewCatalogo(app.db.Pool)).ComFontes(itemSupplierUC),
		&purchase_requisition_uc.GeneratePurchaseOrdersUseCase{
			Aprovacoes:       costCenterGestaoRepo,
			Geracao:          poGeracao,
			Reqs:             purchaseReqRepository,
			POs:              poRepo,
			Auth:             authService,
			Preferred:        itemSupplierUC,
			SupplierDefaults: supplierUC,
			PriceProvider:    purchasePriceUC,
			ServiceLinker:    prodOrderRepo,
		},
	)

	// purchase quotations (liberação p/ cotação → preços → seleção → pedidos)
	purchaseQuotationRepository := purchaseQuotationRepo.New(queries, app.db.Pool)
	purchaseQuotationUC := purchase_quotation_uc.NewPurchaseQuotationUseCase(purchaseQuotationRepository, purchaseReqRepository, plannedRepo, authService)
	purchaseQuotationUC.SupplierDefaults = supplierUC // não convida fornecedor bloqueado para compras
	purchaseQuotationHandler := handler.NewPurchaseQuotationHandler(
		purchaseQuotationUC,
		&purchase_quotation_uc.GenerateOrdersFromQuotationUseCase{
			Geracao:          poGeracao,
			Quotations:       purchaseQuotationRepository,
			Reqs:             purchaseReqRepository,
			Planejadas:       plannedRepo,
			POs:              poRepo,
			Auth:             authService,
			SupplierDefaults: supplierUC,
		},
	)

	// sales order
	soRepo := salesOrderRepo.NewSalesOrderRepositorySQLC(queries)
	// Captured so the automatic credit check and stock reservation (ATP) can be
	// attached once the customer/financial/stock repositories are available below.
	changeStatusSalesOrderUC := &sales_order_uc.ChangeStatusSalesOrderUseCase{Repo: soRepo, Auth: authService}
	cancelSalesOrderItemUC := &sales_order_uc.CancelSalesOrderItemUseCase{Repo: soRepo, Auth: authService}
	cancelSalesOrderUC := &sales_order_uc.CancelSalesOrderUseCase{Repo: soRepo, Auth: authService, Titulos: financialRepo.NewFinancialRepositoryPG(app.db.Pool).(sales_order_uc.RecebiveisDoPedido)}
	// Motor de aprovação: os módulos pedem aprovação e os efetivadores de cada
	// tipo são ligados mais abaixo, quando os repositórios existem.
	aprovacaoUC := &aprovacao_uc.UseCase{Repo: aprovacaoRepo.New(app.db.Pool), Auth: authService}
	amostragemUC := &amostragem_uc.UseCase{Repo: amostragemRepo.New(app.db.Pool), Auth: authService}
	amostragemHandler := handler.NewAmostragemHandler(amostragemUC)
	aprovacaoHandler := handler.NewAprovacaoHandler(aprovacaoUC)
	changeStatusSalesOrderUC.Aprovacoes = aprovacaoUC
	unblockSalesOrderUC := &sales_order_uc.UnblockSalesOrderUseCase{Repo: soRepo, Auth: authService, Aprovacoes: aprovacaoUC}
	createSalesOrderUC := &sales_order_uc.CreateSalesOrderUseCase{Repo: soRepo, Auth: authService, Representatives: representativeRepository}
	updateSalesOrderUC := &sales_order_uc.UpdateSalesOrderUseCase{Repo: soRepo, Auth: authService, Representatives: representativeRepository}
	createSalesOrderItemUC := &sales_order_uc.CreateSalesOrderItemUseCase{Repo: soRepo, Auth: authService, Items: itemRepo, Unidades: unitOfMeasureRepo.NewCatalogo(app.db.Pool)}
	repetirPedidoUC := &sales_order_uc.RepetirPedidoUseCase{Pedido: createSalesOrderUC, Linha: createSalesOrderItemUC}
	repetirPedidoHandler := &handler.RepetirPedidoHandler{UC: repetirPedidoUC}
	// Portal do Cliente, fase 0 (.ai/tasks/portal-do-cliente.md).
	portalHandler := &handler.PortalHandler{UC: &portal_uc.UseCase{Repo: portalRepo.New(app.db.Pool), Auth: authService, Repetir: repetirPedidoUC, BaseURL: app.config.PortalBaseURL, Empresa: app.config.PortalEmpresa}}
	updateSalesOrderItemUC := &sales_order_uc.UpdateSalesOrderItemUseCase{Repo: soRepo, Auth: authService, Items: itemRepo}
	salesOrderHandler := handler.NewSalesOrderHandler(
		createSalesOrderUC,
		updateSalesOrderUC,
		&sales_order_uc.GetSalesOrderUseCase{Repo: soRepo, Auth: authService},
		&sales_order_uc.ListSalesOrdersUseCase{Repo: soRepo, Auth: authService},
		&sales_order_uc.ListSalesOrdersByCustomerUseCase{Repo: soRepo, Auth: authService},
		&sales_order_uc.ListSalesOrdersByStatusUseCase{Repo: soRepo, Auth: authService},
		cancelSalesOrderUC,
		&sales_order_uc.BlockSalesOrderUseCase{Repo: soRepo, Auth: authService},
		unblockSalesOrderUC,
		changeStatusSalesOrderUC,
		&sales_order_uc.ListSalesOrdersAdvancedUseCase{Repo: soRepo, Auth: authService},
		&sales_order_uc.SalesOrderReportUseCase{Repo: soRepo, Auth: authService},
		&sales_order_uc.AnalyzeSalesOrderUseCase{Repo: soRepo, Auth: authService},
		&sales_order_uc.ReleaseSalesOrderUseCase{Repo: soRepo, Auth: authService},
		&sales_order_uc.AttendSalesOrderUseCase{Repo: soRepo, Auth: authService},
		&sales_order_uc.ConferSalesOrderUseCase{Repo: soRepo, Auth: authService},
		&sales_order_uc.SaveSalesOrderDelayReasonUseCase{Repo: soRepo, Auth: authService},
		createSalesOrderItemUC,
		updateSalesOrderItemUC,
		&sales_order_uc.ListSalesOrderItemsUseCase{Repo: soRepo, Auth: authService},
		cancelSalesOrderItemUC,
	)
	// Cadastro de transportadora: o perfil de transporte do fornecedor (RNTRC,
	// modal, tabela de frete, frota, regiões) e a cotação comparativa de frete.
	shippingCarrierHandler := handler.NewShippingCarrierHandler(&shipping_carrier_uc.UseCase{Repo: shippingCarrierRepo.New(app.db.Pool)})

	// Beneficiamento: material do cliente em poder da empresa. O razão é separado
	// do estoque próprio de propósito — ver a migration 000370.
	// O repositório fiscal entra como emissor da nota: é ele quem numera e grava a
	// saída. A interface EscritorDeNota é estreita de propósito — o beneficiamento
	// não depende do módulo fiscal inteiro.
	customerMaterialUC := &customer_material_uc.UseCase{
		Repo:  customerMaterialRepo.New(app.db.Pool),
		Notas: fiscalRepo.NewFiscalRepositoryPG(app.db.Pool),
		// Resolve o destinatário pelo mesmo caminho da nota de venda, para o mesmo
		// cliente não sair com endereço diferente em cada tipo de nota.
		Clientes: &fiscalUC.ResolvedorDeDestinatario{Customers: customerRepo.New(queries, app.db.Pool)},
		// Pedido de beneficiamento = pedido de venda: confere a remessa e traz o
		// serviço para a nota.
		Pedidos: customerMaterialRepo.NewPedidos(app.db.Pool),
	}
	customerMaterialHandler := handler.NewCustomerMaterialHandler(customerMaterialUC)

	// Rateio de comissão: o pedido e o orçamento usam as mesmas regras, então o
	// mesmo caso de uso atende os dois — o documento vem da rota.
	salesCommissionHandler := handler.NewSalesCommissionHandler(&sales_commission_uc.UseCase{Repo: salesCommissionRepo.New(app.db.Pool)})
	salesQuotationRepository := salesQuotationRepo.New(app.db.Pool)
	custRepo := customerRepo.New(queries, app.db.Pool)
	createSalesOrderUC.Customers, updateSalesOrderUC.Customers = custRepo, custRepo
	salesQuotationUC := &sales_quotation_uc.UseCase{Repo: salesQuotationRepository, Auth: authService, Customers: custRepo, Divisions: sdRepo, Items: itemRepo, Representatives: representativeRepository, Aprovacoes: aprovacaoUC, Unidades: unitOfMeasureRepo.NewCatalogo(app.db.Pool)}
	aprovacaoUC.Registrar(aprovacao.OrcamentoPoliticaComercial, &sales_quotation_uc.LiberacaoDeOrcamento{Repo: salesQuotationRepository})
	salesQuotationConvertUC := &sales_quotation_uc.ConvertUseCase{Quotes: salesQuotationUC, UOW: salesQuotationRepo.NewConversionUnitOfWork(app.db.Pool), Confirmar: changeStatusSalesOrderUC}
	salesQuotationHandler := handler.NewSalesQuotationHandler(
		salesQuotationUC,
		salesQuotationConvertUC,
	)
	representativeHandler := handler.NewRepresentativeHandler(&representative_uc.UseCase{Repo: representativeRepository, Auth: authService})

	salesGoalRepository := salesGoalRepo.New(app.db.Pool)
	salesGoalHandler := handler.NewSalesGoalHandler(&sales_goal_uc.UseCase{Repo: salesGoalRepository, Auth: authService, Representatives: representativeRepository})

	technicalAssistanceRepository := technicalAssistanceRepo.New(app.db.Pool)
	technicalAssistanceHandler := handler.NewTechnicalAssistanceHandler(&technical_assistance_uc.UseCase{
		Repo:             technicalAssistanceRepository,
		RMAs:             technicalAssistanceRepository,
		SalesOrders:      soRepo,
		ProductionOrders: prodOrderRepo,
		Items:            itemRepo,
		Auth:             authService,
		Garantia:         serieUC,
		SLA:              slaUC,
	})
	consumerServiceRepository := consumerServiceRepo.New(app.db.Pool)
	consumerServiceHandler := handler.NewConsumerServiceHandler(&consumer_service_uc.UseCase{
		Repo: consumerServiceRepository,
		Auth: authService,
	})
	recurringSalesRepository := recurringSalesRepo.New(app.db.Pool)
	recurringSalesHandler := handler.NewRecurringSalesHandler(&recurring_sales_uc.UseCase{
		Repo:            recurringSalesRepository,
		Auth:            authService,
		SalesOrders:     createSalesOrderUC,
		SalesOrderItems: createSalesOrderItemUC,
		Representatives: representativeRepository,
		PedidosGerados:  soRepo,
	})
	commercialCommissionHandler := handler.NewCommercialCommissionHandler(&commercial_commission_uc.UseCase{
		Repo: commercialCommissionRepo.New(app.db.Pool), Auth: authService,
	})

	// cutting plan (plano de corte — fase 1: 1D; fase 2: firmar/baixa + retalhos)
	cuttingPlanUC := cutting_plan_uc.NewCuttingPlanUseCase(cuttingPlanRepo, stockRepository, itemRepo)
	// Optional external true-shape nesting engine (DeepNest/ProNest-style service).
	// When NESTING_SERVICE_URL is set it overrides the native bounding-box provider.
	if nestingURL := strings.TrimSpace(os.Getenv("NESTING_SERVICE_URL")); nestingURL != "" {
		cuttingPlanUC = cuttingPlanUC.WithTrueShapeProvider(nesting.NewHTTPProvider(nestingURL))
	}
	// Machine scheduling for cut plans (fase de complementos).
	cuttingPlanUC = cuttingPlanUC.WithMachineRepo(machineRepo)
	// Auto-generate cutting demand from production/planned orders (fase 5).
	cuttingDemandUC := cutting_plan_uc.NewDemandUseCase(cuttingPlanRepo, itemRepo, itemRepoStructureQuery, prodOrderRepo, plannedRepo)
	cuttingPlanHandler := handler.NewCuttingPlanHandler(cuttingPlanUC, cuttingDemandUC)

	// Production consumption/completion post stock movements automatically.
	prodOrderAddConsumptionUC.StockRepo = stockRepository
	prodOrderAddConsumptionUC.Transacao = func(ctx context.Context, fn func(productionOrderUc.ApontamentoRepos) error) error {
		tx, err := app.db.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if err := fn(productionOrderUc.ApontamentoRepos{
			Ordens:  productionOrderRepo.NewProductionOrderRepositoryPGX(tx),
			Estoque: stockRepo.NewStockRepositoryTx(tx),
		}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	prodOrderCompleteUC.StockRepo = stockRepository
	prodOrderOperationalUC.Stock = stockRepository
	mrpGetProfileUC.Stock = stockRepository
	prodOrderCompleteUC.Structure = itemRepoStructure // recebe co-produtos/sucata no fecho da OF
	// Scrap return posts a valued IN movement of the scrap by-product.
	prodOrderReturnScrapUC.StockRepo = stockRepository
	prodOrderReturnScrapUC.CustoAutomatico = prodOrderSettleCostUC
	// Apontamento baixa os materiais automáticos da OF (lista da OF).
	prodOrderAddAppointmentUC.StockRepo = stockRepository
	prodOrderAddAppointmentUC.Transacao = func(ctx context.Context, fn func(productionOrderUc.ApontamentoRepos) error) error {
		tx, err := app.db.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if err := fn(productionOrderUc.ApontamentoRepos{
			Ordens:  productionOrderRepo.NewProductionOrderRepositoryPGX(tx),
			Estoque: stockRepo.NewStockRepositoryTx(tx),
			Pessoas: employee.NewShopFloor(tx),
		}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	estoqueHandler := &handler.EstoqueHandler{UC: &estoque_uc.UseCase{
		Ops: stockRepository, Auth: authService,
		Compras:    purchase_requisition_uc.NewPurchaseRequisitionUseCase(purchaseReqRepository, authService).ComAprovacoesDoCentro(costCenterGestaoRepo).ComCatalogoDeUnidades(unitOfMeasureRepo.NewCatalogo(app.db.Pool)).ComFontes(itemSupplierUC),
		Planejadas: plannedCreateUC,
		Aprovacoes: aprovacaoUC,
		// Consignação recebida confere fornecedor inativo/bloqueado p/ recebimento.
		Fornecedores: supplierUC,
	}}
	createStockMovementUC := &stock_uc.CreateStockMovementUseCase{Repo: stockRepository, Auth: authService, Tipos: stockRepository}
	demandaUC.Saida = createStockMovementUC
	// A transação da demanda leva junto a saída de estoque: o "Atender" trava
	// a demanda e grava a saída na mesma transação.
	demandaUC.Transacao = func(ctx context.Context, fn func(independent_demand_uc.Repos) error) error {
		tx, err := app.db.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		r := independentDemand.NewIndependentDemandRepositorySQLC(queries.WithTx(tx)).ComDB(tx)
		estoqueTx := stockRepo.NewStockRepositoryTx(tx)
		saidaTx := &stock_uc.CreateStockMovementUseCase{Repo: estoqueTx, Auth: authService, Tipos: estoqueTx}
		if err := fn(independent_demand_uc.Repos{Demandas: r, Acomp: r, Saida: saidaTx}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	listStockMovementsUC := &stock_uc.ListStockMovementsUseCase{Repo: stockRepository, Auth: authService}
	getStockBalanceUC := &stock_uc.GetStockBalanceUseCase{Repo: stockRepository, Auth: authService}
	reserveStockUC := &stock_uc.ReserveStockUseCase{Repo: stockRepository, Auth: authService}
	releaseReserveUC := &stock_uc.ReleaseReservationUseCase{Repo: stockRepository, Auth: authService}
	consumeReserveUC := &stock_uc.ConsumeReservationUseCase{Repo: stockRepository, Auth: authService}
	createInventoryUC := &stock_uc.CreateInventoryUseCase{Repo: stockRepository, Auth: authService}
	countInventoryUC := &stock_uc.CountInventoryItemUseCase{Repo: stockRepository, Auth: authService}
	adjustInventoryUC := &stock_uc.AdjustInventoryUseCase{Repo: stockRepository, Auth: authService}
	closeInventoryUC := &stock_uc.CloseInventoryUseCase{Repo: stockRepository, Auth: authService, Aprovacoes: aprovacaoUC}
	aprovacaoUC.Registrar(aprovacao.AjusteInventario, &stock_uc.AprovacaoDeInventario{Repo: stockRepository, Auth: authService})
	aprovacaoUC.Registrar(aprovacao.RequisicaoMaterial, &estoque_uc.AprovacaoDeRequisicao{Ops: stockRepository})
	getInventoryUC := &stock_uc.GetInventoryUseCase{Repo: stockRepository, Auth: authService}
	listInventoriesUC := &stock_uc.ListInventoriesUseCase{Repo: stockRepository, Auth: authService}
	// lot traceability (rastreabilidade de lote/corrida + genealogia)
	registerLotUC := &stock_uc.RegisterLotUseCase{Repo: stockRepository, Auth: authService}
	listLotBalancesUC := &stock_uc.ListLotBalancesUseCase{Repo: stockRepository, Auth: authService}
	getLotGenealogyUC := &stock_uc.GetLotGenealogyUseCase{Repo: stockRepository, Auth: authService}
	// consumption average (consumo médio mensal → ROP)
	recalcCMUC := &stock_uc.RecalcConsumptionAverageUseCase{Repo: stockRepository, Auth: authService}
	getCMUC := &stock_uc.GetConsumptionAverageUseCase{Repo: stockRepository, Auth: authService}
	stockHandler := handler.NewStockHandler(
		createStockMovementUC,
		listStockMovementsUC,
		getStockBalanceUC,
		reserveStockUC,
		releaseReserveUC,
		consumeReserveUC,
		createInventoryUC,
		countInventoryUC,
		adjustInventoryUC,
		closeInventoryUC,
		getInventoryUC,
		listInventoriesUC,
	).WithLot(registerLotUC, listLotBalancesUC, getLotGenealogyUC).
		WithConsumptionAverage(recalcCMUC, getCMUC).
		WithSeparacao(&stock_uc.SeparacaoUseCase{Repo: stockRepository, Auth: authService})

	// financial
	fRepo := financialRepo.NewFinancialRepositoryPG(app.db.Pool)
	fiscalRepository := fiscalRepo.NewFiscalRepositoryPG(app.db.Pool)
	// NF-e de remessa para industrialização (OS de terceiro, CFOP 5901/6901).
	thirdPartyServiceHandler.Remessa = &fiscalUC.RemessaIndustrializacaoUseCase{Repo: fiscalRepository, Auth: authService, Leitor: thirdPartyServiceRepository.(*thirdPartyServiceRepo.Repo)}
	// Ordem de fabricação impressa: o timbre vem da configuração fiscal.
	prodOrderHandler.WithFicha(&productionOrderUc.FichaDaOrdemUseCase{Repo: prodOrderRepo, Marca: fiscalRepository, Auth: authService, Documentos: ofDocumentoUC})
	prodOrderHandler.WithCadastrosDoPosto(&productionOrderUc.CadastrosDoPostoUseCase{Repo: prodOrderRepo, Auth: authService})
	// CIAP: o crédito do ICMS do ativo imobilizado, em parcelas (VFIS0345).
	ciapHandler := &handler.CIAPHandler{UC: &fiscalUC.CIAPUseCase{Repo: fiscalRepo.NewCIAPPG(app.db.Pool), Fiscal: fiscalRepository, Auth: authService}}
	// Parâmetros e vínculos da contabilização automática (entrada, pagamentos,
	// recebimentos e saídas leem do mesmo lugar).
	contabilRepo := fiscalRepo.NewFiscalEntryDocumentRepositoryPG(fiscalRepository)
	// Venda: receita, impostos, CMV, e o estorno de estoque e contabilidade no cancelamento.
	saidaContabil := fiscalRepository.(*fiscalRepo.FiscalRepositoryPG)

	// Brand the PDF cutting map with the company letterhead from fiscal config.
	cuttingPlanUC.WithBranding(fiscalRepository).WithMapaPDF(documentosExport.MapaCorte{})

	// supplier SEFAZ cadastral query (FocusNFE)
	supplierSefazHandler := handler.NewSupplierSefazHandler(&supplier_uc.ConsultSupplierSefazUseCase{
		Repo:       suppRepo,
		FiscalRepo: fiscalRepository,
		Auth:       authService,
	})

	cnabHandler := handler.NewCNABHandler()
	ibptHandler := handler.NewIBPTHandler(&ibpt_uc.IBPTUseCase{Repo: ibptRepo.NewIBPTRepositoryPG(app.db.Pool)})
	shipmentRepoPG := shipmentRepo.NewShipmentRepositoryPG(app.db.Pool)
	regrasDoRomaneio := shipmentRepo.NewRegrasDoRomaneioPG(app.db.Pool)
	shipmentBaseUC := &shipment_uc.ShipmentUseCase{Repo: shipmentRepoPG, Stock: stockRepository, Regras: regrasDoRomaneio}
	shipmentBaseUC.Transacao = func(ctx context.Context, fn func(shipment_uc.RomaneioRepos) error) error {
		tx, err := app.db.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if err := fn(shipment_uc.RomaneioRepos{
			Romaneios: shipmentRepo.NewShipmentRepositoryTx(tx),
			Estoque:   stockRepo.NewStockRepositoryTx(tx),
		}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	shipmentAutoFillUC := &shipment_uc.ShipmentAutoFillUseCase{
		Regras:         regrasDoRomaneio,
		ShipmentRepo:   shipmentRepoPG,
		SalesRepo:      &shipmentRepo.SalesOrderAdapter{Repo: soRepo},
		PurchaseRepo:   &shipmentRepo.PurchaseOrderAdapter{Repo: poRepo},
		ProductionRepo: &shipmentRepo.ProductionOrderAdapter{Repo: prodOrderRepo},
	}
	shipmentExportUC := &shipment_uc.ShipmentExportUseCase{
		ShipmentRepo: shipmentRepoPG,
		Enricher:     nil,
	}
	// Documentos impressos: cada rotina com o layout próprio.
	impressaoUC := &impressao_uc.UseCase{Consultas: impressaoRepo.New(app.db.Pool), Gerador: documentosExport.Gerador{}, Auth: authService}
	reclamacaoUC.Timbre = impressaoUC
	impressaoHandler := &handler.ImpressaoHandler{UC: impressaoUC}
	// Documentos do RH com o timbre da empresa.
	employeePontoUC.Timbre, employeePontoUC.Desenho = impressaoUC, documentosExport.RH{}
	employeeLGPDUC.Timbre, employeeLGPDUC.Desenho = impressaoUC, documentosExport.RH{}
	shipmentHandler := handler.NewShipmentHandler(shipmentBaseUC).
		WithAutoFill(shipmentAutoFillUC).
		WithExport(shipmentExportUC)
	cadastroFinanceiroHandler := &handler.CadastroFinanceiroHandler{
		ListPlanos:   &financial_uc.ListPlanoContasCadastroUseCase{Repo: fRepo, Auth: authService},
		UsoPlano:     &financial_uc.UsoPlanoContasUseCase{Repo: fRepo, Auth: authService},
		UpdatePlano:  &financial_uc.UpdatePlanoContasUseCase{Repo: fRepo, Auth: authService},
		DeletePlano:  &financial_uc.DeletePlanoContasUseCase{Repo: fRepo, Auth: authService},
		ListCentros:  &financial_uc.ListCentrosCustoCadastroUseCase{Repo: fRepo, Auth: authService},
		UsoCentro:    &financial_uc.UsoCentroCustoUseCase{Repo: fRepo, Auth: authService},
		UpdateCentro: &financial_uc.UpdateCentroCustoUseCase{Repo: fRepo, Auth: authService},
		DeleteCentro: &financial_uc.DeleteCentroCustoUseCase{Repo: fRepo, Auth: authService},
	}
	// Integrações externas (docs/dev/integracoes-provedores.md): cada adaptador
	// só entra com a configuração completa; sem ela, a porta fica desligada.
	// No treino (cópia do banco de produção) nada sai para banco, WhatsApp ou
	// transportadora, mesmo que alguém preencha as variáveis: a cópia tem clientes
	// e títulos reais.
	externas := !app.config.IsTraining()
	var cobrancaBancaria ports.CobrancaBancaria = integracoes.CobrancaDesligada{}
	if cfg := (interAdapter.Config{ClientID: app.config.InterClientID, ClientSecret: app.config.InterClientSecret, CertFile: app.config.InterCertFile,
		KeyFile: app.config.InterKeyFile, ContaCorrente: app.config.InterContaCorrente, Sandbox: app.config.InterSandbox}); externas && cfg.Configurado() {
		if c, err := interAdapter.New(cfg); err != nil {
			slog.Error("Banco Inter não configurado: certificado inválido", "erro", err)
		} else if app.config.InterEmpresaID == 0 {
			slog.Error("Banco Inter não ligado: defina INTER_EMPRESA_ID, a empresa dona da conta")
		} else {
			// A conta é de UMA empresa: as outras da base veem a integração desligada.
			cobrancaBancaria = integracoes.CobrancaDaEmpresa{Inner: c, Empresa: app.config.InterEmpresaID}
		}
	}
	var mensageiro ports.Mensageiro = integracoes.MensageiroDesligado{}
	if cfg := (whatsappAdapter.Config{Token: app.config.WhatsAppToken, PhoneNumberID: app.config.WhatsAppPhoneID, Template: app.config.WhatsAppTemplate,
		Idioma: app.config.WhatsAppTemplateLang}); externas && cfg.Configurado() {
		mensageiro = whatsappAdapter.New(cfg)
	}
	var cotacaoDeFrete ports.CotacaoDeFrete = integracoes.CotacaoDesligada{}
	var rastreioDeCarga ports.RastreioDeCarga = integracoes.RastreioDesligado{}
	if cfg := (freteRapidoAdapter.Config{Token: app.config.FreteRapidoToken, PlatformCode: app.config.FreteRapidoPlatform}); externas && cfg.Configurado() {
		fr := freteRapidoAdapter.New(cfg)
		cotacaoDeFrete, rastreioDeCarga = fr, fr
	}
	// Cobrança (melhoria 10): retorno CNAB com baixa automática e PIX pela porta
	// (adaptador desligado até haver PSP contratado).
	fRepoPG := fRepo.(*financialRepo.FinancialRepositoryPG)
	cnabHandler.Registrar = fRepoPG
	cobrancaHandler := &handler.CobrancaHandler{
		Retorno: &financial_uc.RetornoBancarioUseCase{Titulos: fRepoPG, Baixa: &financial_uc.BaixarContaReceberUseCase{Repo: fRepo, Auth: authService, FiscalRepo: fiscalRepository, Contabil: saidaContabil}},
		Pix:     &financial_uc.CobrancaPixUseCase{Repo: fRepo, Auth: authService, Cobranca: cobrancaBancaria, Gravar: fRepoPG},
		Fluxo:   &financial_uc.FluxoComPedidosUseCase{Repo: fRepoPG},
		DRE:     &financial_uc.DREGerencialUseCase{Repo: fRepoPG},
	}
	// Pagamento pelo banco (migração 542): remessa CNAB 240 de pagamento e baixa pelo retorno.
	pagamentoBancoHandler := &handler.PagamentoBancoHandler{UC: &financial_uc.PagamentoBancoUseCase{
		Store: financialRepo.NewPagamentosBanco(app.db.Pool), Auth: authService,
		Baixa: &financial_uc.BaixarContaPagarUseCase{Repo: fRepo, Auth: authService, FiscalRepo: fiscalRepository, Contabil: saidaContabil}}}
	cobrancaNoBanco := &financial_uc.CobrancaNoBanco{Cobranca: cobrancaBancaria, Titulos: fRepoPG}
	_, bancoLigado := cobrancaBancaria.(integracoes.CobrancaDesligada)
	_, zapLigado := mensageiro.(integracoes.MensageiroDesligado)
	_, freteLigado := cotacaoDeFrete.(integracoes.CotacaoDesligada)
	integracoesHandler := &handler.IntegracoesHandler{BancoDaEmpresa: integracoes.CobrancaDaEmpresa{Empresa: app.config.InterEmpresaID}.Atende, Banco: !bancoLigado, WhatsApp: !zapLigado, Frete: !freteLigado, Portal: app.config.PortalBaseURL != "",
		Treino: app.config.IsTraining(), WebhookToken: app.config.InterWebhookToken, Cobranca: cobrancaBancaria}
	interWebhookHandler := &handler.InterWebhookHandler{Token: app.config.InterWebhookToken, EmpresaID: app.config.InterEmpresaID, Sessao: fRepoPG.SessaoDoSistema,
		UC: &financial_uc.AvisoDoBancoUseCase{Cobranca: cobrancaBancaria, Titulos: fRepoPG, ContaBancariaID: app.config.InterContaBancariaID,
			Baixa: &financial_uc.BaixarContaReceberUseCase{Repo: fRepo, Auth: authService, FiscalRepo: fiscalRepository, Contabil: saidaContabil}}}

	// Contrato programado (VCON0200): pedido aprovado ou título no dia útil do
	// calendário industrial, renovação automática e reajuste pelo índice.
	contratoProgramadoRepo := procurementRepo.NewContratoProgramado(app.db.Pool)
	indicesUC := &procurement_uc.IndicesUseCase{Repo: procurementRepo.NewIndices(app.db.Pool), Fonte: contratoprogramado.NovoBancoCentral(), Auth: authService}
	contratoProgramadoUC := &procurement_uc.ContratoProgramadoUseCase{
		Repo:    contratoProgramadoRepo,
		Auth:    authService,
		Pedidos: &purchase_order_uc.PedidoDoContrato{Criar: poCreateUC, Incluir: poAddItemUC, Aprovar: poApproveUC, Cancelar: poCancelUC},
		Titulos: &financial_uc.TituloDoContrato{Criar: &financial_uc.CreateContaPagarUseCase{Repo: fRepo, Auth: authService}},
		Sessao:  contratoprogramado.SessaoDoResponsavel,
	}
	contratoProgramadoHandler := handler.NewContratoProgramadoHandler(contratoProgramadoUC, indicesUC)
	app.contratoProgramadoScheduler = contratoprogramado.NewScheduler(iqfRepository, indicesUC, contratoProgramadoUC, app.logger)

	financialHandler := handler.NewFinancialHandler(
		&financial_uc.CreateContaBancariaUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.ListContasBancariasUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.CreateCondicaoPagamentoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.ListCondicoesPagamentoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.CreatePlanoContasUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.ListPlanoContasUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.CreateCentroCustoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.ListCentrosCustoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.CreateContaPagarUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.ListContasPagarUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetContaPagarUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.ApproveContaPagarUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.BaixarContaPagarUseCase{Repo: fRepo, Auth: authService, FiscalRepo: fiscalRepository, Contabil: saidaContabil},
		&financial_uc.CancelContaPagarUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetAgingPagarUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.CreateContaReceberUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.ListContasReceberUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetContaReceberUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.BaixarContaReceberUseCase{Repo: fRepo, Auth: authService, FiscalRepo: fiscalRepository, Contabil: saidaContabil, Banco: cobrancaNoBanco},
		&financial_uc.CancelContaReceberUseCase{Repo: fRepo, Auth: authService, Banco: cobrancaNoBanco},
		&financial_uc.GetAgingReceberUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetFluxoCaixaUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetFluxoProjetadoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetSaldoContasUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.ApurarImpostosUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetTaxAssessmentUseCase{Repo: fRepo, Auth: authService},
		// Reports
		&financial_uc.GetLivroEntradasUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetLivroSaidasUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetImpostosSaidasUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetImpostosEntradasUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetDREUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetAgingReceberDetalhadoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetAgingPagarDetalhadoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetExtratoPorFornecedorUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetExtratoPorClienteUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetProdutosVendidosUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetProdutosProduzidosUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetHistoricoCustosUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetFichaTecnicaCustoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetCurvaABCClientesUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetCurvaABCProdutosUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetComprasPeriodoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.ImportarOFXUseCase{Repo: fRepo, Auth: authService},
	)

	// Conciliação bancária: o extrato importado contra o fluxo de caixa (VFIN0620).
	conciliacaoHandler := handler.NewConciliacaoHandler(
		&financial_uc.ConciliacaoUseCase{Repo: fRepo, Auth: authService})

	// adiantamentos (advance payments)
	adiantamentoHandler := handler.NewAdiantamentoHandler(
		&financial_uc.CreateAdiantamentoUseCase{Repo: fRepo, Auth: authService, Contabil: saidaContabil},
		&financial_uc.ListAdiantamentosUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.GetAdiantamentoUseCase{Repo: fRepo, Auth: authService},
		&financial_uc.AplicarAdiantamentoUseCase{Repo: fRepo, Auth: authService, Contabil: saidaContabil},
		&financial_uc.CancelarAdiantamentoUseCase{Repo: fRepo, Auth: authService},
	)

	contaPagarParceladaHandler := handler.NewContaPagarParceladaHandler(&financial_uc.CreateContaPagarParceladaUseCase{Repo: fRepo, Auth: authService})
	cpPorPlanoHandler := handler.NewContasPagarPorPlanoHandler(&financial_uc.ContasPagarPorPlanoUseCase{Repo: fRepo, Auth: authService})
	financiamentoHandler := handler.NewFinanciamentoHandler(&financial_uc.FinanciamentoUseCase{Repo: fRepo, Financ: financialRepo.NewFinanciamentoRepositoryPG(app.db.Pool), Auth: authService})

	// fiscal module
	// Customers/SalesOrders completam o destinatário da nota (endereço exigido
	// pela NF-e) e resolvem a condição de pagamento que vira duplicata e título.
	createFiscalExitUC := &fiscalUC.CreateFiscalExitUseCase{Repo: fiscalRepository, Auth: authService, Customers: custRepo, SalesOrders: soRepo, Beneficios: fiscalRepo.NewBeneficioFiscalPG(app.db.Pool), Parametros: fiscalRepo.NewParametroICMSIPIPG(app.db.Pool), Cadastro: fiscalRepo.NewCadastroTributarioPG(app.db.Pool), Transportadoras: fiscalRepo.NewCadastroTributarioPG(app.db.Pool), IBPT: ibptRepo.NewIBPTRepositoryPG(app.db.Pool), Reforma: reformaRepo}
	reformaTributariaHandler := handler.NewReformaTributariaHandler(reformaTributariaUC)
	// CFOP da nota conferido contra a tabela oficial na prévia e na autorização.
	cfopCatalogo := fiscalParamsRepo.NewFiscalParamsRepository(queries, app.db.Pool)
	previaNFeUC := &fiscalUC.PreviaNFeUseCase{Identificacao: fiscalRepository.(fiscalUC.IdentificacaoFiscalDosItens), Unidades: unitOfMeasureRepo.NewCatalogo(app.db.Pool), TiposNota: fiscalRepo.NewCadastroTributarioPG(app.db.Pool), CFOPs: cfopCatalogo, Repo: fiscalRepository, Auth: authService, Customers: custRepo, Orders: soRepo, Reforma: reformaRepo, Series: serieRepository}
	previaNFeUC.Desenho = documentosExport.Gerador{}
	previaNFeHandler := handler.NewPreviaNFeHandler(previaNFeUC)
	// Nota de crédito/débito da reforma (finNFe 5 e 6): abate o título da venda ao autorizar.
	notaAjusteUC := &fiscalUC.NotaDeAjusteUseCase{Fiscal: fiscalRepository, Ajustes: fiscalRepo.NewNotaAjustePG(app.db.Pool), Auth: authService, Contabil: saidaContabil}
	notaAjusteHandler := handler.NewNotaAjusteHandler(notaAjusteUC)
	destinatarioNotaHandler := handler.NewDestinatarioNotaHandler(&fiscalUC.DestinatarioDaNotaUseCase{Customers: custRepo, Fiscal: fiscalRepository, Auth: authService})
	// Nota de entrada completa: XML lido por inteiro, conciliação dos itens com
	// o cadastro, plano de contas por item e parcelas distribuídas por plano —
	// que viram, na aprovação, um título do contas a pagar por parcela com rateio.
	fiscalEntryDocs := contabilRepo
	avisoPelaNota, _ := fiscalRepository.(fiscalDomainRepo.AvisoPelaNotaRepository)
	uploadNFeEntryUC := &fiscalUC.UploadNFEEntryUseCase{Repo: fiscalRepository, Docs: fiscalEntryDocs, Auth: authService, PurchaseOrders: poRepo, Tolerances: purchaseToleranceUC, SupplierItems: itemSupplierUC, Avisos: avisoPelaNota}
	fiscalEntryHandler := handler.NewFiscalEntryHandler(
		uploadNFeEntryUC,
		&fiscalUC.ImportNFeByKeyUseCase{Upload: uploadNFeEntryUC},
		&fiscalUC.SaveFiscalEntryConciliationUseCase{Docs: fiscalEntryDocs, Fiscal: fiscalRepository, Tolerancias: purchaseToleranceUC, Auth: authService, Avisos: avisoPelaNota},
		&fiscalUC.SuggestFiscalEntryItemUseCase{Docs: fiscalEntryDocs, Auth: authService},
		fiscalEntryDocs,
		authService,
	).ComUnidades(&fiscalUC.FiscalEntryUnitsUseCase{
		Docs: fiscalEntryDocs, Fiscal: fiscalRepository, Tolerancias: purchaseToleranceUC,
		Conversoes: itemConversionUC, Sinonimos: unitOfMeasureUC, Auth: authService,
	})
	// Cancelamento com estorno (financeiro, estoque, pedido e contabilidade),
	// pedidos em aberto do item, parâmetros da contabilização automática e a
	// caixa de entrada DF-e (notas emitidas contra o CNPJ da empresa).
	recebidasRepo := fiscalRepo.NewReceivedDocumentsRepositoryPG(fiscalRepository)
	dfeUC := &fiscalUC.DFeUseCase{
		Repo:     fiscalRepository,
		Recebida: recebidasRepo,
		ByKey:    &fiscalUC.ImportNFeByKeyUseCase{Upload: uploadNFeEntryUC},
		Auth:     authService,
		// Pré-lançamento das NF-e de fornecedor cadastrado (melhoria 11).
		Fornecedores: fiscalRepository.(fiscalUC.FornecedoresDaEmpresa),
	}
	sugestaoItemEntradaHandler := handler.NewSugestaoItemEntradaHandler(&fiscalUC.SugestaoItemEntradaUseCase{Docs: fiscalEntryDocs, Fiscal: fiscalRepository, Auth: authService})
	fiscalEntryEnterpriseHandler := handler.NewFiscalEntryEnterpriseHandler(
		&fiscalUC.CancelFiscalEntryUseCase{Docs: fiscalEntryDocs, Fiscal: fiscalRepository, FinancialRepo: fRepo, Auth: authService},
		&fiscalUC.PedidosDoItemUseCase{Docs: fiscalEntryDocs, Auth: authService},
		&fiscalUC.AccountingParamsUseCase{Docs: fiscalEntryDocs, Auth: authService},
		dfeUC,
	)
	itemDaNotaHandler := handler.NewItemDaNotaHandler(&fiscalUC.ItemDaNotaUseCase{Docs: fiscalEntryDocs, Cadastro: createItemUc, Auth: authService})
	fornecedorDaNotaHandler := handler.NewFornecedorDaNotaHandler(&fiscalUC.FornecedorDaNotaUseCase{
		Docs: fiscalEntryDocs, Fiscal: fiscalRepository, Cadastro: supplierUC, Auth: authService})
	// Devolução de compra: NF-e de saída (finalidade 4) referenciando a entrada.
	// Fase 5.1: devolução de venda (NF-e de entrada própria ou NF do cliente).
	devolucaoVendaUC := &devolucao_venda_uc.UseCase{Repo: devolucaoVendaRepo.New(app.db.Pool), Fiscal: fiscalRepository, FinancialRepo: fRepo, Auth: authService}
	devolucaoVendaUC.Transacao = func(ctx context.Context, fn func(fiscalDomainRepo.FiscalRepository, devolucaoVendaDom.Repository) error) error {
		tx, err := app.db.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if err := fn(fiscalRepo.NewFiscalRepositoryTx(tx), devolucaoVendaRepo.NewTx(tx)); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	devolucaoVendaHandler := handler.NewDevolucaoVendaHandler(devolucaoVendaUC)
	// Fase 5.2: contrato de venda.
	contratoVendaHandler := handler.NewContratoVendaHandler(&contrato_venda_uc.UseCase{Repo: contratoVendaRepo.New(app.db.Pool), Auth: authService, Items: itemRepo})
	devolucaoUC := &fiscalUC.DevolucaoCompraUseCase{
		Repo: fiscalRepository, Docs: fiscalEntryDocs, Devolucoes: fiscalRepo.NewDevolucaoRepositoryPG(fiscalRepository),
		Estoque: saidaContabil, FinancialRepo: fRepo, Auth: authService,
		Transacao: func(ctx context.Context, fn func(fiscalDomainRepo.FiscalRepository) error) error {
			tx, err := app.db.Pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx)
			if err := fn(fiscalRepo.NewFiscalRepositoryTx(tx)); err != nil {
				return err
			}
			return tx.Commit(ctx)
		},
	}
	// A prévia mostra o mesmo payload da transmissão (com as referências por item da devolução).
	previaNFeUC.Devolucao = devolucaoUC
	devolucaoHandler := handler.NewDevolucaoCompraHandler(devolucaoUC)
	// Frete sobre compras: CT-e da transportadora rateado no custo das notas.
	freteHandler := handler.NewFreteHandler(&fiscalUC.FreteUseCase{
		Repo: fiscalRepo.NewFreightRepositoryPG(fiscalRepository), Docs: fiscalEntryDocs, Fiscal: fiscalRepository, FinancialRepo: fRepo, Auth: authService,
	})
	// Sincronização agendada das NF-e recebidas (uma vez por hora por empresa).
	app.dfeScheduler = dfesched.NewScheduler(dfeUC, recebidasRepo, app.logger)
	// NF-e de saída a partir do pedido de venda (total ou parcial): cliente,
	// itens, preços, frete, condição de pagamento e representante vêm do pedido.
	faturamentoDoPedido := fiscalRepo.NewSalesOrderInvoicingRepositoryPG(fiscalRepository)
	// Simulador de tributação: o mesmo cálculo da nota (Tributador), sem gravar.
	// Serve ao fiscal (conferir a parametrização) e ao orçamento/pedido (sugerir
	// IPI, ICMS e ST antes de faturar).
	tributador := &fiscalUC.Tributador{Repo: fiscalRepository, Parametros: fiscalRepo.NewParametroICMSIPIPG(app.db.Pool), Cadastro: fiscalRepo.NewCadastroTributarioPG(app.db.Pool)}
	simularTributacaoHandler := handler.NewSimularTributacaoHandler(&fiscalUC.SimularTributacaoUseCase{
		Tributador: tributador, Customers: custRepo, Orders: soRepo, Itens: fiscalEntryDocs, ItemsRepo: itemRepo, Auth: authService, Reforma: reformaRepo,
	})
	// Orçamento e pedido: linha sem imposto informado é tributada pela regra.
	sugestorTributos := &fiscalUC.SugestorTributos{Tributador: tributador, Customers: custRepo, Orders: soRepo, Itens: fiscalEntryDocs}
	createSalesOrderItemUC.Tributos = sugestorTributos
	updateSalesOrderItemUC.Tributos = sugestorTributos
	salesQuotationUC.Tributos = sugestorTributos
	faturarPedidoHandler := handler.NewFaturarPedidoHandler(&fiscalUC.FaturarPedidoUseCase{
		Create:      createFiscalExitUC,
		Fiscal:      fiscalRepository,
		Faturamento: faturamentoDoPedido,
		Itens:       fiscalEntryDocs,
		Pedidos:     soRepo,
		Clientes:    custRepo,
		Comissoes:   salesCommissionRepo.New(app.db.Pool),
		Auth:        authService,
	})
	// Efeitos da NF-e (estoque, reservas, títulos, pedido) como pendência
	// reprocessável: rodam numa transação só, que também resolve a pendência.
	// A NF-e cancelada devolve ao pedido a reserva que tinha consumido; a
	// transação é a da confirmação do pedido (ligada mais abaixo).
	reposicaoDeReservas := &sales_order_uc.ReposicaoDeReservas{}
	efeitosNFe := &fiscalUC.EfeitosNFe{
		Reservas:    reposicaoDeReservas,
		Fiscal:      fiscalRepository,
		Customers:   custRepo,
		Orders:      soRepo,
		Itens:       itemRepo,
		Pendencias:  fiscalRepo.NewPendenciasPG(app.db.Pool),
		GeraTitulos: true,
		TiposNota:   fiscalRepo.NewCadastroTributarioPG(app.db.Pool),
		Conversor:   itemConversionUC,
		Transacao: func(ctx context.Context, fn func(fiscalUC.EfeitosRepos) error) error {
			tx, err := app.db.Pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx)
			if err := fn(fiscalUC.EfeitosRepos{
				Financeiro:  financialRepo.NewFinancialRepositoryTx(tx),
				Estoque:     stockRepo.NewStockRepositoryTx(tx),
				Pedidos:     salesOrderRepo.NewSalesOrderRepositorySQLC(sqlc.New(tx)),
				Faturamento: fiscalRepo.NewFiscalRepositoryTx(tx),
				Pendencias:  fiscalRepo.NewPendenciasTx(tx),
				Series:      serieRepo.NewTx(tx),
				Consignacao: stockRepo.NewStockRepositoryTx(tx),
				Romaneios:   shipmentRepo.NewShipmentRepositoryTx(tx),
			}); err != nil {
				return err
			}
			return tx.Commit(ctx)
		},
	}
	// Cancelar a NF-e de remessa devolve a peça na OS de terceiro.
	efeitosNFe.Remessas = thirdPartyServiceRepository.(*thirdPartyServiceRepo.Repo)
	// A prévia confere a conversão de unidade que a baixa de estoque vai precisar.
	efeitosNFe.Consignacao = stockRepository
	previaNFeUC.Efeitos = efeitosNFe
	previaNFeUC.Saldos = stockRepository
	app.efeitosNFeScheduler = fiscalefeitos.NewScheduler(efeitosNFe, app.logger)
	pendenciasNFeHandler := handler.NewPendenciasNFeHandler(efeitosNFe, authService)
	notaDaCargaUC := &fiscalUC.CreateFiscalExitFromLoadUseCase{
		CreateUC:       createFiscalExitUC,
		FiscalRepo:     fiscalRepository,
		ShipmentRepo:   shipmentRepoPG,
		SalesOrderRepo: soRepo,
		Itens:          fiscalEntryDocs,
		Faturamento:    faturamentoDoPedido,
	}
	// Fluxo guiado da expedição (melhoria 6): NF-e direto do romaneio e o estado
	// amarrado pedido → romaneio → nota → despacho.
	shipmentHandler.NFe = notaDaCargaUC
	shipmentHandler.Frete = &shipment_uc.FreteOnlineUseCase{Repo: shipmentRepoPG, Cotacao: cotacaoDeFrete, Rastreio: rastreioDeCarga}
	shipmentHandler.Fluxo = &shipment_uc.FluxoDaExpedicaoUseCase{Repo: shipmentRepoPG, Pedidos: &shipmentRepo.SalesOrderAdapter{Repo: soRepo},
		Notas: shipment_uc.SituacaoDaNotaFunc(func(ctx context.Context, id int64) (string, error) {
			n, err := fiscalRepository.GetExitByID(ctx, id)
			if err != nil {
				return "", err
			}
			return string(n.Status), nil
		})}
	fiscalHandler := handler.NewFiscalHandler(
		&fiscalUC.CreateFiscalEntryUseCase{Repo: fiscalRepository, Docs: fiscalEntryDocs, Auth: authService, PurchaseOrders: poRepo, Tolerances: purchaseToleranceUC, SupplierItems: itemSupplierUC},
		uploadNFeEntryUC,
		// Inspecao: o mesmo portão do recebimento físico (FINS0212) — material com
		// roteiro de inspeção ativo entra no depósito de inspeção e abre a ordem.
		&fiscalUC.ApproveFiscalEntryUseCase{Regras: fiscalRepository.(fiscalUC.RegrasDaEntrada), FiscalRepo: fiscalRepository, Docs: fiscalEntryDocs, FinancialRepo: fRepo, Tolerancias: purchaseToleranceUC, Inspecao: loteUC, Auth: authService, Terceiros: thirdPartyServiceRepository.(*thirdPartyServiceRepo.Repo), FormaPadrao: suppRepo.(fiscalUC.FormaPadraoDoFornecedor)},
		&fiscalUC.ListFiscalEntriesUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.GetFiscalEntryUseCase{Repo: fiscalRepository, Docs: fiscalEntryDocs, Tolerancias: purchaseToleranceUC, Auth: authService},
		createFiscalExitUC,
		notaDaCargaUC,
		&fiscalUC.AuthorizeFiscalExitUseCase{ConferenciaEstoque: previaNFeUC, Identificacao: fiscalRepository.(fiscalUC.IdentificacaoFiscalDosItens), Unidades: unitOfMeasureRepo.NewCatalogo(app.db.Pool), TiposNota: fiscalRepo.NewCadastroTributarioPG(app.db.Pool), CFOPs: cfopCatalogo, Efeitos: efeitosNFe, Repo: fiscalRepository, FinancialRepo: fRepo, Auth: authService, StockRepo: stockRepository, SalesOrderRepo: soRepo, CustomerRepo: custRepo, BeneficiamentoGuard: customerMaterialUC, Faturamento: faturamentoDoPedido, Contabil: saidaContabil, Devolucao: devolucaoUC, DevolucaoVenda: devolucaoVendaUC, NotaAjuste: notaAjusteUC, Reforma: reformaRepo, Series: serieRepository},
		// BeneficiamentoEstorno: cancelar a nota de retorno devolve ao saldo do
		// cliente o material que ela havia baixado (documento 6 da Usimac).
		&fiscalUC.CancelFiscalExitUseCase{EstoqueDaNota: stockRepository, Efeitos: efeitosNFe, Repo: fiscalRepository, FinancialRepo: fRepo, Auth: authService, BeneficiamentoEstorno: customerMaterialUC, Faturamento: faturamentoDoPedido, Pedidos: soRepo, Contabil: saidaContabil, Devolucao: devolucaoUC, DevolucaoVenda: devolucaoVendaUC, NotaAjuste: notaAjusteUC},
		&fiscalUC.ListFiscalExitsUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.GetFiscalExitUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.GetFiscalConfigUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.UpdateFiscalConfigUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.EmitirCCeUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.CreateCTeUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.ListCTeUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.GetCTeUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.UpsertNcmTaxUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.ListNcmTaxesUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.DeleteNcmTaxUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.UpsertICMSInterstateUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.ListICMSInterstateUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.UpsertICMSInternalUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.ListICMSInternalUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.ConsultarNFeUseCase{Repo: fiscalRepository, Auth: authService, Efeitos: efeitosNFe, DevolucaoVenda: devolucaoVendaUC, NotaAjuste: notaAjusteUC},
		&fiscalUC.ListCartasCorrecaoUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.GetDANFEUseCase{Repo: fiscalRepository, Auth: authService},
	)
	fiscalHandler.XMLDaSaida = &fiscalUC.GetExitXMLUseCase{Repo: fiscalRepository, Auth: authService}
	fiscalHandler.Descartar = &fiscalUC.DescartarNotaUseCase{Auth: authService, Notas: fiscalRepository.(fiscalUC.NotasDescartaveis), Romaneios: shipmentRepoPG, Beneficiamento: customerMaterialUC}

	// company branding (report letterhead logo + brand colour)
	fiscalBrandingHandler := handler.NewFiscalBrandingHandler(
		&fiscalUC.UpdateBrandingUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.GetBrandingUseCase{Repo: fiscalRepository, Auth: authService},
	)

	// maintenance
	maintRepo := maintenanceRepo.New(queries, app.db.Pool)
	maintUC := maintenance_uc.New(maintRepo, authService)
	maintHandler := handler.NewMaintenanceHandler(maintUC)
	crpUC.WithMaintenance(maintRepo)

	// mrp exception notifications
	notificationRepository := notificationRepo.New(app.db.Pool)
	if app.metrics != nil {
		app.metrics.SetExtraCollector(notificationRepository.PrometheusMetrics)
	}
	emailSvc := notification.NewEmailService(notification.SMTPConfig{
		Host:            app.config.SMTPHost,
		Port:            app.config.SMTPPort,
		User:            app.config.SMTPUser,
		Password:        app.config.SMTPPassword,
		From:            app.config.SMTPFrom,
		DataEnvironment: app.config.DataEnvironment,
	})
	notifyExcUC := mrp_uc.NewNotifyExceptionsUseCase(mrpRepo, emailSvc).WithOutbox(notificationRepository)
	mrpHandleExcUC := &mrp_calculation_uc.HandleMRPExceptionUseCase{Exceptions: mrpRepo, Orders: plannedRepo, Auth: authService}
	mrpExcHandler := handler.NewMRPExceptionsHandler(notifyExcUC, mrpHandleExcUC)

	// Pedido de compra: documento (PDF/e-mail), acompanhamento de entregas,
	// histórico de preço, notas por linha e previsão de pagamentos.
	poConsultas := purchaseOrderRepo.NewConsultasPG(app.db.Pool, fiscalRepository)
	poPrevisaoUC := &purchase_order_uc.PrevisaoPagamentosUseCase{Repo: poRepo, Condicoes: custRepo, Auth: authService}
	// Portal: DANFE/XML pela mesma consulta da tela fiscal e e-mail ao representante.
	portalHandler.UC.Documentos = &fiscalUC.GetDANFEUseCase{Repo: fiscalRepository, Auth: authService}
	portalHandler.UC.XMLGuardado = fiscalRepository
	portalHandler.UC.Email = notification.NewCentralEmailProvider(emailSvc)
	poComprasHandler := &handler.PurchaseOrderComprasHandler{
		Documento: &purchase_order_uc.DocumentoPedidoUseCase{Repo: poRepo, Consultas: poConsultas, Previsao: poPrevisaoUC,
			Gerador: pedidocompraExport.Gerador{}, Email: notification.NewCentralEmailProvider(emailSvc), Mensageiro: mensageiro, Auth: authService},
		AcompanhamentoUC: &purchase_order_uc.AcompanhamentoUseCase{Repo: poRepo, Consultas: poConsultas, Auth: authService},
		Historico:        &purchase_order_uc.HistoricoPrecoUseCase{Consultas: poConsultas, Auth: authService},
		NotasUC:          &purchase_order_uc.NotasDoPedidoUseCase{Repo: poRepo, Consultas: poConsultas, Auth: authService},
		Acompanhar:       &purchase_order_uc.AcompanhamentoDoPedidoUseCase{Repo: poRepo, Fonte: poConsultas, Auth: authService},
		Previsao:         poPrevisaoUC,
	}

	// fiscal: CT-e SEFAZ authorization
	cteAuthorizeHandler := handler.NewCTeAuthorizeHandler(
		&fiscalUC.AuthorizeCTeUseCase{Repo: fiscalRepository, Auth: authService, Reforma: reformaRepo},
	)

	// fiscal: NFS-e (service invoices)
	nfseRepository := nfseRepo.NewNFSeRepositoryPG(app.db.Pool)
	nfseHandler := handler.NewNFSeHandler(
		&nfse_uc.CreateNFSeUseCase{Repo: nfseRepository, Auth: authService, Clientes: custRepo},
		&nfse_uc.AuthorizeNFSeUseCase{Repo: nfseRepository, Config: fiscalRepository, Auth: authService, Titulos: fRepo.(nfse_uc.TitulosDaNFSe), Reforma: reformaRepo, IBPT: ibptRepo.NewIBPTRepositoryPG(app.db.Pool)},
		&nfse_uc.CancelNFSeUseCase{Repo: nfseRepository, Config: fiscalRepository, Auth: authService, Titulos: fRepo.(nfse_uc.TitulosDaNFSe)},
		&nfse_uc.ListNFSeUseCase{Repo: nfseRepository, Auth: authService},
		&nfse_uc.GetNFSeUseCase{Repo: nfseRepository, Auth: authService},
	)
	nfseHandler.XML = &nfse_uc.GetNFSeXMLUseCase{Repo: nfseRepository, Config: fiscalRepository, Auth: authService}
	app.xmlNotasScheduler = xmlnotas.NewScheduler(fiscalRepository.(*fiscalRepo.FiscalRepositoryPG), fiscalHandler.XMLDaSaida, nfseHandler.XML, app.logger)

	// fiscal: manifestação do destinatário + inutilização de numeração
	fiscalManifestHandler := handler.NewFiscalManifestHandler(
		&fiscalUC.ManifestarDestinatarioUseCase{Repo: fiscalRepository, Auth: authService},
		&fiscalUC.InutilizarNumeracaoUseCase{Repo: fiscalRepository, Auth: authService},
	)

	// customer
	custLifecycle := customerRepo.NewLifecycle(custRepo)
	customerUC := customer_uc.NewCustomerUseCase(custRepo).WithLifecycle(custLifecycle, cnpjProvider, representativeRepository)
	customerUC.ConferirTransportadora = func(ctx context.Context, id int64) error {
		return transportadoraRepo.Conferir(ctx, app.db.Pool, &id)
	}
	app.clienteReceitaScheduler = clientereceita.NewScheduler(custLifecycle, customerUC, app.logger)
	app.creditoRevisaoScheduler = creditorevisao.NewScheduler(custLifecycle, customerUC, app.logger)
	createSalesOrderItemUC.Prices = custRepo
	updateSalesOrderItemUC.Prices = custRepo
	// Políticas comerciais e alçada de desconto no pedido (Fase 5.3): a mesma
	// política do orçamento; acima da alçada o pedido vai à aprovação.
	parametrosComerciais := parametrosComerciaisRepo.New(app.db.Pool)
	politicaDoPedido := &sales_order_uc.PoliticaDoPedido{Repo: soRepo, Customers: custRepo, Aprovacoes: aprovacaoUC, Parametros: parametrosComerciais}
	createSalesOrderItemUC.Politica = politicaDoPedido
	salesQuotationConvertUC.Alcada = politicaDoPedido
	updateSalesOrderItemUC.Politica = politicaDoPedido
	updateSalesOrderItemUC.Contratos = contratoVendaRepo.New(app.db.Pool)
	parametrosComerciaisHandler := handler.NewParametrosComerciaisHandler(&parametros_comerciais_uc.UseCase{Repo: parametrosComerciais, Auth: authService})
	customerHandler := handler.NewCustomerHandler(customerUC)

	// Romaneio export enrichment: real company (with branding), parties, carrier
	// and item data, so exported romaneios carry the professional letterhead.
	shipmentExportUC.Enricher = &shipmentRepo.RomaneioEnricherAdapter{
		DB:         app.db.Pool,
		Fiscal:     fiscalRepository,
		Customers:  custRepo,
		Suppliers:  suppRepo,
		Items:      itemRepo,
		Sales:      &shipmentRepo.SalesOrderAdapter{Repo: soRepo},
		Purchases:  &shipmentRepo.PurchaseOrderAdapter{Repo: poRepo},
		Production: &shipmentRepo.ProductionOrderAdapter{Repo: prodOrderRepo},
	}

	// Confirming a sales order (status "P") now runs an automatic credit-limit
	// check (exposure = open receivables + other open orders) and reserves
	// available stock per line (ATP). A credit-blocked order neither feeds the
	// MRP nor reserves stock.
	changeStatusSalesOrderUC.CreditChecker = &sales_order_uc.CreditChecker{
		SalesRepo:     soRepo,
		CustomerRepo:  custRepo,
		FinancialRepo: fRepo,
		Lifecycle:     custLifecycle,
	}
	changeStatusSalesOrderUC.Reserver = &sales_order_uc.OrderStockReserver{
		SalesRepo: soRepo,
		StockRepo: stockRepository,
	}
	// Confirmação do pedido é tudo ou nada: status, crédito, demandas e reservas
	// na mesma transação.
	changeStatusSalesOrderUC.Transacao = func(ctx context.Context, fn func(sales_order_uc.ConfirmacaoRepos) error) error {
		tx, err := app.db.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		q := sqlc.New(tx)
		if err := fn(sales_order_uc.ConfirmacaoRepos{
			Pedidos:  salesOrderRepo.NewSalesOrderRepositorySQLC(q),
			Estoque:  stockRepo.NewStockRepositoryTx(tx),
			Condicao: salesOrderRepo.NewCondicaoPedidoRepo(tx),
		}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	// O desbloqueio (manual ou pela aprovação de crédito) termina a confirmação
	// que o bloqueio interrompeu, na mesma transação da confirmação.
	conclusaoDoDesbloqueio := &sales_order_uc.ConclusaoDoDesbloqueio{
		Transacao: changeStatusSalesOrderUC.Transacao, Reserver: changeStatusSalesOrderUC.Reserver,
	}
	unblockSalesOrderUC.Conclusao = conclusaoDoDesbloqueio
	// O cancelamento solta as reservas e fecha as linhas na mesma transação.
	cancelSalesOrderUC.Transacao = changeStatusSalesOrderUC.Transacao
	// Troca da condição de pagamento de pedido já gravado: na mesma transação da
	// confirmação, com a análise de crédito refeita no pedido confirmado.
	alterarCondicaoPedidoUC := &sales_order_uc.AlterarCondicaoPagamentoUseCase{
		Repo: soRepo, Auth: authService, Condicoes: custRepo, Credito: changeStatusSalesOrderUC.CreditChecker,
		Transacao: changeStatusSalesOrderUC.Transacao, Aprovacoes: aprovacaoUC,
	}
	cancelSalesOrderItemUC.Transacao = changeStatusSalesOrderUC.Transacao
	updateSalesOrderItemUC.Transacao = changeStatusSalesOrderUC.Transacao
	reposicaoDeReservas.Transacao = changeStatusSalesOrderUC.Transacao
	aprovacaoUC.Registrar(aprovacao.LiberacaoCredito, &sales_order_uc.LiberacaoDeCredito{Conclusao: conclusaoDoDesbloqueio, Tipo: aprovacao.LiberacaoCredito, Aprovacoes: aprovacaoUC})
	aprovacaoUC.Registrar(aprovacao.PedidoPoliticaComercial, &sales_order_uc.LiberacaoDeCredito{Conclusao: conclusaoDoDesbloqueio, Tipo: aprovacao.PedidoPoliticaComercial, Aprovacoes: aprovacaoUC})

	// fiscal params (legal devices, CFOPs, ICMS/IPI tax params + ICMS apuração + Simples Nacional)
	fpRepo := fiscalParamsRepo.NewFiscalParamsRepository(queries, app.db.Pool)
	legalDeviceUC := &fiscal_params_uc.LegalDeviceUseCase{Repo: fpRepo, Auth: authService}
	cfopUC := &fiscal_params_uc.CFOPUseCase{Repo: fpRepo, Auth: authService}
	taxParamUC := &fiscal_params_uc.TaxParamUseCase{Repo: fpRepo}
	fiscalParamsHandler := handler.NewFiscalParamsHandler(legalDeviceUC, cfopUC, taxParamUC)

	dapiUC := &fiscal_params_uc.DAPITransferReasonUseCase{Repo: fpRepo}
	apuracaoAdjUC := &fiscal_params_uc.ICMSApuracaoAdjCodeUseCase{Repo: fpRepo}
	adjCodeUC := &fiscal_params_uc.ICMSAdjustmentCodeUseCase{Repo: fpRepo}
	apuracaoLineUC := &fiscal_params_uc.ICMSApuracaoLineUseCase{Repo: fpRepo}
	summaryUC := &fiscal_params_uc.ICMSSummaryEntryUseCase{Repo: fpRepo}
	simplesUC := &fiscal_params_uc.SimplesNacionalUseCase{Repo: fpRepo}
	icmsApuracaoHandler := handler.NewICMSApuracaoHandler(dapiUC, apuracaoAdjUC, adjCodeUC, apuracaoLineUC, summaryUC, simplesUC)

	reductionUC := &fiscal_params_uc.ICMSReductionSubstitutionUseCase{Repo: fpRepo}
	summaryAdditionalUC := &fiscal_params_uc.ICMSSummaryAdditionalUseCase{Repo: fpRepo}
	stRestUC := &fiscal_params_uc.ICMSSTRestitutionUseCase{Repo: fpRepo}
	specialNoteUC := &fiscal_params_uc.SpecialAdjustmentNoteUseCase{Repo: fpRepo}
	icmsReductionHandler := handler.NewICMSReductionHandler(reductionUC, summaryAdditionalUC, stRestUC, specialNoteUC)

	spedUC := &fiscalUC.SPEDUseCase{FiscalParamsRepo: fpRepo}
	spedHandler := handler.NewSPEDHandler(spedUC)
	spedAutomaticoHandler := handler.NewSpedAutomaticoHandler(&fiscalUC.SpedAutomaticoUseCase{
		Periodo: fiscalRepo.NewSpedRepositoryPG(fiscalRepository), Config: fiscalRepository, CIAP: fiscalRepo.NewCIAPPG(app.db.Pool)})

	// accounting / SPED ECD
	acctRepo := accountingRepo.New(queries, app.db.Pool)
	acctPlanUC := &accounting_uc.AccountingPlanUseCase{Repo: acctRepo}
	acctAccountUC := &accounting_uc.AccountingAccountUseCase{Repo: acctRepo}
	acctEntryUC := &accounting_uc.JournalEntryUseCase{Repo: acctRepo}
	acctDemUC := &accounting_uc.DemonstrativeUseCase{Repo: acctRepo}
	acctECDUC := &accounting_uc.ECDUseCase{Repo: acctRepo}
	acctBalanceteUC := &accounting_uc.BalanceteUseCase{Repo: acctRepo}
	accountingHandler := handler.NewAccountingHandler(acctPlanUC, acctAccountUC, acctEntryUC, acctDemUC, acctECDUC, acctBalanceteUC)

	// stock movement types
	smtRepo := stockMovementRepo.New(app.db.Pool)
	smtUC := stock_movement_uc.New(smtRepo)
	smtHandler := handler.NewStockMovementTypeHandler(smtUC)

	// location (countries + UFs)
	locRepo := locationRepo.New(queries)
	locationUC := location_uc.New(locRepo)
	locationHandler := handler.NewLocationHandler(locationUC)

	// item classifications
	itemClassRepo := itemClassificationRepo.New(queries)
	itemClassUC := item_classification_uc.New(itemClassRepo)
	itemClassHandler := handler.NewItemClassificationHandler(itemClassUC)

	// Audit trail reader (ADMIN-only query side; writes happen in middleware).
	auditHandler := handler.NewAuditHandler(audit.NewReader(app.db.Pool))
	systemUpdateManager := system_update_uc.NewManager(app.config.SystemUpdateDir, app.config.BackendReleaseURL, nil)
	systemUpdateHandler := handler.NewSystemUpdateHandler(systemUpdateManager)
	// Modo simulação (melhoria 2): o pedido de cópia do banco para o treino.
	simulacaoHandler := &handler.SimulacaoHandler{M: system_update_uc.NewSimulacaoManager(app.config.SimulationDir, nomeDoBanco(app.config.DatabaseURL), app.config.IsTraining())}
	notificationHandler := handler.NewNotificationHandler(notification_uc.New(notificationRepository))
	workerOwner := os.Getenv("HOSTNAME")
	if workerOwner == "" {
		workerOwner = "venturerp-api"
	}
	app.notificationWorker = notification.NewWorker(notificationRepository, notification.NewCentralEmailProvider(emailSvc), workerOwner)
	cobrancaHandler.Aviso = &financial_uc.AvisoDeCobrancaUseCase{Repo: fRepo, Auth: authService, Contatos: fRepoPG,
		Email: notification.NewCentralEmailProvider(emailSvc), Mensageiro: mensageiro}

	// routes
	idempotencyStore := httpmw.NewIdempotencyStore(24*time.Hour, app.db.Pool)
	// Perfis de acesso da empresa: restringem, por módulo e ação, o que o papel
	// já permite. Usuário sem perfil segue só com o papel.
	acessoRepository := acessoRepo.New(app.db.Pool)
	controleDeAcesso := httpmw.NewControleDeAcesso(acessoRepository)
	employeePersonalUC.Acesso = controleDeAcesso
	// Contrato criado já ativo: exige aprovar em Suprimentos (liberação).
	procurementUC.Areas = controleDeAcesso
	poApproveUC.Autorizacao = controleDeAcesso    // autorizar a alçada: ADMIN ou perfil com autorizar em Suprimentos
	contratoProgramadoUC.Areas = controleDeAcesso // termos do contrato em vigor: aprovar em Suprimentos
	employeePayrollUC.Acesso = controleDeAcesso
	employeeHealthUC.Acesso = controleDeAcesso
	employeeProvisionUC.Acesso = controleDeAcesso
	employeePontoUC.Acesso = controleDeAcesso
	employeeLGPDUC.Acesso = controleDeAcesso
	indicadoresHandler := &handler.IndicadoresHandler{UC: &indicadores_uc.UseCase{Repo: indicadoresRepo.New(app.db.Pool), Acesso: controleDeAcesso}}
	pendenciasHandler := &handler.PendenciasHandler{Central: &pendencias_uc.CentralUseCase{Repo: pendenciasRepo.New(app.db.Pool),
		Terceiros: thirdPartyServiceRepository.(*thirdPartyServiceRepo.Repo), Acesso: controleDeAcesso}}
	acessoHandler := handler.NewAcessoHandler(&acesso_uc.UseCase{Repo: acessoRepository, Auth: authService, Cache: controleDeAcesso}, controleDeAcesso)
	// Fase 4: governança do cadastro de item (cada área libera a sua visão).
	app.revisoesScheduler = itemrevisoes.NewScheduler(itemGovernancaRepo.New(app.db.Pool), app.logger)
	itemGovernancaUC := &item_governanca_uc.UseCase{Repo: itemGovernancaRepo.New(app.db.Pool), Auth: authService, Items: itemRepo, Areas: controleDeAcesso}
	createItemUc.Governanca = itemGovernancaUC
	updateItemUc.Uso = itemGovernancaUC
	itemGovernancaHandler := handler.NewItemGovernancaHandler(itemGovernancaUC)
	// Setores e responsáveis por grupo do PDM: o grupo aponta para o setor, não
	// para a pessoa (migração 000473).
	setorHandler := handler.NewSetorHandler(&setor_uc.UseCase{Repo: setorRepo.New(app.db.Pool), Usuario: func(ctx context.Context) *uuid.UUID {
		if id, err := authService.UserID(ctx); err == nil {
			return &id
		}
		return nil
	}})
	r.Group(func(r chi.Router) {
		r.Use(httpmw.JWTForEnvironment(app.config.JWTSecret, app.config.DataEnvironment, app.logger, userRepo))
		r.Use(httpmw.TenantBodyGuard)
		r.Use(controleDeAcesso.Middleware)
		r.Use(httpmw.ItemBusinessCodeCompatibility(app.db.Pool))
		// Audit trail for authenticated mutations (after JWT so the actor is known).
		r.Use(httpmw.Audit(app.auditSink))
		// Idempotency-Key support for mutating requests (safe retries).
		r.Use(httpmw.Idempotency(idempotencyStore))

		r.Route("/api/acesso", func(r chi.Router) {
			r.Get("/minhas-permissoes", acessoHandler.MinhasPermissoes)
			// Preferências de exibição do próprio usuário (qualquer perfil).
			prefGet, prefPut := handler.MinhasPreferencias(&preferencias_uc.UseCase{Repo: preferenciasRepo.New(app.db.Pool)})
			r.Get("/minhas-preferencias", prefGet)
			r.Put("/minhas-preferencias", prefPut)
			r.With(httpmw.RequireRole("ADMIN")).Get("/catalogo", acessoHandler.Catalogo)
			r.With(httpmw.RequireRole("ADMIN")).Get("/perfis", acessoHandler.ListarPerfis)
			r.With(httpmw.RequireRole("ADMIN")).Post("/perfis", acessoHandler.CriarPerfil)
			r.With(httpmw.RequireRole("ADMIN")).Put("/perfis/{id}", acessoHandler.AtualizarPerfil)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/perfis/{id}", acessoHandler.ExcluirPerfil)
			r.With(httpmw.RequireRole("ADMIN")).Get("/usuarios", acessoHandler.ListarUsuarios)
			r.With(httpmw.RequireRole("ADMIN")).Put("/usuarios/{userId}/perfis", acessoHandler.DefinirPerfisDoUsuario)
			r.With(httpmw.RequireRole("ADMIN")).Get("/usuarios/{userId}/acesso", acessoHandler.AcessoDaPessoa)
			r.With(httpmw.RequireRole("ADMIN")).Put("/usuarios/{userId}/acesso", acessoHandler.DefinirAcessoDaPessoa)
		})
		// Aprovações: quem aprova é decidido pela alçada (perfil/usuário do
		// nível), não pela rota; políticas são configuração (ADMIN).
		r.Route("/api/aprovacoes", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/solicitacoes", aprovacaoHandler.ListarSolicitacoes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/solicitacoes/{id}", aprovacaoHandler.Obter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/solicitacoes/{id}/aprovar", aprovacaoHandler.Aprovar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/solicitacoes/{id}/reprovar", aprovacaoHandler.Reprovar)
			// Delegação: o titular passa as aprovações a um substituto por um período.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/delegacoes", aprovacaoHandler.ListarDelegacoes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/usuarios", aprovacaoHandler.Usuarios)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/delegacoes", aprovacaoHandler.CriarDelegacao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/delegacoes/{id}/cancelar", aprovacaoHandler.CancelarDelegacao)
			r.With(httpmw.RequireRole("ADMIN")).Get("/politicas", aprovacaoHandler.ListarPoliticas)
			r.With(httpmw.RequireRole("ADMIN")).Put("/politicas/{tipo}", aprovacaoHandler.SalvarPolitica)
		})

		// Audit trail (read): who changed what, when. Restricted to ADMIN.
		r.With(httpmw.RequireRole("ADMIN")).Get("/api/audit-log", auditHandler.List)
		if !app.config.IsTraining() {
			r.With(httpmw.RequireRole("ADMIN")).Post("/api/system/update", systemUpdateHandler.Request)
			r.With(httpmw.RequireRole("ADMIN")).Get("/api/system/update/status", systemUpdateHandler.Status)
			r.With(httpmw.RequireRole("ADMIN")).Post("/api/system/simulacao", simulacaoHandler.Pedir)
			r.With(httpmw.RequireRole("ADMIN")).Get("/api/system/simulacao/status", simulacaoHandler.Status)
		}
		r.Route("/api/notifications", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/events", notificationHandler.ListEvents)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/recipients/users", notificationHandler.ListEligibleUsers)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/recipients/departments", notificationHandler.ListEligibleDepartments)
			r.With(httpmw.RequireRole("ADMIN")).Get("/settings", notificationHandler.GetSettings)
			r.With(httpmw.RequireRole("ADMIN")).Put("/settings", notificationHandler.SaveSettings)
			r.With(httpmw.RequireRole("ADMIN")).Get("/subscriptions", notificationHandler.ListSubscriptions)
			r.With(httpmw.RequireRole("ADMIN")).Post("/subscriptions", notificationHandler.CreateSubscription)
			r.With(httpmw.RequireRole("ADMIN")).Put("/subscriptions/{id}", notificationHandler.UpdateSubscription)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/subscriptions/{id}", notificationHandler.DeleteSubscription)
			r.With(httpmw.RequireRole("ADMIN")).Post("/test-email", notificationHandler.TestEmail)
			r.With(httpmw.RequireRole("ADMIN")).Get("/deliveries", notificationHandler.ListDeliveries)
			r.With(httpmw.RequireRole("ADMIN")).Post("/deliveries/{id}/retry", notificationHandler.RetryDelivery)
			r.With(httpmw.RequireRole("ADMIN")).Get("/dead-letters", notificationHandler.ListDeadLetters)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/alerts", notificationHandler.ListAlerts)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/alerts/{id}", notificationHandler.GetAlert)
		})
		r.Route("/api/stock/cycle-counts", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", notificationHandler.ListCycleCounts)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", notificationHandler.CreateCycleCount)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", notificationHandler.GetCycleCount)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/transition", notificationHandler.TransitionCycleCount)
		})
		r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/api/warehouse-addresses", prodOrderHandler.ListWarehouseAddresses)
		r.Route("/api/password-change-requests", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", passwordChangeHandler.Request)
			r.With(httpmw.RequireRole("ADMIN")).Get("/", passwordChangeHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/mine", passwordChangeHandler.Mine)
			r.With(httpmw.RequireRole("ADMIN")).Post("/{requestID}/approve", passwordChangeHandler.Approve)
			r.With(httpmw.RequireRole("ADMIN")).Post("/{requestID}/reject", passwordChangeHandler.Reject)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{requestID}/complete", passwordChangeHandler.Complete)
		})
		r.Route("/api/items", func(r chi.Router) {
			r.Route("/governanca", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/parametros", itemGovernancaHandler.Parametros)
				r.With(httpmw.RequireRole("ADMIN")).Put("/parametros", itemGovernancaHandler.SalvarParametros)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/regras", itemGovernancaHandler.Regras)
				r.With(httpmw.RequireRole("ADMIN")).Put("/regras/{campo}", itemGovernancaHandler.SalvarRegra)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/politicas", itemGovernancaHandler.Politicas)
				r.With(httpmw.RequireRole("ADMIN")).Put("/politicas", itemGovernancaHandler.SalvarPoliticas)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pendentes", itemGovernancaHandler.Pendentes)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/duplicados", itemGovernancaHandler.Duplicados)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}", itemGovernancaHandler.Painel)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/itens/{item}/liberacoes", itemGovernancaHandler.Liberar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/itens/{item}/estorno", itemGovernancaHandler.Estornar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/itens/{item}/status", itemGovernancaHandler.MudarStatus)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}/historico", itemGovernancaHandler.Historico)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}/uso", itemGovernancaHandler.Uso)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}/prontidao", itemGovernancaHandler.Prontidao)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}/gtins", itemGovernancaHandler.Embalagens)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/itens/{item}/gtins", itemGovernancaHandler.SalvarEmbalagens)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/atributos-livres/nomes", itemGovernancaHandler.NomesDeAtributosLivres)
				r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/atributos-livres/resumo", itemGovernancaHandler.ResumoDeAtributosLivres)
				r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/busca/resumo", itemGovernancaHandler.ResumoDeAtributosLivres)
				r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/cuidados", itemGovernancaHandler.CuidadosDosItens)
				r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/itens/{item}/responsaveis", setorHandler.ResponsaveisDoItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}/impostos", simularTributacaoHandler.ImpostosDoItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}/atributos-livres", itemGovernancaHandler.AtributosLivres)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/itens/{item}/atributos-livres", itemGovernancaHandler.SalvarAtributosLivres)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}/revisoes", itemGovernancaHandler.Revisoes)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/itens/{item}/revisoes", itemGovernancaHandler.CriarRevisao)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}/saldo", itemGovernancaHandler.Saldo)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/itens/{item}/previa-fiscal", itemGovernancaHandler.PreviaFiscal)
			})
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", itemHandler.CreateItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", itemHandler.UpdateItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/impacto", itemHandler.ImpactoDaAlteracao)
			// Leitura do catálogo: é o que resolve a descrição do item na tela do
			// chão de fábrica. Criar e alterar item seguem fora do alcance dele.
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/", itemHandler.ListItems)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/with-masks", itemHandler.ListItemsWithMasks)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/search/{code}", itemHandler.FindItemByCodeHandler)
			r.With(httpmw.RequirePermission(httpmw.PermItemActivate)).Get("/{code}/activation-readiness", itemActivationHandler.ValidateActivation)

			r.Route("/structure", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", structureHandler.Create)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/update", structureHandler.Update)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{parentCode}/{childCode}", structureHandler.Delete)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{parentItemCode}/children", structureHandler.GetAllDirectChildren)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/resolve/{itemCode}", queryStructureHandler.ResolveStructure)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{itemCode}/configuration-check", queryStructureHandler.CheckConfiguration)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/consult", queryStructureHandler.ConsultStructure)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/where-used/{itemCode}", queryStructureHandler.WhereUsed)
				// Conferências da tela de estrutura: simular a fórmula antes de
				// gravar e ver quem alterou o quê depois.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/simulate-formula", structureExtrasHandler.SimulateFormula)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{itemCode}/history", structureExtrasHandler.History)
				// Configurador embutido: um botão da própria estrutura, não uma tela.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{itemCode}/configurator", structureConfiguratorHandler.Panel)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{itemCode}/configurator/apply", structureConfiguratorHandler.Apply)
			})
		})
		r.Route("/api/allocations", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", allocationBaseHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", allocationBaseHandler.List)
		})
		r.Route("/api/cost-center", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", costCenterHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", costCenterHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/cadastro", costCenterManutHandler.ListCadastro)
			// Cadastro único com gestão, orçamento, árvore e aprovação de requisição.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/gestao", costCenterGestaoHandler.Centros)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/usuarios", costCenterGestaoHandler.Usuarios)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/orcamento", costCenterGestaoHandler.Orcamento)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/orcamento", costCenterGestaoHandler.SalvarOrcamento)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/arvore", costCenterGestaoHandler.Arvore)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/aprovacoes", costCenterGestaoHandler.Aprovacoes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/aprovacoes/{id}/aprovar", costCenterGestaoHandler.Aprovar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/aprovacoes/{id}/reprovar", costCenterGestaoHandler.Reprovar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{costCenterCode}/gestao", costCenterGestaoHandler.SalvarGestao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{costCenterCode}", costCenterHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{costCenterCode}/uso", costCenterManutHandler.UsoCentro)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{costCenterCode}", costCenterManutHandler.UpdateCentro)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/{costCenterCode}", costCenterManutHandler.DeleteCentro)
		})
		r.Route("/api/setores", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/", setorHandler.Setores)
			r.With(httpmw.RequireRole("ADMIN")).Put("/", setorHandler.SalvarSetor)
			r.With(httpmw.RequireRole("ADMIN")).Put("/{codigo}/membros", setorHandler.DefinirMembros)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/grupos/{grupo}/responsaveis", setorHandler.ResponsaveisDoGrupo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/grupos/{grupo}/responsaveis", setorHandler.SalvarResponsaveis)
		})
		r.Route("/api/delivery-promise-params", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", deliveryPromiseParamsHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/update", deliveryPromiseParamsHandler.Update)
		})
		r.Route("/api/delivery-promise", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/occupation", deliveryPromiseHandler.Occupation)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/simular", deliveryPromiseHandler.Simular)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/lines", deliveryPromiseHandler.ListarLinhas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/lines", deliveryPromiseHandler.SalvarLinha)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/tank-reservations", deliveryPromiseHandler.ReserveTank)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/tank-reservations/{code}", deliveryPromiseHandler.CancelReservation)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/tank-reservations/expire", deliveryPromiseHandler.ExpireReservations)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/reschedule", deliveryPromiseHandler.Reschedule)
		})
		r.Route("/api/delivery-reschedule", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", deliveryRescheduleHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list/{sales_order_code}", deliveryRescheduleHandler.ListByOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/preview/{sales_order_code}", deliveryRescheduleHandler.Preview)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/batch", deliveryRescheduleHandler.CreateBatch)
		})
		r.Route("/api/independent-demand", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", independentDemandHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", independentDemandHandler.CreateUma)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/update/{code}", independentDemandHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/delete/{code}", independentDemandHandler.Delete)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list-from-date/{date}", independentDemandHandler.ListFromDate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list-by-item/{itemCode}", independentDemandHandler.ListByItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", independentDemandHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/get-by-code/{code}", independentDemandHandler.GetByCode)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/consumo", independentDemandHandler.Consumo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/cancelar", independentDemandHandler.Cancelar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/encerrar", independentDemandHandler.Encerrar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/atender", independentDemandHandler.Atender)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/gerar-of", independentDemandHandler.GerarOF)
		})
		r.Route("/api/projects", func(r chi.Router) {
			r.Use(httpmw.RequireRole("ADMIN", "USER"))
			r.Mount("/", projectHandler.Routes())
		})
		r.Route("/api/industrial-calendar", func(r chi.Router) {
			r.Use(httpmw.RequireRole("ADMIN", "USER"))
			r.Mount("/", industrialCalendarHandler.Routes())
		})
		r.Route("/api/machine", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", machineHandler.CreateMachine)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", machineHandler.ListMachines)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", machineHandler.GetMachineByCode)
			// Alterar o cadastro: o caso de uso existia sem rota, então máquina
			// e tipo só podiam ser criados e excluídos, nunca corrigidos.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", machineHandler.UpdateMachine)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/{code}", machineHandler.DeleteMachine)
			r.Route("/consumables", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", machineConsumableHandler.Upsert)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", machineConsumableHandler.List)
				r.With(httpmw.RequireRole("ADMIN")).Delete("/{id}", machineConsumableHandler.Delete)
			})
			r.Route("/types", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", machineHandler.CreateType)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", machineHandler.ListTypes)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", machineHandler.GetTypeByCode)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", machineHandler.UpdateType)
				r.With(httpmw.RequireRole("ADMIN")).Delete("/{code}", machineHandler.DeleteType)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/machines", machineHandler.ListMachinesByType)
				// Equipe do posto (migração 539): operadores por máquina e quem opera.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/crew", employeeHealthHandler.Crew)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/crew", employeeHealthHandler.SaveCrew)
			})
			r.Route("/time", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", machineHandler.CreateItemTime)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", machineHandler.ListItemTimes)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}", machineHandler.GetItemTime)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/production/calculate", machineHandler.CalculateProductionTime)
			})
			r.Route("/schedule", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", machineHandler.CreateSchedule)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", machineHandler.ListSchedules)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}", machineHandler.GetSchedule)
				// Sequenciamento da fila da máquina: o caso de uso já existia,
				// mas não tinha rota — a fila só podia crescer, nunca ser
				// reordenada, ter o apontamento corrigido ou o slot removido.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/reorder", machineHandler.ReorderSchedule)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/status", machineHandler.UpdateScheduleStatus)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/times", machineHandler.UpdateScheduleTimes)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", machineHandler.DeleteSchedule)
			})
		})
		r.Route("/api/mrp-calculation", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/run", mrpHandler.Run)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/profile/{item_code}/{plan_code}", mrpHandler.GetProfile)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/profile/{item_code}/{plan_code}/operational", mrpHandler.ConsultProfile)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/configured-rules", mrpHandler.CreateConfiguredRule)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/configured-rules/{item_code}", mrpHandler.ListConfiguredRules)
			// MRP suggestion bridge: list suggestions for a plan, firm one into planned_orders
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/suggestions/{plan_code}", mrpHandler.ListSuggestions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/suggestions/{code}/firm", mrpHandler.FirmarSugestao)
			// Pegging do último cálculo: origens, cadeia para baixo e para cima.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pegging/{plan_code}/roots", peggingHandler.Roots)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pegging/{plan_code}/down", peggingHandler.Down)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pegging/{plan_code}/up", peggingHandler.Up)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pegging/sales-order/{order_code}", peggingHandler.SalesOrder)
		})
		r.Route("/api/item-calendar-promise", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", itemCalendarPromiseHandler.UpsertDay)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{item_code}/{mask}/{year}/{month}", itemCalendarPromiseHandler.ListMonth)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{item_code}/{mask}/{year}/{month}/workdays", itemCalendarPromiseHandler.GetWorkdays)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{item_code}/{mask}/{year}/{month}/{day}", itemCalendarPromiseHandler.GetDay)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{item_code}/{mask}/{year}/{month}/{day}", itemCalendarPromiseHandler.DeleteDay)
		})
		r.Route("/api/order-priority", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", opHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", opHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/find/{value}", opHandler.FindByValue)
		})
		r.Route("/api/overhead-allocation", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", overHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", overHandler.List)
		})
		r.Route("/api/planned-order", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", plannedHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", plannedHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/firm", plannedHandler.Firm)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/transition", plannedHandler.Transition)
		})
		r.Route("/api/production-order", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN")).Post("/scanner/tokens", prodOrderHandler.CreateScanToken)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR"), httpmw.RequirePermission(httpmw.PermProductionReport)).Post("/scanner/scan", prodOrderHandler.Scan)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", prodOrderHandler.Create)
			// O posto precisa ACHAR a ordem antes de apontar nela; sem a lista, a
			// tela do operador abre vazia e o perfil não serve para nada.
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/list", prodOrderHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR"), httpmw.RequirePermission(httpmw.PermProductionReport)).Get("/shop-floor-lookups", prodOrderHandler.CadastrosDoPosto)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/maintenance", prodOrderHandler.Maintenance)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/delivery-candidates", prodOrderHandler.DeliveryCandidates)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/material-availability", prodOrderHandler.MaterialAvailabilitySummary)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}", prodOrderHandler.GetByCode)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}", prodOrderHandler.Maintain)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}/origin", prodOrderHandler.Origin)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/operational", prodOrderHandler.Operational)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/pdf", prodOrderHandler.PDF)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/start", prodOrderHandler.Start)
			// Documentos da OF: o posto lê e dá ciência; o PCP atualiza a revisão.
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/documents", ofDocumentoHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/documents/events", ofDocumentoHandler.Eventos)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR"), httpmw.RequirePermission(httpmw.PermProductionReport)).Post("/{id}/documents/{linha}/ack", ofDocumentoHandler.Ciencia)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/documents/refresh", ofDocumentoHandler.Atualizar)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/documents/{doc}/files/{arquivo}/download", ofDocumentoHandler.Download)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR"), httpmw.RequirePermission(httpmw.PermProductionReport), httpmw.RequireIdempotencyKey).Post("/appointment", prodOrderHandler.AddAppointment)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR"), httpmw.RequirePermission(httpmw.PermProductionReport)).Post("/consumption", prodOrderHandler.AddConsumption)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/complete", prodOrderHandler.Complete)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/close", prodOrderHandler.Close)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/cancel", prodOrderHandler.Cancel)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/appointments", prodOrderHandler.GetAppointments)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/consumptions", prodOrderHandler.GetConsumptions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/settle-cost", prodOrderHandler.SettleCost)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/cost", prodOrderHandler.GetCost)
			r.With(httpmw.RequireRole("ADMIN")).Post("/costs/resettle", prodOrderHandler.ReapurarCustos)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR"), httpmw.RequirePermission(httpmw.PermProductionReport)).Post("/{id}/scrap-return", prodOrderHandler.ReturnScrap)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/operations/explode", prodOrderHandler.ExplodeRoute)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/operations", prodOrderHandler.ListOrderOperations)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR"), httpmw.RequirePermission(httpmw.PermProductionReport)).Post("/operations/advance", prodOrderHandler.AdvanceOperation)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/materials", prodOrderHandler.ListMaterials)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/material-availability", prodOrderHandler.MaterialAvailability)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{id}/chain", prodOrderHandler.Chain)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/materials", prodOrderHandler.AddMaterial)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/materials/replace", prodOrderHandler.ReplaceMaterial)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/materials/{materialID}", prodOrderHandler.DeleteMaterial)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/materials/lots", prodOrderHandler.AllocateLots)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/materials/lots/batch", prodOrderHandler.AllocateLotsBatch)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/scrap-destinations", prodOrderHandler.AddScrapDestination)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/scrap-destinations/{destinationID}", prodOrderHandler.UpdateScrapDestination)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/scrap-destinations/{destinationID}", prodOrderHandler.DeleteScrapDestination)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/wms-settings", prodOrderHandler.ConfigureWMS)
			r.With(httpmw.RequireRole("ADMIN")).Put("/manufacturing-stock-settings", prodOrderHandler.ConfigureManufacturingStock)
			r.With(httpmw.RequireRole("ADMIN")).Put("/manufacturing-item-stock-settings", prodOrderHandler.ConfigureManufacturingItemStock)
			r.With(httpmw.RequireRole("ADMIN")).Put("/warehouse-addresses", prodOrderHandler.ConfigureWarehouseAddress)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/temporary-lot", prodOrderHandler.ConfigureTemporaryLot)
		})
		r.Route("/api/mrp-reports", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/profile", mrpReportHandler.Profile)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/availability", mrpReportHandler.Availability)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/grouped-needs", mrpReportHandler.GroupedNeeds)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/explosion/{itemCode}", mrpReportHandler.Explosion)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/reorder-point", mrpReportHandler.ReorderPoint)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/coverage", mrpReportHandler.Coverage)
		})
		// Configurador antigo (`questions`) REMOVIDO — substituído por /api/configurator.
		// BOM header (versão/status/tipo) — as linhas da estrutura ficam em /api/items/structure.
		r.Route("/api/bom-headers", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", bomHeaderHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}", bomHeaderHandler.ListByItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", bomHeaderHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/changes", bomHeaderHandler.Changes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}/status", bomHeaderHandler.UpdateStatus)
		})
		r.Route("/api/warehouse", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", warehouseHandler.CreateWarehouse)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", warehouseHandler.ListWarehouses)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", warehouseHandler.GetWarehouse)
			r.With(httpmw.RequireRole("ADMIN")).Put("/{code}", warehouseHandler.UpdateWarehouse)
		})
		r.Route("/api/pdm", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create-group", groupHandler.CreateGroup)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/groups", groupHandler.ListGroups)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/groups/{code}", groupHandler.GetGroup)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/groups/{code}", groupHandler.UpdateGroup)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create-modifier", modifierHandler.CreateModifier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/modifiers", modifierHandler.ListModifiers)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/modifiers/{id}", modifierHandler.GetModifier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/modifiers/{id}", modifierHandler.UpdateModifier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/modifiers/{id}/abbreviation", pdmPadraoHandler.SalvarAbreviacao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/groups/{code}/modifiers", pdmPadraoHandler.ModificadoresDoGrupo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/groups/{code}/modifiers", pdmPadraoHandler.SalvarModificadoresDoGrupo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/modelo", pdmPadraoHandler.Modelo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/uso", pdmPadraoHandler.Uso)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/atributos", pdmPadraoHandler.SalvarAtributo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/atributos/{id}", pdmPadraoHandler.SalvarAtributo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/atributos/{id}", pdmPadraoHandler.InativarAtributo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/descricao", pdmPadraoHandler.Previa)
		})
		r.Route("/api/enterprise", func(r chi.Router) {
			// Criar empresa é ato de administrador; o criador fica vinculado a ela.
			r.With(httpmw.RequireRole("ADMIN")).Post("/create", enterpriseHandler.CreateEnterprise)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", enterpriseHandler.ListEnterprises)
			// Identificação da empresa da sessão — o único lugar dela (VEMP0100).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/identificacao", enterpriseHandler.Identificacao)
			r.With(httpmw.RequireRole("ADMIN")).Put("/identificacao", enterpriseHandler.AtualizarIdentificacao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", enterpriseHandler.GetEnterprise)
		})
		r.Route("/api/cnpj", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{cnpj}", cnpjHandler.Lookup)
		})
		// Generic report export: POST /api/reports/export?format=xlsx|pdf|csv
		r.Route("/api/reports", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/export", reportExportHandler.Export)
		})
		r.Route("/api/employee", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", employeeHandler.CreateEmployee)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", employeeHandler.ListEmployees)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/by-role/{role}", employeeHandler.ListEmployeesByRole)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", employeeHandler.GetEmployee)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/update", employeeHandler.UpdateEmployee)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/deactivate", employeeHandler.DeactivateEmployee)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/history", employeeHandler.History)
			// O funcionário do usuário logado: qualquer papel (o operador também usa).
			r.Get("/me", employeeHandler.Me)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/users", employeeHandler.CompanyUsers)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/job-positions", employeeHandler.ListJobPositions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/job-positions", employeeHandler.SaveJobPosition)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/job-positions/{id}", employeeHandler.SaveJobPosition)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/job-positions/{id}", employeeHandler.DeleteJobPosition)
			// Chão de fábrica. As regras e o catálogo de habilitações são lidos
			// por qualquer perfil (o posto precisa saber se pede PIN).
			r.Get("/shop-floor/settings", employeeHandler.ShopFloorSettings)
			r.With(httpmw.RequireRole("ADMIN")).Put("/shop-floor/settings", employeeHandler.SaveShopFloorSettings)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/qualifications", employeeHandler.ListQualifications)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/qualifications", employeeHandler.SaveQualification)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/qualifications/{id}", employeeHandler.SaveQualification)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/qualifications/{id}", employeeHandler.DeleteQualification)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/qualifications", employeeHandler.ListEmployeeQualifications)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/qualifications", employeeHandler.GrantQualification)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/qualifications/{id}", employeeHandler.RevokeQualification)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/badge", employeeHandler.SetBadge)
			// O próprio funcionário troca o PIN (o caso de uso confere o vínculo).
			r.Put("/{code}/pin", employeeHandler.SetPIN)
			// Desligamento assistido: o que está com a pessoa e a passagem em lote.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/photo", employeeHandler.GetPhoto)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/photo", employeeHandler.SavePhoto)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/photo", employeeHandler.DeletePhoto)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/leavers/pending", employeeHandler.Leavers)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/pendencies", employeeHandler.Pendencies)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/handover", employeeHandler.TransferPendencies)
			// EPI (NR-6), ferramentas em posse, treinamentos e matriz de competências.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/epi-items", employeeHandler.ListEpiItems)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/epi-items", employeeHandler.SaveEpiItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/epi-items/{id}", employeeHandler.SaveEpiItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/epi-overdue", employeeHandler.OverdueEpi)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/epi-deliveries/{id}/return", employeeHandler.ReturnEpi)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/epi-deliveries/{id}/sign", employeeHandler.SignEpi)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/epi", employeeHandler.ListEpiDeliveries)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/epi", employeeHandler.DeliverEpi)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/tools-available", employeeHandler.AvailableTools)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/tool-custody/{id}/return", employeeHandler.ReturnTool)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/tools", employeeHandler.ListToolCustody)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/tools", employeeHandler.CheckOutTool)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/training-courses", employeeHandler.ListTrainingCourses)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/training-courses", employeeHandler.SaveTrainingCourse)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/training-courses/{id}", employeeHandler.SaveTrainingCourse)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/trainings", employeeHandler.ListEmployeeTrainings)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/trainings", employeeHandler.RecordTraining)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/trainings/{id}/certificate", employeeHandler.SetTrainingCertificate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/trainings/{id}/certificate", employeeHandler.TrainingCertificate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/competency-matrix", employeeHandler.CompetencyMatrix)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/departments/{department}/qualifications", employeeHandler.SetDepartmentQualifications)
		})
		// Dados pessoais, salário, conta e dependentes: módulo RH (LGPD).
		r.Route("/api/employee-rh/payroll", func(r chi.Router) {
			r.Use(httpmw.RequireRole("ADMIN", "USER"))
			r.Get("/", employeeHandler.ListPayrolls)
			r.Get("/suggestion", employeeHandler.PayrollSuggestion)
			r.Post("/", employeeHandler.PostPayroll)
			r.Get("/{id}", employeeHandler.GetPayroll)
			r.Get("/{id}/files/{arquivo}", employeeHandler.PayrollFile)
			r.Post("/{id}/cancel", employeeHandler.CancelPayroll)
		})
		r.Route("/api/employee-rh/{code}", func(r chi.Router) {
			r.Use(httpmw.RequireRole("ADMIN", "USER"))
			r.Get("/personal", employeeHandler.GetPersonalData)
			r.Put("/personal", employeeHandler.SavePersonalData)
			r.Get("/dependents", employeeHandler.ListDependents)
			r.Post("/dependents", employeeHandler.SaveDependent)
			r.Put("/dependents/{id}", employeeHandler.SaveDependent)
			r.Delete("/dependents/{id}", employeeHandler.DeleteDependent)
			// Ausências e ASO (migração 539): dado de RH/saúde.
			r.Get("/absences", employeeHealthHandler.Absences)
			r.Get("/absences/impact", employeeHealthHandler.AbsenceImpact)
			r.Get("/vacation-periods", employeeHealthHandler.VacationPeriods)
			r.Post("/absences", employeeHealthHandler.AddAbsence)
			r.Delete("/absences/{id}", employeeHealthHandler.DeleteAbsence)
			r.Get("/absences/{id}/file", employeeHealthHandler.AbsenceFile)
			r.Get("/exams", employeeHealthHandler.Exams)
			r.Post("/exams", employeeHealthHandler.AddExam)
			r.Delete("/exams/{id}", employeeHealthHandler.DeleteExam)
			r.Get("/exams/{id}/file", employeeHealthHandler.ExamFile)
			// LGPD (migração 544): acessos, relatório do titular e anonimização.
			r.Get("/payslips", employeeHandler.Payslips)
			r.Get("/payslips/{run}", employeeHandler.Payslip)
			r.Get("/lgpd", employeeLGPDHandler.Situacao)
			r.Get("/lgpd/report", employeeLGPDHandler.Relatorio)
			r.Get("/lgpd/report/pdf", employeeLGPDHandler.RelatorioPDF)
			r.Post("/lgpd/anonymize", employeeLGPDHandler.Anonimizar)
		})
		// Provisão mensal de férias e 13º (migração 541).
		r.Route("/api/employee-rh/provisions", func(r chi.Router) {
			r.Use(httpmw.RequireRole("ADMIN", "USER"))
			r.Get("/", employeeProvisionHandler.List)
			r.Get("/preview", employeeProvisionHandler.Preview)
			r.Post("/", employeeProvisionHandler.Post)
			r.Get("/{id}", employeeProvisionHandler.Get)
			r.Post("/{id}/cancel", employeeProvisionHandler.Cancel)
		})
		// Ponto (AFD do relógio) e banco de horas (migração 543).
		r.Route("/api/employee-rh/ponto", func(r chi.Router) {
			r.Use(httpmw.RequireRole("ADMIN", "USER"))
			r.Get("/settings", employeePontoHandler.Configuracao)
			r.Put("/settings", employeePontoHandler.SalvarConfiguracao)
			r.Get("/schedules", employeePontoHandler.Jornadas)
			r.Post("/schedules", employeePontoHandler.IncluirJornada)
			r.Put("/schedules/{id}", employeePontoHandler.AlterarJornada)
			r.Delete("/schedules/{id}", employeePontoHandler.ExcluirJornada)
			r.Put("/employees/{code}/schedule", employeePontoHandler.AtribuirJornada)
			r.Get("/imports", employeePontoHandler.Importacoes)
			r.Post("/imports", employeePontoHandler.Importar)
			r.Get("/month", employeePontoHandler.Mes)
			r.Get("/month/{code}", employeePontoHandler.Espelho)
			r.Get("/month/{code}/pdf", employeePontoHandler.EspelhoPDF)
			r.Post("/punches", employeePontoHandler.IncluirBatida)
			r.Post("/punches/{id}/disregard", employeePontoHandler.DesconsiderarBatida)
			r.Get("/closings", employeePontoHandler.Fechamentos)
			r.Post("/closings", employeePontoHandler.Fechar)
			r.Get("/closings/{id}", employeePontoHandler.Fechamento)
			r.Post("/closings/{id}/reopen", employeePontoHandler.Reabrir)
			r.Get("/closings/{id}/csv", employeePontoHandler.CSV)
			r.Get("/closings/{id}/accountant", employeePontoHandler.Variaveis)
			r.Get("/accountant-layout", employeePontoHandler.LayoutContador)
			r.Put("/accountant-layout", employeePontoHandler.SalvarLayoutContador)
		})
		r.Route("/api/employee-rh/health", func(r chi.Router) {
			r.Use(httpmw.RequireRole("ADMIN", "USER"))
			r.Get("/absences", employeeHealthHandler.AbsencesBetween)
			r.Get("/exams-due", employeeHealthHandler.ExamsDue)
			r.Get("/labor-charges", employeeHealthHandler.LaborCharges)
			r.Put("/labor-charges", employeeHealthHandler.SaveLaborCharges)
		})
		r.Route("/api/planning-policy", func(r chi.Router) {
			r.Use(httpmw.RequireRole("ADMIN", "USER"))
			r.Get("/", planningPolicyHandler.List)
			r.Post("/", planningPolicyHandler.Create)
			r.Get("/efetiva", planningPolicyHandler.Effective)
			r.Get("/{id}", planningPolicyHandler.Get)
			r.Put("/{id}", planningPolicyHandler.Update)
			r.Delete("/{id}", planningPolicyHandler.Delete)
		})
		r.Route("/api/planning-params", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", planningParamsHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{number}", planningParamsHandler.GetByNumber)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/update", planningParamsHandler.Update)
		})
		r.Route("/api/production-plan", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", productionPlanHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", productionPlanHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", productionPlanHandler.GetByCode)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/update", productionPlanHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", productionPlanHandler.Delete)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/inter-factories", productionPlanHandler.ListInterFactories)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/inter-factories", productionPlanHandler.ReplaceInterFactories)
		})
		r.Route("/api/restriction", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", restrictionHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", restrictionHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", restrictionHandler.GetByCode)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}", restrictionHandler.GetByItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/customer/{customerCode}", restrictionHandler.GetByCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/evaluate", restrictionHandler.Evaluate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", restrictionHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/deactivate", restrictionHandler.Deactivate)
		})
		r.Route("/api/restriction-reason", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", restrictionReasonHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", restrictionReasonHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", restrictionReasonHandler.GetByCode)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", restrictionReasonHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", restrictionReasonHandler.Delete)
		})
		r.Route("/api/sales-division", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", salesDivisionHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", salesDivisionHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", salesDivisionHandler.GetByCode)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", salesDivisionHandler.Update)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/{code}", salesDivisionHandler.Delete)
			r.With(httpmw.RequireRole("ADMIN")).Patch("/{code}/status", salesDivisionHandler.SetStatus)
		})
		// Beneficiamento / estoque de terceiros. Consultar é de USER; movimentar,
		// bloquear e encerrar mexem em saldo de material que não é da empresa e
		// ficam com ADMIN, como o cliente pediu na matriz de responsabilidades.
		r.Route("/api/customer-material", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerMaterialHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/balance", customerMaterialHandler.Saldo)
			// Relatórios do levantamento da Usimac: movimentação (entrada e saída)
			// e horas trabalhadas para o terceiro (apontamento só de horas).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/movements", customerMaterialHandler.RelatorioDeMovimentos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/hours", customerMaterialHandler.HorasDeBeneficiamento)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", customerMaterialHandler.Obter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/items/{itemId}/movements", customerMaterialHandler.Movimentos)
			// Histórico e auditoria da remessa (migração 000371): quem, quando, o
			// que mudou de quê para quê, e por quê. Consulta, por isso USER também.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/audit", customerMaterialHandler.Trilha)
			r.With(httpmw.RequireRole("ADMIN")).Post("/", customerMaterialHandler.Receber)
			r.With(httpmw.RequireRole("ADMIN")).Post("/items/{itemId}/movements", customerMaterialHandler.Movimentar)
			r.With(httpmw.RequireRole("ADMIN")).Post("/{id}/block", customerMaterialHandler.Bloquear)
			r.With(httpmw.RequireRole("ADMIN")).Post("/{id}/unblock", customerMaterialHandler.Desbloquear)
			r.With(httpmw.RequireRole("ADMIN")).Post("/{id}/close", customerMaterialHandler.Encerrar)
			// Faturamento: cria a nota com 5124 + 5902/5903 e baixa o saldo do cliente.
			r.With(httpmw.RequireRole("ADMIN")).Post("/{id}/invoice", customerMaterialHandler.Faturar)
			// O faturamento abre preenchido pelo pedido de beneficiamento.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/invoice-proposal", customerMaterialHandler.PropostaDeFaturamento)
			// Vincula o pedido depois do recebimento e libera o material retido
			// por falta dele.
			r.With(httpmw.RequireRole("ADMIN")).Post("/{id}/sales-order", customerMaterialHandler.VincularPedido)
			r.With(httpmw.RequireRole("ADMIN")).Post("/notes/{id}/discard", customerMaterialHandler.DescartarNota)
			r.With(httpmw.RequireRole("ADMIN")).Post("/hours/{id}/sales-order", customerMaterialHandler.VincularPedidoDaOF)
			// Estorno da baixa de uma nota. O cancelamento da NF-e já dispara isto;
			// a rota conclui o caso em que o cancelamento passou e o estorno falhou.
			r.With(httpmw.RequireRole("ADMIN")).Post("/notes/{fiscalExitId}/reverse", customerMaterialHandler.Estornar)
		})

		r.Route("/api/shipping-carriers", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", shippingCarrierHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/quote", shippingCarrierHandler.Quote)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier/{supplierCode}", shippingCarrierHandler.GetBySupplier)
			// Cadastros de apoio da transportadora (antes das rotas /{id}).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/vehicle-types", shippingCarrierHandler.ListVehicleTypes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/vehicle-types", shippingCarrierHandler.SaveVehicleType)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/vehicle-types/{typeId}", shippingCarrierHandler.SaveVehicleType)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/vehicle-types/{typeId}", shippingCarrierHandler.DeleteVehicleType)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/occurrence-types", shippingCarrierHandler.ListOccurrenceTypes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/occurrence-types", shippingCarrierHandler.SaveOccurrenceType)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/occurrence-types/{typeId}", shippingCarrierHandler.SaveOccurrenceType)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/occurrence-types/{typeId}", shippingCarrierHandler.DeleteOccurrenceType)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", shippingCarrierHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", shippingCarrierHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}", shippingCarrierHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{id}/status", shippingCarrierHandler.SetStatus)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/usage", shippingCarrierHandler.Usage)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/{id}", shippingCarrierHandler.Delete)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/occurrences", shippingCarrierHandler.ListOccurrences)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/occurrences", shippingCarrierHandler.CreateOccurrence)
		})

		r.Route("/api/sales-order", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/repetir", repetirPedidoHandler.Repetir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", salesOrderHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/customer-po", handler.SalesOrderCustomerPO(&sales_order_uc.SetCustomerPOUseCase{Repo: salesOrderRepo.NewPedidoCompraRepo(app.db.Pool), Auth: authService}))
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/payment-term", handler.SalesOrderPaymentTerm(alterarCondicaoPedidoUC))
			// Sugestão de IPI/ICMS/ST para orçamento e pedido (mesmo cálculo da nota).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/tributacao/simular", simularTributacaoHandler.Simular)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", salesOrderHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/search", salesOrderHandler.Search)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/report", salesOrderHandler.Report)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", salesOrderHandler.GetByCode)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", salesOrderHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/cancel", salesOrderHandler.Cancel)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/analyze", salesOrderHandler.Analyze)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/release", salesOrderHandler.Release)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/attend", salesOrderHandler.Attend)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/conference", salesOrderHandler.Confer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/delay-reason", salesOrderHandler.SaveDelayReason)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/block", salesOrderHandler.Block)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/unblock", salesOrderHandler.Unblock)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/status", salesOrderHandler.ChangeStatus)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/representatives", salesCommissionHandler.ListOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/representatives", salesCommissionHandler.SaveOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/customer/{customerCode}", salesOrderHandler.ListByCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/status/{status}", salesOrderHandler.ListByStatus)
			r.Route("/items", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", salesOrderHandler.CreateItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", salesOrderHandler.ListItems)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{itemCode}", salesOrderHandler.UpdateItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{itemCode}/cancel", salesOrderHandler.CancelItem)
			})
		})
		r.Route("/api/sales-quotation", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/parameters", salesQuotationHandler.GetParameters)
			r.With(httpmw.RequireRole("ADMIN")).Put("/parameters", salesQuotationHandler.SaveParameters)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/parameters", salesQuotationHandler.ResetParameters)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/commission-patterns", salesQuotationHandler.ListCommissionPatterns)
			r.With(httpmw.RequireRole("ADMIN")).Post("/commission-patterns", salesQuotationHandler.SaveCommissionPattern)
			r.With(httpmw.RequireRole("ADMIN")).Patch("/commission-patterns/{code}/status", salesQuotationHandler.SetCommissionPatternStatus)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/cancellation-reasons", salesQuotationHandler.ListCancellationReasons)
			r.With(httpmw.RequireRole("ADMIN")).Post("/cancellation-reasons", salesQuotationHandler.SaveCancellationReason)
			r.With(httpmw.RequireRole("ADMIN")).Patch("/cancellation-reasons/{code}/status", salesQuotationHandler.SetCancellationReasonStatus)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", salesQuotationHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", salesQuotationHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/report", salesQuotationHandler.Report)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", salesQuotationHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", salesQuotationHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/cancel", salesQuotationHandler.Cancel)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/attend", salesQuotationHandler.Attend)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/uncancel", salesQuotationHandler.Uncancel)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/status", salesQuotationHandler.ChangeStatus)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/release", salesQuotationHandler.ChangeRelease)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/events", salesQuotationHandler.ListEvents)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/payment-schedule", salesQuotationHandler.PaymentSchedule)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/representatives", salesCommissionHandler.ListQuotation)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/representatives", salesCommissionHandler.SaveQuotation)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/convert-to-order", salesQuotationHandler.Convert)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/dav", salesQuotationHandler.GenerateDAV)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/attachments", salesQuotationHandler.ListAttachments)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/attachments", salesQuotationHandler.CreateAttachment)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/attachments/{attachmentID}", salesQuotationHandler.DownloadAttachment)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/attachments/{attachmentID}", salesQuotationHandler.DeleteAttachment)
			r.Route("/items", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", salesQuotationHandler.CreateItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", salesQuotationHandler.ListItems)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{itemCode}", salesQuotationHandler.UpdateItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{itemCode}/cancel", salesQuotationHandler.CancelItem)
			})
		})
		// Pós-venda: perfil do item, número de série e base instalada.
		r.Route("/api/contratos-venda", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", contratoVendaHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", contratoVendaHandler.Criar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", contratoVendaHandler.Obter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/situacao", contratoVendaHandler.Situacao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/programacao", contratoVendaHandler.Programar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}/programacao/{parcela}", contratoVendaHandler.RemoverParcela)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/chamadas", contratoVendaHandler.Chamar)
		})
		r.Route("/api/parametros-comerciais", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", parametrosComerciaisHandler.Obter)
			r.With(httpmw.RequireRole("ADMIN")).Put("/", parametrosComerciaisHandler.Salvar)
		})
		r.Route("/api/devolucoes-venda", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/previa", devolucaoVendaHandler.Previa)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", devolucaoVendaHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", devolucaoVendaHandler.Criar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", devolucaoVendaHandler.Obter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/nf", devolucaoVendaHandler.GerarNF)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/efetivar", devolucaoVendaHandler.Efetivar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/cancelamento", devolucaoVendaHandler.Cancelar)
		})
		r.Route("/api/pos-venda", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/perfis", serieHandler.Perfis)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/perfis/{item}", serieHandler.Perfil)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/perfis/{item}", serieHandler.SalvarPerfil)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/series", serieHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/series", serieHandler.Cadastrar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/series/{id}", serieHandler.Obter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/series/{id}/instalacao", serieHandler.Instalar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/series/{id}/transferencia", serieHandler.Transferir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/series/{id}/baixa", serieHandler.Baixar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/series/{id}/garantia-estendida", serieHandler.EstenderGarantia)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/garantia", serieHandler.ConsultarGarantia)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/indicadores", posVendaQualidadeHandler.Indicadores)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/chamados/{code}/capa", posVendaQualidadeHandler.AbrirCAPA)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/recuperacoes", posVendaQualidadeHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recuperacoes", posVendaQualidadeHandler.Abrir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/recuperacoes/{id}", posVendaQualidadeHandler.Obter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recuperacoes/{id}/situacao", posVendaQualidadeHandler.Mudar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recuperacoes/{id}/tratamento", posVendaQualidadeHandler.TratarRecusa)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recuperacoes/doca", posVendaQualidadeHandler.AbrirDaDoca)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/recuperacoes/divergencias-livres", posVendaQualidadeHandler.DivergenciasLivres)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recuperacoes/{id}/provas", posVendaQualidadeHandler.JuntarProva)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/recuperacoes/{id}/provas/{prova}", posVendaQualidadeHandler.TirarProva)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/recuperacoes/{id}/provas/{arquivo}/download", posVendaQualidadeHandler.BaixarProva)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recuperacoes/{id}/enviada", posVendaQualidadeHandler.MarcarEnviada)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/recuperacoes/{id}/pdf", posVendaQualidadeHandler.PDF)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/sla/regras", slaHandler.Regras)
			r.With(httpmw.RequireRole("ADMIN")).Post("/sla/regras", slaHandler.Criar)
			r.With(httpmw.RequireRole("ADMIN")).Put("/sla/regras/{id}", slaHandler.Alterar)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/sla/regras/{id}", slaHandler.Excluir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/sla/painel", slaHandler.Painel)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/sla/expediente", slaHandler.Expediente)
			r.With(httpmw.RequireRole("ADMIN")).Put("/sla/expediente", slaHandler.SalvarExpediente)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/os-parametros", osHandler.Parametros)
			r.With(httpmw.RequireRole("ADMIN")).Put("/os-parametros", osHandler.SalvarParametros)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/os", osHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os", osHandler.Abrir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/os/{id}", osHandler.Obter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os/{id}/agenda", osHandler.Agendar())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os/{id}/inicio", osHandler.Iniciar())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os/{id}/conclusao", osHandler.Concluir())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os/{id}/reabertura", osHandler.Reabrir())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os/{id}/cancelamento", osHandler.Cancelar())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os/{id}/faturamento", osHandler.Faturar())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os/{id}/horas", osHandler.AddHora())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os/{id}/pecas", osHandler.AddPeca())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/os/{id}/despesas", osHandler.AddDespesa())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/os/{id}/{tipo}/{lancamento}", osHandler.Remover)
		})
		// Envio de arquivos em partes (qualquer usuário autenticado, limitado pela
		// cota da empresa). Download só pelo módulo dono do arquivo.
		r.Route("/api/arquivos", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/formatos", arquivoHandler.Formatos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/envios", arquivoHandler.IniciarEnvio)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/envios/{id}", arquivoHandler.Envio)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/envios/{id}/partes", arquivoHandler.EnviarParte)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/envios/{id}/concluir", arquivoHandler.Concluir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/envios/{id}", arquivoHandler.Cancelar)
			// Limites: só leitura. Quem altera é a VentureERP (deploy/production/limite-arquivos.sh).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/parametros", arquivoHandler.Parametros)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/espaco", arquivoHandler.Espaco)
			r.With(httpmw.RequireRole("ADMIN")).Post("/espaco/remover", arquivoHandler.RemoverConteudo)
		})
		r.Route("/api/technical-assistance", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/defect-groups", technicalAssistanceHandler.CreateDefectGroup)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/defect-groups", technicalAssistanceHandler.ListDefectGroups)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/defect-reasons", technicalAssistanceHandler.CreateDefectReason)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/defect-reasons", technicalAssistanceHandler.ListDefectReasons)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/warranty-responsibles", technicalAssistanceHandler.CreateWarrantyResponsible)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/warranty-responsibles", technicalAssistanceHandler.ListWarrantyResponsibles)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calls", technicalAssistanceHandler.CreateCall)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls", technicalAssistanceHandler.ListCalls)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls/report", technicalAssistanceHandler.Report)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls/{code}", technicalAssistanceHandler.GetCall)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calls/{code}/items", technicalAssistanceHandler.AddCallItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calls/{code}/return-notes", technicalAssistanceHandler.AddReturnNote)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calls/{code}/generate-orders", technicalAssistanceHandler.GenerateOrders)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/calls/{code}/status", technicalAssistanceHandler.UpdateStatus)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calls/{code}/rmas", technicalAssistanceHandler.CreateRMA)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls/{code}/rmas", technicalAssistanceHandler.ListRMAs)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/rmas/{rmaCode}", technicalAssistanceHandler.GetRMA)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/rmas/{rmaCode}/transition", technicalAssistanceHandler.TransitionRMA)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/rmas/{rmaCode}/evidences", technicalAssistanceHandler.AddRMAEvidence)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/rmas/{rmaCode}/evidences", technicalAssistanceHandler.ListRMAEvidences)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/rmas/{rmaCode}/evidences/{evidenceID}", technicalAssistanceHandler.DownloadRMAEvidence)
		})
		r.Route("/api/consumer-service", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/call-types", consumerServiceHandler.CreateCallType)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/call-types", consumerServiceHandler.ListCallTypes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/knowledge-sources", consumerServiceHandler.CreateKnowledgeSource)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/knowledge-sources", consumerServiceHandler.ListKnowledgeSources)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/consumers", consumerServiceHandler.CreateConsumer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/consumers", consumerServiceHandler.ListConsumers)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/consumers/labels", consumerServiceHandler.ListConsumers)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/consumers/{code}", consumerServiceHandler.GetConsumer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/consumers/{code}", consumerServiceHandler.UpdateConsumer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/consumers/{code}/phones", consumerServiceHandler.AddConsumerPhone)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/consumers/{code}/emails", consumerServiceHandler.AddConsumerEmail)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/consumers/{code}/contacts", consumerServiceHandler.AddConsumerContact)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/customer-contacts", consumerServiceHandler.CreateCustomerContact)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/customer-contacts", consumerServiceHandler.ListCustomerContacts)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/customer-contacts/report", consumerServiceHandler.ListCustomerContacts)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calls", consumerServiceHandler.CreateCall)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls", consumerServiceHandler.ListCalls)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls/report", consumerServiceHandler.ReportCalls)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls/labels", consumerServiceHandler.ListConsumers)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls/{code}", consumerServiceHandler.GetCall)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/calls/{code}", consumerServiceHandler.UpdateCall)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calls/{code}/returns", consumerServiceHandler.AddCallReturn)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calls/{code}/attachments", consumerServiceHandler.AddCallAttachment)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls/{code}/attachments", consumerServiceHandler.ListCallAttachments)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calls/{code}/attachments/{attachmentCode}/download", consumerServiceHandler.DownloadCallAttachment)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/calls/{code}/attachments/{attachmentCode}", consumerServiceHandler.DeleteCallAttachment)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calls/{code}/checklist", consumerServiceHandler.AddChecklistItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/calls/checklist/{itemCode}", consumerServiceHandler.SetChecklistItemDone)
		})
		r.Route("/api/recurring-sales", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN")).Put("/parameters", recurringSalesHandler.UpsertParameters)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/parameters/{enterpriseCode}", recurringSalesHandler.GetParameters)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/adjustment-dates", recurringSalesHandler.CreateAdjustmentDate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/adjustment-dates", recurringSalesHandler.ListAdjustmentDates)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", recurringSalesHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", recurringSalesHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/monthly-revenue", recurringSalesHandler.RevenueProjection)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/future-commissions", recurringSalesHandler.CommissionProjection)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/adjustments/calculate", recurringSalesHandler.CalculateAdjustment)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", recurringSalesHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", recurringSalesHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/representatives", recurringSalesHandler.AddRepresentative)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/generate-order", recurringSalesHandler.MarkOrderGenerated)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/generated-order", recurringSalesHandler.ClearGeneratedOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/cancel", recurringSalesHandler.Cancel)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/recalculate-adjustment", recurringSalesHandler.RecalculateAdjustment)
		})
		r.Route("/api/commercial-commissions", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN")).Put("/settings", commercialCommissionHandler.UpsertSettings)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/settings", commercialCommissionHandler.GetSettings)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/ledger", commercialCommissionHandler.List)
			r.With(httpmw.RequireRole("ADMIN")).Post("/ledger/{code}/{action}", commercialCommissionHandler.Transition)
		})
		r.Route("/api/representatives", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", representativeHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", representativeHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/report", representativeHandler.Report)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/follow-up", representativeHandler.FollowUp)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", representativeHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", representativeHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/block", representativeHandler.Block)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/unblock", representativeHandler.Unblock)
			r.Route("/types", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", representativeHandler.CreateType)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", representativeHandler.ListTypes)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", representativeHandler.GetType)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", representativeHandler.UpdateType)
			})
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/enterprises", representativeHandler.AddEnterprise)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/accounting", representativeHandler.AddAccounting)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/regions", representativeHandler.AddRegion)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/segments", representativeHandler.AddSegment)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/sales-plans", representativeHandler.AddSalesPlan)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/sales-plans", representativeHandler.ListSalesPlans)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/interests", representativeHandler.AddInterest)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/interest-classifications", representativeHandler.ListInterestClassifications)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/phones", representativeHandler.AddPhone)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/emails", representativeHandler.AddEmail)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/correspondence-addresses", representativeHandler.AddCorrespondenceAddress)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contacts", representativeHandler.AddContact)
		})
		r.Route("/api/sales-goals", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", salesGoalHandler.CreateGoal)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", salesGoalHandler.ListGoals)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/report", salesGoalHandler.Report)
			r.Route("/periods", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", salesGoalHandler.CreatePeriod)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", salesGoalHandler.ListPeriods)
			})
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/items", salesGoalHandler.AddGoalItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/group-targets", salesGoalHandler.UpsertGroupTarget)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/group-customers", salesGoalHandler.AddGroupCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/balances", salesGoalHandler.UpsertBalance)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", salesGoalHandler.GetGoal)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", salesGoalHandler.UpdateGoal)
		})
		r.Route("/api/purchase-order", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", purchaseOrderHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", purchaseOrderHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", purchaseOrderHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/consultation", purchaseOrderHandler.Consult)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/acompanhamento", poComprasHandler.Acompanhamento)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/historico-preco", poComprasHandler.HistoricoPreco)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/previsao-pagamentos", poComprasHandler.PrevisaoGeral)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/para-conferir", purchaseOrderHandler.ParaConferir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/para-conferir", purchaseOrderHandler.LinhasParaConferir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/pdf", poComprasHandler.PDF)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/destinatarios", poComprasHandler.Destinatarios)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/envios", poComprasHandler.Envios)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/enviar", poComprasHandler.Enviar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/enviar-whatsapp", poComprasHandler.EnviarWhatsApp)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/notas", poComprasHandler.Notas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/historico", poComprasHandler.AcompanhamentoDoPedido)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/previsao-pagamentos", poComprasHandler.PrevisaoDoPedido)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/items/{lineCode}/followups", poComprasHandler.Followups)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/items/{lineCode}/followups", poComprasHandler.RegistrarFollowup)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/attachments/{attachmentID}/download", purchaseOrderHandler.DownloadAttachment)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", purchaseOrderHandler.GetByCode)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", purchaseOrderHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/cancel", purchaseOrderHandler.Cancel)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier/{supplierCode}", purchaseOrderHandler.ListBySupplier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/status/{status}", purchaseOrderHandler.ListByStatus)
			// MRP purchase suggestions
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/suggestions", purchaseSuggestionHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/suggestions/{code}/approve", purchaseSuggestionHandler.Approve)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/suggestions/{code}/reject", purchaseSuggestionHandler.Reject)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/items", purchaseOrderItemHandler.AddItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/items/{lineCode}", purchaseOrderItemHandler.UpdateItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/items/{lineCode}/cancel", purchaseOrderItemHandler.CancelItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/receipts", purchaseOrderHandler.Receive)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/conference", purchaseOrderHandler.Conferir)
			// Alçada de valores: approve evaluates the limit; authorize releases a
			// blocked order and is restricted to a higher authority (ADMIN).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/approve", purchaseOrderHandler.Approve)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/authorize", purchaseOrderHandler.Authorize) // autorizar em Suprimentos (perfil)
		})
		r.Route("/api/procurement", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/records", procurementHandler.CreateRecord)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/records", procurementHandler.ListRecords)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/records/{id}", procurementHandler.GetRecord)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/records/{id}/status", procurementHandler.UpdateStatus)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/receiving-inspections/{id}/disposition", procurementHandler.DisposeInspection)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/supplier-scorecards", procurementHandler.CreateSupplierScorecard)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/suppliers/{supplierCode}/scorecards", procurementHandler.ListSupplierScorecards)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/receiving-inspection-routes", procurementHandler.CreateReceivingInspectionRoute)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/receiving-inspection-routes", procurementHandler.ListReceivingInspectionRoutes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/receiving-inspection-routes/{id}", procurementHandler.GetReceivingInspectionRoute)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/receiving-inspection-orders", procurementHandler.GenerateReceivingInspectionOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/receiving-inspection-orders", procurementHandler.ListReceivingInspectionOrders)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/receiving-inspection-orders/{id}", procurementHandler.GetReceivingInspectionOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/receiving-inspection-orders/{id}/results", procurementHandler.RecordReceivingInspectionResult)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/receiving-inspection-orders/{id}/analysis", procurementHandler.AnalyzeReceivingInspectionOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/receiving-inspection-orders/{id}/quality-reports", procurementHandler.LinkReceivingInspectionQualityReport)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/receiving-inspection-orders/{id}/quality-reports", procurementHandler.ListReceivingInspectionQualityReports)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/receiving-inspection-orders/{id}/quality-reports/{reportID}", procurementHandler.UnlinkReceivingInspectionQualityReport)
			// IQF auto-computation from real inspection/delivery data.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/supplier-scorecards/compute", procurementHandler.ComputeSupplierScorecard)
			// IQF por recebimento (prazo, quantidade, qualidade, documentação).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier-iqf", iqfHandler.Resumos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier-evaluation/criteria", iqfHandler.Criterios)
			r.With(httpmw.RequireRole("ADMIN")).Put("/supplier-evaluation/criteria", iqfHandler.SalvarCriterios)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier-evaluation/suppliers/{supplierCode}", iqfHandler.Fornecedor)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier-evaluation/suppliers/{supplierCode}/pdf", iqfHandler.Relatorio)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier-evaluation/ranking", iqfHandler.Ranking)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier-evaluation/receipts", iqfHandler.DetalheDoRecebimento)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/supplier-evaluation/checklists", iqfHandler.ResponderChecklist)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/supplier-evaluation/corrections", iqfHandler.Corrigir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/supplier-evaluation/corrections/{recebimento}/{criterio}", iqfHandler.RemoverCorrecao)
			// Alçada de valores (approval limits).
			r.With(httpmw.RequireRole("ADMIN")).Post("/approval-limits", procurementHandler.CreateApprovalLimit)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/approval-limits", procurementHandler.ListApprovalLimits)
			// Contratos de fornecedores.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/supplier-contracts", procurementHandler.CreateSupplierContract)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier-contracts", procurementHandler.ListSupplierContracts)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier-contracts/{id}", procurementHandler.GetSupplierContract)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/supplier-contracts/{id}/status", procurementHandler.UpdateSupplierContractStatus)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/supplier-contracts/{id}/consume", procurementHandler.ConsumeSupplierContract)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier-contracts/{id}/terms", contratoProgramadoHandler.Termos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/supplier-contracts/{id}/terms", contratoProgramadoHandler.SalvarTermos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/supplier-contracts/{id}/not-renew", contratoProgramadoHandler.NaoRenovar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/supplier-contracts/{id}/process", contratoProgramadoHandler.Processar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/economic-indices", contratoProgramadoHandler.Indices)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/economic-indices/refresh", contratoProgramadoHandler.AtualizarIndices)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/economic-indices/{code}/values", contratoProgramadoHandler.SalvarValorManual)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/economic-indices/{code}/values/{competence}", contratoProgramadoHandler.RemoverValorManual)
			// Histórico consolidado de movimentações de compra.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/purchase-movements", procurementHandler.ListPurchaseMovementHistory)
			// Aviso de recebimento + divergências (FAVR).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/receiving-notices", procurementHandler.CreateReceivingNotice)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/receiving-notices", procurementHandler.ListReceivingNotices)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/receiving-notices/{id}", procurementHandler.GetReceivingNotice)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/receiving-notices/{id}/status", procurementHandler.UpdateReceivingNoticeStatus)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/receiving-divergences", procurementHandler.CreateReceivingDivergence)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/receiving-divergences", procurementHandler.ListReceivingDivergences)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/receiving-divergences/{id}/resolution", procurementHandler.ResolveReceivingDivergence)
			// EDI de fornecedores (FEDS).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/edi-messages", procurementHandler.CreateEDIMessage)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/edi-messages", procurementHandler.ListEDIMessages)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/edi-messages/{id}", procurementHandler.GetEDIMessage)
			// Importação / nacionalização com custo (FREC0203 / FIMP).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/import-processes", procurementHandler.CreateImportProcess)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/import-processes", procurementHandler.ListImportProcesses)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/import-processes/{id}", procurementHandler.GetImportProcess)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/import-processes/{id}/recompute", procurementHandler.RecomputeImportProcess)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/import-processes/{id}/status", procurementHandler.UpdateImportProcessStatus)
			// Parâmetros de suprimentos (FUTL0125).
			r.With(httpmw.RequireRole("ADMIN")).Put("/parameters", procurementHandler.UpsertParameter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/parameters", procurementHandler.ListParameters)
			// Homologação de fornecedor (FAVF0203).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/supplier-homologations", procurementHandler.CreateSupplierHomologation)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/suppliers/{supplierCode}/homologations", procurementHandler.ListSupplierHomologations)
			// Geração de itens por fornecedor a partir do histórico (FFOR0204).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/suppliers/{supplierCode}/generate-items", procurementHandler.GenerateItemSuppliers)
		})
		r.Route("/api/sales-forecast", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", salesForecastHandler.CreateForecast)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create-monthly", salesForecastHandler.CreateMonthlyForecast)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/generate", salesForecastHandler.GenerateForecast)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list/{year}", salesForecastHandler.ListForecasts)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}", salesForecastHandler.GetForecastByItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/actuals", salesForecastHandler.ListActuals)
			r.Route("/blocks", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", salesForecastHandler.CreateBlock)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", salesForecastHandler.ListBlocks)
			})
			r.Route("/appropriation", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", salesForecastHandler.CreateAppropriation)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", salesForecastHandler.ListAppropriations)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/set-default", salesForecastHandler.SetDefaultAppropriation)
			})
		})
		r.Route("/api/stock", func(r chi.Router) {
			// Operações além do lançamento: transferência entre almoxarifados,
			// estorno, kardex, posição em data, reposição, análise e requisição
			// ao almoxarifado.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/transfers", estoqueHandler.Transferir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/scan", estoqueHandler.ResolverLeitura)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/transit", estoqueHandler.Transitos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/transit", estoqueHandler.EnviarParaTransito)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/transit/{id}/settle", estoqueHandler.BaixarTransito)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/kardex/{itemCode}", estoqueHandler.Kardex)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/position", estoqueHandler.Posicao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/replenishment", estoqueHandler.Reposicao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/replenishment/purchase-requisition", estoqueHandler.ReposicaoParaRequisicao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/replenishment/generate", estoqueHandler.GerarReposicao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/replenishment/policies", estoqueHandler.PoliticasDeReposicao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/replenishment/policies", estoqueHandler.SalvarPoliticaDeReposicao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/replenishment/policies/{id}", estoqueHandler.ExcluirPoliticaDeReposicao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/analysis", estoqueHandler.Analise)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/accuracy", estoqueHandler.Acuracidade)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/aging", estoqueHandler.IdadeDoEstoque)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/aging/lots", estoqueHandler.IdadeDosLotes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/kanban", estoqueHandler.CartoesKanban)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/kanban", estoqueHandler.SalvarCartaoKanban)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/kanban/{id}/trigger", estoqueHandler.AcionarCartaoKanban)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/replenishment/suggest-levels", estoqueHandler.NiveisPeloConsumo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/lots/expiring", estoqueHandler.LotesAVencer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/closings", estoqueHandler.Fechamentos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/closings/simulate", estoqueHandler.SimularFechamento)
			r.With(httpmw.RequireRole("ADMIN")).Post("/closings", estoqueHandler.FecharMes)
			r.With(httpmw.RequireRole("ADMIN")).Post("/closings/{id}/reopen", estoqueHandler.ReabrirMes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/lot-statuses", estoqueHandler.SituacoesLote)
			r.With(httpmw.RequireRole("ADMIN")).Put("/lot-statuses", estoqueHandler.SalvarSituacaoLote)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/consignments", estoqueHandler.Consignacoes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/consignments", estoqueHandler.ReceberConsignacao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/consignments/{id}/return", estoqueHandler.DevolverConsignacao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/consignments/{id}/consume", estoqueHandler.ConsumirConsignacao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/cnpj-transfers", estoqueHandler.TransferenciasEntreCNPJs)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/inventory-tolerances", estoqueHandler.ToleranciasPorPerfil)
			r.With(httpmw.RequireRole("ADMIN")).Put("/inventory-tolerances", estoqueHandler.SalvarToleranciaDoPerfil)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/inventory-tolerances/{id}", estoqueHandler.ExcluirToleranciaDoPerfil)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/discrepancy-reasons", estoqueHandler.MotivosDeDivergencia)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/discrepancy-reasons", estoqueHandler.SalvarMotivoDeDivergencia)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/parameters", estoqueHandler.Parametros)
			r.With(httpmw.RequireRole("ADMIN")).Put("/parameters", estoqueHandler.SalvarParametros)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item-control/{itemCode}", estoqueHandler.ControleDoItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/item-control/{itemCode}", estoqueHandler.SalvarControleDoItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/inconsistencies", estoqueHandler.Inconsistencias)
			r.With(httpmw.RequireRole("ADMIN")).Post("/inconsistencies/fix", estoqueHandler.AcertarInconsistencia)
			r.Route("/material-requisitions", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", estoqueHandler.ListarRequisicoes)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", estoqueHandler.CriarRequisicao)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", estoqueHandler.ObterRequisicao)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/issue", estoqueHandler.AtenderRequisicao)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/cancel", estoqueHandler.CancelarRequisicao)
			})
			r.Route("/movements", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/reverse", estoqueHandler.Estornar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", stockHandler.CreateMovement)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", stockHandler.ListMovements)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}", stockHandler.ListMovementsByItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/warehouse/{warehouseId}", stockHandler.ListMovementsByWarehouse)
			})
			r.Route("/separation", func(r chi.Router) {
				// Sugestão de separação: de qual lote e endereço tirar, na ordem
				// FEFO (padrão) ou FIFO.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/suggest/{itemCode}", stockHandler.SugerirSeparacao)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/transfer", stockHandler.TransferirEndereco)
			})
			r.Route("/putaway", func(r chi.Router) {
				// Onde guardar o que chegou: endereço fixo → consolidação →
				// vazio na zona → qualquer um com espaço.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/suggest/{itemCode}", stockHandler.SugerirGuarda)
			})
			r.Route("/waves", func(r chi.Router) {
				// Onda de separação: várias necessidades numa caminhada só, com
				// reserva por endereço para duas ondas não prometerem a mesma peça.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", stockHandler.ListarOndas)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/order-lines/{orderCode}", stockHandler.LinhasDePedidoParaOnda)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/load-lines/{loadCode}", estoqueHandler.LinhasDeCargaParaOnda)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", stockHandler.CriarOnda)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/confirm", stockHandler.ConfirmarOnda)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/cancel", stockHandler.CancelarOnda)
			})
			r.Route("/abc", func(r chi.Router) {
				// Curva ABC pelo valor consumido; alimenta a frequência da
				// contagem cíclica.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recalc", stockHandler.ApurarCurvaABC)
			})
			r.Route("/balances", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/by-address", stockHandler.SaldoPorEndereco)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/get", stockHandler.GetBalance)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", stockHandler.ListBalances)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/warehouse/{warehouseId}", stockHandler.ListBalancesByWarehouse)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}", stockHandler.ListBalancesByItem)
				// ATP com situação do estoque: inspeção e rejeição não são prometíveis.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/atp/{itemCode}", estoqueHandler.ATP)
			})
			r.Route("/lots", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/register", stockHandler.RegisterLot)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/status", estoqueHandler.MudarSituacaoDoLote)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/implant", estoqueHandler.ImplantarLote)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}", stockHandler.ListLotBalances)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/genealogy/{itemCode}/{lot}", stockHandler.GetLotGenealogy)
			})
			r.Route("/consumption-average", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recalc", stockHandler.RecalcConsumptionAverage)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{itemCode}", stockHandler.GetConsumptionAverage)
			})
			r.Route("/reservations", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", stockHandler.ListReservations)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", stockHandler.ReserveStock)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{id}/release", stockHandler.ReleaseReservation)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{id}/consume", stockHandler.ConsumeReservation)
			})
			r.Route("/inventories", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/create", stockHandler.CreateInventory)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/list", stockHandler.ListInventories)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", stockHandler.GetInventory)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/close", stockHandler.CloseInventory)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/count", stockHandler.CountInventoryItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/adjust", stockHandler.AdjustInventoryItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/items", stockHandler.ListInventoryItems)
			})
		})
		// Contrato canônico de inventário; /api/stock/inventories permanece como compatibilidade.
		r.Route("/api/inventory", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", stockHandler.CreateInventory)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", stockHandler.ListInventories)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", stockHandler.GetInventory)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/items", stockHandler.ListInventoryItems)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/close", stockHandler.CloseInventory)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/finish-count", stockHandler.FinishCount)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/recount", stockHandler.RecountInventory)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/notebooks", estoqueHandler.Cadernos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/notebooks", estoqueHandler.GerarCadernos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/notebooks/{number}/printed", estoqueHandler.MarcarCadernoImpresso)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/count", stockHandler.CountInventoryItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/adjust", stockHandler.AdjustInventoryItem)
		})
		r.Route("/api/fiscal", func(r chi.Router) {
			r.With(httpmw.RequirePermission(httpmw.PermFiscalAuthorize)).Post("/manifestacao", fiscalManifestHandler.Manifestar)
			r.With(httpmw.RequirePermission(httpmw.PermFiscalAuthorize)).Post("/inutilizacao", fiscalManifestHandler.Inutilizar)
			r.With(httpmw.RequirePermission(httpmw.PermAdmin)).Post("/ibpt/import", ibptHandler.Import)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/ibpt/lookup", ibptHandler.Lookup)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/entries/create", fiscalHandler.CreateEntry)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/entries/upload-nfe", fiscalHandler.UploadNFE)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/entries/upload-xml", fiscalEntryHandler.UploadXML)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/entries/import-key", fiscalEntryHandler.ImportByKey)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/entries/{code}/conciliacao", fiscalEntryHandler.SaveConciliation)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/entries/{code}/itens/{itemId}/sugestoes", fiscalEntryHandler.SuggestItems)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/entries/{code}/unidades/sugestoes", fiscalEntryHandler.UnitSuggestions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/entries/{code}/unidades/resolver", fiscalEntryHandler.ApplyUnitResolution)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/entries/sugestao-item", sugestaoItemEntradaHandler.Sugerir)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/entries/{code}/xml", fiscalEntryHandler.DownloadXML)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/entries/{code}/approve", fiscalHandler.ApproveEntry)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/entries/{code}/cancelar", fiscalEntryEnterpriseHandler.Cancelar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/entries/{code}/fornecedor", fornecedorDaNotaHandler.Cadastrar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/entries/{code}/itens/{itemId}/cadastrar-item", itemDaNotaHandler.Cadastrar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/entries/{code}/itens/{itemId}/pedidos", fiscalEntryEnterpriseHandler.PedidosDoItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contabilizacao/parametros", fiscalEntryEnterpriseHandler.GetParametrosContabeis)
			r.With(httpmw.RequireRole("ADMIN")).Put("/contabilizacao/parametros", fiscalEntryEnterpriseHandler.SaveParametrosContabeis)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/entries/{code}/devolucao", devolucaoHandler.Previa)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/devolucoes", devolucaoHandler.Criar)
			r.With(httpmw.RequirePermission(httpmw.PermFiscalAuthorize)).Post("/devolucoes/{id}/efetivar", devolucaoHandler.Reprocessar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/fretes", freteHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/fretes", freteHandler.Criar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/fretes/upload-xml", freteHandler.UploadXML)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/fretes/{id}", freteHandler.Obter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/fretes/{id}", freteHandler.Atualizar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/fretes/{id}/lancar", freteHandler.Lancar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/fretes/{id}/cancelar", freteHandler.Cancelar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/recebidas", fiscalEntryEnterpriseHandler.ListarRecebidas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/recebidas/status", fiscalEntryEnterpriseHandler.StatusRecebidas)
			r.With(httpmw.RequireRole("ADMIN")).Put("/recebidas/automatico", fiscalEntryEnterpriseHandler.AutomaticoRecebidas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recebidas/sincronizar", fiscalEntryEnterpriseHandler.SincronizarRecebidas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recebidas/{chave}/manifestar", fiscalEntryEnterpriseHandler.ManifestarRecebida)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/recebidas/{chave}/importar", fiscalEntryEnterpriseHandler.ImportarRecebida)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/entries/list", fiscalHandler.ListEntries)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/entries/lookup", fiscalHandler.LookupEntries)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/entries/{code}", fiscalHandler.GetEntry)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/exits/create", fiscalHandler.CreateExit)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/exits/from-load", fiscalHandler.CreateExitFromLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/destinatario/{code}", destinatarioNotaHandler.DoCliente)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/sugestao-cfop", destinatarioNotaHandler.SugerirCfop)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/sales-order/{code}/previa", faturarPedidoHandler.Previa)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/exits/from-sales-order", faturarPedidoHandler.Faturar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/tributacao/simular", simularTributacaoHandler.Simular)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/exits/{code}/authorize", fiscalHandler.AuthorizeExit)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/exits/{code}/cancel", fiscalHandler.CancelExit)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/exits/{code}/descartar", fiscalHandler.DescartarExit)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/exits/{code}/carta-correcao", fiscalHandler.EmitirCCe)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/list", fiscalHandler.ListExits)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{code}", fiscalHandler.GetExit)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/config", fiscalHandler.GetConfig)
			r.With(httpmw.RequireRole("ADMIN")).Put("/config", fiscalHandler.UpdateConfig)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/config/branding", fiscalBrandingHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/config/logo", fiscalBrandingHandler.Logo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/cte/create", fiscalHandler.CreateCTe)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/cte/list", fiscalHandler.ListCTe)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/cte/{code}", fiscalHandler.GetCTe)
			r.With(httpmw.RequirePermission(httpmw.PermFiscalAuthorize)).Post("/cte/{code}/authorize", cteAuthorizeHandler.Authorize)
			// NFS-e (service invoices)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/nfse/create", nfseHandler.Create)
			r.With(httpmw.RequirePermission(httpmw.PermFiscalAuthorize)).Post("/nfse/{code}/authorize", nfseHandler.Authorize)
			r.With(httpmw.RequirePermission(httpmw.PermFiscalAuthorize)).Post("/nfse/{code}/cancel", nfseHandler.Cancel)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/nfse/list", nfseHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/nfse/{code}", nfseHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/nfse/{code}/xml", nfseHandler.GetXML)
			// NF-e status consultation, CC-e list, DANFE PDF URL
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{id}/status", fiscalHandler.ConsultarNFe)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{id}/pendencias", pendenciasNFeHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/exits/{id}/reprocessar-efeitos", pendenciasNFeHandler.Reprocessar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{id}/cartas-correcao", fiscalHandler.ListCartasCorrecao)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{id}/danfe", fiscalHandler.GetDANFE)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{id}/xml", fiscalHandler.GetExitXML)
			// Prévia da nota: monta o documento que iria para a SEFAZ e lista as
			// pendências, sem transmitir nada.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{id}/previa", previaNFeHandler.Previa)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{id}/previa/pdf", previaNFeHandler.PreviaPDF)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{id}/previa/xml", previaNFeHandler.PreviaXML)
			// Nota de crédito (desconto depois da venda) e de débito (multa e juros) da reforma.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/exits/{id}/nota-ajuste", notaAjusteHandler.Criar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/exits/{id}/itens/{itemId}/cclass-trib", reformaTributariaHandler.DefinirClassTribDaLinha)
			// Número de série das linhas de item que controla série.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/exits/{id}/series", serieHandler.LinhasDaNota)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/exits/{id}/itens/{itemId}/series", serieHandler.DefinirSeriesDaLinha)
			// Reforma tributária (IBS/CBS): tabela oficial, alíquotas por ano e
			// cClassTrib padrão por CFOP. Gravar é configuração fiscal (ADMIN).
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/reforma/classificacoes", reformaTributariaHandler.ListarClassificacoes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/reforma/aliquotas", reformaTributariaHandler.ListarAliquotas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/reforma/modo", reformaTributariaHandler.Modo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/reforma/prontidao", reformaTributariaHandler.Prontidao)
			r.With(httpmw.RequireRole("ADMIN")).Put("/reforma/modo", reformaTributariaHandler.SalvarModo)
			r.With(httpmw.RequireRole("ADMIN")).Put("/reforma/aliquotas/{ano}", reformaTributariaHandler.SalvarAliquotas)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/reforma/aliquotas/{ano}", reformaTributariaHandler.ExcluirAliquotas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/reforma/cfop", reformaTributariaHandler.ListarCFOP)
			r.With(httpmw.RequireRole("ADMIN")).Put("/reforma/cfop/{cfop}", reformaTributariaHandler.SalvarCFOP)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/reforma/cfop/{cfop}", reformaTributariaHandler.ExcluirCFOP)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/reforma/compra-gov", reformaTributariaHandler.CompraGov)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/reforma/credito-presumido", reformaTributariaHandler.CreditoPresumidoResiduos)
			r.With(httpmw.RequireRole("ADMIN")).Put("/reforma/compra-gov/redutor/{ano}", reformaTributariaHandler.SalvarRedutorCompraGov)
			r.With(httpmw.RequireRole("ADMIN")).Put("/reforma/compra-gov/clientes/{code}", reformaTributariaHandler.DefinirEnteDoCliente)
			// NCM tax table management
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/tabelas/ncm", fiscalHandler.UpsertNcmTax)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/tabelas/ncm", fiscalHandler.ListNcmTaxes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/tabelas/ncm/{ncm}", fiscalHandler.DeleteNcmTax)
			// ICMS table management
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/tabelas/icms-interestadual", fiscalHandler.UpsertICMSInterstate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/tabelas/icms-interestadual", fiscalHandler.ListICMSInterstate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/tabelas/icms-interno", fiscalHandler.UpsertICMSInternal)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/tabelas/icms-interno", fiscalHandler.ListICMSInternal)
			// Fiscal params support tables
			r.Route("/support", func(r chi.Router) {
				r.Route("/dispositivos-legais", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN")).Post("/", fiscalParamsHandler.CreateLegalDevice)
					r.With(httpmw.RequireRole("ADMIN")).Put("/", fiscalParamsHandler.UpdateLegalDevice)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", fiscalParamsHandler.ListLegalDevices)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", fiscalParamsHandler.GetLegalDevice)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/tipo/{type}", fiscalParamsHandler.ListLegalDevicesByType)
				})
				r.Route("/cfops", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN")).Post("/", fiscalParamsHandler.CreateCFOP)
					r.With(httpmw.RequireRole("ADMIN")).Put("/", fiscalParamsHandler.UpdateCFOP)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", fiscalParamsHandler.ListCFOPs)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", fiscalParamsHandler.GetCFOP)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/direcao/{direction}", fiscalParamsHandler.ListCFOPsByDirection)
				})
				r.Route("/parametros-icms-ipi", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", fiscalParamsHandler.CreateTaxParam)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", fiscalParamsHandler.UpdateTaxParam)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", fiscalParamsHandler.ListTaxParams)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", fiscalParamsHandler.GetTaxParam)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/uf/{uf}", fiscalParamsHandler.ListTaxParamsByUF)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}", fiscalParamsHandler.ListTaxParamsByItem)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/ncm/{ncmCode}", fiscalParamsHandler.ListTaxParamsByNCM)
				})
				// DAPI Transfer Reasons
				r.Route("/motivos-transferencia-dapi", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsApuracaoHandler.CreateDAPIReason)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", icmsApuracaoHandler.UpdateDAPIReason)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", icmsApuracaoHandler.ListDAPIReasons)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", icmsApuracaoHandler.GetDAPIReason)
				})
				// ICMS Apuração Adjustment Codes (tabela 5.1.1)
				r.Route("/codigos-ajuste-apuracao-icms", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsApuracaoHandler.CreateApuracaoAdjCode)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", icmsApuracaoHandler.UpdateApuracaoAdjCode)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", icmsApuracaoHandler.ListApuracaoAdjCodes)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", icmsApuracaoHandler.GetApuracaoAdjCode)
				})
				// ICMS Adjustment Codes (tabelas 5.2/5.3/5.6/5.7)
				r.Route("/codigos-ajuste-icms", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsApuracaoHandler.CreateAdjCode)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", icmsApuracaoHandler.UpdateAdjCode)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", icmsApuracaoHandler.ListAdjCodes)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", icmsApuracaoHandler.GetAdjCode)
				})
				// ICMS Apuração Lines
				r.Route("/linhas-apuracao-icms", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsApuracaoHandler.CreateApuracaoLine)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", icmsApuracaoHandler.UpdateApuracaoLine)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", icmsApuracaoHandler.ListApuracaoLines)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", icmsApuracaoHandler.GetApuracaoLine)
				})
				// ICMS Summary Entries
				r.Route("/lancamentos-resumo-icms", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsApuracaoHandler.CreateSummaryEntry)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", icmsApuracaoHandler.UpdateSummaryEntry)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", icmsApuracaoHandler.ListSummaryEntries)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", icmsApuracaoHandler.GetSummaryEntry)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/notas", icmsApuracaoHandler.AddSummaryEntryNote)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/notas", icmsApuracaoHandler.ListSummaryEntryNotes)
				})
				// Simples Nacional Apuração
				r.Route("/apuracao-simples-nacional", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsApuracaoHandler.CreateSimplesApuracao)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", icmsApuracaoHandler.UpdateSimplesApuracao)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", icmsApuracaoHandler.ListSimplesApuracoes)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{period}/{annex}", icmsApuracaoHandler.GetSimplesApuracao)
				})
			})
		})
		// ICMS Reduction / Substitution / Deferral
		r.Route("/api/fiscal/ciap", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/parametros", ciapHandler.Parametros)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/parametros", ciapHandler.SalvarParametros)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/bens", ciapHandler.Bens)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/bens", ciapHandler.CriarBem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/bens/{id}", ciapHandler.AtualizarBem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/bens/{id}/baixa", ciapHandler.BaixarBem)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/bens/{id}", ciapHandler.ExcluirBem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/apuracao", ciapHandler.Previa)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/apuracao", ciapHandler.Apurar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/apuracao/fechar", ciapHandler.Fechar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/apuracoes", ciapHandler.Apuracoes)
		})

		r.Route("/api/fiscal/icms-reducao", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsReductionHandler.CreateReduction)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", icmsReductionHandler.UpdateReduction)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", icmsReductionHandler.ListReductions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/find", icmsReductionHandler.FindReduction)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", icmsReductionHandler.GetReduction)
		})
		// ICMS Summary Entry Additionals (aba Adicionais)
		r.Route("/api/fiscal/icms-resumo-adicionais", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsReductionHandler.AddSummaryAdditional)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", icmsReductionHandler.ListSummaryAdditionals)
		})
		// ICMS ST Restitution / Ressarcimento / Complementação
		r.Route("/api/fiscal/icms-st-restituicao", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsReductionHandler.CreateSTRestitution)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", icmsReductionHandler.UpdateSTRestitution)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", icmsReductionHandler.ListSTRestitutions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", icmsReductionHandler.GetSTRestitution)
		})
		// Special Adjustment Notes
		r.Route("/api/fiscal/notas-especiais", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", icmsReductionHandler.CreateSpecialNote)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", icmsReductionHandler.UpdateSpecialNote)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", icmsReductionHandler.ListSpecialNotes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", icmsReductionHandler.GetSpecialNote)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/emitir", icmsReductionHandler.EmitirSpecialNote)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/cancelar", icmsReductionHandler.CancelarSpecialNote)
		})
		// SPED EFD
		r.Route("/api/fiscal/sped", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/efd", spedHandler.GenerateEFD)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/efd/automatico", spedAutomaticoHandler.Gerar)
		})
		// Stock Movement Types
		r.Route("/api/estoque/tipos-movimento", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", smtHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", smtHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", smtHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", smtHandler.GetByID)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/sigla/{sigla}", smtHandler.GetBySigla)
		})
		r.Route("/api/financial", func(r chi.Router) {
			r.With(httpmw.RequirePermission(httpmw.PermFinancialManage)).Post("/cnab/remessa-240", cnabHandler.GenerateRemessa240)
			// Pagamento pelo banco (CNAB 240): folha e fornecedores.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pagamentos-banco/titulos", pagamentoBancoHandler.Titulos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/pagamentos-banco/titulos/{id}/codigo-barras", pagamentoBancoHandler.CodigoBarras)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pagamentos-banco/contas/{id}/cnab", pagamentoBancoHandler.ConfigCNAB)
			r.With(httpmw.RequirePermission(httpmw.PermFinancialManage)).Put("/pagamentos-banco/contas/{id}/cnab", pagamentoBancoHandler.SalvarConfigCNAB)
			r.With(httpmw.RequirePermission(httpmw.PermFinancialManage)).Post("/pagamentos-banco/contas/{id}/cnab/nsa", pagamentoBancoHandler.ReservarNSA)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pagamentos-banco/remessas", pagamentoBancoHandler.Remessas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/pagamentos-banco/remessas", pagamentoBancoHandler.Gerar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pagamentos-banco/remessas/{id}", pagamentoBancoHandler.Remessa)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pagamentos-banco/remessas/{id}/arquivo", pagamentoBancoHandler.Arquivo)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/pagamentos-banco/remessas/{id}/cancelar", pagamentoBancoHandler.Cancelar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/pagamentos-banco/retorno", pagamentoBancoHandler.Retorno)
			// Adiantamentos (advance payments)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/adiantamentos/create", adiantamentoHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/adiantamentos/list", adiantamentoHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/adiantamentos/{id}", adiantamentoHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/adiantamentos/{id}/aplicar", adiantamentoHandler.Aplicar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/adiantamentos/{id}/cancelar", adiantamentoHandler.Cancelar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-bancarias/create", financialHandler.CreateContaBancaria)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-bancarias/list", financialHandler.ListContasBancarias)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/condicoes-pagamento/create", financialHandler.CreateCondicaoPagamento)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/condicoes-pagamento/list", financialHandler.ListCondicoesPagamento)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/plano-contas/create", financialHandler.CreatePlanoContas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/plano-contas/list", financialHandler.ListPlanoContas)
			r.With(httpmw.RequireRole("ADMIN")).Put("/plano-contas/{id}/conta-contabil", fiscalEntryEnterpriseHandler.VincularPlanoContabil)
			r.With(httpmw.RequireRole("ADMIN")).Put("/contas-bancarias/{id}/conta-contabil", fiscalEntryEnterpriseHandler.VincularContaBancariaContabil)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/centros-custo/create", financialHandler.CreateCentroCusto)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/centros-custo/list", financialHandler.ListCentrosCusto)
			// Manutenção do cadastro: alterar e excluir só no "momento certo" —
			// as regras (uso, filhas, conta-pai) ficam nos casos de uso.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/plano-contas/cadastro", cadastroFinanceiroHandler.ListPlanoContas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/plano-contas/{id}/uso", cadastroFinanceiroHandler.UsoPlanoContas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/plano-contas/{id}", cadastroFinanceiroHandler.UpdatePlanoContas)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/plano-contas/{id}", cadastroFinanceiroHandler.DeletePlanoContas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/centros-custo/cadastro", cadastroFinanceiroHandler.ListCentrosCusto)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/centros-custo/{id}/uso", cadastroFinanceiroHandler.UsoCentroCusto)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/centros-custo/{id}", cadastroFinanceiroHandler.UpdateCentroCusto)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/centros-custo/{id}", cadastroFinanceiroHandler.DeleteCentroCusto)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-pagar/create", financialHandler.CreateContaPagar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-pagar/create-parcelada", contaPagarParceladaHandler.Criar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-pagar/list", financialHandler.ListContasPagar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-pagar/{id}", financialHandler.GetContaPagar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-pagar/{id}/approve", financialHandler.ApproveContaPagar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-pagar/{id}/reject", financialHandler.RejectContaPagar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-pagar/{id}/baixar", financialHandler.BaixarContaPagar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-pagar/{id}/cancel", financialHandler.CancelContaPagar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-pagar/aging", financialHandler.GetAgingPagar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-pagar/por-plano-contas", cpPorPlanoHandler.List)
			// Contratos de financiamento/empréstimo: geram todos os títulos das parcelas de uma vez.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/financiamentos/simular", financiamentoHandler.Simular)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/financiamentos", financiamentoHandler.Criar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/financiamentos", financiamentoHandler.Listar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/financiamentos/{id}", financiamentoHandler.Detalhar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/financiamentos/{id}/cancelar", financiamentoHandler.Cancelar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-receber/create", financialHandler.CreateContaReceber)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-receber/list", financialHandler.ListContasReceber)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-receber/{id}", financialHandler.GetContaReceber)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-receber/{id}/baixar", financialHandler.BaixarContaReceber)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-receber/{id}/pix", cobrancaHandler.GerarPix)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-receber/{id}/aviso", cobrancaHandler.EnviarAviso)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/retorno-bancario", cobrancaHandler.ProcessarRetorno)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contas-receber/{id}/cancel", financialHandler.CancelContaReceber)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-receber/aging", financialHandler.GetAgingReceber)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/fluxo-caixa", financialHandler.GetFluxoCaixa)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/fluxo-projetado", financialHandler.GetFluxoProjetado)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/fluxo-projetado-pedidos", cobrancaHandler.FluxoComPedidos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/dre-gerencial", cobrancaHandler.DREGerencial)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/saldo-contas", financialHandler.GetSaldoContas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/apuracao-impostos", financialHandler.ApurarImpostos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/apuracao-impostos/{competencia}", financialHandler.GetTaxAssessment)
			// Reports
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/livro-entradas", financialHandler.GetLivroEntradas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/livro-saidas", financialHandler.GetLivroSaidas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/impostos-saidas", financialHandler.GetImpostosSaidas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/impostos-entradas", financialHandler.GetImpostosEntradas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/dre", financialHandler.GetDRE)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/aging-receber", financialHandler.GetAgingReceberDetalhado)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/aging-pagar", financialHandler.GetAgingPagarDetalhado)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/extrato-fornecedor/{id}", financialHandler.GetExtratoPorFornecedor)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/extrato-cliente/{id}", financialHandler.GetExtratoPorCliente)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/produtos-vendidos", financialHandler.GetProdutosVendidos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/produtos-produzidos", financialHandler.GetProdutosProduzidos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/historico-custos", financialHandler.GetHistoricoCustos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/ficha-tecnica/{item_code}", financialHandler.GetFichaTecnicaCusto)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/curva-abc-clientes", financialHandler.GetCurvaABCClientes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/curva-abc-produtos", financialHandler.GetCurvaABCProdutos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/relatorios/compras-periodo", financialHandler.GetComprasPeriodo)
			// Bank statement reconciliation
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/conciliacao/{conta_id}/importar-ofx", financialHandler.ImportarOFX)
			// O extrato importado e a conciliação manual. Antes a importação era a
			// única rota: as linhas entravam no banco e nenhuma tela as mostrava.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/conciliacao/{conta_id}/extrato", conciliacaoHandler.Extrato)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/conciliacao/{conta_id}/auto", conciliacaoHandler.AutoConciliar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/conciliacao/extrato/{id}/candidatos", conciliacaoHandler.Candidatos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/conciliacao/extrato/{id}/conciliar", conciliacaoHandler.Conciliar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/conciliacao/extrato/{id}/lancar", conciliacaoHandler.Lancar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/conciliacao/extrato/{id}/desfazer", conciliacaoHandler.Desfazer)
		})
		r.Route("/api/routing", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", routingHandler.ListOperations)
			r.Route("/operations", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", routingHandler.CreateOperation)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", routingHandler.ListOperations)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", routingHandler.GetOperation)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}", routingHandler.UpdateOperation)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}", routingHandler.DeactivateOperation)
				// Documentos que valem em todo roteiro que usa a operação.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/documents", routingHandler.ListOperationDocuments)
			})
			r.Route("/routes", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", routingHandler.CreateRoute)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", routingHandler.ListRoutesByItem)
				// Roteiros-modelo (sem item): ponto de partida para criar o roteiro de um item por cópia.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/templates", routingHandler.ListRouteTemplates)
				r.Route("/{id}", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/copy", routingHandler.CopyRoute)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/materials", routingHandler.ListRouteMaterials)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/materials", routingHandler.SetRouteMaterialStep)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/performance", routingHandler.RoutePerformance)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", routingHandler.GetRouteDetail)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", routingHandler.UpdateRoute)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/", routingHandler.DeactivateRoute)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/reativar", routingHandler.ReactivateRoute)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/lead-time", routingHandler.GetLeadTime)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/readiness", routingHandler.RouteReadiness)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/edges", routingHandler.GetNetworkEdges)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/edges", routingHandler.SetNetworkEdge)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/edges", routingHandler.DeleteNetworkEdge)
				})
			})
			// Documentos de processo: o vínculo (operação de biblioteca ou etapa)
			// vem no corpo, por isso o cadastro é uma rota só.
			r.Route("/documents", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", routingHandler.AddOperationDocument)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{docId}", routingHandler.UpdateOperationDocument)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{docId}", routingHandler.RemoveOperationDocument)
			})
			r.Route("/route-operations", func(r chi.Router) {
				r.Route("/{routeId}", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", routingHandler.AddRouteOperation)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{opId}", routingHandler.UpdateRouteOperation)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{opId}", routingHandler.RemoveRouteOperation)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/network/set", routingHandler.SetNetworkEdge)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/network", routingHandler.DeleteNetworkEdge)
					// Alternative resources per operation (R5).
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{opId}/resources", routingHandler.AddRouteOpResource)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{opId}/resources", routingHandler.ListRouteOpResources)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{opId}/resources/{resourceId}", routingHandler.UpdateRouteOpResource)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{opId}/resources/{resourceId}/primary", routingHandler.SetRouteOpResourcePrimary)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{opId}/resources/{resourceId}", routingHandler.RemoveRouteOpResource)
					// Tools required by the operation (R3).
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{opId}/tools", toolHandler.AddRouteOpTool)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{opId}/tools", toolHandler.ListRouteOpTools)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{opId}/tools/{toolLinkId}", toolHandler.RemoveRouteOpTool)
					// Documentos de processo da etapa (desenho, instrução, ficha).
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{opId}/documents", routingHandler.ListStepDocuments)
					// Ponto de inspeção amarrado à etapa.
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{opId}/inspections", routingHandler.AddRouteInspection)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{opId}/inspections/{inspectionId}", routingHandler.RemoveRouteInspection)
				})
			})
			// Tooling master with useful-life tracking (R3).
			r.Route("/tools", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", toolHandler.CreateTool)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", toolHandler.ListTools)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/replacement", toolHandler.ListToolsNeedingReplacement)
				// Serials (physical instances) addressed by their own id.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/serials/{serialId}", toolHandler.GetSerial)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/serials/{serialId}", toolHandler.UpdateSerial)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/serials/{serialId}", toolHandler.DeactivateSerial)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", toolHandler.GetTool)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}", toolHandler.UpdateTool)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}", toolHandler.DeactivateTool)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/reset-life", toolHandler.ResetToolLife)
				// Serials of a tool master.
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/serials", toolHandler.CreateSerial)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/serials", toolHandler.ListSerials)
			})
		})
		r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/api/implantacao/painel", implantacaoHandler.GetPainel)
		r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/api/pendencias/dia", pendenciasHandler.DoDia)
		r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/api/indicadores", indicadoresHandler.Calcular)
		r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/api/integracoes/status", integracoesHandler.Status)
		r.With(httpmw.RequireRole("ADMIN")).Post("/api/integracoes/inter/webhook-registrar", integracoesHandler.RegistrarWebhookInter)
		r.Route("/api/third-party-services", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/prices", thirdPartyServiceHandler.ListPrices)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/prices/resolve", thirdPartyServiceHandler.ResolvePrice)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/cost", thirdPartyServiceHandler.ResolveCost)
			r.With(httpmw.RequireRole("ADMIN")).Post("/prices", thirdPartyServiceHandler.CreatePrice)
			r.With(httpmw.RequireRole("ADMIN")).Post("/prices/readjust", thirdPartyServiceHandler.Readjust)
			r.With(httpmw.RequireRole("ADMIN")).Post("/prices/copy-move", thirdPartyServiceHandler.CopyMove)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/prices/{id}", thirdPartyServiceHandler.GetPrice)
			r.With(httpmw.RequireRole("ADMIN")).Put("/prices/{id}", thirdPartyServiceHandler.UpdatePrice)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/prices/{id}", thirdPartyServiceHandler.DeletePrice)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/prices/{id}/history", thirdPartyServiceHandler.History)
			r.With(httpmw.RequireRole("ADMIN")).Post("/production-orders/{productionOrderID}/orders", thirdPartyServiceHandler.CreateOrders)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/orders", thirdPartyServiceHandler.ListOrders)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/orders/report", thirdPartyServiceHandler.ListOrders)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/orders/{id}", thirdPartyServiceHandler.GetOrder)
			r.With(httpmw.RequireRole("ADMIN")).Patch("/orders/{id}/status", thirdPartyServiceHandler.UpdateOrderStatus)
			r.With(httpmw.RequireRole("ADMIN")).Post("/orders/{id}/movements", thirdPartyServiceHandler.AddMovement)
			r.With(httpmw.RequireRole("ADMIN")).Post("/orders/{id}/nfe-remessa", thirdPartyServiceHandler.NFeRemessa)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/em-poder", thirdPartyServiceHandler.EmPoder)
			r.With(httpmw.RequireRole("ADMIN")).Post("/corrigir-remessas", thirdPartyServiceHandler.CorrigirRemessas)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/orders/{id}/movements", thirdPartyServiceHandler.ListMovements)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/orders/{id}/history", thirdPartyServiceHandler.OrderHistory)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/global-conversions", thirdPartyServiceHandler.ListGlobalConversions)
			r.With(httpmw.RequireRole("ADMIN")).Post("/global-conversions", thirdPartyServiceHandler.UpsertGlobalConversion)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/global-conversions/{id}", thirdPartyServiceHandler.DeleteGlobalConversion)
		})
		// Configurador de Produto (Fase 1): Conjuntos/Variáveis, Características,
		// Características do Item e geração de máscara.
		r.Route("/api/configurator", func(r chi.Router) {
			adminUser := httpmw.RequireRole("ADMIN", "USER")
			// Conjuntos + Variáveis
			r.With(adminUser).Post("/sets", configuratorHandler.CreateSet)
			r.With(adminUser).Get("/sets", configuratorHandler.ListSets)
			r.With(adminUser).Get("/sets/{id}", configuratorHandler.GetSet)
			r.With(adminUser).Put("/sets/{id}", configuratorHandler.UpdateSet)
			r.With(adminUser).Delete("/sets/{id}", configuratorHandler.DeactivateSet)
			r.With(adminUser).Post("/sets/{id}/variables", configuratorHandler.CreateVariable)
			r.With(adminUser).Get("/sets/{id}/variables", configuratorHandler.ListVariables)
			r.With(adminUser).Get("/variables/{varId}", configuratorHandler.GetVariable)
			r.With(adminUser).Put("/variables/{varId}", configuratorHandler.UpdateVariable)
			r.With(adminUser).Delete("/variables/{varId}", configuratorHandler.DeactivateVariable)
			r.With(adminUser).Post("/variables/{varId}/languages", configuratorHandler.SetVariableLanguage)
			r.With(adminUser).Delete("/variables/languages/{langId}", configuratorHandler.DeleteVariableLanguage)
			// Características
			r.With(adminUser).Post("/characteristics", configuratorHandler.CreateCharacteristic)
			r.With(adminUser).Get("/characteristics", configuratorHandler.ListCharacteristics)
			r.With(adminUser).Get("/characteristics/{id}", configuratorHandler.GetCharacteristic)
			r.With(adminUser).Put("/characteristics/{id}", configuratorHandler.UpdateCharacteristic)
			r.With(adminUser).Delete("/characteristics/{id}", configuratorHandler.DeactivateCharacteristic)
			r.With(adminUser).Post("/characteristics/{id}/languages", configuratorHandler.SetCharacteristicLanguage)
			r.With(adminUser).Delete("/characteristics/languages/{langId}", configuratorHandler.DeleteCharacteristicLanguage)
			r.With(adminUser).Get("/characteristics/{id}/items", configuratorHandler.ListCharacteristicItems)
			r.With(adminUser).Post("/characteristics/{id}/receiving-items", configuratorHandler.AddReceivingItem)
			r.With(adminUser).Get("/characteristics/{id}/receiving-items", configuratorHandler.ListReceivingItems)
			r.With(adminUser).Delete("/characteristics/receiving-items/{recvId}", configuratorHandler.DeleteReceivingItem)
			// Migração do configurador legado (questions → cfg_*), idempotente.
			// Características do Item
			r.With(adminUser).Post("/items/{itemCode}/characteristics", configuratorHandler.AddItemCharacteristic)
			r.With(adminUser).Get("/items/{itemCode}/characteristics", configuratorHandler.ListItemCharacteristics)
			r.With(adminUser).Put("/item-characteristics/{id}", configuratorHandler.UpdateItemCharacteristic)
			r.With(adminUser).Delete("/item-characteristics/{id}", configuratorHandler.RemoveItemCharacteristic)
			// Geração de máscara
			r.With(adminUser).Post("/generate-mask", configuratorHandler.GenerateMask)
			r.With(adminUser).Post("/generate-masks", configuratorHandler.GenerateMasks)
			// Tipos de Descrição
			r.With(adminUser).Post("/description-types", configuratorHandler.CreateDescriptionType)
			r.With(adminUser).Get("/description-types", configuratorHandler.ListDescriptionTypes)
			r.With(adminUser).Get("/description-types/{id}", configuratorHandler.GetDescriptionType)
			r.With(adminUser).Put("/description-types/{id}", configuratorHandler.UpdateDescriptionType)
			r.With(adminUser).Delete("/description-types/{id}", configuratorHandler.DeactivateDescriptionType)
			// Descrição de Itens Configurados
			r.With(adminUser).Post("/item-descriptions", configuratorHandler.CreateItemDescription)
			r.With(adminUser).Get("/items/{itemCode}/descriptions", configuratorHandler.ListItemDescriptions)
			r.With(adminUser).Get("/item-descriptions/{id}", configuratorHandler.GetItemDescription)
			r.With(adminUser).Put("/item-descriptions/{id}/lines", configuratorHandler.UpdateItemDescriptionLines)
			r.With(adminUser).Post("/item-descriptions/{id}/reload", configuratorHandler.ReloadItemDescription)
			r.With(adminUser).Post("/item-descriptions/{id}/render", configuratorHandler.RenderItemDescription)
			r.With(adminUser).Delete("/item-descriptions/{id}", configuratorHandler.DeleteItemDescription)
			// Regras de Variáveis Equivalentes (pai → filho)
			r.With(adminUser).Post("/equivalent-rules", configuratorHandler.CreateEquivalentRule)
			r.With(adminUser).Post("/equivalent-rules/apply", configuratorHandler.ApplyEquivalent)
			r.With(adminUser).Get("/parents/{parentItemCode}/equivalent-rules", configuratorHandler.ListEquivalentRules)
			r.With(adminUser).Get("/equivalent-rules/{id}", configuratorHandler.GetEquivalentRule)
			r.With(adminUser).Put("/equivalent-rules/{id}", configuratorHandler.UpdateEquivalentRule)
			r.With(adminUser).Delete("/equivalent-rules/{id}", configuratorHandler.DeactivateEquivalentRule)
			// Regras de Itens Configurados
			r.With(adminUser).Post("/item-rules", configuratorHandler.CreateItemRule)
			r.With(adminUser).Post("/item-rules/evaluate", configuratorHandler.EvaluateItemRules)
			r.With(adminUser).Get("/items/{itemCode}/rules", configuratorHandler.ListItemRules)
			r.With(adminUser).Get("/item-rules/{id}", configuratorHandler.GetItemRule)
			r.With(adminUser).Put("/item-rules/{id}", configuratorHandler.UpdateItemRule)
			r.With(adminUser).Delete("/item-rules/{id}", configuratorHandler.DeleteItemRule)
		})
		// Cadastro de Desenhos (com revisões, distribuições e vínculo de características).
		r.Route("/api/drawings", func(r chi.Router) {
			adminUser := httpmw.RequireRole("ADMIN", "USER")
			r.With(adminUser).Post("/", drawingHandler.Create)
			r.With(adminUser).Get("/", drawingHandler.List)
			r.With(adminUser).Get("/{id}", drawingHandler.Get)
			r.With(adminUser).Put("/{id}", drawingHandler.Update)
			r.With(adminUser).Delete("/{id}", drawingHandler.Deactivate)
			r.With(adminUser).Post("/{id}/revisions", drawingHandler.AddRevision)
			r.With(adminUser).Get("/{id}/revisions", drawingHandler.ListRevisions)
			r.With(adminUser).Put("/revisions/{revId}", drawingHandler.UpdateRevision)
			r.With(adminUser).Delete("/revisions/{revId}", drawingHandler.DeleteRevision)
			r.With(adminUser).Post("/revisions/{revId}/distributions", drawingHandler.AddDistribution)
			r.With(adminUser).Delete("/distributions/{distId}", drawingHandler.DeleteDistribution)
			r.With(adminUser).Post("/{id}/characteristics", drawingHandler.AddCharacteristic)
			r.With(adminUser).Get("/{id}/characteristics", drawingHandler.ListCharacteristics)
			r.With(adminUser).Delete("/characteristics/{charLinkId}", drawingHandler.DeleteCharacteristic)
			r.With(adminUser).Put("/item-code", drawingHandler.MaintainItemDrawingCode)
			r.With(adminUser).Get("/item-code/{itemCode}", drawingHandler.GetItemDrawingCode)
			r.With(adminUser).Get("/manufacturing-parameters", drawingHandler.GetManufacturingParameters)
			r.With(adminUser).Put("/manufacturing-parameters", drawingHandler.UpdateManufacturingParameters)
		})
		// Cadastro de Máscara de Lotes/Séries + geração automática de código de lote.
		r.Route("/api/lot-masks", func(r chi.Router) {
			adminUser := httpmw.RequireRole("ADMIN", "USER")
			r.With(adminUser).Post("/", lotMaskHandler.Create)
			r.With(adminUser).Get("/", lotMaskHandler.List)
			r.With(adminUser).Post("/generate", lotMaskHandler.Generate)
			r.With(adminUser).Get("/{id}", lotMaskHandler.Get)
			r.With(adminUser).Put("/{id}", lotMaskHandler.Update)
			r.With(adminUser).Delete("/{id}", lotMaskHandler.Deactivate)
			r.With(adminUser).Post("/{id}/parts", lotMaskHandler.AddPart)
			r.With(adminUser).Put("/parts/{partId}", lotMaskHandler.UpdatePart)
			r.With(adminUser).Delete("/parts/{partId}", lotMaskHandler.DeletePart)
		})
		// Ficha de Produção da Ferramenta (tool production sheet): binds physical
		// tool serials to the operations of a production order (OFC excluded).
		r.Route("/api/tool-production-sheet", func(r chi.Router) {
			// O posto (OPERATOR) confere na VPRO1000 a ferramenta e a série da
			// ordem antes de produzir: lê a ficha. Vincular e substituir seguem
			// do PCP/ferramentaria.
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/orders", toolSheetHandler.ListOrders)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/substitutions", toolSheetHandler.ListSubstitutions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/assign", toolSheetHandler.Assign)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/substitute", toolSheetHandler.Substitute)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/{orderId}", toolSheetHandler.GetSheet)
		})
		r.Route("/api/cutting-plans", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", cuttingPlanHandler.CreatePlan)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/from-orders", cuttingPlanHandler.GenerateFromOrders)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", cuttingPlanHandler.ListPlans)
			r.Route("/{id}", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", cuttingPlanHandler.GetPlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/", cuttingPlanHandler.DeletePlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/optimize", cuttingPlanHandler.Optimize)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/release", cuttingPlanHandler.Release)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/export", cuttingPlanHandler.ExportMap)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/program", cuttingPlanHandler.GetProgram)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/schedule", cuttingPlanHandler.Schedule)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/order-costs", cuttingPlanHandler.ListOrderCosts)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/parts", cuttingPlanHandler.AddPart)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/parts/{partId}", cuttingPlanHandler.RemovePart)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/stock", cuttingPlanHandler.AddStock)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/stock/{stockId}", cuttingPlanHandler.RemoveStock)
			})
		})
		r.Route("/api/cutting-settings", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", cuttingPlanHandler.GetSettings)
			r.With(httpmw.RequireRole("ADMIN")).Put("/", cuttingPlanHandler.UpdateSettings)
		})
		r.Route("/api/stock-remnants", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", cuttingPlanHandler.ListRemnants)
		})
		// Margem de contribuição (FoccoERP FCST0108/0254/0320): quanto sobra de
		// cada venda depois de impostos, custo, despesas e do descasamento de caixa.
		r.Route("/api/margin", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/parameters", marginHandler.GetParameters)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/parameters/list", marginHandler.ListParameters)
			r.With(httpmw.RequireRole("ADMIN")).Put("/parameters", marginHandler.SaveParameters)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/generate", marginHandler.Generate)
			// "E se eu vender assim?" — a mesma cascata da apuração, antes de vender.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/simulate", marginHandler.Simulate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/report", marginHandler.Report)
		})

		r.Route("/api/aps", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/sequence", apsHandler.SequenceOrders)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/sequence/events/export", apsHandler.ExportSequencingEvents)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/sequence/resources", apsHandler.ListSequencingResources)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/sequence/view", apsHandler.ViewSequencing)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/sequence/settings", apsHandler.GetSequencingSettings)
			r.With(httpmw.RequireRole("ADMIN")).Put("/sequence/settings", apsHandler.UpdateSequencingSettings)
			// Matriz de tempo de preparação: quanto custa trocar de um item (ou
			// família) para outro em cada centro. É o que permite ao
			// sequenciamento agrupar itens parecidos em vez de tratar todo
			// setup como se fosse igual.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/setup-matrix/{workCenterID}", apsHandler.ListSetupMatrix)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/setup-matrix", apsHandler.UpsertSetupTransition)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/setup-matrix/{id}", apsHandler.DeleteSetupTransition)
			// Famílias de preparação: é o que permite cobrir muitos itens com
			// poucas regras, em vez de um par para cada combinação.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/setup-families", apsHandler.ListSetupFamilies)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/setup-families/{family}/items", apsHandler.ListSetupFamilyItems)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/setup-families", apsHandler.AssignSetupFamily)
			r.With(httpmw.RequireRole("ADMIN")).Post("/resource-groups", apsHandler.UpsertResourceGroup)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/resource-groups", apsHandler.ListResourceGroups)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/resource-groups/{id}", apsHandler.DeleteResourceGroup)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/machine-calendars", apsHandler.UpsertMachineCalendar)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/machine-calendars", apsHandler.ListMachineCalendars)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/machine-calendars/{id}", apsHandler.DeleteMachineCalendar)
			r.With(httpmw.RequireRole("ADMIN", "USER"), httpmw.RequireIdempotencyKey).Post("/machine-downtimes", apsHandler.CreateMachineDowntime)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/machine-downtimes", apsHandler.ListMachineDowntimes)
			r.With(httpmw.RequireRole("ADMIN"), httpmw.RequireIdempotencyKey).Delete("/machine-downtimes/{id}", apsHandler.DeleteMachineDowntime)
			// Cronômetro do operador: a máquina parou agora, voltou agora. Parada
			// de chão de fábrica dura minutos e acontece várias vezes por turno;
			// exigir data e hora nas duas pontas garante que ninguém registre.
			// O terminal da parada (VPRO1200) é do posto: o perfil OPERATOR abre e
			// fecha a parada da própria máquina — antes o menu oferecia a tela ao
			// operador e as três rotas respondiam 403.
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR"), httpmw.RequirePermission(httpmw.PermProductionReport)).Post("/machine-stops/open", apsHandler.OpenMachineStop)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR"), httpmw.RequirePermission(httpmw.PermProductionReport)).Post("/machine-stops/{machineID}/close", apsHandler.CloseMachineStop)
			r.With(httpmw.RequireRole("ADMIN", "USER", "OPERATOR")).Get("/machine-stops/{machineID}", apsHandler.MachineStopStatus)
			r.With(httpmw.RequireRole("ADMIN")).Put("/employees/{id}/sequencing-profile", apsHandler.UpsertEmployeeSequencingProfile)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/employees/{id}/sequencing-profile", apsHandler.GetEmployeeSequencingProfile)
			r.With(httpmw.RequireRole("ADMIN")).Patch("/employees/{employeeID}/contacts/{contactID}", apsHandler.UpdateEmployeeContact)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/employees/{employeeID}/contacts/{contactID}", apsHandler.DeleteEmployeeContact)
			r.With(httpmw.RequireRole("ADMIN")).Patch("/employees/{employeeID}/functions/{functionID}", apsHandler.UpdateEmployeeFunction)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/employees/{employeeID}/functions/{functionID}", apsHandler.DeleteEmployeeFunction)
			r.With(httpmw.RequireRole("ADMIN")).Put("/resources/{id}/industrial-profile", apsHandler.UpsertMachineIndustrialProfile)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/resources/{id}/industrial-profile", apsHandler.GetMachineIndustrialProfile)
			r.With(httpmw.RequireRole("ADMIN")).Patch("/resources/{machineID}/services/{serviceID}", apsHandler.UpdateMachineService)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/resources/{machineID}/services/{serviceID}", apsHandler.DeleteMachineService)
			r.With(httpmw.RequireRole("ADMIN")).Patch("/resources/{machineID}/services/{serviceID}/items/{itemID}", apsHandler.UpdateMachineServiceItem)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/resources/{machineID}/services/{serviceID}/items/{itemID}", apsHandler.DeleteMachineServiceItem)
			r.With(httpmw.RequireRole("ADMIN")).Patch("/resources/{machineID}/special-values/{fieldID}", apsHandler.UpdateMachineSpecialValue)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/resources/{machineID}/special-values/{fieldID}", apsHandler.DeleteMachineSpecialValue)
			r.With(httpmw.RequireRole("ADMIN")).Put("/work-centers/{id}/sequencing", apsHandler.UpdateWorkCenterSequencing)
			r.With(httpmw.RequireRole("ADMIN")).Put("/resources/{id}/sequencing", apsHandler.UpdateResourceSequencing)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/gantt/order/{orderID}", apsHandler.GetGanttByOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/gantt/work-center", apsHandler.GetGanttByWorkCenter)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/gantt/month/{year}/{month}", apsHandler.GetMonthGantt)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/gantt/month/{year}/{month}/export", apsHandler.ExportMonthGantt)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/gantt/board", apsHandler.GetGanttBoard)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/gantt/board/export", apsHandler.ExportGanttBoard)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/gantt/reschedule", apsHandler.RescheduleSequence)
		})
		r.Route("/api/planning", func(r chi.Router) {
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun), httpmw.RequireIdempotencyKey).Post("/run-pipeline", planningHandler.RunPipeline)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/auto-run", planningHandler.GetAutoRun)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Put("/auto-run", planningHandler.UpdateAutoRun)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Post("/auto-run/run-now", planningHandler.RunAutoRunNow)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/runs", planningHandler.ListRuns)
			// Cenários de simulação (what-if) do planejamento.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/scenarios", scenarioHandler.List)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Post("/scenarios", scenarioHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/scenarios/{id}", scenarioHandler.Get)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Put("/scenarios/{id}", scenarioHandler.Update)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Delete("/scenarios/{id}", scenarioHandler.Delete)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/scenarios/{id}/base-demands", scenarioHandler.BaseDemands)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Post("/scenarios/{id}/changes", scenarioHandler.AddChange)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Delete("/scenarios/{id}/changes/{changeID}", scenarioHandler.DeleteChange)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Post("/scenarios/{id}/calculate", scenarioHandler.Calculate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/scenarios/{id}/compare", scenarioHandler.Compare)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Post("/scenarios/{id}/promote", scenarioHandler.Promote)
		})
		r.Route("/api/shipments", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/loads", shipmentHandler.CreateLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/loads", shipmentHandler.ListLoads)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/loads/monitor", shipmentHandler.LoadMonitor)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/loads/separation-monitor", shipmentHandler.SeparationMonitor)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/loads/logistic-panel", shipmentHandler.LogisticPanel)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/loads/{loadCode}", shipmentHandler.GetLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/loads/{loadCode}/shipments", shipmentHandler.AddShipmentToLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/loads/{loadCode}/shipments/{shipmentCode}", shipmentHandler.RemoveShipmentFromLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/loads/{loadCode}/fiscal-notes", shipmentHandler.AddFiscalNoteToLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/loads/{loadCode}/release", shipmentHandler.ReleaseLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/loads/{loadCode}/start-loading", shipmentHandler.StartLoading)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/loads/{loadCode}/finish-loading", shipmentHandler.FinishLoading)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/loads/{loadCode}/ship", shipmentHandler.ShipLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/loads/{loadCode}/cancel", shipmentHandler.CancelLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/loads/{loadCode}/box", shipmentHandler.AssignBoxToLoad)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/delivery-instructions", shipmentHandler.CreateDeliveryInstruction)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/delivery-instructions", shipmentHandler.ListDeliveryInstructions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/dispatch-boxes", shipmentHandler.CreateDispatchBox)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/dispatch-boxes", shipmentHandler.ListDispatchBoxes)

			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", shipmentHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", shipmentHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", shipmentHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/items", shipmentHandler.AddItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/items/confer", shipmentHandler.ConferItem)

			// Ciclo de vida (máquina de estado): separar → conferir → despachar.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/separate", shipmentHandler.Separate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/confer", shipmentHandler.Confer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/ship", shipmentHandler.Ship)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/cancel", shipmentHandler.Cancel)

			// Transporte / viagem, volumes (packing), vínculo NF-e e auditoria.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/transport", shipmentHandler.UpdateTransport)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/volumes", shipmentHandler.AddVolume)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/volumes", shipmentHandler.ListVolumes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/volumes/{volumeID}", shipmentHandler.DeleteVolume)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/nfe-link", shipmentHandler.LinkFiscalExit)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/nfe", shipmentHandler.EmitirNFe)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/cotacao-online", shipmentHandler.CotacaoOnline)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/rastreio", shipmentHandler.Rastreio)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/fluxo/pedido/{code}", shipmentHandler.FluxoDoPedido)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/events", shipmentHandler.ListEvents)

			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/auto-fill/sales-order", shipmentHandler.AutoFillFromSalesOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/auto-fill/purchase-order", shipmentHandler.AutoFillFromPurchaseOrder)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/auto-fill/production-order", shipmentHandler.AutoFillFromProductionOrder)

			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/export/pdf", impressaoHandler.Romaneio())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/export/xlsx", shipmentHandler.ExportXLSX)
		})
		r.Route("/api/impressao", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/pedido-venda/{code}", impressaoHandler.PedidoVenda())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/nota-entrada/{code}", impressaoHandler.NotaEntrada())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-receber", impressaoHandler.ContasReceber())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/contas-pagar", impressaoHandler.ContasPagar())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/plano-materiais/{code}", impressaoHandler.PlanoMateriais())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/capacidade/{code}", impressaoHandler.Capacidade())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/programacao", impressaoHandler.Programacao())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/kardex", impressaoHandler.Kardex())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/custo-producao", impressaoHandler.CustoProducao())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/romaneio/{code}", impressaoHandler.Romaneio())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/proposta/{code}", impressaoHandler.Proposta())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/cotacao/{code}", impressaoHandler.Cotacao())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/cliente/{code}", impressaoHandler.FichaCliente())
		})
		r.Route("/api/crp", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/plans", crpHandler.ListPlans)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/calculate", crpHandler.CalculateCRP)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{planCode}", crpHandler.ListByPlan)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{planCode}/overloaded", crpHandler.ListOverloadedByPlan)
		})
		r.Route("/api/standard-cost", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/rollup", standardCostHandler.RollUp)
			r.With(httpmw.RequireRole("ADMIN")).Post("/rollup/todos", custoIndustrialHandler.ApurarTodos)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/variacoes", custoIndustrialHandler.Variacoes)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/margem/pedido/{code}", custoIndustrialHandler.MargemDoPedido)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/items/{itemCode}", standardCostHandler.GetStandardCost)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/work-centers", standardCostHandler.ListWorkCenters)
			r.Route("/work-center-costs", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", standardCostHandler.UpsertWorkCenterCost)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", standardCostHandler.ListWorkCenterCosts)
			})
			r.Route("/purchase-costs", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", standardCostHandler.UpsertItemPurchaseCost)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{itemCode}", standardCostHandler.GetItemPurchaseCost)
			})
			// Esquema de rateio de indiretos (migração 000373): é o que faz
			// `overhead_cost` deixar de ser sempre zero. Cadastrar a taxa muda o
			// custo de TODO produto, então manter é ADMIN; consultar é USER.
			r.Route("/overhead-rules", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", standardCostHandler.ListarRegrasDeRateio)
				r.With(httpmw.RequireRole("ADMIN")).Post("/", standardCostHandler.CriarRegraDeRateio)
				r.With(httpmw.RequireRole("ADMIN")).Put("/{id}", standardCostHandler.AtualizarRegraDeRateio)
				r.With(httpmw.RequireRole("ADMIN")).Delete("/{id}", standardCostHandler.DesativarRegraDeRateio)
			})
			// Histórico da apuração: responde "por que o custo subiu" comparando
			// duas apurações componente a componente.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/history/{itemCode}", standardCostHandler.HistoricoDeCusto)
		})
		r.Route("/api/quality", func(r chi.Router) {
			r.Route("/plans", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", qualityHandler.CreatePlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", qualityHandler.GetPlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}", qualityHandler.DeactivatePlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/by-item/{itemCode}", qualityHandler.ListPlansByItem)
			})
			r.Route("/characteristics", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", qualityHandler.AddCharacteristic)
			})
			r.Route("/records", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", qualityHandler.CreateRecord)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", qualityHandler.GetRecord)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/by-order/{orderID}", qualityHandler.ListRecordsByOrder)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/by-item/{itemCode}", qualityHandler.ListRecordsByItem)
			})
			r.Route("/non-conformances", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", qualityHandler.CreateNC)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/open", qualityHandler.ListOpenNCs)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", qualityHandler.GetNC)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/by-item/{itemCode}", qualityHandler.ListNCsByItem)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/disposition", qualityHandler.DispositionNC)
			})
			// Certificado de qualidade ao cliente (cancelar = EXCLUIR).
			r.Route("/certificados", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", qualidadeDocsHandler.ListarCertificados)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", qualidadeDocsHandler.EmitirCertificado)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", qualidadeDocsHandler.ObterCertificado)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/pdf", qualidadeDocsHandler.PDFCertificado)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/cancelar", qualidadeDocsHandler.CancelarCertificado)
			})
			// Documentos controlados (aprovar revisão = APROVAR).
			r.Route("/documentos", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", qualidadeDocsHandler.ListarDocumentos)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", qualidadeDocsHandler.CriarDocumento)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/revisoes/{rev}/arquivo", qualidadeDocsHandler.ArquivoDaRevisao)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/revisoes/{rev}/arquivos/{arquivo}/download", qualidadeDocsHandler.ArquivoDaRevisaoDownload)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", qualidadeDocsHandler.ObterDocumento)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}", qualidadeDocsHandler.AtualizarDocumento)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}/rascunho", qualidadeDocsHandler.GravarRascunho)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}/rascunho", qualidadeDocsHandler.DescartarRascunho)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/aprovar", qualidadeDocsHandler.AprovarDocumento)
			})
			// Metrologia: instrumentos, calibrações e impacto da reprovação.
			r.Route("/instrumentos", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", metrologiaHandler.Listar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", metrologiaHandler.Criar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", metrologiaHandler.Obter)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}", metrologiaHandler.Atualizar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/calibracoes", metrologiaHandler.Calibrar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/baixar", metrologiaHandler.Baixar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/impacto", metrologiaHandler.Impacto)
			})
			// CAPA/8D: encerramento pela eficácia é APROVAR; cancelamento, EXCLUIR.
			r.Route("/capas", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", capaHandler.Listar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", capaHandler.Abrir)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/acoes-pendentes", capaHandler.AcoesPendentes)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/usuarios", capaHandler.Usuarios)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", capaHandler.Obter)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}/analise", capaHandler.Analisar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/avancar", capaHandler.Avancar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/encerrar", capaHandler.Encerrar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/cancelar", capaHandler.Cancelar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/acoes", capaHandler.AdicionarAcao)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}/acoes/{acao}", capaHandler.AtualizarAcao)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/ncs", capaHandler.VincularNC)
			})
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/ncs", capaHandler.NCs)
			// Lote de inspeção: abertura manual, resultados, decisão de uso
			// (APROVAR no catálogo), cancelamento (EXCLUIR) e laudos.
			r.Route("/lotes", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", loteHandler.Listar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/fila", loteHandler.Fila)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", loteHandler.Abrir)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/contexto", loteHandler.Contexto)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/fotos/{arquivo}/download", loteHandler.BaixarFoto)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", loteHandler.Obter)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/resultados", loteHandler.GravarResultados)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/decisao", loteHandler.Decidir)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}/inspetor", loteHandler.DefinirInspetor)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/cancelar", loteHandler.Cancelar)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/laudos", loteHandler.VincularLaudo)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}/laudos/{laudo}", loteHandler.DesvincularLaudo)
			})
			// Amostragem NBR 5426: procedimentos, calculadora, plano do lote e
			// estado de severidade por item × fornecedor/operação.
			r.Route("/amostragem", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/tabelas", amostragemHandler.Tabelas)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/calcular", amostragemHandler.Calcular)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/procedimentos", amostragemHandler.ListarProcedimentos)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/procedimentos", amostragemHandler.CriarProcedimento)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/procedimentos/{id}", amostragemHandler.ObterProcedimento)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/procedimentos/{id}", amostragemHandler.AtualizarProcedimento)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/plano-do-lote", amostragemHandler.PlanoDoLote)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/estados", amostragemHandler.Estados)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/eventos", amostragemHandler.Eventos)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/estados/liberar", amostragemHandler.LiberarSuspensao)
			})
		})
		r.Route("/api/maintenance", func(r chi.Router) {
			r.Route("/plans", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", maintHandler.CreatePlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", maintHandler.ListPlans)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}", maintHandler.GetPlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}", maintHandler.DeactivatePlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/by-machine/{machineId}", maintHandler.ListPlansByMachine)
			})
			r.Route("/orders", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", maintHandler.CreateOrder)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/advance", maintHandler.AdvanceOrder)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/generate", maintHandler.GenerateOrders)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/by-plan/{planId}", maintHandler.ListOrdersByPlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/by-work-center/{wcId}", maintHandler.ListOrdersByWorkCenter)
			})
		})
		r.Route("/api/forecast", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/statistical", handler.StatisticalForecastHandler)
		})
		r.Route("/api/mrp-calculation/exceptions", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{plan_code}", mrpHandler.ListExceptions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/notify", mrpExcHandler.Notify)
			r.With(httpmw.RequirePermission(httpmw.PermPlanningRun)).Post("/{code}/handle", mrpExcHandler.Handle)
		})
		r.Route("/api/fiscal/entries/import-nfe", func(r chi.Router) {
			// Desativada: não convertia unidade, não passava pela inspeção e não era
			// transacional. A entrada de nota é pelas telas de NF-e de entrada.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", func(w http.ResponseWriter, _ *http.Request) {
				security.RespondErrorCode(w, http.StatusGone, "ROTA_DESATIVADA", "esta importação foi desativada: lance a nota pela tela de NF-e de entrada")
			})
		})
		r.Route("/api/location", func(r chi.Router) {
			r.Route("/countries", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", locationHandler.CreateCountry)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", locationHandler.UpdateCountry)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", locationHandler.ListCountries)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{sigla}", locationHandler.GetCountry)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{sigla}/ufs", locationHandler.ListUFsByCountry)
			})
			r.Route("/ufs", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", locationHandler.CreateUF)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", locationHandler.UpdateUF)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", locationHandler.ListUFs)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{sigla}", locationHandler.GetUF)
			})
		})
		r.Route("/api/items/classifications", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", itemClassHandler.ListCatalog)
			r.Route("/masks", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", itemClassHandler.CreateMask)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", itemClassHandler.UpdateMask)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", itemClassHandler.ListMasks)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", itemClassHandler.GetMask)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{maskCode}/items", itemClassHandler.ListByMask)
			})
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", itemClassHandler.CreateClassification)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", itemClassHandler.UpdateClassification)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{maskCode}/{code}", itemClassHandler.GetClassification)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{parentID}/children", itemClassHandler.ListChildren)
		})
		r.Route("/api/accounting", func(r chi.Router) {
			r.Route("/plans", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", accountingHandler.CreatePlan)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", accountingHandler.ListPlans)
			})
			r.Route("/accounts", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", accountingHandler.CreateAccount)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", accountingHandler.ListAccounts)
			})
			r.Route("/journal-entries", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", accountingHandler.CreateJournalEntry)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", accountingHandler.ListJournalEntries)
			})
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/balancete", accountingHandler.Balancete)
			r.Route("/demonstratives", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", accountingHandler.CreateDemonstrative)
			})
			r.Route("/sped/ecd", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", accountingHandler.GenerateECD)
			})
		})
		r.Route("/api/customers", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/portal-links", portalHandler.CriarLink)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/portal-links", portalHandler.ListarLinks)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/portal-links/{id}", portalHandler.RevogarLink)
			// ── Support tables (cadastros de apoio) ──────────────────────────
			r.Route("/support", func(r chi.Router) {
				r.Route("/regions", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateRegion)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", customerHandler.UpdateRegion)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListRegions)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", customerHandler.GetRegion)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", customerHandler.DeleteSupport("regions"))
					r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/active", customerHandler.SetSupportActive("regions"))
				})
				r.Route("/market-segments", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateMarketSegment)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateMarketSegment)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListMarketSegments)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", customerHandler.DeleteSupport("market-segments"))
					r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/active", customerHandler.SetSupportActive("market-segments"))
				})
				r.Route("/contact-types", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateContactType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListContactTypes)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateContactType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", customerHandler.DeleteSupport("contact-types"))
				})
				r.Route("/customer-types", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateCustomerType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListCustomerTypes)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateCustomerType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", customerHandler.DeleteSupport("customer-types"))
					r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/active", customerHandler.SetSupportActive("customer-types"))
				})
				r.Route("/carriers", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateCarrier)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListCarriers)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateCarrier)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", customerHandler.DeleteSupport("carriers"))
					r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/active", customerHandler.SetSupportActive("carriers"))
				})
				r.Route("/carrier-groups", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateCarrierGroup)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListCarrierGroups)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateCarrierGroup)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", customerHandler.DeleteSupport("carrier-groups"))
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/members", customerHandler.AddCarrierToGroup)
				})
				r.Route("/payment-conditions", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreatePaymentCondition)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListPaymentConditions)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdatePaymentCondition)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/installments", customerHandler.AddInstallment)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/installments", customerHandler.ListInstallments)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/installments/{id}", customerHandler.DeleteInstallment)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/simulate", customerHandler.SimulatePaymentPlan)
				})
				r.Route("/sales-tables", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateSalesTable)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListSalesTables)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/resolve-by-item", customerHandler.ResolveSalesTablesForItem)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/prices/", customerHandler.UpdateSalesTablePrice)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/prices/{id}", customerHandler.DeleteSalesTablePrice)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/pricing", customerHandler.PriceSalesItem)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/price-formation", customerHandler.FormSalesPrice)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/generate-prices", customerHandler.GenerateSalesTablePrices)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{tableCode}", customerHandler.GetSalesTable)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{tableCode}", customerHandler.UpdateSalesTable)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{tableCode}/price-history", customerHandler.ListSalesTablePriceHistory)
					r.Route("/{tableCode}/prices", func(r chi.Router) {
						r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateSalesTablePrice)
						r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListSalesTablePrices)
						r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{itemCode}", customerHandler.GetSalesTablePrice)
					})
				})
				r.Route("/sales-price-policies", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateSalesPricePolicy)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListSalesPricePolicies)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", customerHandler.GetSalesPricePolicy)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateSalesPricePolicy)
				})
				r.Route("/commercial-policies", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateCommercialPolicy)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListCommercialPolicies)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/evaluate", customerHandler.EvaluateCommercialPolicies)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", customerHandler.GetCommercialPolicy)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateCommercialPolicy)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/lines", customerHandler.AddCommercialPolicyLine)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/lines", customerHandler.ListCommercialPolicyLines)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/specific-items", customerHandler.AddCommercialPolicySpecificItem)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/specific-items", customerHandler.ListCommercialPolicySpecificItems)
				})
				r.Route("/invoice-types", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateInvoiceType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", customerHandler.UpdateInvoiceType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListInvoiceTypes)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateInvoiceTypeByCode)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", customerHandler.DeleteSupport("invoice-types"))
					r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/active", customerHandler.SetSupportActive("invoice-types"))
				})
				r.Route("/tax-types", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateTaxType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListTaxTypes)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateTaxType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}", customerHandler.DeleteSupport("tax-types"))
					r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/active", customerHandler.SetSupportActive("tax-types"))
				})
				r.Route("/credit-policy", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.GetCreditPolicy)
					r.With(httpmw.RequireRole("ADMIN")).Put("/", customerHandler.SaveCreditPolicy)
				})
			})
			// ── Main customer CRUD ───────────────────────────────────────────
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", customerHandler.CreateCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", customerHandler.ListCustomers)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/credit-suggestion", customerHandler.CreditSuggestion)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/saneamento", customerHandler.Saneamento)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", customerHandler.GetCustomer)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/{code}", customerHandler.DeleteCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/usage", customerHandler.CustomerUsage)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/overview", customerHandler.CustomerOverview)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/inactivate", customerHandler.InactivateCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/reactivate", customerHandler.ReactivateCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/registration-check", customerHandler.RefreshRegistration)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/credit-suggestion", customerHandler.CreditSuggestion)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/credit-limit", customerHandler.SetCreditLimit)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/credit-reviews", customerHandler.ListCreditReviews)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/financial-statements", customerHandler.ListFinancialStatements)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/financial-statements", customerHandler.AddFinancialStatement)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/{code}/financial-statements/{id}", customerHandler.DeleteFinancialStatement)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/addresses/{id}", customerHandler.UpdateAddress)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/addresses/{id}", customerHandler.DeleteAddress)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}/contacts/{id}", customerHandler.UpdateContact)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{code}/contacts/{id}", customerHandler.DeleteContact)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/report/pdf", impressaoHandler.FichaCliente())
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", customerHandler.UpdateCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/block", customerHandler.BlockCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/unblock", customerHandler.UnblockCustomer)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/establishments", customerHandler.ListEstablishments)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/addresses", customerHandler.AddAddress)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/contacts", customerHandler.AddContact)
		})

		r.Route("/api/suppliers", func(r chi.Router) {
			// ── Support tables (cadastros de apoio) ──────────────────────────
			r.Route("/support", func(r chi.Router) {
				r.Route("/supplier-types", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", supplierHandler.CreateSupplierType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", supplierHandler.UpdateSupplierType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", supplierHandler.ListSupplierTypes)
				})
				r.Route("/contact-types", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", supplierHandler.CreateContactType)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", supplierHandler.ListContactTypes)
				})
				r.Route("/parameters", func(r chi.Router) {
					r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", supplierHandler.UpsertParameters)
					r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", supplierHandler.GetParameters)
				})
			})
			// ── Main supplier CRUD ───────────────────────────────────────────
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", supplierHandler.CreateSupplier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", supplierHandler.ListSuppliers)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/saneamento", supplierHandler.Saneamento)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", supplierHandler.GetSupplier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/pendencias", supplierHandler.Pendencias)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", supplierHandler.UpdateSupplier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/block", supplierHandler.BlockSupplier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/{code}/unblock", supplierHandler.UnblockSupplier)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/{code}", supplierHandler.DeleteSupplier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/establishments", supplierHandler.ListEstablishments)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/purchasing-defaults", supplierHandler.GetPurchasingDefaults)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/sefaz-query", supplierSefazHandler.Query)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/addresses", supplierHandler.AddAddress)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/phones", supplierHandler.AddPhone)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/emails", supplierHandler.AddEmail)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/due-dates", supplierHandler.AddDueDate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contacts", supplierHandler.AddContact)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contacts/phones", supplierHandler.AddContactPhone)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/contacts/emails", supplierHandler.AddContactEmail)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/enterprises", supplierHandler.ListEnterprises)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/enterprises", supplierHandler.AddEnterprise)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/enterprises", supplierHandler.UpdateEnterprise)
			// Conta bancária / chave PIX para a remessa de pagamento.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/bank-accounts", supplierHandler.ListBankAccounts)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/bank-accounts", supplierHandler.AddBankAccount)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/bank-accounts", supplierHandler.UpdateBankAccount)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/bank-accounts/{id}", supplierHandler.DeactivateBankAccount)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/bank-accounts/{id}/confirm", supplierHandler.ConfirmBankAccount)
			// Certidões, certificações e licenças com validade.
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/documents", supplierHandler.ListDocuments)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/history", supplierHandler.History)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/receita", supplierHandler.AtualizarDaReceita)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/documents", supplierHandler.AddDocument)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/documents", supplierHandler.UpdateDocument)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/documents/{id}", supplierHandler.DeactivateDocument)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/documents/{id}/arquivo", supplierHandler.DocumentFile)
		})

		r.Route("/api/fiscal-classifications", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", fiscalClassHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", fiscalClassHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", fiscalClassHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", fiscalClassHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/languages", fiscalClassHandler.AddLanguage)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/export-attributes", fiscalClassHandler.AddExportAttribute)
		})

		// Conversão de unidade é dado mestre operacional, não configuração de
		// sistema: quem cadastra o item ("1 barra = 6.000 mm") é quem sabe a
		// conversão dele, e exigir ADMIN para isso obrigava a parar o cadastro e
		// pedir para outra pessoa. O cadastro do próprio item já é ADMIN+USER —
		// era a conversão que destoava. Toda alteração fica no log de auditoria.
		r.Route("/api/item-conversions", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", itemConversionHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/convert", itemConversionHandler.Convert)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/assistente", itemConversionHandler.Assistente)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/assistente/aplicar", itemConversionHandler.AplicarAssistente)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/simulate", itemConversionHandler.Simulate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}", itemConversionHandler.ListByItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}/versions", itemConversionHandler.Versions)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}/history", itemConversionHandler.History)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}/coverage", itemConversionHandler.Coverage)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}/lots", itemConversionHandler.Lots)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/lots", itemConversionHandler.SaveLot)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/lots/{id}", itemConversionHandler.DeleteLot)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/impact", itemConversionHandler.Impact)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{id}", itemConversionHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}", itemConversionHandler.Delete)
		})

		// Catálogo de unidades da empresa, sinônimos (texto da nota → unidade)
		// e conversões padrão (mesma dimensão). Migração 474.
		r.Route("/api/units-of-measure", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", unitOfMeasureHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", unitOfMeasureHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/resolve", unitOfMeasureHandler.Resolve)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/aliases", unitOfMeasureHandler.ListAliases)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/aliases", unitOfMeasureHandler.CreateAlias)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/aliases/{id}", unitOfMeasureHandler.DeleteAlias)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/standard-conversions", unitOfMeasureHandler.ListStandard)
			r.With(httpmw.RequireRole("ADMIN")).Post("/standard-conversions", unitOfMeasureHandler.SaveStandard)
			r.With(httpmw.RequireRole("ADMIN")).Delete("/standard-conversions/{id}", unitOfMeasureHandler.DeleteStandard)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/{code}", unitOfMeasureHandler.Update)
			r.With(httpmw.RequireRole("ADMIN")).Post("/{code}/activate", unitOfMeasureHandler.Activate)
			r.With(httpmw.RequireRole("ADMIN")).Post("/{code}/deactivate", unitOfMeasureHandler.Deactivate)
		})

		r.Route("/api/purchase-requisitions", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", purchaseRequisitionHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", purchaseRequisitionHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", purchaseRequisitionHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/items", purchaseRequisitionHandler.AddItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/generate-orders", purchaseRequisitionHandler.GeneratePurchaseOrders)
		})

		r.Route("/api/purchase-quotations", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", purchaseQuotationHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", purchaseQuotationHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", purchaseQuotationHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/suppliers", purchaseQuotationHandler.AddSupplier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/prices", purchaseQuotationHandler.RecordPrice)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Patch("/prices/{priceID}/select", purchaseQuotationHandler.SelectPrice)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/generate-orders", purchaseQuotationHandler.GenerateOrders)
		})

		r.Route("/api/entry-operations", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", entryOperationHandler.Create)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", entryOperationHandler.Update)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", entryOperationHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", entryOperationHandler.Get)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/validate", entryOperationHandler.Validate)
			r.Route("/state-groups", func(r chi.Router) {
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", entryOperationHandler.CreateStateGroup)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", entryOperationHandler.ListStateGroups)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", entryOperationHandler.GetStateGroup)
				r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{code}/ufs", entryOperationHandler.AddStateGroupUF)
			})
		})

		r.Route("/api/item-suppliers", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/search", itemSupplierHandler.SearchExternal)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", itemSupplierHandler.Upsert)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/item/{itemCode}", itemSupplierHandler.ListByItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/supplier/{supplierCode}", itemSupplierHandler.ListBySupplier)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/quality-reports", itemSupplierHandler.CreateQualityReport)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/quality-reports", itemSupplierHandler.ListQualityReports)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/quality-reports/{reportID}/download", itemSupplierHandler.DownloadQualityReport)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}", itemSupplierHandler.Delete)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/block", itemSupplierHandler.Block)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/unblock", itemSupplierHandler.Unblock)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{id}/block-history", itemSupplierHandler.BlockHistory)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/{id}/clear-learned", itemSupplierHandler.ClearLearned)
		})

		r.Route("/api/purchase-order-tolerances", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", purchaseToleranceHandler.Save)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", purchaseToleranceHandler.Save)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", purchaseToleranceHandler.List)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/evaluate", purchaseToleranceHandler.Evaluate)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/{id}", purchaseToleranceHandler.Delete)
		})

		r.Route("/api/purchase-price-tables", func(r chi.Router) {
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/", purchasePriceHandler.CreateTable)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Put("/", purchasePriceHandler.UpdateTable)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/", purchasePriceHandler.ListTables)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/items", purchasePriceHandler.AddItem)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/items/copy-adjustments", purchasePriceHandler.CopyAdjustments)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/sources", purchasePriceHandler.ListSourcePrices)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Post("/sources/apply", purchasePriceHandler.ApplySourcePrices)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}", purchasePriceHandler.GetTable)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/items", purchasePriceHandler.ListItems)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Get("/{code}/candidates", purchasePriceHandler.ListCandidates)
			r.With(httpmw.RequireRole("ADMIN", "USER")).Delete("/items/{id}", purchasePriceHandler.DeleteItem)
		})
	})
	// Liveness: process is up (no dependency checks). Kept at /health for
	// backward compatibility, plus the conventional /health/live alias.
	r.Get("/health", app.livenessHandler)
	r.Get("/health/live", app.livenessHandler)

	// Readiness: the process can serve traffic — i.e. the database answers.
	// Load balancers / orchestrators should route only when this is 200.
	r.Get("/health/ready", app.readinessHandler)
	// Public compatibility contract used before desktop authentication.
	r.Get("/api/version", versionHandler)
	// Aviso de pagamento do Banco Inter (servidor a servidor, segredo no caminho).
	r.Post("/api/integracoes/inter/webhook/{token}", interWebhookHandler.Receber)
	// Portal do cliente: público, autenticado pelo token do link. Limite próprio
	// por IP: o do login (20/min) barrava o cliente baixando as notas, e dividir a
	// cota deixava o tráfego do portal travar o login da empresa no mesmo IP. O
	// token tem 256 bits: o limite segura carga, não adivinhação.
	portalLimiter := httpmw.NewRateLimiter(60.0/60.0, 30)
	r.Group(func(r chi.Router) {
		r.Use(portalLimiter.Middleware)
		r.Get("/api/portal/{token}", portalHandler.Resumo)
		r.Post("/api/portal/{token}/pedidos/{code}/repetir", portalHandler.PedirDeNovo)
		r.Get("/api/portal/{token}/notas/{id}/{tipo}", portalHandler.Documento)
	})

	// Prometheus metrics, optionally guarded by a bearer token.
	if app.metrics != nil && app.config.MetricsEnabled && app.config.MetricsToken != "" {
		r.Get("/metrics", app.metricsHandler())
	}

	return r
}

func versionHandler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, appversion.Current())
}

// corsOrigins splits the comma-separated CORS_ALLOWED_ORIGINS config value.
func (app *application) corsOrigins() []string {
	raw := strings.TrimSpace(app.config.CORSAllowedOrigins)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (app *application) livenessHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"timestamp": time.Now().UTC(),
		"service":   "core-api",
	})
}

func (app *application) readinessHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := app.db.Pool.Ping(ctx); err != nil {
		app.logger.Error("readiness check failed", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status":   "unavailable",
			"database": "down",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ready",
		"database": "up",
	})
}

// metricsHandler exposes Prometheus metrics, optionally behind a static bearer
// token (METRICS_TOKEN) so the endpoint can be scraped over an untrusted network.
func (app *application) metricsHandler() http.HandlerFunc {
	h := app.metrics.Handler()
	token := app.config.MetricsToken
	return func(w http.ResponseWriter, r *http.Request) {
		received := r.Header.Get("Authorization")
		expected := "Bearer " + token
		if token == "" || subtle.ConstantTimeCompare([]byte(received), []byte(expected)) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (app *application) run(r chi.Router) error {
	addr := app.config.ServerPort
	if addr == "" {
		addr = "5070"
	}
	if !strings.HasPrefix(addr, ":") {
		addr = ":" + addr
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           r,
		WriteTimeout:      120 * time.Second,
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	// Listen for SIGINT/SIGTERM so the orchestrator (or Ctrl-C) can drain
	// in-flight requests instead of cutting connections mid-transaction.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErr := make(chan error, 1)
	if app.dfeScheduler != nil {
		go app.dfeScheduler.Run(ctx)
	}
	if app.creditoRevisaoScheduler != nil {
		go app.creditoRevisaoScheduler.Run(ctx)
	}
	if app.iqfFotoScheduler != nil {
		go app.iqfFotoScheduler.Run(ctx)
	}
	if app.contratoProgramadoScheduler != nil {
		go app.contratoProgramadoScheduler.Run(ctx)
	}
	if app.clienteReceitaScheduler != nil {
		go app.clienteReceitaScheduler.Run(ctx)
	}
	if app.xmlNotasScheduler != nil {
		go app.xmlNotasScheduler.Run(ctx)
	}
	if app.arquivosVarredura != nil {
		go app.arquivosVarredura.Run(ctx)
	}
	if app.revisoesScheduler != nil {
		go app.revisoesScheduler.Run(ctx)
	}
	if app.efeitosNFeScheduler != nil {
		go app.efeitosNFeScheduler.Run(ctx)
	}
	if app.planningScheduler != nil {
		go app.planningScheduler.Run(ctx)
	}
	if app.materiaisOFRotina != nil {
		go app.materiaisOFRotina.Run(ctx)
	}
	if app.custoOFRotina != nil {
		go app.custoOFRotina.Run(ctx)
	}
	workerDone := make(chan struct{})
	if app.notificationWorker != nil {
		go func() {
			defer close(workerDone)
			app.notificationWorker.Run(ctx)
		}()
	} else {
		close(workerDone)
	}
	go func() {
		app.logger.Info("server listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
		timeout := time.Duration(app.config.ShutdownTimeoutSec) * time.Second
		if timeout <= 0 {
			timeout = 15 * time.Second
		}
		app.logger.Info("shutdown signal received, draining", "timeout", timeout.String())

		shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			app.logger.Error("graceful shutdown failed, forcing close", "error", err)
			return srv.Close()
		}
		select {
		case <-workerDone:
		case <-shutdownCtx.Done():
			app.logger.Error("notification worker drain timed out")
			return shutdownCtx.Err()
		}
		app.logger.Info("server stopped cleanly")
		return nil
	}
}

// nomeDoBanco tira o nome do banco do DATABASE_URL (sem credenciais).
func nomeDoBanco(databaseURL string) string {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Path, "/")
}
