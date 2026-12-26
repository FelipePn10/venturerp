package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	convservice "github.com/FelipePn10/panossoerp/internal/domain/item_conversion/service"
	uomrepo "github.com/FelipePn10/panossoerp/internal/domain/unit_of_measure/repository"
)

// FiscalEntryDocumentRepository é a nota de entrada como documento completo:
// cabeçalho, itens conciliados e classificados, parcelas e a distribuição de
// cada parcela por plano de contas. Toda gravação aqui é transacional — nota
// meio gravada (itens sem cabeçalho, parcela sem rateio, título sem estoque)
// é exatamente o que a conferência existe para impedir.
type FiscalEntryDocumentRepository interface {
	// FindEntryByChave devolve a nota ativa (não cancelada) da empresa com a chave, ou nil.
	FindEntryByChave(ctx context.Context, chave string) (*entity.FiscalEntry, error)
	// FindEntryByNumero devolve a nota ativa (não cancelada) da empresa com o mesmo
	// emitente, série e número, ou nil. É o que segura a nota sem chave lançada duas vezes.
	FindEntryByNumero(ctx context.Context, cnpjEmitente, serie string, numero int64) (*entity.FiscalEntry, error)
	// CreateEntryDocument grava cabeçalho, itens e parcelas numa transação. A
	// mesma chave importada ao mesmo tempo por duas pessoas entra uma vez só.
	CreateEntryDocument(ctx context.Context, e *entity.FiscalEntry) (*entity.FiscalEntry, error)
	// GetEntryXML devolve o XML original guardado (vazio quando a nota foi
	// lançada à mão).
	GetEntryXML(ctx context.Context, id int64) (numero int64, xml string, err error)
	// GetEntryDocument lê a nota com itens (com os nomes do cadastro) e parcelas.
	GetEntryDocument(ctx context.Context, id int64) (*entity.FiscalEntry, error)
	// SaveConciliation grava a conciliação/classificação dos itens, os vínculos
	// produto × fornecedor a memorizar e, quando parcelas != nil, substitui as
	// parcelas e a distribuição. Tudo ou nada.
	SaveConciliation(ctx context.Context, entryID int64, cab HeaderConciliation, itens []ItemConciliation, vinculos []SupplierItemLink, parcelas []*entity.FiscalEntryInstallment, status entity.FiscalEntryStatus) error
	// AprovarEntrada efetiva a nota numa transação só: títulos do contas a
	// pagar (fornecedor e retenções) com rateio, entrada no estoque, baixa e
	// faturamento do pedido de compra, lançamentos contábeis e a situação.
	// Recusa nota que não esteja pendente/conferida (aprovar duas vezes
	// duplicaria tudo).
	AprovarEntrada(ctx context.Context, a AprovacaoEntrada) (*ResultadoAprovacao, error)
	// CancelarEntrada cancela a nota. Aprovada, estorna tudo o que a aprovação
	// fez — desde que nenhum título tenha sido pago e o material ainda esteja
	// no estoque.
	CancelarEntrada(ctx context.Context, c CancelamentoEntrada) (*ResultadoCancelamento, error)

	// Apoio à conciliação.
	FindSupplierByDocument(ctx context.Context, document string) (*SupplierRef, error)
	// SupplierByCode devolve o fornecedor da empresa pelo código (situação e
	// bloqueio), ou nil.
	SupplierByCode(ctx context.Context, code int64) (*SupplierRef, error)
	// LinkSupplierToPendingEntries liga o fornecedor às notas ainda não
	// aprovadas da empresa emitidas pelo CNPJ e sem fornecedor; devolve quantas.
	LinkSupplierToPendingEntries(ctx context.Context, cnpj string, code int64) (int64, error)
	ResolveByEAN(ctx context.Context, supplierCode *int64, ean string) (*ItemMatch, error)
	LastAccountForItem(ctx context.Context, itemCode int64) (*ItemAccount, error)
	PlanoContasByCodigo(ctx context.Context, codigo string) (*int64, error)
	// ContaPadraoDoCentro: a conta contábil padrão do centro de custo (gestão).
	// ContasQueExigemCentro: das contas do plano, as que exigem centro de custo
	// no lançamento (id → código).
	ContasQueExigemCentro(ctx context.Context, ids []int64) (map[int64]string, error)
	ContaPadraoDoCentro(ctx context.Context, centroID int64) (*int64, error)
	SearchItems(ctx context.Context, termos []string, limite int) ([]ItemCandidate, error)
	ItemsByCode(ctx context.Context, codes []int64) (map[int64]ItemCandidate, error)
	// FatorDeConversao: quanto 1 unidade `de` vale na unidade `para` para o
	// item — conversão do item (direta ou inversa, sem máscara), depois a
	// conversão global da empresa. Nil quando não há conversão cadastrada.
	FatorDeConversao(ctx context.Context, itemCode int64, de, para string) (*decimal.Decimal, error)
	// ConversaoDeUnidade: o caminho completo (fator, origem e explicação) na
	// data da nota. Nil quando não há caminho.
	ConversaoDeUnidade(ctx context.Context, itemCode int64, mascara string, data time.Time, de, para string) (*convservice.Caminho, error)
	// NormalizarUnidades traduz o texto da nota (UND, PÇ) para o catálogo,
	// considerando os sinônimos do fornecedor.
	NormalizarUnidades(ctx context.Context, fornecedor *int64, textos []string) (map[string]uomrepo.Resolucao, error)
	// CustoDeReferencia: valor por unidade de estoque na última nota aprovada.
	CustoDeReferencia(ctx context.Context, itemCode int64, excetoNota int64) (*decimal.Decimal, error)
	// FatorHistorico: fator da última nota aprovada do fornecedor para o item/unidade.
	FatorHistorico(ctx context.Context, fornecedor, itemCode int64, unidade string) (*decimal.Decimal, error)
	// PesoDoItem: peso líquido por unidade de estoque e a unidade do peso.
	PesoDoItem(ctx context.Context, itemCode int64) (decimal.Decimal, string, error)
	ExistingPlanos(ctx context.Context, ids []int64) (map[int64]bool, error)
	ExistingCentros(ctx context.Context, ids []int64) (map[int64]bool, error)
	ExistingWarehouses(ctx context.Context, ids []int64) (map[int64]string, error)
	SupplierLinksForEntry(ctx context.Context, supplierCode int64) ([]ItemCandidate, error)
	EntryOperations(ctx context.Context, codes []int64) (map[int64]EntryOperation, error)
	// PurchaseOrderLines lista as linhas do pedido de compra do fornecedor:
	// por referência (número/código do pedido que vem no XML) ou pelos códigos
	// das linhas. Linhas de outra empresa nunca voltam.
	PurchaseOrderLines(ctx context.Context, supplierCode int64, refs []string, lineCodes []int64) ([]PurchaseOrderLine, error)
	// OpenPurchaseOrderLines lista as linhas do fornecedor para o item ainda
	// com saldo a faturar (para vincular a nota ao pedido na conferência).
	OpenPurchaseOrderLines(ctx context.Context, supplierCode, itemCode int64) ([]PurchaseOrderLine, error)
	// UltimoPrecoDeCompra: o preço da última compra do item (nota aprovada; sem
	// nota, o último pedido do fornecedor). Nil quando nunca foi comprado.
	UltimoPrecoDeCompra(ctx context.Context, supplierCode *int64, itemCode int64) (*PrecoDeCompra, error)
	NCMIPIRates(ctx context.Context, ncms []string) (map[string]decimal.Decimal, error)
	// Contabilização.
	AccountingParams(ctx context.Context) (*AccountingPostingParams, error)
	SaveAccountingParams(ctx context.Context, p *AccountingPostingParams) error
	PlanoContasAccounts(ctx context.Context, planoIDs []int64) (map[int64]int64, error)
	ValidAccountingAccounts(ctx context.Context, planID int64, ids []int64) (map[int64]bool, error)
	// VincularPlanoContaContabil liga (ou desliga, nil) o plano de contas
	// gerencial à conta contábil.
	VincularPlanoContaContabil(ctx context.Context, planoID int64, contaID *int64) error
	AccountingPlanExists(ctx context.Context, planID int64) (bool, error)
	// ContaContabilDoBanco: a conta contábil ligada à conta bancária (nil se não ligada).
	ContaContabilDoBanco(ctx context.Context, contaBancariaID int64) (*int64, error)
	// VincularContaBancariaContabil liga (ou desliga, com nil) a conta bancária à conta contábil.
	VincularContaBancariaContabil(ctx context.Context, contaBancariaID int64, contaID *int64) error
	// Contabilizado diz se a origem já tem lançamentos contábeis na empresa.
	// RetencaoTipo devolve o imposto do título de retenção (vazio nos demais).
	RetencaoTipo(ctx context.Context, contaPagarID int64) (string, error)
	Contabilizado(ctx context.Context, origem string, id int64) (bool, error)
}

