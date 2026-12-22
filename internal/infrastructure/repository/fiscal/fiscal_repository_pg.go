package fiscal

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ = time.Now
var _ = uuid.UUID{}

// conexao: o pool ou uma transação aberta — dentro de uma transação, o Begin
// interno vira savepoint e as gravações entram no tudo-ou-nada de quem chamou.
type conexao interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type FiscalRepositoryPG struct {
	// pool só para a trava consultiva do faturamento (precisa de conexão
	// dedicada); todo o resto passa por db, que pode ser uma transação.
	pool *pgxpool.Pool
	db   conexao
}

var _ repository.FiscalRepository = (*FiscalRepositoryPG)(nil)

func NewFiscalRepositoryPG(pool *pgxpool.Pool) repository.FiscalRepository {
	return &FiscalRepositoryPG{pool: pool, db: pool}
}

// NewFiscalRepositoryTx devolve o repositório ligado a uma transação aberta
// (sem a trava consultiva, que exige conexão própria do pool).
func NewFiscalRepositoryTx(tx pgx.Tx) *FiscalRepositoryPG {
	return &FiscalRepositoryPG{db: tx}
}

// ---------- Fiscal Entries ----------

func (r *FiscalRepositoryPG) CreateEntry(ctx context.Context, e *entity.FiscalEntry) (*entity.FiscalEntry, error) {
	err := r.db.QueryRow(ctx,
		`INSERT INTO public.fiscal_entries
			(chave_acesso, numero_nf, serie, modelo, data_emissao, data_entrada,
			 cnpj_emitente, razao_social_emitente, ie_emitente, uf_emitente,
			 valor_produtos, valor_frete, valor_seguro, valor_desconto,
			 valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
			 tipo_documento, purchase_order_code, cte_code, status, xml_path, notes, created_by, supplier_code, enterprise_id)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28)
		 RETURNING id, is_active, created_at, updated_at`,
		e.ChaveAcesso, e.NumeroNF, e.Serie, e.Modelo, e.DataEmissao, e.DataEntrada,
		e.CnpjEmitente, e.RazaoSocialEmitente, e.IEEmitente, e.UFEmitente,
		e.ValorProdutos, e.ValorFrete, e.ValorSeguro, e.ValorDesconto,
		e.ValorIPI, e.ValorICMS, e.ValorPIS, e.ValorCOFINS, e.ValorTotal,
		e.TipoDocumento, e.PurchaseOrderCode, e.CteCode, e.Status, e.XmlPath, e.Notes, e.CreatedBy, e.SupplierCode, e.EnterpriseID,
	).Scan(&e.ID, &e.IsActive, &e.CreatedAt, &e.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("creating fiscal entry: %w", err)
	}
	return e, nil
}

func (r *FiscalRepositoryPG) CreateEntryItem(ctx context.Context, item *entity.FiscalEntryItem) (*entity.FiscalEntryItem, error) {
	err := r.db.QueryRow(ctx,
		`INSERT INTO public.fiscal_entry_items
			(fiscal_entry_id, sequence, item_code, ncm, cfop, quantity, unit_price, total_price,
			 base_icms, aliq_icms, valor_icms, base_ipi, aliq_ipi, valor_ipi, valor_pis, valor_cofins,
			 cst_icms, cst_ipi, cst_pis, cst_cofins,
			 gera_credito_icms, gera_credito_ipi, gera_credito_pis, gera_credito_cofins,
			 description, notes, uom,item_supplier_id,supplier_item_identifier,resolution_strategy,resolved_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31)
		 RETURNING id, created_at`,
		item.FiscalEntryID, item.Sequence, item.ItemCode, item.Ncm, item.Cfop, item.Quantity, item.UnitPrice, item.TotalPrice,
		item.BaseICMS, item.AliqICMS, item.ValorICMS, item.BaseIPI, item.AliqIPI, item.ValorIPI, item.ValorPIS, item.ValorCOFINS,
		item.CstICMS, item.CstIPI, item.CstPIS, item.CstCOFINS,
		item.GeraCreditoICMS, item.GeraCreditoIPI, item.GeraCreditoPIS, item.GeraCreditoCOFINS,
		item.Description, item.Notes, item.UOM, item.ItemSupplierID, item.SupplierItemCode, item.ResolutionStrategy, item.ResolvedAt,
	).Scan(&item.ID, &item.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("creating fiscal entry item: %w", err)
	}
	return item, nil
}

func (r *FiscalRepositoryPG) GetEntryByID(ctx context.Context, id int64) (*entity.FiscalEntry, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var e entity.FiscalEntry
	err = r.db.QueryRow(ctx,
		`SELECT id, chave_acesso, numero_nf, serie, modelo, data_emissao, data_entrada,
		        cnpj_emitente, razao_social_emitente, ie_emitente, uf_emitente,
		        valor_produtos, valor_frete, valor_seguro, valor_desconto,
		        valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		        tipo_documento, purchase_order_code, cte_code, status, xml_path, notes,
		        is_active, created_at, updated_at, created_by, supplier_code
		 FROM public.fiscal_entries WHERE id = $1 AND enterprise_id=$2`, id, enterpriseID,
	).Scan(&e.ID, &e.ChaveAcesso, &e.NumeroNF, &e.Serie, &e.Modelo, &e.DataEmissao, &e.DataEntrada,
		&e.CnpjEmitente, &e.RazaoSocialEmitente, &e.IEEmitente, &e.UFEmitente,
		&e.ValorProdutos, &e.ValorFrete, &e.ValorSeguro, &e.ValorDesconto,
		&e.ValorIPI, &e.ValorICMS, &e.ValorPIS, &e.ValorCOFINS, &e.ValorTotal,
		&e.TipoDocumento, &e.PurchaseOrderCode, &e.CteCode, &e.Status, &e.XmlPath, &e.Notes,
		&e.IsActive, &e.CreatedAt, &e.UpdatedAt, &e.CreatedBy, &e.SupplierCode)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("nota fiscal de entrada %d não encontrada", id))
		}
		return nil, fmt.Errorf("getting fiscal entry: %w", err)
	}
	return &e, nil
}

func (r *FiscalRepositoryPG) GetEntryItems(ctx context.Context, fiscalEntryID int64) ([]*entity.FiscalEntryItem, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT id, fiscal_entry_id, sequence, item_code, ncm, cfop, quantity, unit_price, total_price,
		        base_icms, aliq_icms, valor_icms, base_ipi, aliq_ipi, valor_ipi, valor_pis, valor_cofins,
		        cst_icms, cst_ipi, cst_pis, cst_cofins,
		        gera_credito_icms, gera_credito_ipi, gera_credito_pis, gera_credito_cofins,
		        description, notes, created_at,uom,item_supplier_id,supplier_item_identifier,resolution_strategy,resolved_at
		 FROM public.fiscal_entry_items i WHERE i.fiscal_entry_id = $1
		 AND EXISTS(SELECT 1 FROM fiscal_entries e WHERE e.id=i.fiscal_entry_id AND e.enterprise_id=$2)
		 ORDER BY i.sequence`, fiscalEntryID, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("listing fiscal entry items: %w", err)
	}
	defer rows.Close()
	return scanEntryItems(rows)
}

func (r *FiscalRepositoryPG) ListEntries(ctx context.Context) ([]*entity.FiscalEntry, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT id, chave_acesso, numero_nf, serie, modelo, data_emissao, data_entrada,
		        cnpj_emitente, razao_social_emitente, ie_emitente, uf_emitente,
		        valor_produtos, valor_frete, valor_seguro, valor_desconto,
		        valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		        tipo_documento, purchase_order_code, cte_code, status, xml_path, notes,
		        is_active, created_at, updated_at, created_by, supplier_code, valor_ibs, valor_cbs, valor_is
		 FROM public.fiscal_entries WHERE enterprise_id=$1 ORDER BY created_at DESC`, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("listing fiscal entries: %w", err)
	}
	defer rows.Close()
	return scanEntries(rows)
}

func (r *FiscalRepositoryPG) ListEntriesByStatus(ctx context.Context, status entity.FiscalEntryStatus) ([]*entity.FiscalEntry, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return nil, tenantErr
	}
	rows, err := r.db.Query(ctx,
		`SELECT id, chave_acesso, numero_nf, serie, modelo, data_emissao, data_entrada,
		        cnpj_emitente, razao_social_emitente, ie_emitente, uf_emitente,
		        valor_produtos, valor_frete, valor_seguro, valor_desconto,
		        valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		        tipo_documento, purchase_order_code, cte_code, status, xml_path, notes,
		        is_active, created_at, updated_at, created_by, supplier_code, valor_ibs, valor_cbs, valor_is
		 FROM public.fiscal_entries WHERE status = $1 AND enterprise_id=$2 ORDER BY created_at DESC`, status, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("listing fiscal entries by status: %w", err)
	}
	defer rows.Close()
	return scanEntries(rows)
}

func (r *FiscalRepositoryPG) UpdateEntryStatus(ctx context.Context, id int64, status entity.FiscalEntryStatus) (*entity.FiscalEntry, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return nil, tenantErr
	}
	var e entity.FiscalEntry
	err := r.db.QueryRow(ctx,
		`UPDATE public.fiscal_entries SET status = $1, updated_at = NOW() WHERE id = $2 AND enterprise_id=$3
		 RETURNING id, chave_acesso, numero_nf, serie, modelo, data_emissao, data_entrada,
		           cnpj_emitente, razao_social_emitente, ie_emitente, uf_emitente,
		           valor_produtos, valor_frete, valor_seguro, valor_desconto,
		           valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		           tipo_documento, purchase_order_code, cte_code, status, xml_path, notes,
		           is_active, created_at, updated_at, created_by, supplier_code`,
		status, id, enterpriseID,
	).Scan(&e.ID, &e.ChaveAcesso, &e.NumeroNF, &e.Serie, &e.Modelo, &e.DataEmissao, &e.DataEntrada,
		&e.CnpjEmitente, &e.RazaoSocialEmitente, &e.IEEmitente, &e.UFEmitente,
		&e.ValorProdutos, &e.ValorFrete, &e.ValorSeguro, &e.ValorDesconto,
		&e.ValorIPI, &e.ValorICMS, &e.ValorPIS, &e.ValorCOFINS, &e.ValorTotal,
		&e.TipoDocumento, &e.PurchaseOrderCode, &e.CteCode, &e.Status, &e.XmlPath, &e.Notes,
		&e.IsActive, &e.CreatedAt, &e.UpdatedAt, &e.CreatedBy, &e.SupplierCode)
	if err != nil {
		return nil, fmt.Errorf("updating fiscal entry status: %w", err)
	}
	return &e, nil
}

