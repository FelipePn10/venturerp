package fiscal_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/itemresolution"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/engine"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/FelipePn10/panossoerp/internal/pkg/datetime"

	customerrepo "github.com/FelipePn10/panossoerp/internal/domain/customer/repository"
	salesrepo "github.com/FelipePn10/panossoerp/internal/domain/sales_order/repository"
)

// SimularTributacaoUseCase calcula a tributação de uma venda sem gravar nada:
// o contador confere a parametrização antes de faturar, e o orçamento e o
// pedido sugerem IPI, ICMS e ST com o mesmo cálculo que a nota vai fazer.
type SimularTributacaoUseCase struct {
	Tributador *Tributador
	Customers  customerrepo.CustomerRepository
	Orders     salesrepo.SalesOrderRepository
	Itens      interface {
		ItemsByCode(ctx context.Context, codes []int64) (map[int64]repository.ItemCandidate, error)
	}
	// ItemsRepo resolve o código do item que a pessoa conhece (comercial) na
	// chave interna, como o pedido faz (itemresolution).
	ItemsRepo any
	Auth      ports.AuthService
	// Reforma: alíquotas, cClassTrib e cobrança do IBS/CBS. Opcional: sem
	// ele vale a lei e a tributação integral.
	Reforma repository.ReformaTributariaRepository
}

// SimularTributacaoDTO: o cliente (ou UF/IE à mão), a finalidade, o tipo de
// nota e as linhas. NCM e origem vêm do cadastro do item quando não informados.
type SimularTributacaoDTO struct {
	CustomerCode     *int64          `json:"customer_code,omitempty"`
	SalesOrderCode   *int64          `json:"sales_order_code,omitempty"`
	UFDestino        *string         `json:"uf_destino,omitempty"`
	IEDestinatario   *string         `json:"ie_destinatario,omitempty"`
	TipoPessoa       *string         `json:"tipo_pessoa,omitempty"`
	FinalidadeCompra *string         `json:"finalidade_compra,omitempty"`
	InvoiceTypeID    *int64          `json:"invoice_type_id,omitempty"`
	Cfop             string          `json:"cfop,omitempty"`
	ValorFrete       decimal.Decimal `json:"valor_frete,omitempty"`
	ValorDesconto    decimal.Decimal `json:"valor_desconto,omitempty"`
	// DataFatoGerador: a data prevista do faturamento (AAAA-MM-DD); vazia =
	// hoje. Decide a lei: de 2027 em diante sem PIS/COFINS, IPI zero e o
	// IBS/CBS somado ao total.
	DataFatoGerador *string                    `json:"data_fato_gerador,omitempty"`
	Itens           []SimularTributacaoItemDTO `json:"itens"`

	// semIBSCBSEmbutido: preços já sem o IBS/CBS embutido (2ª passada interna).
	semIBSCBSEmbutido []decimal.Decimal
}

type SimularTributacaoItemDTO struct {
	// ItemCode é o código do item (o comercial, como na tela); NCM e origem vêm
	// do cadastro dele quando não informados.
	ItemCode      *request.TextCode `json:"item_code,omitempty"`
	Ncm           *string           `json:"ncm,omitempty"`
	Origem        *string           `json:"origem_mercadoria,omitempty"`
	Quantidade    decimal.Decimal   `json:"quantidade"`
	ValorUnitario decimal.Decimal   `json:"valor_unitario"`
}

// SimulacaoTributacao é o resultado: o contexto que valeu, cada linha com a
// regra e a explicação, os totais e as pendências que impediriam a nota.
type SimulacaoTributacao struct {
	Regime           string           `json:"regime"`
	UFOrigem         string           `json:"uf_origem"`
	UFDestino        string           `json:"uf_destino"`
	TipoDestinatario string           `json:"tipo_destinatario"`
	FinalidadeCompra string           `json:"finalidade_compra,omitempty"`
	OrigemFinalidade string           `json:"origem_finalidade"`
	ConsumidorFinal  bool             `json:"consumidor_final"`
	TipoNota         *string          `json:"tipo_nota,omitempty"`
	ExigeRegra       bool             `json:"exige_regra"`
	Itens            []SimulacaoLinha `json:"itens"`
	Totais           SimulacaoTotais  `json:"totais"`
	ValorTotalNota   float64          `json:"valor_total_nota"`
	// DataFatoGerador usada e como o IBS/CBS entra no preço (POR_FORA ou
	// EMBUTIDO). ValorTotalCobrado é o que o cliente paga: em 2027 em diante
	// o total da nota + IBS + CBS (vNFTot); em 2026 igual ao total da nota.
	DataFatoGerador   string               `json:"data_fato_gerador"`
	CobrancaIBSCBS    string               `json:"cobranca_ibs_cbs,omitempty"`
	ValorTotalCobrado float64              `json:"valor_total_cobrado"`
	Pendencias        []SimulacaoPendencia `json:"pendencias"`
}

