package fiscal_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"

	"github.com/shopspring/decimal"

	customerentity "github.com/FelipePn10/panossoerp/internal/domain/customer/entity"
	customerrepo "github.com/FelipePn10/panossoerp/internal/domain/customer/repository"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/engine"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	fiscalrepository "github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	salesentity "github.com/FelipePn10/panossoerp/internal/domain/sales_order/entity"
	salesrepo "github.com/FelipePn10/panossoerp/internal/domain/sales_order/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

// PlanoDaNota é a condição de pagamento da nota já resolvida em parcelas.
//
// É o mesmo cálculo que a proposta mostra ao cliente no orçamento; aqui ele vira
// duplicata na NF-e e título no contas a receber, para que os três números —
// proposta, nota e cobrança — sejam sempre o mesmo.
type PlanoDaNota struct {
	CondicaoCode      *int64
	CondicaoDescricao string
	Parcelas          []customerentity.ParcelaCalculada
	// Origem diz de onde a condição veio (pedido de venda ou nenhuma), para a
	// prévia poder explicar o que o usuário está vendo.
	Origem string
	// Aviso traz o problema de cadastro que impediu o cálculo, quando houver.
	Aviso string
	// SemCobranca: a nota não cobra nada do cliente — só devolve o material
	// dele (retorno de industrialização sem serviço). Sem duplicata, sem título
	// e, para a SEFAZ, "sem pagamento" (tPag 90).
	SemCobranca bool
	// PedidoCompra: o número do pedido de compra do cliente, do pedido de
	// venda da nota. Vai no xPed do cabeçalho e de cada item.
	PedidoCompra string
}

// resolverPlanoDaNota descobre a condição de pagamento que vale para a nota e a
// transforma em parcelas sobre o valor total do documento.
//
// A condição vem do pedido de venda que originou a nota; sem pedido (ou sem
// condição nele), a nota é à vista.
func resolverPlanoDaNota(
	ctx context.Context,
	exit *entity.FiscalExit,
	items []*entity.FiscalExitItem,
	customers customerrepo.CustomerRepository,
	orders salesrepo.SalesOrderRepository,
) (PlanoDaNota, error) {
	plano := PlanoDaNota{Origem: "SEM_CONDICAO"}
	if exit == nil {
		return plano, nil
	}
	// Pedido ou condição inexistente seguem para à vista; falha de leitura é
	// erro. Antes qualquer falha virava "à vista" em silêncio, e a nota ia
	// para a SEFAZ com as duplicatas erradas.
	ausente := func(err error) bool { return err != nil && errorsuc.EhNaoEncontrado(err) }
	var order *salesentity.SalesOrder
	if exit.SalesOrderCode != nil && orders != nil {
		o, err := orders.GetByCode(ctx, *exit.SalesOrderCode)
		if err != nil && !ausente(err) {
			return plano, fmt.Errorf("lendo o pedido da nota: %w", err)
		}
		if err == nil && o != nil {
			order = o
			if o.CustomerPONumber != nil {
				plano.PedidoCompra = strings.TrimSpace(*o.CustomerPONumber)
			}
		}
	}

	// Parcela-se o que o cliente PAGA. Na nota de beneficiamento o material dele
	// volta junto (CFOP 5902/5903) e não é cobrado: a fatura da NF-e 5.911 é de
	// R$ 230,00 sobre R$ 412,60 de nota.
	total := entity.ValorCobrado(exit, items)
	if total.IsZero() && exit.ValorTotal.IsPositive() {
		plano.Origem, plano.SemCobranca = "SEM_COBRANCA", true
		return plano, nil
	}
	agora := time.Now()
	datas := customerentity.DatasBase{Emissao: exit.DataEmissao, Faturamento: &agora}
	if exit.DataSaida != nil {
		datas.Entrega = exit.DataSaida
	}

	var cond *customerentity.PaymentCondition
	if customers != nil && order != nil && order.PaymentTermCode != nil {
		c, err := customers.GetPaymentConditionByCode(ctx, *order.PaymentTermCode)
		if err != nil && !ausente(err) {
			return plano, fmt.Errorf("lendo a condição de pagamento do pedido: %w", err)
		}
		if err == nil && c != nil {
			cond, plano.Origem = c, "PEDIDO_DE_VENDA"
		}
	}

	if cond == nil {
		// À vista: uma parcela na emissão. É o comportamento que a nota já tinha
		// antes de existir condição de pagamento, então nada muda para quem não
		// usa condição.
		plano.Parcelas = []customerentity.ParcelaCalculada{{
			Numero: 1, Percentual: decimal.NewFromInt(100), Valor: total.Round(2),
			Vencimento: exit.DataEmissao, Evento: customerentity.BaseEmissao, Descricao: "à vista",
		}}
		return plano, nil
	}

	plano.CondicaoCode = &cond.Code
	plano.CondicaoDescricao = cond.Description
	parcelas, err := customerentity.CalcularPlano(cond, total, datas)
	if err != nil {
		// Percentual que não fecha 100 é problema do CADASTRO da condição. A nota
		// não pode inventar a divisão, então cai em parcela única e avisa.
		plano.Aviso = err.Error()
		plano.Parcelas = []customerentity.ParcelaCalculada{{
			Numero: 1, Percentual: decimal.NewFromInt(100), Valor: total.Round(2),
			Vencimento: exit.DataEmissao, Evento: customerentity.BaseEmissao, Descricao: "à vista",
		}}
		return plano, nil
	}
	plano.Parcelas = parcelas
	return plano, nil
}