func (r *FiscalRepositoryPG) NFNumberExists(ctx context.Context, numero int64, serie string) (bool, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return false, tenantErr
	}
	var existe bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM public.fiscal_exits
		  WHERE enterprise_id=$1 AND numero_nf=$2 AND ltrim(serie,'0') = ltrim($3,'0'))`, enterpriseID, numero, serie).Scan(&existe)
	if err != nil {
		return false, fmt.Errorf("checking NF number: %w", err)
	}
	return existe, nil
}

func (r *FiscalRepositoryPG) GetNextNFNumber(ctx context.Context) (int64, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return 0, tenantErr
	}
	var next int64
	err := r.db.QueryRow(ctx,
		`SELECT COALESCE(MAX(numero_nf), 0) + 1 FROM public.fiscal_exits WHERE enterprise_id=$1`, enterpriseID).Scan(&next)
	if err != nil {
		return 0, fmt.Errorf("getting next NF number: %w", err)
	}
	return next, nil
}

func scanEntries(rows pgx.Rows) ([]*entity.FiscalEntry, error) {
	var result []*entity.FiscalEntry
	for rows.Next() {
		var e entity.FiscalEntry
		if err := rows.Scan(
			&e.ID, &e.ChaveAcesso, &e.NumeroNF, &e.Serie, &e.Modelo, &e.DataEmissao, &e.DataEntrada,
			&e.CnpjEmitente, &e.RazaoSocialEmitente, &e.IEEmitente, &e.UFEmitente,
			&e.ValorProdutos, &e.ValorFrete, &e.ValorSeguro, &e.ValorDesconto,
			&e.ValorIPI, &e.ValorICMS, &e.ValorPIS, &e.ValorCOFINS, &e.ValorTotal,
			&e.TipoDocumento, &e.PurchaseOrderCode, &e.CteCode, &e.Status, &e.XmlPath, &e.Notes,
			&e.IsActive, &e.CreatedAt, &e.UpdatedAt, &e.CreatedBy, &e.SupplierCode, &e.ValorIBS, &e.ValorCBS, &e.ValorIS,
		); err != nil {
			return nil, fmt.Errorf("scanning fiscal entry: %w", err)
		}
		result = append(result, &e)
	}
	return result, rows.Err()
}

func scanEntryItems(rows pgx.Rows) ([]*entity.FiscalEntryItem, error) {
	var result []*entity.FiscalEntryItem
	for rows.Next() {
		var it entity.FiscalEntryItem
		if err := rows.Scan(
			&it.ID, &it.FiscalEntryID, &it.Sequence, &it.ItemCode, &it.Ncm, &it.Cfop, &it.Quantity, &it.UnitPrice, &it.TotalPrice,
			&it.BaseICMS, &it.AliqICMS, &it.ValorICMS, &it.BaseIPI, &it.AliqIPI, &it.ValorIPI, &it.ValorPIS, &it.ValorCOFINS,
			&it.CstICMS, &it.CstIPI, &it.CstPIS, &it.CstCOFINS,
			&it.GeraCreditoICMS, &it.GeraCreditoIPI, &it.GeraCreditoPIS, &it.GeraCreditoCOFINS,
			&it.Description, &it.Notes, &it.CreatedAt, &it.UOM, &it.ItemSupplierID, &it.SupplierItemCode, &it.ResolutionStrategy, &it.ResolvedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning fiscal entry item: %w", err)
		}
		result = append(result, &it)
	}
	return result, rows.Err()
}

// ---------- Fiscal Exits ----------

func (r *FiscalRepositoryPG) CreateExit(ctx context.Context, e *entity.FiscalExit) (*entity.FiscalExit, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	e.EnterpriseID = enterpriseID
	err = r.db.QueryRow(ctx,
		`INSERT INTO public.fiscal_exits
			(chave_acesso, numero_nf, serie, data_emissao, data_saida,
			 cnpj_destinatario, razao_social_destinatario, ie_destinatario, uf_destinatario,
			 cfop, natureza_operacao, valor_produtos, valor_frete, valor_seguro, valor_desconto,
			 valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
			 sales_order_code, status, created_by, base_icms_st, valor_icms_st,
			 source_type, shipment_load_code, shipment_code, fiscal_coupon_number,
			 fiscal_coupon_date, fiscal_coupon_ecf_serial,enterprise_id,
			 dest_logradouro, dest_numero, dest_complemento, dest_bairro, dest_municipio,
			 dest_codigo_municipio, dest_cep, dest_email, dest_telefone, customer_code,
			 customer_material_remittance_id, finalidade, nfe_referenciada, fiscal_entry_id, supplier_code,
			 finalidade_compra, invoice_type_id, informacoes_complementares, tipo_documento, devolucao_venda_id,
			 tipo_frete, shipping_carrier_id, transportador, local_entrega, suframa_destinatario,
			 tipo_nota_ajuste, nota_ajustada_id)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,
		         $33,$34,$35,$36,$37,$38,$39,$40,$41,$42,$43,$44,$45,$46,$47,$48,$49,$50,$51,$52,$53,$54,$55,$56,$57,$58,$59)
		 RETURNING id, is_active, created_at, updated_at`,
		e.ChaveAcesso, e.NumeroNF, e.Serie, e.DataEmissao, e.DataSaida,
		e.CnpjDestinatario, e.RazaoSocialDestinatario, e.IEDestinatario, e.UFDestinatario,
		e.Cfop, e.NaturezaOperacao, e.ValorProdutos, e.ValorFrete, e.ValorSeguro, e.ValorDesconto,
		e.ValorIPI, e.ValorICMS, e.ValorPIS, e.ValorCOFINS, e.ValorTotal,
		e.SalesOrderCode, e.Status, e.CreatedBy, e.BaseICMSST, e.ValorICMSST,
		e.SourceType, e.ShipmentLoadCode, e.ShipmentCode, e.FiscalCouponNumber,
		e.FiscalCouponDate, e.FiscalCouponECFSerial, enterpriseID,
		e.DestLogradouro, e.DestNumero, e.DestComplemento, e.DestBairro, e.DestMunicipio,
		e.DestCodigoMunicipio, e.DestCEP, e.DestEmail, e.DestTelefone, e.CustomerCode,
		e.CustomerMaterialRemittanceID, finalidadeOuVenda(e.Finalidade), e.NFeReferenciada, e.FiscalEntryID, e.SupplierCode,
		e.FinalidadeCompra, e.InvoiceTypeID, e.InformacoesComplementares, tipoOuSaida(e.TipoDocumento), e.DevolucaoVendaID,
		e.TipoFrete, e.ShippingCarrierID, jsonOuNulo(e.Transportador), jsonOuNulo(e.LocalEntrega), e.SuframaDestinatario,
		e.TipoNotaAjuste, e.NotaAjustadaID,
	).Scan(&e.ID, &e.IsActive, &e.CreatedAt, &e.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("creating fiscal exit: %w", err)
	}
	return e, nil
}

func (r *FiscalRepositoryPG) CreateExitItem(ctx context.Context, item *entity.FiscalExitItem) (*entity.FiscalExitItem, error) {
	err := r.db.QueryRow(ctx,
		`INSERT INTO public.fiscal_exit_items
			(fiscal_exit_id, sequence, item_code, ncm, cfop, quantity, unit_price, total_price,
			 base_icms, aliq_icms, valor_icms, valor_icms_diferido,
			 base_ipi, aliq_ipi, valor_ipi, aliq_pis, valor_pis, aliq_cofins, valor_cofins,
			 cst_icms, cst_ipi, cst_pis, cst_cofins, origem_mercadoria, description,
			 base_icms_st, aliq_icms_st, valor_icms_st, mva,
			 unidade_comercial, codigo_produto, sales_order_item_code, fiscal_entry_item_id, codigo_beneficio_fiscal, regra_icms_ipi_id,
			 icms_reducao_base_pct, icms_diferimento_pct, aliq_credito_simples, valor_credito_simples,
			 icms_uf_dest_base, icms_uf_dest_aliq_interna, icms_aliq_interestadual, icms_uf_dest_valor, fcp_uf_dest_pct, fcp_uf_dest_valor,
			 icms_st_reducao_base_pct, fiscal_exit_item_origem_id, mask, lot, address,
			 icms_valor_desonerado, icms_motivo_desoneracao, ipi_codigo_enquadramento)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,
		         $36,$37,$38,$39,$40,$41,$42,$43,$44,$45,$46,$47,$48,$49,$50,$51,NULLIF($52,''),NULLIF($53,''))
		 RETURNING id, created_at`,
		item.FiscalExitID, item.Sequence, item.ItemCode, item.Ncm, item.Cfop, item.Quantity, item.UnitPrice, item.TotalPrice,
		item.BaseICMS, item.AliqICMS, item.ValorICMS, item.ValorICMSDiferido,
		item.BaseIPI, item.AliqIPI, item.ValorIPI, item.AliqPIS, item.ValorPIS, item.AliqCOFINS, item.ValorCOFINS,
		item.CstICMS, item.CstIPI, item.CstPIS, item.CstCOFINS, item.OrigemMercadoria, item.Description,
		item.BaseICMSST, item.AliqICMSST, item.ValorICMSST, item.MVA,
		item.UnidadeComercial, item.CodigoProduto, item.SalesOrderItemCode, item.FiscalEntryItemID, item.CodigoBeneficioFiscal, item.RegraICMSIPIID,
		item.ICMSReducaoBasePct, item.ICMSDiferimentoPct, item.AliqCreditoSimples, item.ValorCreditoSimples,
		item.ICMSUFDestBase, item.ICMSUFDestAliqInterna, item.ICMSAliqInterestadual, item.ICMSUFDestValor, item.FCPUFDestPct, item.FCPUFDestValor,
		item.ICMSSTReducaoBasePct, item.FiscalExitItemOrigemID, item.Mask, item.Lot, item.Address,
		item.ICMSValorDesonerado, item.ICMSMotivoDesoneracao, item.IPIEnquadramento,
	).Scan(&item.ID, &item.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("creating fiscal exit item: %w", err)
	}
	return item, nil
}

func (r *FiscalRepositoryPG) GetExitByID(ctx context.Context, id int64) (*entity.FiscalExit, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var e entity.FiscalExit
	var transportador, localEntrega []byte
	err = r.db.QueryRow(ctx,
		`SELECT id, chave_acesso, numero_nf, serie, data_emissao, data_saida,
		        cnpj_destinatario, razao_social_destinatario, ie_destinatario, uf_destinatario,
		        cfop, natureza_operacao, valor_produtos, valor_frete, valor_seguro, valor_desconto,
		        valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		        sales_order_code, status, protocolo, xml_path, danfe_path, focus_ref,
		        is_active, created_at, updated_at, created_by, base_icms_st, valor_icms_st,
		        source_type, shipment_load_code, shipment_code, fiscal_coupon_number,
		        fiscal_coupon_date, fiscal_coupon_ecf_serial,
		        dest_logradouro, dest_numero, dest_complemento, dest_bairro, dest_municipio,
		        dest_codigo_municipio, dest_cep, dest_email, dest_telefone, customer_code,
		        finalidade, nfe_referenciada, fiscal_entry_id, supplier_code, finalidade_compra, invoice_type_id, informacoes_complementares, tipo_documento, devolucao_venda_id,
		        tipo_frete, shipping_carrier_id, transportador, local_entrega, suframa_destinatario,
		        COALESCE(valor_ibs, 0), COALESCE(valor_cbs, 0), tipo_nota_ajuste, nota_ajustada_id
		 FROM public.fiscal_exits WHERE id = $1 AND enterprise_id=$2`, id, enterpriseID,
	).Scan(&e.ID, &e.ChaveAcesso, &e.NumeroNF, &e.Serie, &e.DataEmissao, &e.DataSaida,
		&e.CnpjDestinatario, &e.RazaoSocialDestinatario, &e.IEDestinatario, &e.UFDestinatario,
		&e.Cfop, &e.NaturezaOperacao, &e.ValorProdutos, &e.ValorFrete, &e.ValorSeguro, &e.ValorDesconto,
		&e.ValorIPI, &e.ValorICMS, &e.ValorPIS, &e.ValorCOFINS, &e.ValorTotal,
		&e.SalesOrderCode, &e.Status, &e.Protocolo, &e.XmlPath, &e.DanfePath, &e.FocusRef,
		&e.IsActive, &e.CreatedAt, &e.UpdatedAt, &e.CreatedBy, &e.BaseICMSST, &e.ValorICMSST,
		&e.SourceType, &e.ShipmentLoadCode, &e.ShipmentCode, &e.FiscalCouponNumber,
		&e.FiscalCouponDate, &e.FiscalCouponECFSerial,
		&e.DestLogradouro, &e.DestNumero, &e.DestComplemento, &e.DestBairro, &e.DestMunicipio,
		&e.DestCodigoMunicipio, &e.DestCEP, &e.DestEmail, &e.DestTelefone, &e.CustomerCode,
		&e.Finalidade, &e.NFeReferenciada, &e.FiscalEntryID, &e.SupplierCode, &e.FinalidadeCompra, &e.InvoiceTypeID, &e.InformacoesComplementares, &e.TipoDocumento, &e.DevolucaoVendaID,
		&e.TipoFrete, &e.ShippingCarrierID, &transportador, &localEntrega, &e.SuframaDestinatario,
		&e.ValorIBS, &e.ValorCBS, &e.TipoNotaAjuste, &e.NotaAjustadaID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("nota fiscal de saída %d não encontrada", id))
		}
		return nil, fmt.Errorf("getting fiscal exit: %w", err)
	}
	if err := lerJSON(transportador, &e.Transportador); err != nil {
		return nil, fmt.Errorf("lendo a transportadora da nota %d: %w", id, err)
	}
	if err := lerJSON(localEntrega, &e.LocalEntrega); err != nil {
		return nil, fmt.Errorf("lendo o local de entrega da nota %d: %w", id, err)
	}
	return &e, nil
}

func (r *FiscalRepositoryPG) GetExitItems(ctx context.Context, fiscalExitID int64) ([]*entity.FiscalExitItem, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return nil, tenantErr
	}
	rows, err := r.db.Query(ctx,
		`SELECT id, fiscal_exit_id, sequence, item_code, ncm, cfop, quantity, unit_price, total_price,
		        base_icms, aliq_icms, valor_icms, valor_icms_diferido,
		        base_ipi, aliq_ipi, valor_ipi, aliq_pis, valor_pis, aliq_cofins, valor_cofins,
		        cst_icms, cst_ipi, cst_pis, cst_cofins, origem_mercadoria, description,
		        base_icms_st, aliq_icms_st, valor_icms_st, mva,
		        unidade_comercial, codigo_produto, created_at, sales_order_item_code, fiscal_entry_item_id,
		        codigo_beneficio_fiscal, ibscbs_cclass_trib, ibscbs_cst_enviado, ibscbs_cclass_enviado, ibscbs_origem,
		        ibscbs_base, ibs_uf_valor, ibs_mun_valor, cbs_valor, cbs_aliquota_efetiva,
		        regra_icms_ipi_id,
		        icms_reducao_base_pct, icms_diferimento_pct, aliq_credito_simples, valor_credito_simples,
		        icms_uf_dest_base, icms_uf_dest_aliq_interna, icms_aliq_interestadual, icms_uf_dest_valor,
		        fcp_uf_dest_pct, fcp_uf_dest_valor, icms_st_reducao_base_pct,
		        fiscal_exit_item_origem_id, mask, lot, address,
		        icms_valor_desonerado, COALESCE(icms_motivo_desoneracao, ''), COALESCE(ipi_codigo_enquadramento, '')
		 FROM public.fiscal_exit_items i WHERE fiscal_exit_id = $1 AND EXISTS(SELECT 1 FROM fiscal_exits x WHERE x.id=i.fiscal_exit_id AND x.enterprise_id=$2) ORDER BY sequence`, fiscalExitID, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("listing fiscal exit items: %w", err)
	}
	defer rows.Close()
	return scanExitItems(rows)
}

func (r *FiscalRepositoryPG) ListExits(ctx context.Context) ([]*entity.FiscalExit, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return nil, tenantErr
	}
	rows, err := r.db.Query(ctx,
		`SELECT id, chave_acesso, numero_nf, serie, data_emissao, data_saida,
		        cnpj_destinatario, razao_social_destinatario, ie_destinatario, uf_destinatario,
		        cfop, natureza_operacao, valor_produtos, valor_frete, valor_seguro, valor_desconto,
		        valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		        sales_order_code, status, protocolo, xml_path, danfe_path, focus_ref,
		        is_active, created_at, updated_at, created_by, base_icms_st, valor_icms_st,
		        source_type, shipment_load_code, shipment_code, fiscal_coupon_number,
		        fiscal_coupon_date, fiscal_coupon_ecf_serial,
		        dest_logradouro, dest_numero, dest_complemento, dest_bairro, dest_municipio,
		        dest_codigo_municipio, dest_cep, dest_email, dest_telefone, customer_code,
		        finalidade, nfe_referenciada, fiscal_entry_id, supplier_code, finalidade_compra, invoice_type_id, informacoes_complementares, tipo_documento, devolucao_venda_id,
		        COALESCE(valor_ibs, 0), COALESCE(valor_cbs, 0)
		 FROM public.fiscal_exits WHERE enterprise_id=$1 ORDER BY created_at DESC`, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("listing fiscal exits: %w", err)
	}
	defer rows.Close()
	return scanExits(rows)
}

func (r *FiscalRepositoryPG) ListExitsByStatus(ctx context.Context, status entity.FiscalExitStatus) ([]*entity.FiscalExit, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return nil, tenantErr
	}
	rows, err := r.db.Query(ctx,
		`SELECT id, chave_acesso, numero_nf, serie, data_emissao, data_saida,
		        cnpj_destinatario, razao_social_destinatario, ie_destinatario, uf_destinatario,
		        cfop, natureza_operacao, valor_produtos, valor_frete, valor_seguro, valor_desconto,
		        valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		        sales_order_code, status, protocolo, xml_path, danfe_path, focus_ref,
		        is_active, created_at, updated_at, created_by, base_icms_st, valor_icms_st,
		        source_type, shipment_load_code, shipment_code, fiscal_coupon_number,
		        fiscal_coupon_date, fiscal_coupon_ecf_serial,
		        dest_logradouro, dest_numero, dest_complemento, dest_bairro, dest_municipio,
		        dest_codigo_municipio, dest_cep, dest_email, dest_telefone, customer_code,
		        finalidade, nfe_referenciada, fiscal_entry_id, supplier_code, finalidade_compra, invoice_type_id, informacoes_complementares, tipo_documento, devolucao_venda_id,
		        COALESCE(valor_ibs, 0), COALESCE(valor_cbs, 0)
		 FROM public.fiscal_exits WHERE status = $1 AND enterprise_id=$2 ORDER BY created_at DESC`, status, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("listing fiscal exits by status: %w", err)
	}
	defer rows.Close()
	return scanExits(rows)
}

func (r *FiscalRepositoryPG) UpdateExitStatus(ctx context.Context, id int64, status entity.FiscalExitStatus) (*entity.FiscalExit, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return nil, tenantErr
	}
	var e entity.FiscalExit
	err := r.db.QueryRow(ctx,
		`UPDATE public.fiscal_exits SET status = $1, updated_at = NOW() WHERE id = $2 AND enterprise_id=$3
		 RETURNING id, chave_acesso, numero_nf, serie, data_emissao, data_saida,
		           cnpj_destinatario, razao_social_destinatario, ie_destinatario, uf_destinatario,
		           cfop, natureza_operacao, valor_produtos, valor_frete, valor_seguro, valor_desconto,
		           valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		           sales_order_code, status, protocolo, xml_path, danfe_path, focus_ref,
		           is_active, created_at, updated_at, created_by, base_icms_st, valor_icms_st,
		           source_type, shipment_load_code, shipment_code, fiscal_coupon_number,
		           fiscal_coupon_date, fiscal_coupon_ecf_serial,
		           dest_logradouro, dest_numero, dest_complemento, dest_bairro, dest_municipio,
		           dest_codigo_municipio, dest_cep, dest_email, dest_telefone, customer_code,
		           finalidade, nfe_referenciada, fiscal_entry_id, supplier_code, finalidade_compra, invoice_type_id, informacoes_complementares, tipo_documento, devolucao_venda_id,
		        COALESCE(valor_ibs, 0), COALESCE(valor_cbs, 0)`,
		status, id, enterpriseID,
	).Scan(&e.ID, &e.ChaveAcesso, &e.NumeroNF, &e.Serie, &e.DataEmissao, &e.DataSaida,
		&e.CnpjDestinatario, &e.RazaoSocialDestinatario, &e.IEDestinatario, &e.UFDestinatario,
		&e.Cfop, &e.NaturezaOperacao, &e.ValorProdutos, &e.ValorFrete, &e.ValorSeguro, &e.ValorDesconto,
		&e.ValorIPI, &e.ValorICMS, &e.ValorPIS, &e.ValorCOFINS, &e.ValorTotal,
		&e.SalesOrderCode, &e.Status, &e.Protocolo, &e.XmlPath, &e.DanfePath, &e.FocusRef,
		&e.IsActive, &e.CreatedAt, &e.UpdatedAt, &e.CreatedBy, &e.BaseICMSST, &e.ValorICMSST,
		&e.SourceType, &e.ShipmentLoadCode, &e.ShipmentCode, &e.FiscalCouponNumber,
		&e.FiscalCouponDate, &e.FiscalCouponECFSerial,
		&e.DestLogradouro, &e.DestNumero, &e.DestComplemento, &e.DestBairro, &e.DestMunicipio,
		&e.DestCodigoMunicipio, &e.DestCEP, &e.DestEmail, &e.DestTelefone, &e.CustomerCode,
		&e.Finalidade, &e.NFeReferenciada, &e.FiscalEntryID, &e.SupplierCode, &e.FinalidadeCompra, &e.InvoiceTypeID, &e.InformacoesComplementares, &e.TipoDocumento, &e.DevolucaoVendaID, &e.ValorIBS, &e.ValorCBS)
	if err != nil {
		return nil, fmt.Errorf("updating fiscal exit status: %w", err)
	}
	return &e, nil
}

func (r *FiscalRepositoryPG) UpdateExitNumbering(ctx context.Context, id, numero int64, serie string) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx,
		`UPDATE public.fiscal_exits SET numero_nf = $3, serie = COALESCE(NULLIF($4,''), serie), updated_at = NOW()
		  WHERE id = $1 AND enterprise_id = $2`, id, enterpriseID, numero, strings.TrimSpace(serie))
	if err != nil {
		return fmt.Errorf("gravando o número autorizado da NF-e %d: %w", id, err)
	}
	return nil
}

func (r *FiscalRepositoryPG) UpdateExitAuthorization(ctx context.Context, id int64, chaveAcesso, protocolo, focusRef, xmlPath, danfePath string) (*entity.FiscalExit, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return nil, tenantErr
	}
	var e entity.FiscalExit
	err := r.db.QueryRow(ctx,
		`UPDATE public.fiscal_exits SET
		     chave_acesso = $1, protocolo = $2, focus_ref = $3,
		     xml_path    = NULLIF($5, ''),
		     danfe_path  = NULLIF($6, ''),
		     status = 'AUTHORIZED', updated_at = NOW()
		 WHERE id = $4 AND enterprise_id=$7
		 RETURNING id, chave_acesso, numero_nf, serie, data_emissao, data_saida,
		           cnpj_destinatario, razao_social_destinatario, ie_destinatario, uf_destinatario,
		           cfop, natureza_operacao, valor_produtos, valor_frete, valor_seguro, valor_desconto,
		           valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		           sales_order_code, status, protocolo, xml_path, danfe_path, focus_ref,
		           is_active, created_at, updated_at, created_by, base_icms_st, valor_icms_st,
		           source_type, shipment_load_code, shipment_code, fiscal_coupon_number,
		           fiscal_coupon_date, fiscal_coupon_ecf_serial,
		           dest_logradouro, dest_numero, dest_complemento, dest_bairro, dest_municipio,
		           dest_codigo_municipio, dest_cep, dest_email, dest_telefone, customer_code,
		           finalidade, nfe_referenciada, fiscal_entry_id, supplier_code, finalidade_compra, invoice_type_id, informacoes_complementares, tipo_documento, devolucao_venda_id,
		        COALESCE(valor_ibs, 0), COALESCE(valor_cbs, 0), tipo_nota_ajuste, nota_ajustada_id`,
		chaveAcesso, protocolo, focusRef, id, xmlPath, danfePath, enterpriseID,
	).Scan(&e.ID, &e.ChaveAcesso, &e.NumeroNF, &e.Serie, &e.DataEmissao, &e.DataSaida,
		&e.CnpjDestinatario, &e.RazaoSocialDestinatario, &e.IEDestinatario, &e.UFDestinatario,
		&e.Cfop, &e.NaturezaOperacao, &e.ValorProdutos, &e.ValorFrete, &e.ValorSeguro, &e.ValorDesconto,
		&e.ValorIPI, &e.ValorICMS, &e.ValorPIS, &e.ValorCOFINS, &e.ValorTotal,
		&e.SalesOrderCode, &e.Status, &e.Protocolo, &e.XmlPath, &e.DanfePath, &e.FocusRef,
		&e.IsActive, &e.CreatedAt, &e.UpdatedAt, &e.CreatedBy, &e.BaseICMSST, &e.ValorICMSST,
		&e.SourceType, &e.ShipmentLoadCode, &e.ShipmentCode, &e.FiscalCouponNumber,
		&e.FiscalCouponDate, &e.FiscalCouponECFSerial,
		&e.DestLogradouro, &e.DestNumero, &e.DestComplemento, &e.DestBairro, &e.DestMunicipio,
		&e.DestCodigoMunicipio, &e.DestCEP, &e.DestEmail, &e.DestTelefone, &e.CustomerCode,
		&e.Finalidade, &e.NFeReferenciada, &e.FiscalEntryID, &e.SupplierCode, &e.FinalidadeCompra, &e.InvoiceTypeID, &e.InformacoesComplementares, &e.TipoDocumento, &e.DevolucaoVendaID, &e.ValorIBS, &e.ValorCBS, &e.TipoNotaAjuste, &e.NotaAjustadaID)
	if err != nil {
		return nil, fmt.Errorf("updating fiscal exit authorization: %w", err)
	}
	return &e, nil
}

// tipoOuSaida: o tipo da NF-e (0 entrada, 1 saída); zero-valor = saída.
func tipoOuSaida(t *int) int {
	if t == nil {
		return 1
	}
	return *t
}

func scanExits(rows pgx.Rows) ([]*entity.FiscalExit, error) {
	var result []*entity.FiscalExit
	for rows.Next() {
		var e entity.FiscalExit
		if err := rows.Scan(
			&e.ID, &e.ChaveAcesso, &e.NumeroNF, &e.Serie, &e.DataEmissao, &e.DataSaida,
			&e.CnpjDestinatario, &e.RazaoSocialDestinatario, &e.IEDestinatario, &e.UFDestinatario,
			&e.Cfop, &e.NaturezaOperacao, &e.ValorProdutos, &e.ValorFrete, &e.ValorSeguro, &e.ValorDesconto,
			&e.ValorIPI, &e.ValorICMS, &e.ValorPIS, &e.ValorCOFINS, &e.ValorTotal,
			&e.SalesOrderCode, &e.Status, &e.Protocolo, &e.XmlPath, &e.DanfePath, &e.FocusRef,
			&e.IsActive, &e.CreatedAt, &e.UpdatedAt, &e.CreatedBy, &e.BaseICMSST, &e.ValorICMSST,
			&e.SourceType, &e.ShipmentLoadCode, &e.ShipmentCode, &e.FiscalCouponNumber,
			&e.FiscalCouponDate, &e.FiscalCouponECFSerial,
			&e.DestLogradouro, &e.DestNumero, &e.DestComplemento, &e.DestBairro, &e.DestMunicipio,
			&e.DestCodigoMunicipio, &e.DestCEP, &e.DestEmail, &e.DestTelefone, &e.CustomerCode,
			&e.Finalidade, &e.NFeReferenciada, &e.FiscalEntryID, &e.SupplierCode, &e.FinalidadeCompra, &e.InvoiceTypeID, &e.InformacoesComplementares,
			&e.TipoDocumento, &e.DevolucaoVendaID, &e.ValorIBS, &e.ValorCBS,
		); err != nil {
			return nil, fmt.Errorf("scanning fiscal exit: %w", err)
		}
		result = append(result, &e)
	}
	return result, rows.Err()
}

func scanExitItems(rows pgx.Rows) ([]*entity.FiscalExitItem, error) {
	var result []*entity.FiscalExitItem
	for rows.Next() {
		var it entity.FiscalExitItem
		var cstEnv, classEnv, origemEnv *string
		var env entity.ReformaEnviada
		if err := rows.Scan(
			&it.ID, &it.FiscalExitID, &it.Sequence, &it.ItemCode, &it.Ncm, &it.Cfop, &it.Quantity, &it.UnitPrice, &it.TotalPrice,
			&it.BaseICMS, &it.AliqICMS, &it.ValorICMS, &it.ValorICMSDiferido,
			&it.BaseIPI, &it.AliqIPI, &it.ValorIPI, &it.AliqPIS, &it.ValorPIS, &it.AliqCOFINS, &it.ValorCOFINS,
			&it.CstICMS, &it.CstIPI, &it.CstPIS, &it.CstCOFINS, &it.OrigemMercadoria, &it.Description,
			&it.BaseICMSST, &it.AliqICMSST, &it.ValorICMSST, &it.MVA,
			&it.UnidadeComercial, &it.CodigoProduto, &it.CreatedAt, &it.SalesOrderItemCode, &it.FiscalEntryItemID,
			&it.CodigoBeneficioFiscal, &it.ClassTribIBSCBS, &cstEnv, &classEnv, &origemEnv,
			&env.Base, &env.IBSUF, &env.IBSMun, &env.CBS, &env.AliqEfetivaCBS,
			&it.RegraICMSIPIID,
			&it.ICMSReducaoBasePct, &it.ICMSDiferimentoPct, &it.AliqCreditoSimples, &it.ValorCreditoSimples,
			&it.ICMSUFDestBase, &it.ICMSUFDestAliqInterna, &it.ICMSAliqInterestadual, &it.ICMSUFDestValor,
			&it.FCPUFDestPct, &it.FCPUFDestValor, &it.ICMSSTReducaoBasePct,
			&it.FiscalExitItemOrigemID, &it.Mask, &it.Lot, &it.Address,
			&it.ICMSValorDesonerado, &it.ICMSMotivoDesoneracao, &it.IPIEnquadramento,
		); err != nil {
			return nil, fmt.Errorf("scanning fiscal exit item: %w", err)
		}
		if cstEnv != nil {
			env.CST, env.ClassTrib = strings.TrimSpace(*cstEnv), strings.TrimSpace(derefOr(classEnv))
			env.Origem = derefOr(origemEnv)
			it.ReformaEnviada = &env
		}
		if it.ClassTribIBSCBS != nil {
			v := strings.TrimSpace(*it.ClassTribIBSCBS)
			it.ClassTribIBSCBS = &v
		}
		result = append(result, &it)
	}
	return result, rows.Err()
}

// ---------- Fiscal Config ----------

func (r *FiscalRepositoryPG) GetFiscalConfig(ctx context.Context) (*entity.FiscalConfig, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var cfg entity.FiscalConfig
	err = r.db.QueryRow(ctx,
		`SELECT id, enterprise_id, cnpj_empresa, razao_social, COALESCE(trade_name,''), COALESCE(email,''), ie_empresa, regime_tributario, uf_empresa,
		        icms_interno_aliquota, icms_diferimento_percentual,
		        focus_nfe_token, focus_nfe_ambiente, juros_mes, multa_atraso,
		        vencimento_icms_dia, vencimento_ipi_dia, vencimento_pis_cofins_dia,
		        COALESCE(logradouro,''), COALESCE(numero,''), complemento,
		        COALESCE(bairro,''), COALESCE(municipio,''), COALESCE(codigo_municipio,''),
		        COALESCE(cep,''), telefone,
		        logo, logo_mime, brand_color,
		        created_at, updated_at, updated_by,
		        exigir_regra_icms_ipi, aliquota_credito_simples, cbenef_diferimento, obs_retorno_industrializacao, cbenef_suspensao,
		        inscricao_municipal, obs_retorno_sem_servico, nfse_padrao
		 FROM public.fiscal_configs WHERE enterprise_id=$1`, enterpriseID,
	).Scan(&cfg.ID, &cfg.EnterpriseID, &cfg.CnpjEmpresa, &cfg.RazaoSocial, &cfg.TradeName, &cfg.Email, &cfg.IEEmpresa, &cfg.RegimeTributario, &cfg.UFEmpresa,
		&cfg.IcmsInternoAliquota, &cfg.IcmsDiferimentoPercentual,
		&cfg.FocusNfeToken, &cfg.FocusNfeAmbiente, &cfg.JurosMes, &cfg.MultaAtraso,
		&cfg.VencimentoIcmsDia, &cfg.VencimentoIPIDia, &cfg.VencimentoPisCofinsDia,
		&cfg.Logradouro, &cfg.Numero, &cfg.Complemento,
		&cfg.Bairro, &cfg.Municipio, &cfg.CodigoMunicipio,
		&cfg.CEP, &cfg.Telefone,
		&cfg.Logo, &cfg.LogoMime, &cfg.BrandColor,
		&cfg.CreatedAt, &cfg.UpdatedAt, &cfg.UpdatedBy,
		&cfg.ExigirRegraICMSIPI, &cfg.AliquotaCreditoSimples, &cfg.CBenefDiferimento, &cfg.ObsRetornoIndustrializacao, &cfg.CBenefSuspensao,
		&cfg.InscricaoMunicipal, &cfg.ObsRetornoSemServico, &cfg.NFSePadrao)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError("parametrização fiscal não encontrada")
		}
		return nil, fmt.Errorf("getting fiscal config: %w", err)
	}
	return &cfg, nil
}

func (r *FiscalRepositoryPG) UpdateFiscalConfig(ctx context.Context, cfg *entity.FiscalConfig) (*entity.FiscalConfig, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	cfg.EnterpriseID = enterpriseID
	err = r.db.QueryRow(ctx,
		`INSERT INTO public.fiscal_configs
		     (enterprise_id, cnpj_empresa, razao_social, trade_name, email, ie_empresa, regime_tributario, uf_empresa,
		      icms_interno_aliquota, icms_diferimento_percentual,
		      focus_nfe_token, focus_nfe_ambiente, juros_mes, multa_atraso,
		      vencimento_icms_dia, vencimento_ipi_dia, vencimento_pis_cofins_dia,
		      logradouro, numero, complemento, bairro, municipio, codigo_municipio, cep, telefone,
		      updated_at, updated_by, exigir_regra_icms_ipi, aliquota_credito_simples, cbenef_diferimento, obs_retorno_industrializacao, cbenef_suspensao, obs_retorno_sem_servico, nfse_padrao)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF(BTRIM($11),''),$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,NOW(),$26,$27,$28,NULLIF(UPPER(BTRIM($29)),''),NULLIF(BTRIM($30),''),NULLIF(UPPER(BTRIM($31)),''),NULLIF(BTRIM($32),''),COALESCE(NULLIF($33,''),'NACIONAL'))
		 ON CONFLICT (enterprise_id) DO UPDATE SET
		     cnpj_empresa = EXCLUDED.cnpj_empresa, razao_social = EXCLUDED.razao_social,
		     trade_name = EXCLUDED.trade_name, email = EXCLUDED.email,
		     ie_empresa = EXCLUDED.ie_empresa, regime_tributario = EXCLUDED.regime_tributario,
		     uf_empresa = EXCLUDED.uf_empresa,
		     icms_interno_aliquota = EXCLUDED.icms_interno_aliquota,
		     icms_diferimento_percentual = EXCLUDED.icms_diferimento_percentual,
		     focus_nfe_token = COALESCE(NULLIF(BTRIM(EXCLUDED.focus_nfe_token),''), fiscal_configs.focus_nfe_token),
		     focus_nfe_ambiente = EXCLUDED.focus_nfe_ambiente,
		     juros_mes = EXCLUDED.juros_mes, multa_atraso = EXCLUDED.multa_atraso,
		     vencimento_icms_dia = EXCLUDED.vencimento_icms_dia,
		     vencimento_ipi_dia = EXCLUDED.vencimento_ipi_dia,
		     vencimento_pis_cofins_dia = EXCLUDED.vencimento_pis_cofins_dia,
		     logradouro = EXCLUDED.logradouro, numero = EXCLUDED.numero,
		     complemento = EXCLUDED.complemento, bairro = EXCLUDED.bairro,
		     municipio = EXCLUDED.municipio, codigo_municipio = EXCLUDED.codigo_municipio,
		     cep = EXCLUDED.cep, telefone = EXCLUDED.telefone,
		     exigir_regra_icms_ipi = EXCLUDED.exigir_regra_icms_ipi,
		     aliquota_credito_simples = EXCLUDED.aliquota_credito_simples,
		     cbenef_diferimento = EXCLUDED.cbenef_diferimento,
		     obs_retorno_industrializacao = EXCLUDED.obs_retorno_industrializacao,
		     cbenef_suspensao = EXCLUDED.cbenef_suspensao,
		     obs_retorno_sem_servico = EXCLUDED.obs_retorno_sem_servico,
		     nfse_padrao = EXCLUDED.nfse_padrao,
		     updated_at = NOW(), updated_by = EXCLUDED.updated_by
		 RETURNING id, enterprise_id, cnpj_empresa, razao_social, COALESCE(trade_name,''), COALESCE(email,''), ie_empresa, regime_tributario, uf_empresa,
		           icms_interno_aliquota, icms_diferimento_percentual,
		           focus_nfe_token, focus_nfe_ambiente, juros_mes, multa_atraso,
		           vencimento_icms_dia, vencimento_ipi_dia, vencimento_pis_cofins_dia,
		           COALESCE(logradouro,''), COALESCE(numero,''), complemento,
		           COALESCE(bairro,''), COALESCE(municipio,''), COALESCE(codigo_municipio,''),
		           COALESCE(cep,''), telefone,
		           created_at, updated_at, updated_by,
		           exigir_regra_icms_ipi, aliquota_credito_simples, cbenef_diferimento, obs_retorno_industrializacao, cbenef_suspensao, obs_retorno_sem_servico, nfse_padrao`,
		cfg.EnterpriseID, cfg.CnpjEmpresa, cfg.RazaoSocial, cfg.TradeName, cfg.Email, cfg.IEEmpresa, cfg.RegimeTributario, cfg.UFEmpresa,
		cfg.IcmsInternoAliquota, cfg.IcmsDiferimentoPercentual,
		cfg.FocusNfeToken, cfg.FocusNfeAmbiente, cfg.JurosMes, cfg.MultaAtraso,
		cfg.VencimentoIcmsDia, cfg.VencimentoIPIDia, cfg.VencimentoPisCofinsDia,
		cfg.Logradouro, cfg.Numero, cfg.Complemento, cfg.Bairro,
		cfg.Municipio, cfg.CodigoMunicipio, cfg.CEP, cfg.Telefone,
		cfg.UpdatedBy, cfg.ExigirRegraICMSIPI, cfg.AliquotaCreditoSimples, cfg.CBenefDiferimento, cfg.ObsRetornoIndustrializacao, cfg.CBenefSuspensao, cfg.ObsRetornoSemServico, cfg.NFSePadrao,
	).Scan(&cfg.ID, &cfg.EnterpriseID, &cfg.CnpjEmpresa, &cfg.RazaoSocial, &cfg.TradeName, &cfg.Email, &cfg.IEEmpresa, &cfg.RegimeTributario, &cfg.UFEmpresa,
		&cfg.IcmsInternoAliquota, &cfg.IcmsDiferimentoPercentual,
		&cfg.FocusNfeToken, &cfg.FocusNfeAmbiente, &cfg.JurosMes, &cfg.MultaAtraso,
		&cfg.VencimentoIcmsDia, &cfg.VencimentoIPIDia, &cfg.VencimentoPisCofinsDia,
		&cfg.Logradouro, &cfg.Numero, &cfg.Complemento, &cfg.Bairro,
		&cfg.Municipio, &cfg.CodigoMunicipio, &cfg.CEP, &cfg.Telefone,
		&cfg.CreatedAt, &cfg.UpdatedAt, &cfg.UpdatedBy,
		&cfg.ExigirRegraICMSIPI, &cfg.AliquotaCreditoSimples, &cfg.CBenefDiferimento, &cfg.ObsRetornoIndustrializacao, &cfg.CBenefSuspensao, &cfg.ObsRetornoSemServico, &cfg.NFSePadrao)
	if err != nil {
		return nil, fmt.Errorf("upserting fiscal config: %w", err)
	}
	return cfg, nil
}

// SetBranding stores (or clears) the company logo and/or brand colour on the
// fiscal config of the authenticated tenant. Nil/empty arguments leave the corresponding column
// untouched, so callers can update the logo and the colour independently.
func (r *FiscalRepositoryPG) SetBranding(ctx context.Context, logo []byte, logoMime, brandColor string, by uuid.UUID) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx,
		`INSERT INTO public.fiscal_configs (enterprise_id, cnpj_empresa, razao_social, updated_by)
		 VALUES ($1, '00000000000000', 'Empresa', $2)
		 ON CONFLICT (enterprise_id) DO NOTHING`, enterpriseID, by)
	if err != nil {
		return fmt.Errorf("ensuring fiscal config row: %w", err)
	}

	_, err = r.db.Exec(ctx,
		`UPDATE public.fiscal_configs SET
		     logo        = COALESCE($1, logo),
		     logo_mime   = COALESCE($2, logo_mime),
		     brand_color = COALESCE($3, brand_color),
		     updated_at  = NOW(),
		     updated_by  = $4
		 WHERE enterprise_id = $5`,
		nullBytes(logo), nullStr(logoMime), nullStr(brandColor), by, enterpriseID)
	if err != nil {
		return fmt.Errorf("setting branding: %w", err)
	}
	return nil
}

func nullBytes(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	return b
}

func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ---------- NCM Tax Table ----------

func (r *FiscalRepositoryPG) GetNcmTax(ctx context.Context, ncm string) (*entity.NcmTaxTable, error) {
	var n entity.NcmTaxTable
	err := r.db.QueryRow(ctx,
		`SELECT id, ncm, aliq_ipi, aliq_pis, aliq_cofins, cst_pis, cst_cofins, cst_ipi, description, ipi_mantido_zfm, is_active, created_at
		 FROM public.ncm_tax_table WHERE ncm = $1`, ncm,
	).Scan(&n.ID, &n.Ncm, &n.AliqIPI, &n.AliqPis, &n.AliqCofins, &n.CstPis, &n.CstCofins, &n.CstIPI, &n.Description, &n.IPIMantidoZFM, &n.IsActive, &n.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("tributação do NCM %s não cadastrada", ncm))
		}
		return nil, fmt.Errorf("getting NCM tax: %w", err)
	}
	return &n, nil
}

func (r *FiscalRepositoryPG) ListNcmTaxes(ctx context.Context) ([]*entity.NcmTaxTable, error) {
	rows, err := r.db.Query(ctx,
		`SELECT id, ncm, aliq_ipi, aliq_pis, aliq_cofins, cst_pis, cst_cofins, cst_ipi, description, ipi_mantido_zfm, is_active, created_at
		 FROM public.ncm_tax_table ORDER BY ncm`)
	if err != nil {
		return nil, fmt.Errorf("listing NCM taxes: %w", err)
	}
	defer rows.Close()

	var result []*entity.NcmTaxTable
	for rows.Next() {
		var n entity.NcmTaxTable
		if err := rows.Scan(&n.ID, &n.Ncm, &n.AliqIPI, &n.AliqPis, &n.AliqCofins, &n.CstPis, &n.CstCofins, &n.CstIPI, &n.Description, &n.IPIMantidoZFM, &n.IsActive, &n.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning NCM tax: %w", err)
		}
		result = append(result, &n)
	}
	return result, rows.Err()
}

// ---------- Tax Scenarios ----------

func (r *FiscalRepositoryPG) ListTaxScenarios(ctx context.Context) ([]*entity.TaxScenario, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT id, scenario_name, destination_uf, destination_type, aliq_icms, dif_icms_pct,
		        cst_icms, calc_difal, aliq_fcp, is_active, created_at, updated_at
		 FROM public.tax_scenarios WHERE enterprise_id = $1 ORDER BY id`, empresa)
	if err != nil {
		return nil, fmt.Errorf("listing tax scenarios: %w", err)
	}
	defer rows.Close()

	var result []*entity.TaxScenario
	for rows.Next() {
		var s entity.TaxScenario
		if err := rows.Scan(&s.ID, &s.ScenarioName, &s.DestinationUF, &s.DestinationType,
			&s.AliqICMS, &s.DifICMSPct, &s.CstICMS, &s.CalcDifal, &s.AliqFCP,
			&s.IsActive, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning tax scenario: %w", err)
		}
		result = append(result, &s)
	}
	return result, rows.Err()
}