type SimulacaoLinha struct {
	Sequencia     int     `json:"sequencia"`
	ItemCode      *int64  `json:"item_code,omitempty"`
	Ncm           string  `json:"ncm"`
	Origem        string  `json:"origem_mercadoria"`
	ValorProdutos float64 `json:"valor_produtos"`
	RegraICMSIPI  *int64  `json:"regra_icms_ipi_id,omitempty"`
	CSTICMS       string  `json:"cst_icms"`
	BaseICMS      float64 `json:"base_icms"`
	AliqICMSPct   float64 `json:"aliq_icms_pct"`
	ValorICMS     float64 `json:"valor_icms"`
	ReducaoBase   float64 `json:"icms_reducao_base_pct"`
	DiferidoPct   float64 `json:"icms_diferimento_pct"`
	ValorDiferido float64 `json:"valor_icms_diferido"`
	// Zona Franca: ICMS desonerado (abatido do total) e o motivo (7 = SUFRAMA).
	ValorDesonerado   float64 `json:"icms_valor_desonerado,omitempty"`
	MotivoDesoneracao string  `json:"icms_motivo_desoneracao,omitempty"`
	MVAPct            float64 `json:"mva_pct"`
	BaseICMSST        float64 `json:"base_icms_st"`
	AliqICMSSTPct     float64 `json:"aliq_icms_st_pct"`
	ValorICMSST       float64 `json:"valor_icms_st"`
	CSTIPI            string  `json:"cst_ipi"`
	AliqIPIPct        float64 `json:"aliq_ipi_pct"`
	ValorIPI          float64 `json:"valor_ipi"`
	CSTPIS            string  `json:"cst_pis"`
	AliqPISPct        float64 `json:"aliq_pis_pct"`
	ValorPIS          float64 `json:"valor_pis"`
	CSTCOFINS         string  `json:"cst_cofins"`
	AliqCOFINSPct     float64 `json:"aliq_cofins_pct"`
	ValorCOFINS       float64 `json:"valor_cofins"`
	ValorDIFAL        float64 `json:"valor_difal"`
	ValorFCP          float64 `json:"valor_fcp_uf_dest"`
	CreditoSNPct      float64 `json:"aliq_credito_simples_pct"`
	CreditoSN         float64 `json:"valor_credito_simples"`
	// IBS/CBS da linha (grupo da reforma).
	CSTIBSCBS     string  `json:"cst_ibs_cbs,omitempty"`
	ClassTrib     string  `json:"cclass_trib,omitempty"`
	BaseIBSCBS    float64 `json:"base_ibs_cbs"`
	AliqIBSUFPct  float64 `json:"aliq_ibs_uf_pct"`
	AliqIBSMunPct float64 `json:"aliq_ibs_mun_pct"`
	AliqCBSPct    float64 `json:"aliq_cbs_pct"`
	ValorIBS      float64 `json:"valor_ibs"`
	ValorCBS      float64 `json:"valor_cbs"`
	// Cobrança EMBUTIDO (2027 em diante): o valor do produto que a nota terá,
	// com o IBS/CBS tirado do preço negociado.
	ValorProdutosSemIBSCBS *float64 `json:"valor_produtos_sem_ibs_cbs,omitempty"`
	Notas                  []string `json:"notas"`
}