// formaPagamentoNFe traduz a parcela para o código da SEFAZ (tabela tPag).
//
// O código antigo mandava sempre "01" (dinheiro) com o valor inteiro da nota:
// uma venda em 28/56/84 dias saía da SEFAZ declarada como paga em dinheiro no
// ato, o que é informação fiscal errada.
func formaPagamentoNFe(p customerentity.ParcelaCalculada) string {
	if p.DocumentType != nil {
		switch strings.ToUpper(strings.TrimSpace(*p.DocumentType)) {
		case "PIX":
			return "17"
		case "BOLETO", "DUPLICATA", "DUP":
			return "15"
		case "CARTAO_CREDITO", "CARTAO":
			return "03"
		case "CARTAO_DEBITO":
			return "04"
		case "CHEQUE":
			return "02"
		case "DINHEIRO", "ESPECIE":
			return "01"
		case "TRANSFERENCIA", "TED", "DOC":
			return "16"
		}
	}
	if !parcelaAPrazo(p) {
		return "01"
	}
	return "15"
}

// parcelaAPrazo diz se a parcela é cobrança futura, e por isso vira duplicata.
//
// "30% de entrada" é paga no ato: sem prazo e no próprio evento. O que tem dias
// de prazo, ou conta da ENTREGA/FATURAMENTO, é cobrado depois.
func parcelaAPrazo(p customerentity.ParcelaCalculada) bool {
	if p.DiasPrazo > 0 {
		return true
	}
	return p.Evento == customerentity.BaseEntrega || p.Evento == customerentity.BaseFaturamento
}