// ---------- ICMS Tables ----------

func (r *FiscalRepositoryPG) GetICMSInterstate(ctx context.Context, originUF, destUF string) (*decimal.Decimal, error) {
	var aliq decimal.Decimal
	err := r.db.QueryRow(ctx,
		`SELECT aliq_icms FROM public.icms_interstate WHERE origin_uf = $1 AND destination_uf = $2 AND is_active = TRUE`,
		originUF, destUF,
	).Scan(&aliq)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("ICMS interestadual não cadastrado de %s para %s", originUF, destUF))
		}
		return nil, fmt.Errorf("getting ICMS interstate: %w", err)
	}
	return &aliq, nil
}

// icmsInternoNaData: a alíquota interna de cada UF na data — a última da
// agenda já vigente nessa data e, sem nenhuma, a de icms_internal.
const icmsInternoNaData = `
	SELECT i.uf, COALESCE(a.aliq_icms, i.aliq_icms), COALESCE(f.aliq_fcp, i.aliq_fcp)
	  FROM public.icms_internal i
	  LEFT JOIN LATERAL (SELECT g.aliq_icms FROM public.icms_internal_agenda g
	                      WHERE g.uf = i.uf AND g.vigente_desde <= $1::date
	                      ORDER BY g.vigente_desde DESC LIMIT 1) a ON TRUE
	  LEFT JOIN LATERAL (SELECT g.aliq_fcp FROM public.icms_internal_agenda g
	                      WHERE g.uf = i.uf AND g.vigente_desde <= $1::date AND g.aliq_fcp IS NOT NULL
	                      ORDER BY g.vigente_desde DESC LIMIT 1) f ON TRUE
	 WHERE i.is_active = TRUE`