// HeaderConciliation são as escolhas do cabeçalho na conferência.
type HeaderConciliation struct {
	EntryOperationCode *int64
	PurchaseOrderCode  *int64
}

// ItemConciliation é o que o usuário decidiu para um item da nota.
type ItemConciliation struct {
	ItemID                int64
	ItemCode              *int64
	ItemSupplierID        *int64
	ResolutionStrategy    *string
	PlanoContasID         *int64
	CentroCustoID         *int64
	FatorConversao        *decimal.Decimal
	QuantidadeEstoque     *decimal.Decimal
	UnidadeNormalizada    *string
	OrigemConversao       *string
	CaminhoConversao      *string
	CfopEntrada           *string
	CfopEntradaManual     bool
	EntryOperationCode    *int64
	MovimentaEstoque      bool
	GeraFinanceiro        bool
	WarehouseID           *int64
	PurchaseOrderCode     *int64
	PurchaseOrderItemCode *int64
	GeraCreditoICMS       bool
	GeraCreditoIPI        bool
	GeraCreditoPIS        bool
	GeraCreditoCOFINS     bool
	GeraCreditoIBSCBS     bool
}

// SupplierItemLink é o vínculo produto × fornecedor (o "de/para") a memorizar
// para a próxima nota do mesmo fornecedor vir conciliada sozinha.
// PrecoDeCompra é a referência de preço sugerida no lançamento manual.
type PrecoDeCompra struct {
	Preco  decimal.Decimal
	Data   time.Time
	Numero int64
	// DoPedido: veio de um pedido de compra, não de uma nota aprovada.
	DoPedido bool
}