// montarPayloadNFe constrói o documento que vai para a SEFAZ.
//
// Prévia e autorização chamam esta MESMA função: é a única forma de garantir que
// o que o time confere na tela é exatamente o que será transmitido. Enquanto a
// prévia montava o seu próprio resumo, ela podia mostrar um número e a nota sair
// com outro.
func montarPayloadNFe(
	exit *entity.FiscalExit,
	items []*entity.FiscalExitItem,
	cfg *entity.FiscalConfig,
	plano PlanoDaNota,
	rt TributacaoReforma,
) (focusnfe.NFEPayload, []reforma.RetratoItem) {
	ufDest := "PR"
	if exit.UFDestinatario != nil && strings.TrimSpace(*exit.UFDestinatario) != "" {
		ufDest = *exit.UFDestinatario
	}
	razaoDest := "Destinatário"
	if exit.RazaoSocialDestinatario != nil && strings.TrimSpace(*exit.RazaoSocialDestinatario) != "" {
		razaoDest = *exit.RazaoSocialDestinatario
	}
	cnpjDest := ""
	if exit.CnpjDestinatario != nil {
		cnpjDest = *exit.CnpjDestinatario
	}

	localDestino := 1
	if ufDest != cfg.UFEmpresa {
		localDestino = 2
	}
	consumidorFinal, indicadorIE := indicadoresDestinatario(exit)

	formas := make([]focusnfe.NFEFormaPagamento, 0, len(plano.Parcelas))
	duplicatas := make([]focusnfe.NFEDuplicata, 0, len(plano.Parcelas))
	aPrazo := false
	for _, p := range plano.Parcelas {
		valor, _ := p.Valor.Float64()
		formas = append(formas, focusnfe.NFEFormaPagamento{FormaPagamento: formaPagamentoNFe(p), Valor: valor})
		if parcelaAPrazo(p) {
			aPrazo = true
			duplicatas = append(duplicatas, focusnfe.NFEDuplicata{
				// nDup: três dígitos, em sequência (001, 002...). Não leva o número da
				// nota, que só existe depois da autorização: a Focus é quem numera.
				Numero:         fmt.Sprintf("%03d", len(duplicatas)+1),
				DataVencimento: p.Vencimento.Format("2006-01-02"),
				Valor:          valor,
			})
		}
	}
	if len(formas) == 0 {
		formas = append(formas, focusnfe.NFEFormaPagamento{FormaPagamento: "01", Valor: exit.ValorTotal.InexactFloat64()})
	}
	// Só devolve material do cliente: não há o que pagar.
	if plano.SemCobranca {
		formas = []focusnfe.NFEFormaPagamento{{FormaPagamento: "90", Valor: 0}}
		aPrazo = false
	}
	finalidade := exit.Finalidade
	if finalidade == 0 {
		finalidade = 1
	}
	var refs []focusnfe.NFERef
	if exit.NFeReferenciada != nil && *exit.NFeReferenciada != "" {
		refs = []focusnfe.NFERef{{ChaveNFe: *exit.NFeReferenciada}}
	}
	// Devolução e nota de crédito/débito não são cobrança: "sem pagamento"
	// (tPag 90). O acerto financeiro da nota de ajuste é feito no título.
	ajuste := finalidade == 5 || finalidade == 6
	if finalidade == 4 || ajuste {
		formas = []focusnfe.NFEFormaPagamento{{FormaPagamento: "90", Valor: 0}}
		aPrazo = false
	}
	// Duplicata só existe em venda a prazo; à vista o grupo não vai.
	if !aPrazo {
		duplicatas = nil
	}

	itens := buildFocusItems(items, cfg)
	semPISCOFINSPadrao(itens, items, exit.DataEmissao, finalidade)
	for i := range itens {
		itens[i].SoIBSCBS = ajuste
	}
	ratearAcessoriasNFe(itens, exit)
	retrato := aplicarReforma(rt, items, itens)
	modFrete := entity.ModalidadeFreteNFe(exit.TipoFrete, exit.ValorFrete)

	payload := focusnfe.NFEPayload{
		ModalidadeFrete:   modFrete,
		ValorProdutos:     exit.ValorProdutos.InexactFloat64(),
		ValorTotal:        exit.ValorTotal.InexactFloat64(),
		ValorFrete:        exit.ValorFrete.InexactFloat64(),
		ValorSeguro:       exit.ValorSeguro.InexactFloat64(),
		ValorDesc:         exit.ValorDesconto.InexactFloat64(),
		NaturezaOperacao:  exit.NaturezaOperacao,
		DataEmissao:       dataHoraEmissao(exit.DataEmissao, time.Now()),
		TipoDocumento:     tipoOuSaida(exit.TipoDocumento),
		LocalDestino:      localDestino,
		FinalidadeEmissao: finalidade,
		ConsumidorFinal:   consumidorFinal,
		PresencaComprador: presencaComprador(finalidade),
		Emitente: focusnfe.NFEEmitente{
			CNPJ:             cfg.CnpjEmpresa,
			Nome:             cfg.RazaoSocial,
			Logradouro:       cfg.Logradouro,
			Numero:           cfg.Numero,
			Bairro:           cfg.Bairro,
			Municipio:        cfg.Municipio,
			UF:               cfg.UFEmpresa,
			CEP:              cfg.CEP,
			Telefone:         derefStr(cfg.Telefone),
			RegimeTributario: crtDoRegime(cfg),
		},
		Destinatario: focusnfe.NFEDestinatario{
			CNPJCPF:         cnpjDest,
			Nome:            razaoDest,
			Logradouro:      derefStr(exit.DestLogradouro),
			Numero:          derefStr(exit.DestNumero),
			Complemento:     derefStr(exit.DestComplemento),
			Bairro:          derefStr(exit.DestBairro),
			Municipio:       derefStr(exit.DestMunicipio),
			CodigoMunicipio: derefStr(exit.DestCodigoMunicipio),
			UF:              ufDest,
			CEP:             derefStr(exit.DestCEP),
			Telefone:        derefStr(exit.DestTelefone),
			Email:           derefStr(exit.DestEmail),
			IndicadorIE:     indicadorIE,
			IE:              exit.IEDestinatario,
			Suframa:         derefStr(exit.SuframaDestinatario),
		},
		Transportador:         transportadorNFe(exit, modFrete),
		Entrega:               entregaNFe(exit.LocalEntrega),
		Items:                 itens,
		InformacoesAdicionais: derefStr(exit.InformacoesComplementares),
		FormaPagamento:        formas,
		Duplicatas:            duplicatas,
		NotasReferenciadas:    refs,
	}
	// Pedido de compra do cliente: cabeçalho (compra/xPed) e cada item
	// (det/prod/xPed), que é onde o cliente industrial confere.
	if po := strings.TrimSpace(plano.PedidoCompra); po != "" {
		payload.PedidoCompra = po
		for i := range payload.Items {
			payload.Items[i].PedidoCompra = po
		}
	}
	if rt.Simples != nil && rt.Simples.RegimeRegular && rt.Aplica {
		payload.RegimeIBSCBS = 1
	}
	if cg := rt.CompraGov; cg != nil && rt.Aplica {
		payload.CompraGov = &focusnfe.NFECompraGov{Ente: cg.Ente, Redutor: cg.Redutor.InexactFloat64(), Operacao: reforma.OperacaoGovFornecimento}
	}
	if ajuste && exit.TipoNotaAjuste != nil {
		if finalidade == 5 {
			payload.TipoNotaCredito = *exit.TipoNotaAjuste
		} else {
			payload.TipoNotaDebito = *exit.TipoNotaAjuste
		}
	}
	fecharTotaisReforma(&payload, rt, retrato, exit.DataEmissao)
	return payload, retrato
}