func (r *FiscalRepositoryPG) GetICMSInternal(ctx context.Context, uf string, em time.Time) (*decimal.Decimal, *decimal.Decimal, error) {
	var aliqICMS, aliqFCP decimal.Decimal
	err := r.db.QueryRow(ctx,
		`SELECT aliq_icms, aliq_fcp FROM (`+icmsInternoNaData+`) x(uf, aliq_icms, aliq_fcp) WHERE uf = $2`, diaDaNota(em), uf,
	).Scan(&aliqICMS, &aliqFCP)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil, errorsuc.NewNotFoundError(fmt.Sprintf("ICMS interno não cadastrado para a UF %s", uf))
		}
		return nil, nil, fmt.Errorf("getting ICMS internal: %w", err)
	}
	return &aliqICMS, &aliqFCP, nil
}

func (r *FiscalRepositoryPG) ListICMSInterstate(ctx context.Context) (map[string]decimal.Decimal, error) {
	rows, err := r.db.Query(ctx,
		`SELECT origin_uf, destination_uf, aliq_icms FROM public.icms_interstate WHERE is_active = TRUE`)
	if err != nil {
		return nil, fmt.Errorf("listing ICMS interstate: %w", err)
	}
	defer rows.Close()

	result := make(map[string]decimal.Decimal)
	for rows.Next() {
		var origin, dest string
		var aliq decimal.Decimal
		if err := rows.Scan(&origin, &dest, &aliq); err != nil {
			return nil, fmt.Errorf("scanning ICMS interstate: %w", err)
		}
		result[origin+dest] = aliq
	}
	return result, rows.Err()
}