// SimulacaoTotais: os totais da operação simulada.
type SimulacaoTotais struct {
	BaseICMS        float64 `json:"base_icms"`
	ValorICMS       float64 `json:"valor_icms"`
	ValorDiferido   float64 `json:"valor_icms_diferido"`
	ValorDesonerado float64 `json:"icms_valor_desonerado,omitempty"`
	BaseICMSST      float64 `json:"base_icms_st"`
	ValorICMSST     float64 `json:"valor_icms_st"`
	ValorIPI        float64 `json:"valor_ipi"`
	ValorPIS        float64 `json:"valor_pis"`
	ValorCOFINS     float64 `json:"valor_cofins"`
	ValorDIFAL      float64 `json:"valor_difal"`
	ValorFCP        float64 `json:"valor_fcp_uf_dest"`
	BaseIBSCBS      float64 `json:"base_ibs_cbs"`
	ValorIBS        float64 `json:"valor_ibs"`
	ValorCBS        float64 `json:"valor_cbs"`
}

type SimulacaoPendencia struct {
	Nivel    string `json:"nivel"`
	Mensagem string `json:"mensagem"`
}

// pct: fração do motor (0,12) em percentual (12), com quatro casas.
func pct(f decimal.Decimal) float64 { return f.Mul(cemDec).Round(4).InexactFloat64() }