type SupplierItemLink struct {
	SupplierCode        int64
	ItemCode            int64
	SupplierItemCode    string
	SupplierDescription string
	XMLUOM              *string
	ConversionFactor    *decimal.Decimal
	Barcode             *string
	CreatedBy           uuid.UUID
}

// TituloAPagar é um título do contas a pagar nascido da nota: uma parcela do
// fornecedor ou o imposto retido a recolher.
type TituloAPagar struct {
	InstallmentID   int64
	TipoDocumento   string // NFE ou RETENCAO
	RetencaoTipo    string // IRRF, PIS, COFINS, CSLL, INSS, ISS (só RETENCAO)
	NumeroDocumento string
	FornecedorCode  *int64
	FornecedorCNPJ  string
	DataEmissao     time.Time
	DataVencimento  time.Time
	Valor           decimal.Decimal
	ParcelaNumero   int
	ParcelaTotal    int
	FormaPagamento  *string
	PlanoContasID   *int64
	CentroCustoID   *int64
	Observacao      *string
	Rateio          []entity.InstallmentAllocation
}

// MovimentoEntrada é o que um item da nota faz no estoque e no pedido.
type MovimentoEntrada struct {
	ItemID           int64
	ItemCode         int64
	WarehouseID      int64
	Quantidade       decimal.Decimal // na unidade de estoque
	CustoTotal       decimal.Decimal // custo de aquisição da linha toda
	MovimentaEstoque bool
	// Pedido de compra (3-way): a parte já recebida fisicamente não entra de
	// novo no estoque; tudo é somado ao faturado da linha.
	PurchaseOrderItemCode *int64
	FatorPedido           decimal.Decimal // unidades de estoque por unidade do pedido
}