func (r *FiscalRepositoryPG) ListICMSInternal(ctx context.Context, em time.Time) (map[string]struct{ ICMS, FCP decimal.Decimal }, error) {
	rows, err := r.db.Query(ctx, icmsInternoNaData, diaDaNota(em))
	if err != nil {
		return nil, fmt.Errorf("listing ICMS internal: %w", err)
	}
	defer rows.Close()

	result := make(map[string]struct{ ICMS, FCP decimal.Decimal })
	for rows.Next() {
		var uf string
		var icms, fcp decimal.Decimal
		if err := rows.Scan(&uf, &icms, &fcp); err != nil {
			return nil, fmt.Errorf("scanning ICMS internal: %w", err)
		}
		result[uf] = struct{ ICMS, FCP decimal.Decimal }{ICMS: icms, FCP: fcp}
	}
	return result, rows.Err()
}

// ---------- Cancel with motivo ----------

func (r *FiscalRepositoryPG) CancelExitWithMotivo(ctx context.Context, id int64, motivo string, userID uuid.UUID) (*entity.FiscalExit, error) {
	enterpriseID, tenantErr := tenant.ID(ctx)
	if tenantErr != nil {
		return nil, tenantErr
	}
	var e entity.FiscalExit
	err := r.db.QueryRow(ctx,
		`UPDATE public.fiscal_exits SET
		     status = 'CANCELLED',
		     motivo_cancelamento = $1,
		     data_cancelamento = NOW(),
		     cancelado_por = $2,
		     updated_at = NOW()
		 WHERE id = $3 AND enterprise_id=$4
		 RETURNING id, chave_acesso, numero_nf, serie, data_emissao, data_saida,
		           cnpj_destinatario, razao_social_destinatario, ie_destinatario, uf_destinatario,
		           cfop, natureza_operacao, valor_produtos, valor_frete, valor_seguro, valor_desconto,
		           valor_ipi, valor_icms, valor_pis, valor_cofins, valor_total,
		           sales_order_code, status, protocolo, xml_path, danfe_path, focus_ref,
		           is_active, created_at, updated_at, created_by, base_icms_st, valor_icms_st,
		           source_type, shipment_load_code, shipment_code, fiscal_coupon_number,
		           fiscal_coupon_date, fiscal_coupon_ecf_serial,
		           dest_logradouro, dest_numero, dest_complemento, dest_bairro, dest_municipio,
		           dest_codigo_municipio, dest_cep, dest_email, dest_telefone, customer_code,
		           finalidade, nfe_referenciada, fiscal_entry_id, supplier_code, finalidade_compra, invoice_type_id, informacoes_complementares, tipo_documento, devolucao_venda_id,
		        COALESCE(valor_ibs, 0), COALESCE(valor_cbs, 0)`,
		motivo, userID, id, enterpriseID,
	).Scan(&e.ID, &e.ChaveAcesso, &e.NumeroNF, &e.Serie, &e.DataEmissao, &e.DataSaida,
		&e.CnpjDestinatario, &e.RazaoSocialDestinatario, &e.IEDestinatario, &e.UFDestinatario,
		&e.Cfop, &e.NaturezaOperacao, &e.ValorProdutos, &e.ValorFrete, &e.ValorSeguro, &e.ValorDesconto,
		&e.ValorIPI, &e.ValorICMS, &e.ValorPIS, &e.ValorCOFINS, &e.ValorTotal,
		&e.SalesOrderCode, &e.Status, &e.Protocolo, &e.XmlPath, &e.DanfePath, &e.FocusRef,
		&e.IsActive, &e.CreatedAt, &e.UpdatedAt, &e.CreatedBy, &e.BaseICMSST, &e.ValorICMSST,
		&e.SourceType, &e.ShipmentLoadCode, &e.ShipmentCode, &e.FiscalCouponNumber,
		&e.FiscalCouponDate, &e.FiscalCouponECFSerial,
		&e.DestLogradouro, &e.DestNumero, &e.DestComplemento, &e.DestBairro, &e.DestMunicipio,
		&e.DestCodigoMunicipio, &e.DestCEP, &e.DestEmail, &e.DestTelefone, &e.CustomerCode,
		&e.Finalidade, &e.NFeReferenciada, &e.FiscalEntryID, &e.SupplierCode, &e.FinalidadeCompra, &e.InvoiceTypeID, &e.InformacoesComplementares, &e.TipoDocumento, &e.DevolucaoVendaID, &e.ValorIBS, &e.ValorCBS)
	if err != nil {
		return nil, fmt.Errorf("cancelling fiscal exit with motivo: %w", err)
	}
	return &e, nil
}