// numeroDefinitivo: o número fiscal da nota, ou 0 enquanto ela não foi autorizada.
// Quem numera é a Focus, na autorização (ela não recebe número nem série no
// envio); até lá o que está gravado é só controle interno e não vai para o XML.
func numeroDefinitivo(exit *entity.FiscalExit) int64 {
	// Cancelada sem chave é rascunho descartado: o número nunca existiu na SEFAZ.
	if strings.TrimSpace(derefStr(exit.ChaveAcesso)) == "" && exit.Status != entity.ExitStatusAuthorized {
		return 0
	}
	return exit.NumeroNF
}

// serieDefinitiva: a série da autorização; antes dela vale a do painel da Focus.
func serieDefinitiva(exit *entity.FiscalExit) string {
	if strings.TrimSpace(derefStr(exit.ChaveAcesso)) == "" {
		return ""
	}
	return exit.Serie
}

// indicadoresDestinatario: indFinal e indIEDest. Com IE é contribuinte (1);
// "ISENTO" é contribuinte isento (2) e sem IE, não contribuinte (9) — os dois
// são consumidor final. Contribuinte comprando para uso, consumo ou ativo
// também é consumidor final.
func indicadoresDestinatario(exit *entity.FiscalExit) (consumidorFinal, indicadorIE int) {
	ie := ""
	if exit.IEDestinatario != nil {
		ie = strings.TrimSpace(*exit.IEDestinatario)
	}
	switch {
	case ie == "":
		return 1, 9
	case strings.EqualFold(ie, "ISENTO"):
		return 1, 2
	case exit.FinalidadeCompra != nil && *exit.FinalidadeCompra == engine.FinalidadeUsoConsumo:
		return 1, 1
	default:
		return 0, 1
	}
}

// crtDoRegime: o CRT da NF-e (1 Simples, 3 regime normal). A Focus usa o do
// cadastro da empresa no painel; este fica coerente com o do ERP.
func crtDoRegime(cfg *entity.FiscalConfig) int {
	if regimeSimples(cfg) {
		return 1
	}
	return 3
}