func (uc *SimularTributacaoUseCase) Execute(ctx context.Context, dto SimularTributacaoDTO) (*SimulacaoTributacao, error) {
	if uc.Auth != nil && !uc.Auth.CanCreateFiscalExit(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if len(dto.Itens) == 0 {
		return nil, errorsuc.NewValidationError("informe ao menos um item para simular")
	}

	// Destinatário: o informado vence; o que faltar vem do cliente (ou do
	// pedido), como na nota.
	dest := request.CreateFiscalExitDTO{
		CustomerCode: dto.CustomerCode, SalesOrderCode: dto.SalesOrderCode,
		UFDestinatario: dto.UFDestino, IEDestinatario: dto.IEDestinatario, TipoPessoa: dto.TipoPessoa,
	}
	if err := resolverDestinatario(ctx, &dest, uc.Customers, uc.Orders); err != nil {
		return nil, err
	}
	uf := strings.ToUpper(strings.TrimSpace(derefStr(dest.UFDestinatario)))
	if uf == "" {
		return nil, errorsuc.NewValidationError("informe a UF de destino ou um cliente com endereço completo")
	}

	// Código do item → chave interna; NCM e origem do cadastro do item.
	internos := make([]*int64, len(dto.Itens))
	codigos := []int64{}
	for i, it := range dto.Itens {
		if it.ItemCode == nil || strings.TrimSpace(it.ItemCode.String()) == "" {
			continue
		}
		item, err := itemresolution.Resolve(ctx, uc.ItemsRepo, *it.ItemCode)
		if err != nil {
			return nil, err
		}
		c := int64(item.Code)
		internos[i] = &c
		codigos = append(codigos, c)
	}
	cadastro := map[int64]repository.ItemCandidate{}
	if len(codigos) > 0 && uc.Itens != nil {
		var err error
		if cadastro, err = uc.Itens.ItemsByCode(ctx, codigos); err != nil {
			return nil, err
		}
	}

	op := OperacaoTributavel{
		UFDestino: uf, IE: dest.IEDestinatario, TipoPessoa: dest.TipoPessoa, Cliente: dest.CustomerCode,
		Pedido: dto.SalesOrderCode, TipoNotaID: dto.InvoiceTypeID, Cfop: dto.Cfop,
		ValorFrete: dto.ValorFrete, ValorDesconto: dto.ValorDesconto,
		// Como na nota: a SUFRAMA válida do cliente liga o benefício da Zona Franca.
		Suframa: strings.TrimSpace(derefStr(dest.SuframaDestinatario)) != "",
	}
	if dto.FinalidadeCompra != nil {
		op.Finalidade = *dto.FinalidadeCompra
	}
	op.DataFatoGerador = time.Now().In(fusoDaNota) // a virada para 2027 é na hora de Brasília (QA-084)
	if dto.DataFatoGerador != nil && strings.TrimSpace(*dto.DataFatoGerador) != "" {
		d, msg := datetime.Obrigatoria("data do faturamento", *dto.DataFatoGerador)
		if msg != "" {
			return nil, errorsuc.NewValidationError(msg)
		}
		op.DataFatoGerador = d
	}
	linhas := make([]SimulacaoLinha, len(dto.Itens))
	var pend []SimulacaoPendencia
	for i, it := range dto.Itens {
		if !it.Quantidade.IsPositive() {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("linha %d: a quantidade deve ser maior que zero", i+1))
		}
		ncm, origem := "", "0"
		if internos[i] != nil {
			c, ok := cadastro[*internos[i]]
			if !ok {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("linha %d: o item %s não existe nesta empresa", i+1, it.ItemCode.String()))
			}
			ncm = c.NCM
			if strings.TrimSpace(c.Origem) != "" {
				origem = c.Origem
			}
		}
		if it.Ncm != nil && strings.TrimSpace(*it.Ncm) != "" {
			ncm = *it.Ncm
		}
		if it.Origem != nil && strings.TrimSpace(*it.Origem) != "" {
			origem = *it.Origem
		}
		if engine.NormalizarNCM(ncm) == "" {
			pend = append(pend, SimulacaoPendencia{Nivel: NivelImpede, Mensagem: fmt.Sprintf("linha %d sem NCM: a nota não sai sem ele", i+1)})
		}
		n := ncm
		op.Itens = append(op.Itens, LinhaTributavel{ItemCode: internos[i], Ncm: &n, Quantidade: it.Quantidade, ValorUnitario: it.ValorUnitario, Origem: origem})
		linhas[i] = SimulacaoLinha{Sequencia: i + 1, ItemCode: internos[i], Ncm: engine.NormalizarNCM(ncm), Origem: origem,
			ValorProdutos: it.Quantidade.Mul(it.ValorUnitario).Round(2).InexactFloat64()}
	}

	t, err := uc.Tributador.Calcular(ctx, op)
	if err != nil {
		return nil, err
	}
	out := &SimulacaoTributacao{
		Regime: string(t.Regime), UFOrigem: t.Config.UFEmpresa, UFDestino: uf, TipoDestinatario: t.DestinoTipo,
		FinalidadeCompra: t.Finalidade, OrigemFinalidade: t.OrigemFinalidade, ConsumidorFinal: t.ConsumidorFinal,
		ExigeRegra: t.Config.ExigirRegraICMSIPI,
	}
	// Sem a UF da empresa toda operação parece interestadual (alíquota, DIFAL e
	// MVA ajustada saem errados); a prévia da nota já impede, o simulador avisa.
	if strings.TrimSpace(t.Config.UFEmpresa) == "" {
		pend = append(pend, SimulacaoPendencia{Nivel: NivelImpede, Mensagem: "a UF da empresa não está preenchida na Configuração Fiscal (VFIS0100): sem ela o cálculo trata toda operação como interestadual"})
	}
	if t.TipoNota != nil {
		d := fmt.Sprintf("%d — %s", t.TipoNota.Code, t.TipoNota.Descricao)
		out.TipoNota = &d
	}
	produtos := decimal.Zero
	for i, r := range t.Resultado.Itens {
		l := &linhas[i]
		if t.Regras[i] != nil {
			id := t.Regras[i].ID
			l.RegraICMSIPI = &id
		}
		l.CSTICMS, l.BaseICMS, l.AliqICMSPct, l.ValorICMS = r.CSTICMS, r.BaseICMS.InexactFloat64(), pct(r.AliquotaICMS), r.ValorICMS.InexactFloat64()
		l.ReducaoBase, l.DiferidoPct, l.ValorDiferido = r.ReducaoBaseICMSPct.InexactFloat64(), r.DiferimentoICMSPct.InexactFloat64(), r.ValorICMSDiferido.InexactFloat64()
		l.MVAPct, l.BaseICMSST, l.AliqICMSSTPct, l.ValorICMSST = pct(r.MVA), r.BaseICMSST.InexactFloat64(), pct(r.AliquotaICMSST), r.ValorICMSST.InexactFloat64()
		l.CSTIPI, l.AliqIPIPct, l.ValorIPI = r.CSTIPI, pct(r.AliquotaIPI), r.ValorIPI.InexactFloat64()
		l.CSTPIS, l.AliqPISPct, l.ValorPIS = r.CSTPIS, pct(r.AliquotaPIS), r.ValorPIS.InexactFloat64()
		l.CSTCOFINS, l.AliqCOFINSPct, l.ValorCOFINS = r.CSTCOFINS, pct(r.AliquotaCOFINS), r.ValorCOFINS.InexactFloat64()
		l.ValorDIFAL, l.ValorFCP, l.CreditoSNPct, l.CreditoSN = r.ValorDIFAL.InexactFloat64(), r.ValorFCP.InexactFloat64(), r.AliqCreditoSimplesPct.InexactFloat64(), r.ValorCreditoSimples.InexactFloat64()
		l.ValorDesonerado, l.MotivoDesoneracao = r.ValorICMSDesonerado.InexactFloat64(), r.MotivoDesoneracao
		l.Notas = r.Notas
		produtos = produtos.Add(decimal.NewFromFloat(l.ValorProdutos))
	}
	if sem := t.LinhasSemRegra(); len(sem) > 0 {
		nums := make([]string, 0, len(sem))
		for _, i := range sem {
			nums = append(nums, fmt.Sprint(i+1))
		}
		quais := linhasPorExtenso(nums)
		nivel, msg := NivelAtencao, strings.ToUpper(quais[:1])+quais[1:]+" não tem regra de ICMS/IPI no cadastro: seria tributada pela regra geral da empresa (alíquota interna única)"
		if len(nums) > 1 {
			msg = strings.ToUpper(quais[:1]) + quais[1:] + " não têm regra de ICMS/IPI no cadastro: seriam tributadas pela regra geral da empresa (alíquota interna única)"
		}
		if t.Config.ExigirRegraICMSIPI {
			nivel, msg = NivelImpede, "a empresa exige regra de ICMS/IPI e não há regra para "+quais+" neste cenário: a nota não seria transmitida"
		}
		pend = append(pend, SimulacaoPendencia{Nivel: nivel, Mensagem: msg})
	}
	for i, r := range t.Resultado.Itens {
		if (r.CSTICMS == "101" || r.CSTICMS == "201") && !r.AliqCreditoSimplesPct.IsPositive() {
			pend = append(pend, SimulacaoPendencia{Nivel: NivelImpede, Mensagem: fmt.Sprintf("linha %d: CSOSN %s sem alíquota de crédito do Simples configurada", i+1, r.CSTICMS)})
		}
	}
	out.Itens, out.Pendencias = linhas, pend
	if out.Pendencias == nil {
		out.Pendencias = []SimulacaoPendencia{}
	}
	tot := t.Resultado.Totais
	out.Totais = SimulacaoTotais{BaseICMS: tot.BaseICMS.InexactFloat64(), ValorICMS: tot.ValorICMS.InexactFloat64(), ValorDiferido: tot.ValorDiferido.InexactFloat64(),
		BaseICMSST: tot.BaseICMSST.InexactFloat64(), ValorICMSST: tot.ValorICMSST.InexactFloat64(), ValorIPI: tot.ValorIPI.InexactFloat64(), ValorPIS: tot.ValorPIS.InexactFloat64(),
		ValorCOFINS: tot.ValorCOFINS.InexactFloat64(), ValorDIFAL: tot.ValorDIFAL.InexactFloat64(), ValorFCP: tot.ValorFCP.InexactFloat64(),
		ValorDesonerado: tot.ValorICMSDesonerado.InexactFloat64()}
	totalNota := produtos.Add(tot.ValorIPI).Add(tot.ValorICMSST).
		Add(dto.ValorFrete).Sub(dto.ValorDesconto).Sub(tot.ValorICMSDesonerado).Round(2)
	out.ValorTotalNota = totalNota.InexactFloat64()
	out.DataFatoGerador = op.DataFatoGerador.Format("2006-01-02")
	out.ValorTotalCobrado = out.ValorTotalNota

	// IBS/CBS: a mesma regra da transmissão.
	estLinhas := make([]linhaEstimativa, len(op.Itens))
	for i, it := range op.Itens {
		prod := it.Quantidade.Mul(it.ValorUnitario).Round(2)
		estLinhas[i] = linhaEstimativa{ItemCode: it.ItemCode, NCM: engine.NormalizarNCM(derefStr(it.Ncm)), CFOP: dto.Cfop,
			Base: composicaoDoResultado(prod, rateio(prod, produtos, dto.ValorFrete), rateio(prod, produtos, dto.ValorDesconto), t.Resultado.Itens[i])}
	}
	est, err := estimarReforma(ctx, uc.Reforma, t.Regime == engine.RegimeSimples, op.DataFatoGerador, estLinhas)
	if err != nil {
		if _, ok := errorsuc.AsValidation(err); !ok {
			return nil, err
		}
		out.Pendencias = append(out.Pendencias, SimulacaoPendencia{Nivel: NivelImpede, Mensagem: "IBS/CBS: " + err.Error()})
		return out, nil
	}
	if !est.Aplica {
		return out, nil
	}
	out.CobrancaIBSCBS = string(est.Cobranca)
	var base decimal.Decimal
	if est.Embutida() && dto.semIBSCBSEmbutido == nil {
		// QA-082: como a nota, tira o IBS/CBS do preço e recalcula TUDO (ICMS,
		// IBS, CBS) sobre o valor reduzido; a tela mostra o preço combinado e,
		// ao lado, o valor do produto que vai na nota.
		precos := make([]decimal.Decimal, len(est.Grupos))
		segunda := dto
		segunda.Itens = append([]SimularTributacaoItemDTO(nil), dto.Itens...)
		for i, g := range est.Grupos {
			b := estLinhas[i].Base
			precos[i] = decimal.NewFromFloat(linhas[i].ValorProdutos)
			vProd := reforma.ValorSemTributoEmbutido(precos[i], b.Frete.Add(b.Seguro).Add(b.Outras).Sub(b.Desconto), g.IBS.Add(g.CBS.Valor)).Round(2)
			if q := segunda.Itens[i].Quantidade; q.IsPositive() {
				segunda.Itens[i].ValorUnitario = vProd.Div(q).Round(6)
			}
		}
		segunda.semIBSCBSEmbutido = precos
		return uc.Execute(ctx, segunda)
	}
	for i, g := range est.Grupos {
		l := &linhas[i]
		l.CSTIBSCBS, l.ClassTrib, l.BaseIBSCBS = g.CST, g.ClassTrib, g.Base.InexactFloat64()
		l.AliqIBSUFPct, l.AliqIBSMunPct, l.AliqCBSPct = g.IBSUF.AliquotaEfetiva.InexactFloat64(), g.IBSMun.AliquotaEfetiva.InexactFloat64(), g.CBS.AliquotaEfetiva.InexactFloat64()
		l.ValorIBS, l.ValorCBS = g.IBS.InexactFloat64(), g.CBS.Valor.InexactFloat64()
		base = base.Add(g.Base)
		if i < len(dto.semIBSCBSEmbutido) {
			v := l.ValorProdutos
			l.ValorProdutosSemIBSCBS = &v
			l.ValorProdutos = dto.semIBSCBSEmbutido[i].InexactFloat64()
		}
	}
	out.Totais.BaseIBSCBS, out.Totais.ValorIBS, out.Totais.ValorCBS = base.InexactFloat64(), est.IBS.InexactFloat64(), est.CBS.InexactFloat64()
	// Por fora ou já sem o embutido: o cliente paga a nota mais o IBS/CBS (vNFTot).
	out.ValorTotalCobrado = totalNota.Add(est.Cobrado()).Round(2).InexactFloat64()
	return out, nil
}