// ---------- Focus NF-e Logs ----------

func (r *FiscalRepositoryPG) SaveFocusLog(ctx context.Context, fiscalExitID int64, endpoint, method, reqBody, respBody string, statusCode, durationMs int) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO public.focus_nfe_logs (fiscal_exit_id, endpoint, method, request_body, response_body, status_code, duration_ms)
		 VALUES (NULLIF($1, 0),$2,$3,$4,$5,$6,$7)`,
		fiscalExitID, endpoint, method, reqBody, respBody, statusCode, durationMs)
	return err
}

// ReservarTransmissaoCTe grava a referência e põe o CT-e em PROCESSANDO ANTES
// de chamar a Focus: com ela a próxima tentativa consulta em vez de emitir
// outro CT-e (QA-070). Só substitui a referência anterior (refAnterior, que a
// Focus disse não conhecer) se ela tiver mais de 2 minutos.
func (r *FiscalRepositoryPG) ReservarTransmissaoCTe(ctx context.Context, id int64, ref string, refAnterior *string) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx,
		`UPDATE public.fiscal_cte SET status = 'PROCESSANDO', focus_ref = $1, updated_at = NOW()
		  WHERE id = $2 AND enterprise_id = $3
		    AND (status NOT IN ('AUTORIZADO','PROCESSANDO','CANCELADO')
		         OR (status = 'PROCESSANDO' AND focus_ref = $4 AND updated_at < NOW() - interval '2 minutes'))`,
		ref, id, empresa, refAnterior)
	if err != nil {
		return fmt.Errorf("reservando a transmissão do CT-e: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewConflictError("este CT-e já está sendo transmitido à SEFAZ; aguarde e tente de novo para consultar")
	}
	return nil
}

// ---------- Carta de Correção ----------

func (r *FiscalRepositoryPG) SaveCartaCorrecao(ctx context.Context, fiscalExitID int64, texto, focusRef string, userID uuid.UUID) (int, error) {
	var seq int
	err := r.db.QueryRow(ctx,
		`SELECT COALESCE(MAX(numero_seq), 0) + 1 FROM public.carta_correcao WHERE fiscal_exit_id = $1`,
		fiscalExitID).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("getting CC-e sequence: %w", err)
	}
	_, err = r.db.Exec(ctx,
		`INSERT INTO public.carta_correcao (fiscal_exit_id, numero_seq, texto_correcao, focus_ref, status, created_by)
		 VALUES ($1,$2,$3,$4,'ENVIADA',$5)`,
		fiscalExitID, seq, texto, focusRef, userID)
	if err != nil {
		return 0, fmt.Errorf("saving carta correcao: %w", err)
	}
	return seq, nil
}

// ListCartasCorrecao: as cartas são da nota, e a nota tem de ser da empresa.
func (r *FiscalRepositoryPG) ListCartasCorrecao(ctx context.Context, fiscalExitID int64) ([]*entity.CartaCorrecao, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT id, fiscal_exit_id, numero_seq, texto_correcao, focus_ref, status, protocolo, chave_evento, created_at, created_by
		 FROM public.carta_correcao
		 WHERE fiscal_exit_id = $1
		   AND EXISTS (SELECT 1 FROM public.fiscal_exits fe WHERE fe.id = $1 AND fe.enterprise_id = $2)
		 ORDER BY numero_seq`, fiscalExitID, empresa)
	if err != nil {
		return nil, fmt.Errorf("listing cartas correcao: %w", err)
	}
	defer rows.Close()
	var result []*entity.CartaCorrecao
	for rows.Next() {
		var c entity.CartaCorrecao
		if err := rows.Scan(&c.ID, &c.FiscalExitID, &c.NumeroSeq, &c.TextoCorrecao,
			&c.FocusRef, &c.Status, &c.Protocolo, &c.ChaveEvento, &c.CreatedAt, &c.CreatedBy); err != nil {
			return nil, fmt.Errorf("scanning carta correcao: %w", err)
		}
		result = append(result, &c)
	}
	return result, rows.Err()
}

// ---------- CT-e ----------

func (r *FiscalRepositoryPG) CreateCTe(ctx context.Context, c *entity.FiscalCTe) (*entity.FiscalCTe, error) {
	// fiscal_cte não tinha empresa (migração 380): todas viam os CT-e de todas.
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	err = r.db.QueryRow(ctx,
		`INSERT INTO public.fiscal_cte
		     (chave_acesso, numero_cte, serie, data_emissao, data_entrada,
		      cnpj_emitente, razao_social_emitente, ie_emitente, uf_emitente,
		      cfop, valor_frete, valor_seguro, valor_outros, valor_total,
		      valor_icms, base_icms, aliq_icms, cst_icms, tipo_rateio,
		      fiscal_entry_id, status, xml_path, notes, created_by, emission_data, enterprise_id)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26)
		 RETURNING id, is_active, created_at, updated_at`,
		c.ChaveAcesso, c.NumeroCTe, c.Serie, c.DataEmissao, c.DataEntrada,
		c.CnpjEmitente, c.RazaoSocialEmitente, c.IEEmitente, c.UFEmitente,
		c.Cfop, c.ValorFrete, c.ValorSeguro, c.ValorOutros, c.ValorTotal,
		c.ValorICMS, c.BaseICMS, c.AliqICMS, c.CstICMS, c.TipoRateio,
		c.FiscalEntryID, c.Status, c.XmlPath, c.Notes, c.CreatedBy, c.EmissionData, empresa,
	).Scan(&c.ID, &c.IsActive, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("creating CT-e: %w", err)
	}
	return c, nil
}

