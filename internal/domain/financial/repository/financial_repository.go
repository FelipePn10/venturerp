package repository

import (
	"context"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/accounting/contabilizacao"

	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
	fiscalEntity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type BaixaParams struct {
	ContaBancariaID int64           `json:"conta_bancaria_id"`
	ValorPago       decimal.Decimal `json:"valor_pago"`
	Juros           decimal.Decimal `json:"juros"`
	Multa           decimal.Decimal `json:"multa"`
	Desconto        decimal.Decimal `json:"desconto"`
	DataPagamento   time.Time       `json:"data_pagamento"`
	Observacao      *string         `json:"observacao,omitempty"`
	BaixadoPor      uuid.UUID       `json:"baixado_por"`
}

// DateField diz sobre qual data o período filtra. Vazio significa vencimento: é a
// pergunta da cobrança, e mudar o padrão mudaria o resultado de toda consulta que
// já existe.
type DateField string

const (
	DateFieldVencimento DateField = "VENCIMENTO"
	DateFieldEmissao    DateField = "EMISSAO"
)

// Coluna devolve a coluna a filtrar. Só dois valores são aceitos, e o nome nunca
// vem do cliente para a consulta: interpolar texto de fora em SQL é injeção.
func (d DateField) Coluna() string {
	if d == DateFieldEmissao {
		return "data_emissao"
	}
	return "data_vencimento"
}

type CPFilter struct {
	Status       *string    `json:"status,omitempty"`
	FornecedorID *int64     `json:"fornecedor_id,omitempty"`
	StartDate    *time.Time `json:"start_date,omitempty"`
	EndDate      *time.Time `json:"end_date,omitempty"`
	DateField    DateField  `json:"date_field,omitempty"`
	// Documento casa por trecho, sem diferenciar maiúsculas: quem procura digita
	// "1001", não "NF-e 1001/1".
	Documento       *string          `json:"documento,omitempty"`
	TipoDocumento   *string          `json:"tipo_documento,omitempty"`
	PlanoContasID   *int64           `json:"plano_contas_id,omitempty"`
	CentroCustoID   *int64           `json:"centro_custo_id,omitempty"`
	ValorMinimo     *decimal.Decimal `json:"valor_minimo,omitempty"`
	ValorMaximo     *decimal.Decimal `json:"valor_maximo,omitempty"`
	SomenteVencidos bool             `json:"somente_vencidos,omitempty"`
	StatusAprovacao *string          `json:"status_aprovacao,omitempty"`
}

type CRFilter struct {
	Status          *string          `json:"status,omitempty"`
	ClienteID       *int64           `json:"cliente_id,omitempty"`
	StartDate       *time.Time       `json:"start_date,omitempty"`
	EndDate         *time.Time       `json:"end_date,omitempty"`
	DateField       DateField        `json:"date_field,omitempty"`
	Documento       *string          `json:"documento,omitempty"`
	SalesOrderID    *int64           `json:"sales_order_id,omitempty"`
	FiscalExitID    *int64           `json:"fiscal_exit_id,omitempty"`
	ValorMinimo     *decimal.Decimal `json:"valor_minimo,omitempty"`
	ValorMaximo     *decimal.Decimal `json:"valor_maximo,omitempty"`
	SomenteVencidos bool             `json:"somente_vencidos,omitempty"`
}

type AgingResult struct {
	Period string  `json:"period"`
	Total  float64 `json:"total"`
}

// ExtratoSituacao filtra as linhas do extrato pela conciliação.
type ExtratoSituacao string

const (
	ExtratoTodos       ExtratoSituacao = ""
	ExtratoPendentes   ExtratoSituacao = "PENDENTE"
	ExtratoConciliados ExtratoSituacao = "CONCILIADO"
)

type ExtratoFiltro struct {
	Situacao ExtratoSituacao
	Inicio   *time.Time
	Fim      *time.Time
}

// ExtratoLinha é a linha do extrato com o movimento do caixa a que está casada.
type ExtratoLinha struct {
	entity.ExtratoBancario
	MovimentoData      *time.Time
	MovimentoDescricao *string
	MovimentoValor     *decimal.Decimal
	ContasPagarID      *int64
	ContasReceberID    *int64
	// LancadoPeloExtrato: o movimento nasceu desta linha ("lançar no caixa").
	LancadoPeloExtrato bool
}

// CandidatoConciliacao é um movimento do caixa que pode casar com a linha.
type CandidatoConciliacao struct {
	FluxoCaixaID    int64
	Data            time.Time
	Valor           decimal.Decimal
	Tipo            entity.FluxoCaixaTipo
	Descricao       *string
	ContasPagarID   *int64
	ContasReceberID *int64
	// Documento do título baixado, quando o movimento veio de uma baixa.
	Documento     *string
	DiferencaDias int
}

type ProjectedFlow struct {
	Data          time.Time `json:"data"`
	ValorEntradas float64   `json:"valor_entradas"`
	ValorSaidas   float64   `json:"valor_saidas"`
	Saldo         float64   `json:"saldo"`
}

// CPPorPlanoFilter é a consulta do contas a pagar agrupado por plano de contas.
type CPPorPlanoFilter struct {
	StartDate    *time.Time
	EndDate      *time.Time
	DateField    DateField
	Status       *string
	FornecedorID *int64
}

// CPPorPlano é o total do contas a pagar de um plano de contas (e centro de
// custo). Título com rateio entra pela parte de cada plano; título sem rateio
// entra pelo plano do próprio título (ou "sem plano").
type CPPorPlano struct {
	PlanoContasID     *int64          `json:"plano_contas_id,omitempty"`
	PlanoContasCodigo string          `json:"plano_contas_codigo"`
	PlanoContasNome   string          `json:"plano_contas_nome"`
	CentroCustoID     *int64          `json:"centro_custo_id,omitempty"`
	CentroCustoNome   string          `json:"centro_custo_nome,omitempty"`
	QtdTitulos        int             `json:"qtd_titulos"`
	ValorTotal        decimal.Decimal `json:"valor_total"`
	ValorPago         decimal.Decimal `json:"valor_pago"`
	ValorAberto       decimal.Decimal `json:"valor_aberto"`
	ValorVencido      decimal.Decimal `json:"valor_vencido"`
}

type FinancialRepository interface {
	// Rateio do contas a pagar por plano de contas.
	ListRateiosContasPagar(ctx context.Context, ids []int64) (map[int64][]entity.RateioContaPagar, error)
	ContasPagarPorPlano(ctx context.Context, f CPPorPlanoFilter) ([]CPPorPlano, error)

	// Contas Bancarias
	CreateContaBancaria(ctx context.Context, c *entity.ContaBancaria) (*entity.ContaBancaria, error)
	ListContasBancarias(ctx context.Context) ([]*entity.ContaBancaria, error)
	GetContaBancaria(ctx context.Context, id int64) (*entity.ContaBancaria, error)
	UpdateSaldo(ctx context.Context, id int64, novoSaldo decimal.Decimal) error

	// Condicoes Pagamento
	CreateCondicaoPagamento(ctx context.Context, c *entity.CondicaoPagamento) (*entity.CondicaoPagamento, error)
	ListCondicoesPagamento(ctx context.Context) ([]*entity.CondicaoPagamento, error)

	// Plano de Contas
	CreatePlanoContas(ctx context.Context, p *entity.PlanoContas) (*entity.PlanoContas, error)
	ListPlanoContas(ctx context.Context) ([]*entity.PlanoContas, error)
	// ListPlanoContasComInativos devolve também os inativos (a tela de cadastro
	// precisa deles para reativar).
	ListPlanoContasComInativos(ctx context.Context) ([]*entity.PlanoContas, error)
	GetPlanoContas(ctx context.Context, id int64) (*entity.PlanoContas, error)
	GetPlanoContasPorCodigo(ctx context.Context, codigo string) (*entity.PlanoContas, error)
	UpdatePlanoContas(ctx context.Context, p *entity.PlanoContas) (*entity.PlanoContas, error)
	DeletePlanoContas(ctx context.Context, id int64) error
	// UsosPlanoContas: onde o plano é usado (títulos, notas, rateios, contas filhas).
	UsosPlanoContas(ctx context.Context, id int64) ([]entity.UsoCadastro, error)
	// FilhasAtivasPlanoContas conta as contas filhas ativas (pelo código do pai).
	FilhasAtivasPlanoContas(ctx context.Context, codigo string) (int64, error)

	// Centros de Custo
	CreateCentroCusto(ctx context.Context, c *entity.CentroCusto) (*entity.CentroCusto, error)
	ListCentrosCusto(ctx context.Context) ([]*entity.CentroCusto, error)
	ListCentrosCustoComInativos(ctx context.Context) ([]*entity.CentroCusto, error)
	GetCentroCusto(ctx context.Context, id int64) (*entity.CentroCusto, error)
	UpdateCentroCusto(ctx context.Context, c *entity.CentroCusto) (*entity.CentroCusto, error)
	DeleteCentroCusto(ctx context.Context, id int64) error
	UsosCentroCusto(ctx context.Context, id int64) ([]entity.UsoCadastro, error)

	// Contas a Pagar
	CreateContaPagar(ctx context.Context, c *entity.ContaPagar) (*entity.ContaPagar, error)
	// CreateContasPagar grava as parcelas de um título: todas ou nenhuma.
	CreateContasPagar(ctx context.Context, titulos []*entity.ContaPagar) ([]*entity.ContaPagar, error)
	GetContaPagar(ctx context.Context, id int64) (*entity.ContaPagar, error)
	ListContasPagar(ctx context.Context, filters CPFilter) ([]*entity.ContaPagar, error)
	UpdateContaPagar(ctx context.Context, c *entity.ContaPagar) (*entity.ContaPagar, error)
	ApproveContaPagar(ctx context.Context, id int64, approvedBy uuid.UUID) error
	RejectContaPagar(ctx context.Context, id int64, by uuid.UUID, motivo string) error
	BaixarContaPagar(ctx context.Context, id int64, params BaixaParams) error
	BaixarContaPagarAtomico(ctx context.Context, id int64, params BaixaParams, fc entity.FluxoCaixa, valorOriginal decimal.Decimal, contaBancariaID int64, lote *contabilizacao.Lote) error
	CancelContaPagar(ctx context.Context, id int64) error
	GetAgingContasPagar(ctx context.Context) ([]*AgingResult, error)

	// Contas a Receber
	CreateContaReceber(ctx context.Context, c *entity.ContaReceber) (*entity.ContaReceber, error)
	GetContaReceber(ctx context.Context, id int64) (*entity.ContaReceber, error)
	ListContasReceber(ctx context.Context, filters CRFilter) ([]*entity.ContaReceber, error)
	BaixarContaReceber(ctx context.Context, id int64, params BaixaParams) error
	BaixarContaReceberAtomico(ctx context.Context, id int64, params BaixaParams, fc entity.FluxoCaixa, valorOriginal decimal.Decimal, contaBancariaID int64, lote *contabilizacao.Lote) error
	CancelContaReceber(ctx context.Context, id int64) error
	GetAgingContasReceber(ctx context.Context) ([]*AgingResult, error)

	// Cash Flow
	CreateFluxoCaixa(ctx context.Context, f *entity.FluxoCaixa) (*entity.FluxoCaixa, error)
	GetFluxoCaixa(ctx context.Context, startDate, endDate time.Time) ([]*entity.FluxoCaixa, error)
	GetFluxoProjetado(ctx context.Context, startDate time.Time) ([]*ProjectedFlow, error)
	GetSaldoConta(ctx context.Context, contaID int64) (decimal.Decimal, error)
	GetSaldoConsolidado(ctx context.Context) (decimal.Decimal, error)
	MarcarConciliado(ctx context.Context, id int64) error

	// Tax Assessment
	// CreateTaxAssessment grava a apuração e, com cp, o título do imposto na
	// mesma transação. Se a competência já foi apurada (clique duplo, outra
	// aba), devolve a gravada e não cria título nenhum.
	CreateTaxAssessment(ctx context.Context, t *entity.TaxAssessment, cp *entity.ContaPagar) (*entity.TaxAssessment, error)
	UpsertTaxAssessmentCredito(ctx context.Context, t *entity.TaxAssessment) error
	GetTaxAssessment(ctx context.Context, imposto, competencia string) (*entity.TaxAssessment, error)
	ListTaxAssessments(ctx context.Context, competencia string) ([]*entity.TaxAssessment, error)

	// Fiscal Data for Tax Assessment
	GetFiscalDebits(ctx context.Context, competencia string) (map[string]decimal.Decimal, error)
	// GetDebitosPorUF: ICMS-ST, DIFAL e FCP das saídas autorizadas do mês, por
	// UF de destino — o que se recolhe a cada estado (GNRE ou inscrição).
	GetDebitosPorUF(ctx context.Context, competencia string) ([]DebitoPorUF, error)
	GetFiscalCredits(ctx context.Context, competencia string) (map[string]decimal.Decimal, error)
	GetFiscalConfig(ctx context.Context) (*fiscalEntity.FiscalConfig, error)

	// Contas Receber helpers
	CancelContasReceberByFiscalExit(ctx context.Context, fiscalExitID int64) error

	// Reports R01-R12
	GetLivroEntradas(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)
	GetLivroSaidas(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)
	GetImpostosSaidas(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)
	GetImpostosEntradas(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)
	GetDREComCMV(ctx context.Context, startDate, endDate time.Time) (map[string]interface{}, error)
	GetAgingReceberDetalhado(ctx context.Context) ([]map[string]interface{}, error)
	GetAgingPagarDetalhado(ctx context.Context) ([]map[string]interface{}, error)
	GetExtratoPorFornecedor(ctx context.Context, fornecedorID int64, inicio, fim time.Time) ([]map[string]interface{}, error)
	GetExtratoPorCliente(ctx context.Context, clienteID int64, inicio, fim time.Time) ([]map[string]interface{}, error)

	// Reports R13-R19
	GetProdutosVendidos(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)
	GetProdutosProduzidos(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)
	GetHistoricoCustos(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)
	GetFichaTecnicaCusto(ctx context.Context, itemCode int64) ([]map[string]interface{}, error)
	GetCurvaABCClientes(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)
	GetCurvaABCProdutos(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)
	GetComprasPeriodo(ctx context.Context, startDate, endDate time.Time) ([]map[string]interface{}, error)

	// Adiantamentos (advance payments)
	CreateAdiantamentoAtomico(ctx context.Context, a *entity.Adiantamento, fc entity.FluxoCaixa, lote *contabilizacao.Lote) (*entity.Adiantamento, error)
	GetAdiantamento(ctx context.Context, id int64) (*entity.Adiantamento, error)
	ListAdiantamentos(ctx context.Context, tipo *string, parceiroID *int64) ([]*entity.Adiantamento, error)
	AplicarAdiantamentoAtomico(ctx context.Context, advID int64, contaTipo string, contaID int64, valor decimal.Decimal, userID uuid.UUID, dataAplicacao time.Time, lote *contabilizacao.Lote) (*entity.AdiantamentoAplicacao, error)
	ListAplicacoesByAdiantamento(ctx context.Context, advID int64) ([]*entity.AdiantamentoAplicacao, error)
	CancelarAdiantamentoAtomico(ctx context.Context, id int64, motivo string, userID uuid.UUID) (*entity.Adiantamento, error)

	// Conciliação Bancária
	// SaveExtratoItem grava um lançamento do extrato. Devolve false quando a linha
	// JÁ existia (mesmo hash): duplicata é resultado normal de reimportar o mesmo
	// arquivo, e não erro. Sem esse retorno, "duplicado" e "falhou" eram contados
	// um pelo outro — e a tela informava importação bem-sucedida de nada.
	SaveExtratoItem(ctx context.Context, contaID int64, data time.Time, valor decimal.Decimal, tipo, descricao, fitid, hash string) (bool, error)
	// ListExtrato devolve as linhas do extrato da conta com o movimento a que cada
	// uma está casada. A conta tem de ser da empresa autenticada.
	ListExtrato(ctx context.Context, contaID int64, filtro ExtratoFiltro) ([]*ExtratoLinha, error)
	// CandidatosConciliacao lista os movimentos do caixa ainda não conciliados que
	// podem casar com a linha: mesma conta, mesmo sentido e mesmo valor, do mais
	// próximo da data do extrato ao mais distante.
	CandidatosConciliacao(ctx context.Context, extratoID int64) ([]*CandidatoConciliacao, error)
	// ConciliarExtrato casa a linha com o movimento. Recusa (validação) o que as
	// regras de entity.ExtratoBancario não aceitam.
	ConciliarExtrato(ctx context.Context, extratoID, fluxoID int64) error
	// LancarExtratoNoCaixa cria o movimento que falta no caixa a partir da linha
	// (tarifa, IOF, aplicação…), atualiza o saldo da conta e já o deixa conciliado.
	LancarExtratoNoCaixa(ctx context.Context, extratoID int64, descricao string) (int64, error)
	// DesfazerConciliacao solta a linha do movimento. Se o movimento nasceu da
	// própria linha, ele é apagado e o saldo da conta volta.
	DesfazerConciliacao(ctx context.Context, extratoID int64) error
	AutoMatchExtrato(ctx context.Context, contaID int64) (int, error)
}

// DebitoPorUF é um imposto devido a um estado no mês. Imposto: ST, DIFAL ou FCP.
type DebitoPorUF struct {
	Imposto string
	UF      string
	Valor   decimal.Decimal
}