// LancamentoContabil é uma partida (débito/crédito) gerada pela nota.
type LancamentoContabil struct {
	PlanID    int64
	DebitoID  int64
	CreditoID int64
	DebitoCC  *int64
	CreditoCC *int64
	Valor     decimal.Decimal
	Historico string
}

type AprovacaoEntrada struct {
	EntryID     int64
	UserID      uuid.UUID
	Titulos     []TituloAPagar
	Movimentos  []MovimentoEntrada
	Lancamentos []LancamentoContabil
	Custos      map[int64]decimal.Decimal // custo de aquisição por item da nota
}

type ResultadoAprovacao struct {
	TitulosGerados    int
	MovimentosGerados int
	QtdJaRecebida     decimal.Decimal
	// QtdConsignada: o que a nota faturou de material consignado já consumido.
	QtdConsignada      decimal.Decimal
	LancamentosGerados int
	Movimentados       []MovimentoGerado
}

// MovimentoGerado é a entrada no estoque que a aprovação fez para um item.
type MovimentoGerado struct {
	ItemID                int64
	ItemCode              int64
	Mask                  string
	WarehouseID           int64
	Quantidade            decimal.Decimal
	PurchaseOrderCode     *int64
	PurchaseOrderItemCode *int64
}

type CancelamentoEntrada struct {
	EntryID int64
	UserID  uuid.UUID
	Motivo  string
}

type ResultadoCancelamento struct {
	EraAprovada        bool
	TitulosCancelados  int
	MovimentosEstorno  int
	LancamentosEstorno int
	DataEntrada        time.Time
}

type SupplierRef struct {
	Code     int64
	Name     string
	IsActive bool
	// Blocked: bloqueio que alcança a entrada de nota (abrangência TUDO ou
	// RECEBIMENTO). Bloqueio só de pedido ou de pagamento não segura a nota.
	Blocked          bool
	FinancialAccount *string
	// TaxRegime do cadastro (SIMPLES, MEI, NORMAL ou vazio): avisa retenção
	// indevida de optante do Simples.
	TaxRegime string
}

type ItemMatch struct {
	ItemCode       int64
	ItemSupplierID *int64
}

type ItemAccount struct {
	PlanoContasID int64
	CentroCustoID *int64
}

// ItemCandidate é um item do cadastro oferecido na conciliação.
type ItemCandidate struct {
	Code int64
	// BusinessCode é o código que a pessoa conhece (RN-01001); Code é a chave interna.
	BusinessCode string
	// DescricaoNota é o que a nota de venda imprime: a descrição comercial antes
	// do nome interno, nos 120 caracteres do xProd.
	DescricaoNota      string
	Name               string
	UOM                string
	NCM                string
	SupplierItemCode   string
	ItemSupplierID     *int64
	IsActive           bool
	Origem             string // origem da mercadoria (0 nacional, 1 importação direta…)
	DefaultWarehouseID *int64
	// TipoUso: o tipo de uso do cadastro (supplies_type_of_use: 0
	// industrialização, 1 consumo, 2 imobilizado).
	TipoUso int
	// Comprado: item comprado ou de terceiro (engineering_type 1 ou 2) — a venda
	// dele é de revenda
	// (CFOP x102/x108/x403), não de produção do estabelecimento.
	Comprado bool
	// Do vínculo produto × fornecedor (quando a busca parte dele).
	SupplierDescription string
	XMLUOM              *string
	ConversionFactor    *decimal.Decimal
	Barcode             string
}

// EntryOperation é o tipo de operação de entrada (o "TES").
type EntryOperation struct {
	Code             int64
	Description      string
	Natureza         string
	MovimentaEstoque bool
	GeraFinanceiro   bool
	CreditaICMS      bool
	CreditaIPI       bool
	CreditaPISCOFINS bool
	IsActive         bool
	// StateGroupCode e GrupoUFs: com grupo de estados, a operação vale só para
	// fornecedor dessas UFs.
	StateGroupCode *int64
	GrupoUFs       []string
}