func (r *FiscalRepositoryPG) GetCTeByID(ctx context.Context, id int64) (*entity.FiscalCTe, error) {
	var c entity.FiscalCTe
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	err = r.db.QueryRow(ctx,
		`SELECT id, chave_acesso, numero_cte, serie, data_emissao, data_entrada,
		        cnpj_emitente, razao_social_emitente, ie_emitente, uf_emitente,
		        cfop, valor_frete, valor_seguro, valor_outros, valor_total,
		        valor_icms, base_icms, aliq_icms, cst_icms, tipo_rateio,
		        fiscal_entry_id, status, xml_path, notes, is_active, created_at, updated_at, created_by,
		        focus_ref, protocolo, emission_data, valor_ibs, valor_cbs
		 FROM public.fiscal_cte WHERE id = $1 AND enterprise_id = $2`, id, empresa,
	).Scan(&c.ID, &c.ChaveAcesso, &c.NumeroCTe, &c.Serie, &c.DataEmissao, &c.DataEntrada,
		&c.CnpjEmitente, &c.RazaoSocialEmitente, &c.IEEmitente, &c.UFEmitente,
		&c.Cfop, &c.ValorFrete, &c.ValorSeguro, &c.ValorOutros, &c.ValorTotal,
		&c.ValorICMS, &c.BaseICMS, &c.AliqICMS, &c.CstICMS, &c.TipoRateio,
		&c.FiscalEntryID, &c.Status, &c.XmlPath, &c.Notes, &c.IsActive, &c.CreatedAt, &c.UpdatedAt, &c.CreatedBy,
		&c.FocusRef, &c.Protocolo, &c.EmissionData, &c.ValorIBS, &c.ValorCBS)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("CT-e %d não encontrado", id))
		}
		return nil, fmt.Errorf("getting CT-e: %w", err)
	}
	return &c, nil
}

func (r *FiscalRepositoryPG) ListCTe(ctx context.Context) ([]*entity.FiscalCTe, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT id, chave_acesso, numero_cte, serie, data_emissao, data_entrada,
		        cnpj_emitente, razao_social_emitente, ie_emitente, uf_emitente,
		        cfop, valor_frete, valor_seguro, valor_outros, valor_total,
		        valor_icms, base_icms, aliq_icms, cst_icms, tipo_rateio,
		        fiscal_entry_id, status, xml_path, notes, is_active, created_at, updated_at, created_by,
		        focus_ref, protocolo, emission_data, valor_ibs, valor_cbs
		 FROM public.fiscal_cte WHERE is_active = true AND enterprise_id = $1 ORDER BY data_emissao DESC`, empresa)
	if err != nil {
		return nil, fmt.Errorf("listing CT-e: %w", err)
	}
	defer rows.Close()
	var result []*entity.FiscalCTe
	for rows.Next() {
		var c entity.FiscalCTe
		if err := rows.Scan(&c.ID, &c.ChaveAcesso, &c.NumeroCTe, &c.Serie, &c.DataEmissao, &c.DataEntrada,
			&c.CnpjEmitente, &c.RazaoSocialEmitente, &c.IEEmitente, &c.UFEmitente,
			&c.Cfop, &c.ValorFrete, &c.ValorSeguro, &c.ValorOutros, &c.ValorTotal,
			&c.ValorICMS, &c.BaseICMS, &c.AliqICMS, &c.CstICMS, &c.TipoRateio,
			&c.FiscalEntryID, &c.Status, &c.XmlPath, &c.Notes, &c.IsActive, &c.CreatedAt, &c.UpdatedAt, &c.CreatedBy,
			&c.FocusRef, &c.Protocolo, &c.EmissionData, &c.ValorIBS, &c.ValorCBS); err != nil {
			return nil, fmt.Errorf("scanning CT-e: %w", err)
		}
		result = append(result, &c)
	}
	return result, rows.Err()
}

func (r *FiscalRepositoryPG) UpdateCTeStatus(ctx context.Context, id int64, status string) (*entity.FiscalCTe, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	_, err = r.db.Exec(ctx,
		`UPDATE public.fiscal_cte SET status = $1, updated_at = NOW() WHERE id = $2 AND enterprise_id = $3`, status, id, empresa)
	if err != nil {
		return nil, fmt.Errorf("updating CT-e status: %w", err)
	}
	return r.GetCTeByID(ctx, id)
}

// GravarIBSCBSDoCTe grava o IBS/CBS calculado antes da transmissão (débito da
// apuração de 2027 em diante).
func (r *FiscalRepositoryPG) GravarIBSCBSDoCTe(ctx context.Context, id int64, ibs, cbs decimal.Decimal) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx,
		`UPDATE public.fiscal_cte SET valor_ibs = $1, valor_cbs = $2, updated_at = NOW() WHERE id = $3 AND enterprise_id = $4`,
		ibs.Round(2), cbs.Round(2), id, empresa)
	if err != nil {
		return fmt.Errorf("gravando o IBS/CBS do CT-e: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("CT-e %d não encontrado", id))
	}
	return nil
}

func (r *FiscalRepositoryPG) UpdateCTeAuthorization(ctx context.Context, id int64, chaveAcesso, protocolo, focusRef string) (*entity.FiscalCTe, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	_, err = r.db.Exec(ctx,
		`UPDATE public.fiscal_cte SET chave_acesso = $1, protocolo = $2, focus_ref = $3,
		     status = 'AUTORIZADO', updated_at = NOW() WHERE id = $4 AND enterprise_id = $5`,
		chaveAcesso, protocolo, focusRef, id, empresa)
	if err != nil {
		return nil, fmt.Errorf("updating CT-e authorization: %w", err)
	}
	return r.GetCTeByID(ctx, id)
}

// ---------- NCM Tax Table write operations ----------

func (r *FiscalRepositoryPG) UpsertNcmTax(ctx context.Context, n *entity.NcmTaxTable) (*entity.NcmTaxTable, error) {
	err := r.db.QueryRow(ctx,
		`INSERT INTO public.ncm_tax_table (ncm, aliq_ipi, aliq_pis, aliq_cofins, cst_pis, cst_cofins, cst_ipi, description, ipi_mantido_zfm, is_active)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true)
		 ON CONFLICT (ncm) DO UPDATE SET
		     aliq_ipi    = EXCLUDED.aliq_ipi,
		     aliq_pis    = EXCLUDED.aliq_pis,
		     aliq_cofins = EXCLUDED.aliq_cofins,
		     cst_pis     = EXCLUDED.cst_pis,
		     cst_cofins  = EXCLUDED.cst_cofins,
		     cst_ipi     = EXCLUDED.cst_ipi,
		     description = EXCLUDED.description,
		     ipi_mantido_zfm = EXCLUDED.ipi_mantido_zfm,
		     is_active   = true
		 RETURNING id, ncm, aliq_ipi, aliq_pis, aliq_cofins, cst_pis, cst_cofins, cst_ipi, description, ipi_mantido_zfm, is_active, created_at`,
		n.Ncm, n.AliqIPI, n.AliqPis, n.AliqCofins, n.CstPis, n.CstCofins, n.CstIPI, n.Description, n.IPIMantidoZFM,
	).Scan(&n.ID, &n.Ncm, &n.AliqIPI, &n.AliqPis, &n.AliqCofins, &n.CstPis, &n.CstCofins, &n.CstIPI, &n.Description, &n.IPIMantidoZFM, &n.IsActive, &n.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("upserting NCM tax: %w", err)
	}
	return n, nil
}

func (r *FiscalRepositoryPG) DeleteNcmTax(ctx context.Context, ncm string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE public.ncm_tax_table SET is_active = false WHERE ncm = $1`, ncm)
	if err != nil {
		return fmt.Errorf("deleting NCM tax: %w", err)
	}
	return nil
}

// ---------- ICMS table write operations ----------

func (r *FiscalRepositoryPG) UpsertICMSInterstate(ctx context.Context, originUF, destUF string, aliq decimal.Decimal) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO public.icms_interstate (origin_uf, destination_uf, aliq_icms, is_active)
		 VALUES ($1, $2, $3, true)
		 ON CONFLICT (origin_uf, destination_uf) DO UPDATE SET aliq_icms = EXCLUDED.aliq_icms, is_active = true`,
		originUF, destUF, aliq)
	if err != nil {
		return fmt.Errorf("upserting ICMS interstate: %w", err)
	}
	return nil
}

// UpsertICMSInternal: a correção feita pela tela vale a partir de hoje. Com
// agenda já em vigor na UF, entra como linha de hoje na agenda (o passado e as
// mudanças futuras ficam); sem agenda vigente, muda a alíquota base.
func (r *FiscalRepositoryPG) UpsertICMSInternal(ctx context.Context, uf string, aliqICMS, aliqFCP decimal.Decimal) error {
	// Com agenda já em vigor, a correção entra como linha de hoje: os documentos
	// de antes continuam com a alíquota da época. Sem agenda vigente, muda a base.
	_, err := r.db.Exec(ctx,
		`WITH em_vigor AS (SELECT EXISTS (SELECT 1 FROM public.icms_internal_agenda WHERE uf = $1 AND vigente_desde <= CURRENT_DATE) AS sim),
		 agenda AS (
		   INSERT INTO public.icms_internal_agenda (uf, vigente_desde, aliq_icms, aliq_fcp, fonte)
		   SELECT $1, CURRENT_DATE, $2, $3, 'alteração manual' FROM em_vigor WHERE sim
		   ON CONFLICT (uf, vigente_desde) DO UPDATE SET aliq_icms = EXCLUDED.aliq_icms, aliq_fcp = EXCLUDED.aliq_fcp, fonte = EXCLUDED.fonte)
		 INSERT INTO public.icms_internal (uf, aliq_icms, aliq_fcp, is_active)
		 SELECT $1, $2, $3, true FROM em_vigor WHERE NOT sim
		 ON CONFLICT (uf) DO UPDATE SET aliq_icms = EXCLUDED.aliq_icms, aliq_fcp = EXCLUDED.aliq_fcp, is_active = true`,
		uf, aliqICMS, aliqFCP)
	if err != nil {
		return fmt.Errorf("upserting ICMS internal: %w", err)
	}
	return nil
}

// RascunhoDeBeneficiamento devolve o rascunho de nota já criado para a remessa, se
// existir.
//
// Existe porque o faturamento do beneficiamento não é atômico — cria a nota em
// rascunho, grava as linhas e depois baixa o saldo, sem transação possível entre os
// dois módulos. Quando falha no meio, a mensagem manda repetir; sem esta consulta,
// repetir pedia número novo e criava OUTRO rascunho, produzindo duplicata em vez de
// concluir a nota original.
//
// Só DRAFT: nota autorizada ou cancelada não se retoma, e a mesma remessa é
// faturada várias vezes ao longo do tempo (retorno parcial).
func (r *FiscalRepositoryPG) RascunhoDeBeneficiamento(ctx context.Context, remessaID int64) (*entity.FiscalExit, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var id int64
	err = r.db.QueryRow(ctx, `