// rateio: a parte do valor da nota (frete, desconto) que cabe à linha, pelo
// valor dos produtos, como o motor e a NF-e fazem.
func rateio(linha, total, valor decimal.Decimal) decimal.Decimal {
	if !total.IsPositive() || valor.IsZero() {
		return decimal.Zero
	}
	return valor.Mul(linha).Div(total).Round(2)
}

// composicaoDoResultado: a base do IBS/CBS a partir do que o motor calculou
// para a linha (ICMS destacado, DIFAL, FCP, PIS e COFINS).
func composicaoDoResultado(produto, frete, desconto decimal.Decimal, r engine.TaxItemResult) reforma.ComposicaoBase {
	c := reforma.ComposicaoBase{Produto: produto, Frete: frete, Desconto: desconto,
		ICMSUFDest: r.ValorDIFAL, FCPUFDest: r.ValorFCP, PIS: r.ValorPIS, COFINS: r.ValorCOFINS}
	if cstComICMSDestacado[r.CSTICMS] {
		c.ICMS = r.ValorICMS.Sub(r.ValorICMSDiferido)
	}
	return c
}

// linhasPorExtenso: "a linha 2" ou "as linhas 1, 2 e 3".
func linhasPorExtenso(nums []string) string {
	switch len(nums) {
	case 0:
		return ""
	case 1:
		return "a linha " + nums[0]
	}
	return "as linhas " + strings.Join(nums[:len(nums)-1], ", ") + " e " + nums[len(nums)-1]
}