// PurchaseOrderLine é a linha do pedido de compra vista pela nota de entrada.
type PurchaseOrderLine struct {
	Code              int64
	PurchaseOrderCode int64
	OrderNumber       int64
	Sequence          int
	ItemCode          int64
	Status            string
	RequestedQty      decimal.Decimal // unidade do pedido
	ReceivedQty       decimal.Decimal
	InvoicedQty       decimal.Decimal
	CancelledQty      decimal.Decimal
	InternalQty       decimal.Decimal // total na unidade de estoque (0 = mesma unidade)
	UnitPrice         decimal.Decimal // por unidade do pedido
	InternalPrice     decimal.Decimal
	TolerancePct      decimal.Decimal
	WarehouseID       *int64
	AccountingAccount *string
	OperationCode     *int64
	// OrderStatus é a situação da capa: só pedido aprovado recebe material.
	OrderStatus string
	// UtilizationType: a finalidade da compra na linha (INDUSTRIALIZACAO,
	// CONSUMO ou IMOBILIZADO) — decide o CFOP de entrada.
	UtilizationType *string
}

// FatorEstoque é quantas unidades de estoque há em uma unidade do pedido.
func (l PurchaseOrderLine) FatorEstoque() decimal.Decimal {
	if l.InternalQty.IsPositive() && l.RequestedQty.IsPositive() {
		return l.InternalQty.Div(l.RequestedQty)
	}
	return decimal.NewFromInt(1)
}

// AccountingPostingParams são as contas da contabilização automática.
type AccountingPostingParams struct {
	PlanID                       int64  `json:"plan_id"`
	FornecedoresAccountID        int64  `json:"fornecedores_account_id"`
	ICMSRecuperarAccountID       *int64 `json:"icms_recuperar_account_id,omitempty"`
	IPIRecuperarAccountID        *int64 `json:"ipi_recuperar_account_id,omitempty"`
	PISRecuperarAccountID        *int64 `json:"pis_recuperar_account_id,omitempty"`
	COFINSRecuperarAccountID     *int64 `json:"cofins_recuperar_account_id,omitempty"`
	IBSRecuperarAccountID        *int64 `json:"ibs_recuperar_account_id,omitempty"`
	CBSRecuperarAccountID        *int64 `json:"cbs_recuperar_account_id,omitempty"`
	IRRFRecolherAccountID        *int64 `json:"irrf_recolher_account_id,omitempty"`
	PCCRecolherAccountID         *int64 `json:"pcc_recolher_account_id,omitempty"`
	INSSRecolherAccountID        *int64 `json:"inss_recolher_account_id,omitempty"`
	ISSRecolherAccountID         *int64 `json:"iss_recolher_account_id,omitempty"`
	DespesaPadraoAccountID       *int64 `json:"despesa_padrao_account_id,omitempty"`
	ContabilizarEntrada          bool   `json:"contabilizar_entrada"`
	ContabilizarPagamentos       bool   `json:"contabilizar_pagamentos"`
	ContabilizarRecebimentos     bool   `json:"contabilizar_recebimentos"`
	ContabilizarSaidas           bool   `json:"contabilizar_saidas"`
	BancoPadraoAccountID         *int64 `json:"banco_padrao_account_id,omitempty"`
	JurosPagosAccountID          *int64 `json:"juros_pagos_account_id,omitempty"`
	DescontosObtidosAccountID    *int64 `json:"descontos_obtidos_account_id,omitempty"`
	ClientesAccountID            *int64 `json:"clientes_account_id,omitempty"`
	JurosRecebidosAccountID      *int64 `json:"juros_recebidos_account_id,omitempty"`
	DescontosConcedidosAccountID *int64 `json:"descontos_concedidos_account_id,omitempty"`
	ReceitaVendasAccountID       *int64 `json:"receita_vendas_account_id,omitempty"`
	ICMSVendasAccountID          *int64 `json:"icms_vendas_account_id,omitempty"`
	ICMSRecolherAccountID        *int64 `json:"icms_recolher_account_id,omitempty"`
	ICMSSTRecolherAccountID      *int64 `json:"icms_st_recolher_account_id,omitempty"`
	IPIRecolherAccountID         *int64 `json:"ipi_recolher_account_id,omitempty"`
	PISVendasAccountID           *int64 `json:"pis_vendas_account_id,omitempty"`
	PISRecolherAccountID         *int64 `json:"pis_recolher_account_id,omitempty"`
	COFINSVendasAccountID        *int64 `json:"cofins_vendas_account_id,omitempty"`
	COFINSRecolherAccountID      *int64 `json:"cofins_recolher_account_id,omitempty"`
	CMVAccountID                 *int64 `json:"cmv_account_id,omitempty"`
	EstoqueAccountID             *int64 `json:"estoque_account_id,omitempty"`
	IBSVendasAccountID           *int64 `json:"ibs_vendas_account_id,omitempty"`
	IBSRecolherAccountID         *int64 `json:"ibs_recolher_account_id,omitempty"`
	CBSVendasAccountID           *int64 `json:"cbs_vendas_account_id,omitempty"`
	CBSRecolherAccountID         *int64 `json:"cbs_recolher_account_id,omitempty"`
	// Adiantamentos (VFIN0600): pago a fornecedor (ativo) e recebido de cliente (passivo).
	AdiantamentoFornecedoresAccountID *int64 `json:"adiantamento_fornecedores_account_id,omitempty"`
	AdiantamentoClientesAccountID     *int64 `json:"adiantamento_clientes_account_id,omitempty"`
	// Fechamento de estoque: produção em processo e provisão de obsoletos.
	ContabilizarProducao       bool   `json:"contabilizar_producao"`
	ProducaoProcessoAccountID  *int64 `json:"producao_processo_account_id,omitempty"`
	CustosAbsorvidosAccountID  *int64 `json:"custos_absorvidos_account_id,omitempty"`
	ProvisaoObsoletosAccountID *int64 `json:"provisao_obsoletos_account_id,omitempty"`
	DespesaProvisaoAccountID   *int64 `json:"despesa_provisao_account_id,omitempty"`
	// Provisão de férias e 13º (folha, migração 541).
	DespesaFeriasAccountID  *int64     `json:"despesa_ferias_account_id,omitempty"`
	ProvisaoFeriasAccountID *int64     `json:"provisao_ferias_account_id,omitempty"`
	Despesa13AccountID      *int64     `json:"despesa_13_account_id,omitempty"`
	Provisao13AccountID     *int64     `json:"provisao_13_account_id,omitempty"`
	UpdatedBy               *uuid.UUID `json:"-"`
}