// regimeSimples: optante do Simples Nacional ("1" no cadastro fiscal). No
// Simples o grupo IBS/CBS não é exigido em 2026.
func regimeSimples(cfg *entity.FiscalConfig) bool {
	return reforma.SimplesNacional(cfg.RegimeTributario)
}

// ratearAcessoriasNFe distribui frete, seguro e desconto da nota pelos itens,
// na proporção do valor de cada um: a SEFAZ confere o total da nota contra a
// soma dos itens. A sobra de arredondamento fica no último item.
func ratearAcessoriasNFe(itens []focusnfe.NFEItem, exit *entity.FiscalExit) {
	if len(itens) == 0 {
		return
	}
	total := decimal.Zero
	for _, it := range itens {
		total = total.Add(decimal.NewFromFloat(it.ValorBruto))
	}
	if !total.IsPositive() {
		return
	}
	ratear := func(valor decimal.Decimal, set func(i int, v float64)) {
		v := valor.Round(2)
		if !v.IsPositive() {
			return
		}
		resto := v
		for i, it := range itens {
			parte := v.Mul(decimal.NewFromFloat(it.ValorBruto)).Div(total).Round(2)
			if i == len(itens)-1 {
				parte = resto
			}
			resto = resto.Sub(parte)
			set(i, parte.InexactFloat64())
		}
	}
	ratear(exit.ValorFrete, func(i int, v float64) { itens[i].ValorFrete = v })
	ratear(exit.ValorSeguro, func(i int, v float64) { itens[i].ValorSeguro = v })
	ratear(exit.ValorDesconto, func(i int, v float64) { itens[i].ValorDesconto = v })
}

// dataHoraEmissao: a nota do dia sai com a hora da transmissão (a SEFAZ aceita
// até 5 minutos à frente e o DANFE mostra a hora real); data passada vai com a
// meia-noite daquele dia, no fuso de Brasília. O layout usa "-07:00" (o marcador
// de fuso do Go): "-03:00" literal é lido como hora de 12h e saía "-12:00",
// recusado pelo schema da SEFAZ.
func dataHoraEmissao(data, agora time.Time) string {
	brt := time.FixedZone("BRT", -3*60*60)
	a := agora.In(brt)
	if data.Year() == a.Year() && data.YearDay() == a.YearDay() {
		return a.Format("2006-01-02T15:04:05-07:00")
	}
	return time.Date(data.Year(), data.Month(), data.Day(), 0, 0, 0, 0, brt).Format("2006-01-02T15:04:05-07:00")
}

// presencaComprador (indPres): 4 é exclusivo da NFC-e (entrega a domicílio) e
// a SEFAZ rejeita na NF-e (794). Venda faturada pelo ERP é operação não
// presencial (9); nota complementar, de ajuste ou de devolução não tem
// comprador (0 — não se aplica).
func presencaComprador(finalidade int) int {
	if finalidade != 1 {
		return 0
	}
	return 9
}

// SeriesPorLinha lê os números de série escolhidos em cada linha da nota.
type SeriesPorLinha interface {
	SeriesPorLinha(ctx context.Context, fiscalExitID int64) (map[int64][]string, error)
}

// anexarSeries põe os números de série de cada linha no infAdProd do item
// (até 500 caracteres, o limite do campo).
func anexarSeries(ctx context.Context, fonte SeriesPorLinha, exitID int64, items []*entity.FiscalExitItem, payload *focusnfe.NFEPayload) error {
	if fonte == nil {
		return nil
	}
	series, err := fonte.SeriesPorLinha(ctx, exitID)
	if err != nil {
		return fmt.Errorf("lendo os números de série da nota: %w", err)
	}
	if len(series) == 0 || len(payload.Items) != len(items) {
		return nil
	}
	for i, it := range items {
		if ns := series[it.ID]; len(ns) > 0 {
			txt := "Nº de série: " + strings.Join(ns, ", ")
			if r := []rune(txt); len(r) > 500 {
				txt = string(r[:497]) + "..."
			}
			payload.Items[i].InformacoesAdicionaisItem = txt
		}
	}
	return nil
}

// IdentificacaoFiscalDosItens lê o cadastro dos itens da nota, da empresa da sessão.
type IdentificacaoFiscalDosItens interface {
	IdentificacaoFiscal(ctx context.Context, itens []int64) (map[int64]fiscalrepository.IdentificacaoFiscal, error)
}