SELECT id FROM public.fiscal_exits
WHERE customer_material_remittance_id = $1 AND enterprise_id = $2
  AND status = 'DRAFT' AND is_active
LIMIT 1`, remessaID, enterpriseID).Scan(&id)
	if err == pgx.ErrNoRows {
		return nil, nil // sem rascunho pendente: o faturamento cria um novo
	}
	if err != nil {
		return nil, fmt.Errorf("procurando rascunho de beneficiamento da remessa %d: %w", remessaID, err)
	}
	return r.GetExitByID(ctx, id)
}

// finalidadeOuVenda: nota sem finalidade é venda/normal (1).
func finalidadeOuVenda(f int) int {
	if f == 0 {
		return 1
	}
	return f
}

// RegistrarEnvioFocus grava a referência da Focus ANTES do envio: se a resposta
// não voltar (queda, demora da SEFAZ), a nota continua consultável — antes ela
// ficava sem referência e a consulta dizia "não foi enviada".
func (r *FiscalRepositoryPG) RegistrarEnvioFocus(ctx context.Context, id int64, ref string) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx,
		`UPDATE public.fiscal_exits SET focus_ref = $3, motivo_rejeicao = NULL, updated_at = NOW()
		  WHERE id = $1 AND enterprise_id = $2`, id, enterpriseID, ref)
	if err != nil {
		return fmt.Errorf("gravando a referência da Focus da NF-e %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("nota fiscal de saída %d não encontrada", id))
	}
	return nil
}

// RegistrarRejeicao marca a nota como rejeitada guardando o motivo da SEFAZ.
func (r *FiscalRepositoryPG) RegistrarRejeicao(ctx context.Context, id int64, motivo string) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx,
		`UPDATE public.fiscal_exits SET status = 'REJECTED', motivo_rejeicao = NULLIF($3, ''), updated_at = NOW()
		  WHERE id = $1 AND enterprise_id = $2`, id, enterpriseID, motivo)
	if err != nil {
		return fmt.Errorf("gravando a rejeição da NF-e %d: %w", id, err)
	}
	return nil
}

// MotivoRejeicao devolve o motivo guardado da última rejeição (nil se não houver).
func (r *FiscalRepositoryPG) MotivoRejeicao(ctx context.Context, id int64) (*string, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var motivo *string
	if err := r.db.QueryRow(ctx, `SELECT motivo_rejeicao FROM public.fiscal_exits WHERE id = $1 AND enterprise_id = $2`,
		id, enterpriseID).Scan(&motivo); err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("nota fiscal de saída %d não encontrada", id))
		}
		return nil, fmt.Errorf("lendo o motivo da rejeição da NF-e %d: %w", id, err)
	}
	return motivo, nil
}

func derefOr(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// SequenciaDoItemDeSaida: o número do item (nItem) de uma linha de NF de
// saída da empresa — a devolução de venda referencia a nota original por item.
func (r *FiscalRepositoryPG) SequenciaDoItemDeSaida(ctx context.Context, itemID int64) (int, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var seq int
	err = r.db.QueryRow(ctx, `SELECT i.sequence FROM fiscal_exit_items i JOIN fiscal_exits x ON x.id=i.fiscal_exit_id
		WHERE i.id=$1 AND x.enterprise_id=$2`, itemID, enterpriseID).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("lendo o item %d da NF de saída devolvida: %w", itemID, err)
	}
	return seq, nil
}

// ChavesDasRemessasDaNota: as chaves das NF-e do cliente cujo material a nota
// de beneficiamento devolve — uma por remessa, quando a nota junta várias.
func (r *FiscalRepositoryPG) ChavesDasRemessasDaNota(ctx context.Context, exitID int64) ([]string, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `SELECT trim(rm.nfe_key)
		  FROM customer_material_movements m
		  JOIN customer_material_items i ON i.id = m.remittance_item_id AND i.enterprise_id = m.enterprise_id
		  JOIN customer_material_remittances rm ON rm.id = i.remittance_id AND rm.enterprise_id = i.enterprise_id
		 WHERE m.fiscal_exit_id = $1 AND m.enterprise_id = $2 AND m.reversed_at IS NULL
		   AND length(trim(rm.nfe_key)) = 44
		 GROUP BY trim(rm.nfe_key), rm.nfe_number ORDER BY rm.nfe_number`, exitID, enterpriseID)
	if err != nil {
		return nil, fmt.Errorf("lendo as notas de origem do beneficiamento: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// AliquotaIPIDoNCM é o IPI (em %) da tabela tributária para o NCM, com o NCM
// normalizado como o motor da nota faz. found=false quando o NCM não está na
// tabela ou está inativo.
func (r *FiscalRepositoryPG) AliquotaIPIDoNCM(ctx context.Context, ncm string) (decimal.Decimal, bool, error) {
	var aliq decimal.Decimal
	err := r.db.QueryRow(ctx, `SELECT aliq_ipi FROM public.ncm_tax_table
		 WHERE regexp_replace(ncm, '\D', '', 'g') = regexp_replace($1, '\D', '', 'g') AND COALESCE(is_active, TRUE)
		 ORDER BY ncm LIMIT 1`, ncm).Scan(&aliq)
	if err == pgx.ErrNoRows {
		return decimal.Zero, false, nil
	}
	if err != nil {
		return decimal.Zero, false, fmt.Errorf("lendo o IPI do NCM %s: %w", ncm, err)
	}
	return aliq.Mul(decimal.NewFromInt(100)), true, nil
}

// jsonOuNulo grava a foto (transportadora, local de entrega) ou NULL.
func jsonOuNulo[T any](v *T) []byte {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func lerJSON[T any](raw []byte, dest **T) error {
	if len(raw) == 0 {
		return nil
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	*dest = &v
	return nil
}

// DescartarRascunho cancela a nota que nunca foi autorizada. A chave sai: a nota
// não existe na SEFAZ e não pode entrar no SPED como cancelada.
func (r *FiscalRepositoryPG) DescartarRascunho(ctx context.Context, id int64, motivo string, por uuid.UUID) (bool, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	tag, err := r.db.Exec(ctx,
		`UPDATE public.fiscal_exits
		    SET status = 'CANCELLED', motivo_cancelamento = $1, data_cancelamento = NOW(),
		        cancelado_por = $2, chave_acesso = NULL, updated_at = NOW()
		  WHERE id = $3 AND enterprise_id = $4 AND status IN ('DRAFT','REJECTED')`,
		motivo, por, id, enterpriseID)
	if err != nil {
		return false, fmt.Errorf("descartando a NF-e %d: %w", id, err)
	}
	return tag.RowsAffected() == 1, nil
}

func (r *FiscalRepositoryPG) ExitXML(ctx context.Context, id int64) (string, string, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return "", "", err
	}
	var aut, can string
	err = r.db.QueryRow(ctx,
		`SELECT COALESCE(xml_content, ''), COALESCE(xml_cancelamento, '') FROM public.fiscal_exits WHERE id = $1 AND enterprise_id = $2`,
		id, enterpriseID).Scan(&aut, &can)
	if err == pgx.ErrNoRows {
		return "", "", errorsuc.NewNotFoundError(fmt.Sprintf("NF-e de saída %d não encontrada", id))
	}
	if err != nil {
		return "", "", fmt.Errorf("lendo o XML da NF-e %d: %w", id, err)
	}
	return aut, can, nil
}

func (r *FiscalRepositoryPG) SaveExitXML(ctx context.Context, id int64, xml string) error {
	return r.gravarXMLDaSaida(ctx, id, "xml_content", xml)
}

func (r *FiscalRepositoryPG) SaveExitCancelXML(ctx context.Context, id int64, xml string) error {
	return r.gravarXMLDaSaida(ctx, id, "xml_cancelamento", xml)
}

// gravarXMLDaSaida: coluna vem só das duas funções acima, nunca de fora.
func (r *FiscalRepositoryPG) gravarXMLDaSaida(ctx context.Context, id int64, coluna, xml string) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx,
		`UPDATE public.fiscal_exits SET `+coluna+` = $1 WHERE id = $2 AND enterprise_id = $3`,
		xml, id, enterpriseID)
	if err != nil {
		return fmt.Errorf("gravando o XML da NF-e %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("NF-e de saída %d não encontrada", id))
	}
	return nil
}

// NotaSemXML: nota transmitida pela Focus sem a cópia do XML no banco.
type NotaSemXML struct {
	Tipo           string // NFE ou NFSE
	ID             int64
	EnterpriseID   int64
	EnterpriseCode int64
	Actor          uuid.UUID
}

// NotasSemXML lista, de todas as empresas com token da Focus, as notas
// transmitidas que ainda não têm a cópia do XML (ou, cancelada, a do
// cancelamento) e marca a tentativa: cada nota é tentada no máximo uma vez por
// dia, e a que a Focus não tem mais não trava a fila.
func (r *FiscalRepositoryPG) NotasSemXML(ctx context.Context, max int) ([]NotaSemXML, error) {
	rows, err := r.db.Query(ctx, `
		WITH alvos AS (
			SELECT 'NFE' AS tipo, f.id, f.enterprise_id, f.created_by, f.xml_tentativa_em
			  FROM public.fiscal_exits f
			 WHERE f.focus_ref IS NOT NULL
			   AND ((f.status = 'AUTHORIZED' AND f.xml_content IS NULL)
			     OR (f.status = 'CANCELLED' AND (f.xml_content IS NULL OR f.xml_cancelamento IS NULL)))
			   AND (f.xml_tentativa_em IS NULL OR f.xml_tentativa_em < NOW() - INTERVAL '1 day')
			UNION ALL
			SELECT 'NFSE', n.id, n.enterprise_id, n.created_by, n.xml_tentativa_em
			  FROM public.nfse n
			 WHERE n.focus_ref IS NOT NULL AND n.status IN ('AUTORIZADA', 'CANCELADA') AND n.xml_content IS NULL
			   AND (n.xml_tentativa_em IS NULL OR n.xml_tentativa_em < NOW() - INTERVAL '1 day')
		)
		SELECT a.tipo, a.id, a.enterprise_id, e.code, a.created_by
		  FROM alvos a
		  JOIN public.enterprise e ON e.id = a.enterprise_id
		  JOIN public.fiscal_configs c ON c.enterprise_id = a.enterprise_id AND COALESCE(c.focus_nfe_token, '') <> ''
		 ORDER BY a.xml_tentativa_em NULLS FIRST, a.id DESC
		 LIMIT $1`, max)
	if err != nil {
		return nil, fmt.Errorf("listando notas sem XML: %w", err)
	}
	defer rows.Close()
	var out []NotaSemXML
	for rows.Next() {
		var n NotaSemXML
		if err := rows.Scan(&n.Tipo, &n.ID, &n.EnterpriseID, &n.EnterpriseCode, &n.Actor); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, n := range out {
		tabela := "public.fiscal_exits"
		if n.Tipo == "NFSE" {
			tabela = "public.nfse"
		}
		if _, err := r.db.Exec(ctx, `UPDATE `+tabela+` SET xml_tentativa_em = NOW() WHERE id = $1 AND enterprise_id = $2`, n.ID, n.EnterpriseID); err != nil {
			return nil, fmt.Errorf("marcando a tentativa do XML: %w", err)
		}
	}
	return out, nil
}

// diaDaNota: a data (sem hora) que escolhe a alíquota; zero = hoje do processo.
func diaDaNota(em time.Time) string {
	if em.IsZero() {
		em = time.Now()
	}
	return em.Format("2006-01-02")
}