// RegraDaEntrada é o que o cadastro do item define para a entrada por nota.
type RegraDaEntrada struct {
	Roteiro          string
	ExigeCertificado bool
}

// IdentificacaoFiscal é o que o cadastro do item acrescenta à linha da nota.
type IdentificacaoFiscal struct {
	GTIN, GTINTributavel string
	// UnidadeComercial é a unidade a que o fator se refere.
	UnidadeComercial  string
	UnidadeTributavel string
	FatorTributavel   decimal.Decimal
	// DescricaoFixa: o item não permite alterar a descrição no faturamento, e a
	// nota sai com esta. Vazia, a descrição da linha vale.
	DescricaoFixa string
	// DescricaoExportacao vai na nota com CFOP 7xxx.
	DescricaoExportacao string
	// GTINPorUnidade: a caixa tem GTIN próprio, usado quando a linha sai nela.
	GTINPorUnidade map[string]string
	// QuantidadePorUnidade: quantas unidades do item cabem em cada embalagem. É o
	// que leva a linha em caixa até a unidade tributável.
	QuantidadePorUnidade        map[string]decimal.Decimal
	ExTIPI, CNPJFabricante, FCI string
	EscalaRelevante             *bool
	// CEST do item ou, sem ele, o da classificação fiscal de venda.
	CEST string
	// CodigoComercial e DescricaoCadastro entram na linha que não trouxe os seus:
	// a chave interna do item não é o código que o cliente conhece.
	CodigoComercial, DescricaoCadastro string
}