// anexarIdentificacao põe GTIN e unidade tributável do cadastro nas linhas. Linha
// sem item cadastrado (beneficiamento com código do cliente) ou em outra unidade
// que não a comercial do item fica como está.
func anexarIdentificacao(ctx context.Context, fonte IdentificacaoFiscalDosItens, items []*entity.FiscalExitItem, payload *focusnfe.NFEPayload) error {
	if fonte == nil || len(payload.Items) != len(items) {
		return nil
	}
	codigos := make([]int64, 0, len(items))
	for _, it := range items {
		if c := safeInt64(it.ItemCode); c > 0 {
			codigos = append(codigos, c)
		}
	}
	if len(codigos) == 0 {
		return nil
	}
	cadastro, err := fonte.IdentificacaoFiscal(ctx, codigos)
	if err != nil {
		return fmt.Errorf("lendo o GTIN e a unidade tributável dos itens: %w", err)
	}
	for i, it := range items {
		c, ok := cadastro[safeInt64(it.ItemCode)]
		if !ok {
			continue
		}
		linha := &payload.Items[i]
		if (it.Description == nil || strings.TrimSpace(*it.Description) == "") && c.DescricaoCadastro != "" {
			linha.Descricao = c.DescricaoCadastro
		}
		if c.DescricaoFixa != "" {
			linha.Descricao = c.DescricaoFixa
		}
		if c.DescricaoExportacao != "" && strings.HasPrefix(linha.CFOP, "7") {
			linha.Descricao = c.DescricaoExportacao
		}
		if it.CodigoProduto == nil || strings.TrimSpace(*it.CodigoProduto) == "" {
			if c.CodigoComercial != "" {
				linha.CodigoProduto = c.CodigoComercial
			}
		}
		linha.CodigoExTIPI, linha.NumeroFCI, linha.CEST = c.ExTIPI, c.FCI, c.CEST
		// indEscala e CNPJFab pertencem ao grupo do CEST no leiaute: sem CEST o
		// XML reprova no schema e a nota não chega à SEFAZ.
		if c.CEST != "" {
			linha.EscalaRelevante, linha.CNPJFabricante = c.EscalaRelevante, c.CNPJFabricante
		}
		linha.CodigoBarrasComercial = c.GTIN
		// A embalagem cadastrada manda, mesmo sem código: o palete sem GTIN sai SEM
		// GTIN, e não com o código de barras da unidade.
		if g, cadastrada := c.GTINPorUnidade[linha.UnidadeComercial]; cadastrada {
			linha.CodigoBarrasComercial = g
		}
		// cEANTrib acompanha o cEAN quando o item não tem um tributável próprio.
		linha.CodigoBarrasTributavel = c.GTINTributavel
		if linha.CodigoBarrasTributavel == "" {
			linha.CodigoBarrasTributavel = linha.CodigoBarrasComercial
		}
		if c.UnidadeTributavel == "" || !c.FatorTributavel.IsPositive() {
			continue
		}
		fator := c.FatorTributavel
		if c.UnidadeComercial != linha.UnidadeComercial {
			// A linha em embalagem chega à unidade tributável pela quantidade da
			// embalagem; o cEANTrib é o da unidade, não o da caixa.
			embalagem := c.QuantidadePorUnidade[linha.UnidadeComercial]
			if !embalagem.IsPositive() {
				continue
			}
			fator = fator.Mul(embalagem)
			linha.CodigoBarrasTributavel = c.GTINTributavel
			if linha.CodigoBarrasTributavel == "" {
				linha.CodigoBarrasTributavel = c.GTIN
			}
		}
		quantidade := it.Quantity.Mul(fator).Round(4)
		if !quantidade.IsPositive() {
			continue
		}
		linha.UnidadeTributavel = c.UnidadeTributavel
		linha.QuantidadeTributavel = quantidade.InexactFloat64()
		linha.ValorUnitarioTributavel = it.TotalPrice.DivRound(quantidade, 10).InexactFloat64()
	}
	// A SEFAZ exige o par: só o cEANTrib rejeita com 886, e o código da caixa não
	// serve à unidade tributável. Faltando um dos dois, ambos saem SEM GTIN.
	for i := range payload.Items {
		linha := &payload.Items[i]
		if (linha.CodigoBarrasComercial == "") != (linha.CodigoBarrasTributavel == "") {
			linha.CodigoBarrasComercial, linha.CodigoBarrasTributavel = "", ""
		}
	}
	return nil
}

// tipoOuSaida: o tipo da NF-e (0 entrada, 1 saída). A devolução de venda
// emitida pela empresa é NF-e de entrada; o resto é saída.
func tipoOuSaida(t *int) int {
	if t != nil && *t == 0 {
		return 0
	}
	return 1
}

// CodigosFiscaisDeUnidade: o código com que cada unidade do catálogo sai na
// NF-e (units_of_measure.fiscal_code): TONELADA → T, MICROMETRO → UM.
type CodigosFiscaisDeUnidade interface {
	CodigosFiscais(ctx context.Context, codigos ...string) (map[string]string, error)
}

// limiteUnidadeNFe: uCom e uTrib aceitam até 6 caracteres no leiaute.
const limiteUnidadeNFe = 6

// aplicarCodigosFiscaisDeUnidade troca a unidade do cadastro pelo código fiscal
// em uCom e uTrib. A nota levava o código interno: com o catálogo aberto
// (BOBINA, MICROMETRO, TONELADA…), a SEFAZ recusava a unidade com mais de 6
// caracteres e a nota não saía. Unidade que nem traduzida cabe é recusada
// aqui, com o caminho para corrigir, antes de transmitir.
func aplicarCodigosFiscaisDeUnidade(ctx context.Context, fonte CodigosFiscaisDeUnidade, payload *focusnfe.NFEPayload) error {
	pedir := map[string]bool{}
	for _, it := range payload.Items {
		for _, u := range []string{it.UnidadeComercial, it.UnidadeTributavel} {
			if u = strings.ToUpper(strings.TrimSpace(u)); u != "" {
				pedir[u] = true
			}
		}
	}
	if len(pedir) == 0 {
		return nil
	}
	fiscais := map[string]string{}
	if fonte != nil {
		codigos := make([]string, 0, len(pedir))
		for u := range pedir {
			codigos = append(codigos, u)
		}
		var err error
		if fiscais, err = fonte.CodigosFiscais(ctx, codigos...); err != nil {
			return fmt.Errorf("lendo o código fiscal das unidades: %w", err)
		}
	}
	traduzir := func(u string) (string, error) {
		u = strings.ToUpper(strings.TrimSpace(u))
		if u == "" {
			return "", nil
		}
		if f := strings.TrimSpace(fiscais[u]); f != "" {
			u = strings.ToUpper(f)
		}
		if len([]rune(u)) > limiteUnidadeNFe {
			return "", errorsuc.NewValidationError(fmt.Sprintf("a unidade %s tem mais de %d caracteres e a NF-e não aceita: informe o código fiscal dela em Unidades e Conversões (VSUP0110 › Unidades)", u, limiteUnidadeNFe))
		}
		return u, nil
	}
	for i := range payload.Items {
		linha := &payload.Items[i]
		var err error
		if linha.UnidadeComercial, err = traduzir(linha.UnidadeComercial); err != nil {
			return err
		}
		if linha.UnidadeTributavel, err = traduzir(linha.UnidadeTributavel); err != nil {
			return err
		}
	}
	return nil
}

// transportadorNFe: o grupo transporta, se houver transportadora e transporte.
func transportadorNFe(exit *entity.FiscalExit, modFrete int) *focusnfe.NFETransportador {
	t := exit.Transportador
	if t == nil || modFrete == 9 {
		return nil
	}
	return &focusnfe.NFETransportador{CNPJCPF: t.CNPJCPF, Nome: t.Nome, IE: t.IE, Endereco: t.Endereco, Municipio: t.Municipio, UF: t.UF}
}

func entregaNFe(e *entity.LocalEntrega) *focusnfe.NFELocalEntrega {
	if e == nil {
		return nil
	}
	return &focusnfe.NFELocalEntrega{CNPJCPF: e.CNPJCPF, Nome: e.Nome, Logradouro: e.Logradouro, Numero: e.Numero, Complemento: e.Complemento,
		Bairro: e.Bairro, Municipio: e.Municipio, UF: e.UF, CEP: e.CEP}
}
