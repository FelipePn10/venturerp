package fiscal_uc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	seriedom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/serie"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	customerrepo "github.com/FelipePn10/panossoerp/internal/domain/customer/repository"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/engine"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	salesrepo "github.com/FelipePn10/panossoerp/internal/domain/sales_order/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

const (
	NivelImpede  = "IMPEDE"
	NivelAtencao = "ATENCAO"
)

// PreviaNFeUseCase monta a nota como ela será transmitida e lista o que falta.
//
// Não chama a SEFAZ, não muda o status e não grava nada: é seguro rodar quantas
// vezes o time quiser, antes de cada emissão.
type PreviaNFeUseCase struct {
	// CFOPs confere o CFOP de cada linha contra a tabela oficial.
	CFOPs CatalogoCFOP
	// Identificacao: a prévia mostra o GTIN e a unidade tributável que vão à nota.
	Identificacao IdentificacaoFiscalDosItens
	// Unidades: a prévia mostra a unidade como vai no XML (código fiscal).
	Unidades  CodigosFiscaisDeUnidade
	Repo      repository.FiscalRepository
	Auth      ports.AuthService
	Customers customerrepo.CustomerRepository
	Orders    salesrepo.SalesOrderRepository
	// Devolucao, quando presente, liga os itens da devolução de compra à nota
	// de origem (DFeReferenciado), como na transmissão.
	Devolucao *DevolucaoCompraUseCase
	// TiposNota: a prévia mostra a mesma cobrança que a transmissão vai enviar.
	TiposNota LeitorEfeitosTipoNota
	// Efeitos confere, antes da transmissão, se a baixa de estoque vai conseguir
	// converter a unidade da nota para a de estoque. Sem isso a nota seria
	// autorizada na SEFAZ e só a baixa falharia, depois.
	Efeitos *EfeitosNFe
	// Saldos: com o saldo negativo bloqueado, a prévia avisa a falta de estoque
	// antes da transmissão (depois de autorizada, a nota não volta).
	Saldos SaldoParaSaida
	// Reforma resolve alíquotas e cClassTrib como a transmissão resolve.
	Reforma repository.ReformaTributariaRepository
	// Series: linhas de item que controla número de série (pós-venda 3.1).
	Series SeriesDaNota
	// Desenho gera o PDF da prévia no layout do DANFE (imprimir/exportar).
	Desenho DesenhoDaPreviaNFe
}

// DesenhoDaPreviaNFe desenha a prévia em PDF com os mesmos campos da tela.
type DesenhoDaPreviaNFe interface {
	PreviaNFe(d response.PreviaNFeResponse) []byte
}

// PDF é a prévia em PDF: a mesma conferência, para imprimir ou guardar. Passa
// pela mesma permissão e pela mesma montagem da prévia na tela.
func (uc *PreviaNFeUseCase) PDF(ctx context.Context, id int64) (string, []byte, error) {
	if uc.Desenho == nil {
		return "", nil, errorsuc.NewValidationError("a impressão da prévia não está disponível nesta instalação")
	}
	previa, err := uc.Execute(ctx, id)
	if err != nil {
		return "", nil, err
	}
	nome := fmt.Sprintf("previa-nfe-%d.pdf", previa.FiscalExitID)
	if previa.NumeroNF > 0 {
		nome = fmt.Sprintf("previa-nfe-%d-serie-%s.pdf", previa.NumeroNF, previa.Serie)
	}
	return nome, uc.Desenho.PreviaNFe(*previa), nil
}

// SeriesDaNota lê as linhas da nota de item com série e as séries escolhidas.
type SeriesDaNota interface {
	LinhasComSerie(ctx context.Context, fiscalExitID int64) ([]seriedom.LinhaNota, error)
}

// SaldoParaSaida lê o saldo do item no almoxarifado e se ele aceita negativo.
type SaldoParaSaida interface {
	SaldoParaSaida(ctx context.Context, itemCode int64, warehouseID int64) (decimal.Decimal, bool, error)
}

// XML é a prévia no layout da NF-e: o XML que corresponde ao que seria enviado
// à Focus, marcado como prévia (homologação, sem assinatura nem protocolo).
func (uc *PreviaNFeUseCase) XML(ctx context.Context, id int64) (string, []byte, error) {
	if !uc.Auth.CanCreateFiscalExit(ctx) {
		return "", nil, errorsuc.ErrUnauthorized
	}
	m, err := uc.montar(ctx, id)
	if err != nil {
		return "", nil, err
	}
	// Série e número só existem depois da autorização (a Focus define): no
	// rascunho a série gravada é valor de controle, como na prévia da tela.
	numero, serie := numeroDefinitivo(m.exit), serieDefinitiva(m.exit)
	nome := fmt.Sprintf("previa-nfe-%d.xml", m.exit.ID)
	if numero > 0 {
		nome = fmt.Sprintf("previa-nfe-%d-serie-%s.xml", numero, serie)
	}
	return nome, focusnfe.XMLDaPrevia(m.payload, focusnfe.DadosDaPrevia{
		Serie: serie, Numero: numero, IE: derefStr(m.cfg.IEEmpresa), CodigoMunicipio: m.cfg.CodigoMunicipio,
		NomeFantasia: m.cfg.TradeName, Complemento: derefStr(m.cfg.Complemento),
	}), nil
}

// montagemDaPrevia: a nota, as linhas, a configuração e o payload que seria
// enviado à Focus — a mesma montagem para a tela, o PDF e o XML da prévia.
type montagemDaPrevia struct {
	exit        *entity.FiscalExit
	items       []*entity.FiscalExitItem
	cfg         *entity.FiscalConfig
	plano       PlanoDaNota
	efeitosTipo entity.EfeitosDoTipoNota
	rt          TributacaoReforma
	errReforma  error
	payload     focusnfe.NFEPayload
	retrato     []reforma.RetratoItem
}

func (uc *PreviaNFeUseCase) montar(ctx context.Context, id int64) (*montagemDaPrevia, error) {
	exit, err := uc.Repo.GetExitByID(ctx, id)
	if err != nil {
		return nil, err
	}
	items, err := uc.Repo.GetExitItems(ctx, id)
	if err != nil {
		return nil, err
	}
	cfg, err := uc.Repo.GetFiscalConfig(ctx)
	if err != nil {
		return nil, err
	}

	rt, errReforma := resolverReformaDaNota(ctx, uc.Reforma, exit, items, cfg)
	if errReforma != nil {
		if _, ok := errorsuc.AsValidation(errReforma); !ok {
			return nil, errReforma
		}
	}
	exit.ValorIBS, exit.ValorCBS = tributosPorForaDaNota(rt, exit, items, cfg)
	plano, err := resolverPlanoDaNota(ctx, exit, items, uc.Customers, uc.Orders)
	if err != nil {
		return nil, err
	}
	efeitosTipo, err := efeitosDaNota(ctx, uc.TiposNota, exit)
	if err != nil {
		return nil, err
	}
	plano = planoDoTipoNota(plano, efeitosTipo)
	payload, retrato := montarPayloadNFe(exit, items, cfg, plano, rt)
	if fonte, ok := uc.Series.(SeriesPorLinha); ok && uc.Series != nil {
		if err := anexarSeries(ctx, fonte, exit.ID, items, &payload); err != nil {
			return nil, err
		}
	}
	if err := anexarIdentificacao(ctx, uc.Identificacao, items, &payload); err != nil {
		return nil, err
	}
	if uc.Devolucao != nil {
		if err := uc.Devolucao.ReferenciarItens(ctx, exit, items, &payload); err != nil {
			return nil, err
		}
	}
	if err := referenciarDevolucaoDeVenda(ctx, uc.Repo, exit, items, &payload); err != nil {
		return nil, err
	}
	if err := referenciarRemessasDoBeneficiamento(ctx, uc.Repo, exit, &payload); err != nil {
		return nil, err
	}
	completarDadosAdicionais(&payload)
	return &montagemDaPrevia{exit: exit, items: items, cfg: cfg, plano: plano, efeitosTipo: efeitosTipo,
		rt: rt, errReforma: errReforma, payload: payload, retrato: retrato}, nil
}

func (uc *PreviaNFeUseCase) Execute(ctx context.Context, id int64) (*response.PreviaNFeResponse, error) {
	if !uc.Auth.CanCreateFiscalExit(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	m, err := uc.montar(ctx, id)
	if err != nil {
		return nil, err
	}
	exit, items, cfg, payload := m.exit, m.items, m.cfg, m.payload
	plano, efeitosTipo, rt, errReforma, retrato := m.plano, m.efeitosTipo, m.rt, m.errReforma, m.retrato
	payloadJSON, _ := json.MarshalIndent(payload, "", "  ")

	out := &response.PreviaNFeResponse{
		FiscalExitID:     exit.ID,
		NumeroNF:         numeroDefinitivo(exit),
		Serie:            serieDefinitiva(exit),
		Status:           string(exit.Status),
		DataEmissao:      exit.DataEmissao.Format("2006-01-02"),
		NaturezaOperacao: exit.NaturezaOperacao,
		Cfop:             exit.Cfop,
		FinalidadeCompra: exit.FinalidadeCompra,
		Ambiente:         cfg.FocusNfeAmbiente,
		ConsumidorFinal:  payload.ConsumidorFinal == 1,
		SalesOrderCode:   exit.SalesOrderCode,
		ShipmentLoadCode: exit.ShipmentLoadCode,
		PayloadEnviado:   string(payloadJSON),
	}
	if exit.DataSaida != nil {
		out.DataSaida = exit.DataSaida.Format("2006-01-02")
	}
	out.TipoOperacao = "Operação interna (mesmo estado)"
	if payload.LocalDestino == 2 {
		out.TipoOperacao = "Operação interestadual"
	}

	out.Emitente = response.PreviaParteNFe{
		Documento: cfg.CnpjEmpresa, Nome: cfg.RazaoSocial, IE: derefStr(cfg.IEEmpresa),
		Logradouro: cfg.Logradouro, Numero: cfg.Numero, Complemento: derefStr(cfg.Complemento),
		Bairro: cfg.Bairro, Municipio: cfg.Municipio, CodigoMunicipio: cfg.CodigoMunicipio,
		UF: cfg.UFEmpresa, CEP: cfg.CEP, Email: cfg.Email, Telefone: derefStr(cfg.Telefone),
	}
	out.Destinatario = response.PreviaParteNFe{
		Documento: derefStr(exit.CnpjDestinatario), Nome: derefStr(exit.RazaoSocialDestinatario),
		IE: derefStr(exit.IEDestinatario), Logradouro: derefStr(exit.DestLogradouro),
		Numero: derefStr(exit.DestNumero), Complemento: derefStr(exit.DestComplemento),
		Bairro: derefStr(exit.DestBairro), Municipio: derefStr(exit.DestMunicipio),
		CodigoMunicipio: derefStr(exit.DestCodigoMunicipio), UF: derefStr(exit.UFDestinatario),
		CEP: derefStr(exit.DestCEP), Email: derefStr(exit.DestEmail), Telefone: derefStr(exit.DestTelefone),
	}

	for _, it := range items {
		// Mesma unidade que a transmissão usa (buildFocusItems): a da linha,
		// e "UN" só quando a linha não tem.
		unidade := "UN"
		if it.UnidadeComercial != nil && strings.TrimSpace(*it.UnidadeComercial) != "" {
			unidade = strings.ToUpper(strings.TrimSpace(*it.UnidadeComercial))
		}
		out.Itens = append(out.Itens, response.PreviaItemNFe{
			ID: it.ID, Sequence: it.Sequence, ItemCode: it.ItemCode, Descricao: derefStr(it.Description),
			Ncm: derefStr(it.Ncm), Cfop: it.Cfop, UM: unidade,
			Quantidade: it.Quantity.InexactFloat64(), ValorUnit: it.UnitPrice.InexactFloat64(), ValorTotal: it.TotalPrice.InexactFloat64(),
			Origem:  it.OrigemMercadoria,
			CstICMS: derefStr(it.CstICMS), RegraICMSIPI: it.RegraICMSIPIID,
			ReducaoBaseICMSPct: it.ICMSReducaoBasePct.InexactFloat64(), ValorCreditoSimples: it.ValorCreditoSimples.InexactFloat64(),
			ValorICMSDesonerado: it.ICMSValorDesonerado.InexactFloat64(), MotivoDesoneracao: it.ICMSMotivoDesoneracao,
			ValorDIFAL: it.ICMSUFDestValor.InexactFloat64(), ValorFCPUFDest: it.FCPUFDestValor.InexactFloat64(), BaseICMS: it.BaseICMS.InexactFloat64(), AliqICMS: it.AliqICMS.InexactFloat64(), ValorICMS: it.ValorICMS.InexactFloat64(),
			CstIPI: derefStr(it.CstIPI), AliqIPI: it.AliqIPI.InexactFloat64(), ValorIPI: it.ValorIPI.InexactFloat64(),
			CstPIS: derefStr(it.CstPIS), ValorPIS: it.ValorPIS.InexactFloat64(),
			CstCOFINS: derefStr(it.CstCOFINS), ValorCOFINS: it.ValorCOFINS.InexactFloat64(),
			BaseICMSST: it.BaseICMSST.InexactFloat64(), ValorICMSST: it.ValorICMSST.InexactFloat64(), MVA: it.MVA.InexactFloat64(),
		})
		for _, r := range retrato {
			if r.ItemID != it.ID {
				continue
			}
			linha := &out.Itens[len(out.Itens)-1]
			linha.CSTIBSCBS, linha.ClassTrib, linha.OrigemClassTrib = r.Grupo.CST, r.Grupo.ClassTrib, r.Origem
			linha.BaseIBSCBS, linha.ValorIBS = r.Grupo.Base.InexactFloat64(), r.Grupo.IBS.InexactFloat64()
			linha.ValorCBS, linha.AliqEfetivaCBS = r.Grupo.CBS.Valor.InexactFloat64(), r.Grupo.CBS.AliquotaEfetiva.InexactFloat64()
		}
	}

	out.Totais = response.PreviaTotaisNFe{
		ValorProdutos: exit.ValorProdutos.InexactFloat64(), ValorFrete: exit.ValorFrete.InexactFloat64(), ValorSeguro: exit.ValorSeguro.InexactFloat64(),
		ValorDesconto: exit.ValorDesconto.InexactFloat64(), ValorIPI: exit.ValorIPI.InexactFloat64(), ValorICMS: exit.ValorICMS.InexactFloat64(),
		BaseICMSST: exit.BaseICMSST.InexactFloat64(), ValorICMSST: exit.ValorICMSST.InexactFloat64(),
		ValorPIS: exit.ValorPIS.InexactFloat64(), ValorCOFINS: exit.ValorCOFINS.InexactFloat64(), ValorTotalNF: exit.ValorTotal.InexactFloat64(),
		Conferencia: fmt.Sprintf(
			"produtos %s + IPI %s + ICMS-ST %s + frete %s + seguro %s − desconto %s = %s (o ICMS próprio, %s, está embutido no preço e não soma)",
			reais(exit.ValorProdutos), reais(exit.ValorIPI), reais(exit.ValorICMSST), reais(exit.ValorFrete),
			reais(exit.ValorSeguro), reais(exit.ValorDesconto), reais(exit.ValorTotal), reais(exit.ValorICMS)),
	}
	if t := payload.TotaisIBSCBS; t != nil {
		out.Totais.ValorIBS, out.Totais.ValorCBS = t.IBS, t.CBS
		v := t.TotalNota
		out.Totais.ValorTotalComTributos = &v
		out.Totais.Conferencia += fmt.Sprintf("; com IBS %s e CBS %s por fora, o cliente paga %s (vNFTot)",
			reais(decimal.NewFromFloat(t.IBS)), reais(decimal.NewFromFloat(t.CBS)), reais(decimal.NewFromFloat(t.TotalNota)))
	}

	out.Pagamento = response.PreviaPagamentoNFe{
		CondicaoCode: plano.CondicaoCode, CondicaoDescricao: plano.CondicaoDescricao,
		Origem: rotuloOrigemCondicao(plano.Origem), Aviso: plano.Aviso,
	}
	for _, p := range plano.Parcelas {
		valor, _ := p.Valor.Float64()
		pct, _ := p.Percentual.Float64()
		out.Pagamento.Parcelas = append(out.Pagamento.Parcelas, response.PreviaParcelaNFe{
			Numero: p.Numero, Percentual: pct, Valor: valor,
			Vencimento: p.Vencimento.Format("2006-01-02"), Descricao: p.Descricao,
			FormaPagamentoNF: rotuloFormaPagamento(formaPagamentoNFe(p)), Estimado: p.Estimado,
		})
	}

	out.Pendencias = conferirNota(exit, items, cfg, plano)
	out.Pendencias = append(out.Pendencias, conferirDocumentoDaNota(exit, items, cfg, time.Now())...)
	out.Pendencias = append(out.Pendencias, conferirTributacao(exit, items, cfg)...)
	pendCFOP, err := conferirCFOPs(ctx, uc.CFOPs, exit, items, &payload)
	if err != nil {
		return nil, err
	}
	out.Pendencias = append(out.Pendencias, pendCFOP...)
	divPedido, err := divergenciasDoPedido(ctx, uc.Orders, exit, items)
	if err != nil {
		return nil, err
	}
	out.Pendencias = append(out.Pendencias, divPedido...)
	// A mesma tradução da transmissão, numa cópia: a prévia mostra a unidade como
	// vai no XML e acusa aqui a que a SEFAZ recusaria.
	copia := payload
	copia.Items = append([]focusnfe.NFEItem(nil), payload.Items...)
	if err := aplicarCodigosFiscaisDeUnidade(ctx, uc.Unidades, &copia); err != nil {
		if _, validacao := errorsuc.AsValidation(err); !validacao {
			return nil, err
		}
		out.Pendencias = append(out.Pendencias, response.PreviaPendenciaNFe{
			Nivel: NivelImpede, Campo: "itens.unidade", Mensagem: err.Error(),
			ComoResolver: "informe o código fiscal da unidade (até 6 caracteres) em VSUP0110 › Unidades",
		})
	} else if len(copia.Items) == len(out.Itens) {
		for i := range out.Itens {
			if u := copia.Items[i].UnidadeComercial; u != "" {
				out.Itens[i].UM = u
			}
		}
	}
	if errReforma != nil {
		out.Pendencias = append(out.Pendencias, response.PreviaPendenciaNFe{
			Nivel: NivelImpede, Campo: "itens.ibs_cbs", Mensagem: errReforma.Error(),
			ComoResolver: "ajuste em VFIS0670 — Reforma Tributária (alíquotas do ano, cClassTrib do CFOP) ou o cClassTrib da classificação fiscal/linha da nota",
		})
	}
	out.Pendencias = append(out.Pendencias, avisoPISCOFINSExtintos(exit, items)...)
	out.Pendencias = append(out.Pendencias, avisoSimples2027(exit, cfg, rt)...)
	out.Pendencias = append(out.Pendencias, avisoDevolucaoAcimaDoCredito(exit, items, payload.Items, rt)...)
	out.Pendencias = append(out.Pendencias, avisoCFOPEspecialNoPadrao(items, rt)...)
	// SUFRAMA vencida ou com dígito errado: não vai para a nota (a SEFAZ recusaria).
	if exit.CustomerCode != nil && uc.Customers != nil && (exit.SuframaDestinatario == nil || *exit.SuframaDestinatario == "") {
		if c, err := uc.Customers.GetCustomerByCode(ctx, *exit.CustomerCode); err == nil && c != nil && c.SuframaCode != nil &&
			soDigitos(*c.SuframaCode) != "" && SuframaValida(c.SuframaCode, c.SuframaExpiry, time.Now()) == "" {
			out.Pendencias = append(out.Pendencias, response.PreviaPendenciaNFe{
				Nivel: NivelAtencao, Campo: "suframa_destinatario",
				Mensagem:     fmt.Sprintf("a inscrição SUFRAMA do cliente (%s) está vencida ou com o dígito errado e não vai na nota", *c.SuframaCode),
				ComoResolver: "confira a inscrição e a validade na VCLI0500 → Fiscal e gere a nota de novo",
			})
		}
	}
	if rt.SomenteAtual {
		out.Pendencias = append(out.Pendencias, response.PreviaPendenciaNFe{
			Nivel: NivelAtencao, Campo: "itens.ibs_cbs",
			Mensagem:     "a empresa está emitindo só com o modelo atual: a nota sai sem o grupo IBS/CBS, obrigatório no regime normal desde 2026",
			ComoResolver: "volte o modo para Automático em VFIS0670 — Reforma Tributária assim que o motivo do desligamento for resolvido",
		})
	}
	if uc.Series != nil {
		linhas, err := uc.Series.LinhasComSerie(ctx, exit.ID)
		if err != nil {
			return nil, err
		}
		for _, msg := range seriedom.PendenciasDaNota(linhas) {
			out.Pendencias = append(out.Pendencias, response.PreviaPendenciaNFe{Nivel: NivelImpede, Campo: "itens.numero_serie", Mensagem: msg,
				ComoResolver: "escolha as séries da linha na prévia (em estoque); para cadastrar séries, use VATC0100 — Base Instalada"})
		}
		if len(linhas) > 0 && exit.CustomerCode == nil {
			out.Pendencias = append(out.Pendencias, response.PreviaPendenciaNFe{Nivel: NivelImpede, Campo: "customer_code",
				Mensagem:     "a nota tem item com número de série e não está ligada a um cliente do cadastro: a série não tem a quem ser vinculada",
				ComoResolver: "gere a nota a partir do pedido de venda ou informe o cliente do cadastro"})
		}
	}
	if uc.Efeitos != nil && uc.Saldos != nil && efeitosTipo.MovimentaEstoque && efeitosTipo.Tipo != entity.TipoNotaVendaConsignacao {
		faltas, err := uc.faltasDeEstoque(ctx, exit, items)
		if err != nil {
			return nil, err
		}
		out.Pendencias = append(out.Pendencias, faltas...)
	}
	if uc.Efeitos != nil && efeitosTipo.MovimentaEstoque {
		if _, err := uc.Efeitos.quantidadesEmEstoque(ctx, items); err != nil {
			if _, ok := errorsuc.AsValidation(err); !ok {
				return nil, err
			}
			out.Pendencias = append(out.Pendencias, response.PreviaPendenciaNFe{
				Nivel: NivelImpede, Campo: "itens.unidade", Mensagem: err.Error(),
				ComoResolver: "cadastre a conversão de unidade do item em VSUP0110 — Conversão de UM por Item, ou emita a nota na unidade de estoque",
			})
		}
	}
	out.PodeAutorizar = true
	for _, p := range out.Pendencias {
		if p.Nivel == NivelImpede {
			out.PodeAutorizar = false
			break
		}
	}
	return out, nil
}

// ConferirEstoqueParaTransmitir aplica na transmissão a conferência de saldo
// que a prévia já mostrava. A prévia avisava ("a baixa seria recusada depois da
// autorização") mas a transmissão não olhava: quem autorizava direto ficava com
// a nota na SEFAZ e o estoque sem baixar, preso numa pendência. Devolve a
// primeira falta como recusa, com o que fazer.
func (uc *PreviaNFeUseCase) ConferirEstoqueParaTransmitir(ctx context.Context, exit *entity.FiscalExit, items []*entity.FiscalExitItem) error {
	if uc == nil || uc.Efeitos == nil || uc.Saldos == nil {
		return nil
	}
	efeitosTipo, err := efeitosDaNota(ctx, uc.TiposNota, exit)
	if err != nil {
		return err
	}
	if !efeitosTipo.MovimentaEstoque || efeitosTipo.Tipo == entity.TipoNotaVendaConsignacao {
		return nil
	}
	faltas, err := uc.faltasDeEstoque(ctx, exit, items)
	if err != nil {
		return err
	}
	if len(faltas) == 0 {
		return nil
	}
	msg := faltas[0].Mensagem + " — " + faltas[0].ComoResolver
	if len(faltas) > 1 {
		msg += fmt.Sprintf(" (e mais %d item(ns) na mesma situação)", len(faltas)-1)
	}
	return errorsuc.NewValidationError(msg)
}

// faltasDeEstoque soma, por item e almoxarifado, o que a nota vai baixar (na
// unidade de estoque) e compara com o saldo. Unidade sem conversão é apontada
// à parte (quantidadesEmEstoque), então aqui ela é ignorada.
func (uc *PreviaNFeUseCase) faltasDeEstoque(ctx context.Context, exit *entity.FiscalExit, items []*entity.FiscalExitItem) ([]response.PreviaPendenciaNFe, error) {
	depositos, err := uc.Efeitos.depositos(ctx, exit, items)
	if err != nil {
		return nil, err
	}
	quantidades, err := uc.Efeitos.quantidadesEmEstoque(ctx, items)
	if err != nil {
		if _, ok := errorsuc.AsValidation(err); !ok {
			return nil, err
		}
		quantidades = map[int64]decimal.Decimal{}
	}
	type chave struct{ item, almox int64 }
	necessario := map[chave]decimal.Decimal{}
	var ordem []chave
	for _, it := range items {
		if it.ItemCode == nil {
			continue
		}
		k := chave{*it.ItemCode, depositos[*it.ItemCode]}
		if k.almox == 0 {
			// Sem almoxarifado no pedido nem no cadastro, a baixa depois da
			// autorização não teria de onde sair — e a nota já estaria na SEFAZ.
			if _, ja := necessario[k]; !ja {
				ordem = append(ordem, k)
				necessario[k] = decimal.Zero
			}
			continue
		}
		q := it.Quantity
		if v, ok := quantidades[it.ID]; ok {
			q = v
		}
		if _, ok := necessario[k]; !ok {
			ordem = append(ordem, k)
		}
		necessario[k] = necessario[k].Add(q)
	}
	var out []response.PreviaPendenciaNFe
	for _, k := range ordem {
		if k.almox == 0 {
			out = append(out, response.PreviaPendenciaNFe{
				Nivel: NivelImpede, Campo: "itens.almoxarifado",
				Mensagem:     fmt.Sprintf("o item %d não tem almoxarifado no pedido nem no cadastro: a baixa de estoque não teria de onde sair", k.item),
				ComoResolver: "informe o almoxarifado na linha do pedido de venda ou o almoxarifado padrão no cadastro do item (VENT0200)",
			})
			continue
		}
		saldo, permite, err := uc.Saldos.SaldoParaSaida(ctx, k.item, k.almox)
		if err != nil {
			return nil, err
		}
		if permite || saldo.GreaterThanOrEqual(necessario[k]) {
			continue
		}
		out = append(out, response.PreviaPendenciaNFe{
			Nivel: NivelImpede, Campo: "itens.estoque",
			Mensagem: fmt.Sprintf("o item %d tem %s em estoque no almoxarifado %d e a nota baixa %s: a baixa seria recusada depois da autorização",
				k.item, saldo.String(), k.almox, necessario[k].String()),
			ComoResolver: "lance a entrada (produção ou compra) antes de emitir, ou permita saldo negativo no cadastro do almoxarifado (VENT0800)",
		})
	}
	return out, nil
}

// conferirNota é a conferência que antes só existia na recusa da SEFAZ.
//
// A ordem das verificações segue a da nota: primeiro o que impede transmitir,
// depois o que passa mas tem consequência.
func conferirNota(
	exit *entity.FiscalExit,
	items []*entity.FiscalExitItem,
	cfg *entity.FiscalConfig,
	plano PlanoDaNota,
) []response.PreviaPendenciaNFe {
	var p []response.PreviaPendenciaNFe
	impede := func(campo, msg, como string) {
		p = append(p, response.PreviaPendenciaNFe{Nivel: NivelImpede, Campo: campo, Mensagem: msg, ComoResolver: como})
	}
	atencao := func(campo, msg, como string) {
		p = append(p, response.PreviaPendenciaNFe{Nivel: NivelAtencao, Campo: campo, Mensagem: msg, ComoResolver: como})
	}

	// ── Situação da nota
	if exit.Status != entity.ExitStatusDraft && exit.Status != entity.ExitStatusAwaitingAuthorization && exit.Status != entity.ExitStatusRejected {
		impede("status", fmt.Sprintf("a nota está %s e só rascunho ou rejeitada pode ser transmitida", situacaoDaNota(exit.Status)),
			"gere uma nova nota; nota autorizada se resolve por cancelamento ou carta de correção")
	}

	// ── Provedor
	if cfg.FocusNfeToken == nil || strings.TrimSpace(*cfg.FocusNfeToken) == "" {
		impede("token_focus", "o token da Focus NF-e não está configurado, então a nota não pode ser transmitida",
			"informe o token em VFIS0100 — Configuração Fiscal")
	}
	if strings.EqualFold(cfg.FocusNfeAmbiente, "homologacao") {
		atencao("ambiente", "o ambiente é HOMOLOGAÇÃO: a nota é um teste e não tem valor fiscal",
			"para valer de verdade, troque o ambiente para produção em VFIS0100 — Configuração Fiscal")
	}

	// ── Emitente
	exigir := func(valor, campo, rotulo, tela string) {
		if campoSemValor(valor) {
			impede(campo, fmt.Sprintf("%s não está preenchido e a NF-e exige esse campo", rotulo), tela)
		}
	}
	telaFiscal := "preencha em VFIS0100 — Configuração Fiscal"
	exigir(cfg.CnpjEmpresa, "emitente.cnpj", "o CNPJ da empresa", telaFiscal)
	exigir(cfg.RazaoSocial, "emitente.razao_social", "a razão social da empresa", telaFiscal)
	exigir(derefStr(cfg.IEEmpresa), "emitente.ie", "a inscrição estadual da empresa", telaFiscal)
	exigir(cfg.Logradouro, "emitente.logradouro", "o logradouro da empresa", telaFiscal)
	exigir(cfg.Numero, "emitente.numero", "o número do endereço da empresa", telaFiscal)
	exigir(cfg.Bairro, "emitente.bairro", "o bairro da empresa", telaFiscal)
	exigir(cfg.Municipio, "emitente.municipio", "o município da empresa", telaFiscal)
	exigir(cfg.UFEmpresa, "emitente.uf", "a UF da empresa", telaFiscal)
	exigir(cfg.CEP, "emitente.cep", "o CEP da empresa", telaFiscal)
	if codigoMunicipioVazio(cfg.CodigoMunicipio) {
		// A NF-e sai sem ele (o provedor resolve o município pelo nome + UF), mas
		// CT-e, NFS-e e SPED levam o código direto no arquivo.
		atencao("emitente.codigo_municipio",
			"o código IBGE do município da empresa está zerado; a NF-e sai, mas CT-e, NFS-e e os arquivos do SPED (EFD e ECD) vão com código inválido",
			"informe o código IBGE do município em VFIS0100 — Configuração Fiscal (a lista oficial está em ibge.gov.br)")
	}

	// ── Destinatário
	exigirDest := func(valor *string, campo, rotulo string) {
		if valor == nil || strings.TrimSpace(*valor) == "" {
			impede(campo, fmt.Sprintf("%s não está preenchido e a NF-e exige esse campo", rotulo),
				"informe na própria nota ou complete o endereço do cliente em VCLI0500 — Cadastro de Cliente e gere a nota novamente")
		}
	}
	exigirDest(exit.CnpjDestinatario, "destinatario.documento", "o CNPJ/CPF do destinatário")
	exigirDest(exit.RazaoSocialDestinatario, "destinatario.nome", "o nome do destinatário")
	exigirDest(exit.DestLogradouro, "destinatario.logradouro", "o logradouro do destinatário")
	exigirDest(exit.DestNumero, "destinatario.numero", "o número do endereço do destinatário")
	exigirDest(exit.DestBairro, "destinatario.bairro", "o bairro do destinatário")
	exigirDest(exit.DestMunicipio, "destinatario.municipio", "o município do destinatário")
	exigirDest(exit.UFDestinatario, "destinatario.uf", "a UF do destinatário")
	exigirDest(exit.DestCEP, "destinatario.cep", "o CEP do destinatário")
	if exit.IEDestinatario == nil || strings.TrimSpace(*exit.IEDestinatario) == "" || *exit.IEDestinatario == "ISENTO" {
		atencao("destinatario.ie",
			"o destinatário está sem inscrição estadual, então a nota sai como consumidor final não contribuinte",
			"se o cliente é contribuinte, informe a inscrição estadual em VCLI0500 — Cadastro de Cliente; isso muda o cálculo do ICMS e do DIFAL")
	}
	if exit.DestEmail == nil || strings.TrimSpace(*exit.DestEmail) == "" {
		atencao("destinatario.email", "o destinatário não tem e-mail, então não receberá a nota automaticamente",
			"cadastre um contato com e-mail em VCLI0500 — Cadastro de Cliente")
	}

	// ── Operação e itens
	exigir(exit.NaturezaOperacao, "natureza_operacao", "a natureza da operação", "informe na própria nota")
	if len(items) == 0 {
		impede("itens", "a nota não tem nenhum item", "inclua os itens antes de emitir")
	}
	for _, it := range items {
		ref := fmt.Sprintf("item %d", it.Sequence)
		if it.Ncm == nil || strings.TrimSpace(*it.Ncm) == "" {
			impede(fmt.Sprintf("itens[%d].ncm", it.Sequence),
				fmt.Sprintf("%s está sem NCM e a SEFAZ recusa nota com item sem classificação fiscal", ref),
				"preencha a classificação fiscal do item em VENT0200 — Cadastro de Itens, aba Contábil, campo Classif. Fiscal Venda")
		} else if d := engine.NormalizarNCM(*it.Ncm); len(d) != 8 {
			// Vale apontar aqui: NCM torto só apareceria na recusa da SEFAZ, depois de
			// a nota já ter consumido numeração.
			impede(fmt.Sprintf("itens[%d].ncm", it.Sequence),
				fmt.Sprintf("%s tem o NCM %q, com %d dígitos — o NCM tem 8", ref, *it.Ncm, len(d)),
				"corrija a classificação fiscal do item em VENT0200 — Cadastro de Itens, aba Contábil, conferindo o código na tabela TIPI")
		}
		if strings.TrimSpace(it.Cfop) == "" {
			impede(fmt.Sprintf("itens[%d].cfop", it.Sequence), fmt.Sprintf("%s está sem CFOP", ref),
				"informe o CFOP da operação na nota (venda no estado 5101/5102, fora do estado 6101/6102)")
		}
		if !it.Quantity.IsPositive() {
			impede(fmt.Sprintf("itens[%d].quantidade", it.Sequence), fmt.Sprintf("%s está com quantidade zero", ref),
				"corrija a quantidade do item")
		}
		if !it.UnitPrice.IsPositive() {
			impede(fmt.Sprintf("itens[%d].valor_unitario", it.Sequence), fmt.Sprintf("%s está com preço zero", ref),
				"informe o preço do item; verifique se há preço vigente na tabela de venda em VCST0202")
		}
		if it.ValorICMSST.IsPositive() {
			atencao(fmt.Sprintf("itens[%d].cest", it.Sequence),
				fmt.Sprintf("%s tem ICMS-ST calculado; itens com substituição tributária normalmente exigem CEST", ref),
				"informe o CEST na classificação fiscal do item em VENT0200 — Cadastro de Itens, aba Contábil")
		}
	}

	// ── Totais
	if !exit.ValorTotal.IsPositive() {
		impede("valor_total", "o valor total da nota é zero", "verifique preços e quantidades dos itens")
	}

	// ── Pagamento
	if plano.Aviso != "" {
		atencao("pagamento", "a condição de pagamento não pôde ser dividida em parcelas: "+plano.Aviso,
			"ajuste os percentuais das parcelas na VFIN0110 — Condições de Pagamento; a nota sai como parcela única enquanto isso")
	}
	if plano.Origem == "SEM_CONDICAO" {
		atencao("pagamento", "a nota não tem condição de pagamento, então sai como à vista e gera um único título", comoInformarACondicao(exit))
	}
	for _, parcela := range plano.Parcelas {
		if parcela.Estimado {
			atencao("pagamento",
				fmt.Sprintf("a parcela %d conta da entrega ou do faturamento e essa data não está definida: o vencimento mostrado é projetado", parcela.Numero),
				"informe a data de saída da nota para o vencimento sair correto")
		}
	}

	// ── Efeitos fora da nota
	// A nota de beneficiamento devolve material do cliente e se liga à remessa,
	// não ao estoque próprio: o aviso de pedido e estoque não vale para ela.
	// A leitura da nota não traz o vínculo com a remessa: vale a origem gravada.
	beneficiamento := exit.CustomerMaterialRemittanceID != nil || (exit.SourceType != nil && *exit.SourceType == "BENEFICIAMENTO")
	if exit.SalesOrderCode == nil && !beneficiamento {
		atencao("pedido_de_venda",
			// A baixa de estoque acontece de qualquer forma (efeitos da
			// autorização): o que falta sem pedido é o faturamento e a reserva.
			"a nota não está vinculada a um pedido de venda: o estoque é baixado pela nota, mas nenhum pedido é marcado como faturado nem tem as reservas consumidas",
			"fature a partir do pedido ou da carga (aba Cargas da VEXP0100 — Faturar carga) para o pedido e as reservas acompanharem a nota")
	}

	return p
}

func codigoMunicipioVazio(codigo string) bool {
	codigo = strings.TrimSpace(codigo)
	if codigo == "" {
		return true
	}
	for _, r := range codigo {
		if r != '0' {
			return false
		}
	}
	return true
}

func rotuloOrigemCondicao(origem string) string {
	switch origem {
	case "PEDIDO_DE_VENDA":
		return "condição de pagamento do pedido de venda"
	case "SEM_COBRANCA":
		return "sem cobrança: a nota não gera duplicata (sem pagamento)"
	default:
		return "sem condição de pagamento (à vista)"
	}
}

func rotuloFormaPagamento(codigo string) string {
	switch codigo {
	case "01":
		return "01 — Dinheiro"
	case "02":
		return "02 — Cheque"
	case "03":
		return "03 — Cartão de crédito"
	case "04":
		return "04 — Cartão de débito"
	case "15":
		return "15 — Boleto bancário"
	case "16":
		return "16 — Transferência bancária"
	case "17":
		return "17 — PIX"
	default:
		return codigo + " — Outros"
	}
}

func reais(v decimal.Decimal) string {
	return "R$ " + strings.Replace(v.StringFixed(2), ".", ",", 1)
}

// CBenefIndustrializacaoSP: suspensão (CST 50) e diferimento (CST 51) da
// industrialização por encomenda em SP — art. 402 do RICMS/SP e Portaria CAT
// 22/2007 (tabela cBenef da SEFAZ-SP). Sem ele a SEFAZ-SP rejeita a nota (930).
const CBenefIndustrializacaoSP = "SP054020"

// ufExigeBeneficioFiscal: UFs em que a SEFAZ exige o cBenef nos CSTs com
// benefício (NT 2019.001 e regras próprias de cada estado).
var ufExigeBeneficioFiscal = map[string]bool{"PR": true, "RS": true, "RJ": true, "SC": true, "GO": true, "DF": true, "SP": true}

// campoSemValor reconhece também o que o cadastro da empresa grava enquanto
// ninguém preencheu ("A preencher", CEP zerado): a SEFAZ aceitaria, e o endereço
// de mentira sairia impresso na nota.
func campoSemValor(valor string) bool {
	v := strings.TrimSpace(valor)
	return v == "" || strings.EqualFold(v, "A preencher") || v == "00000000"
}

// comoInformarACondicao: a condição é sempre do pedido (a mig. 489 tirou a do
// cliente); a nota a lê do pedido de novo na prévia e na transmissão.
func comoInformarACondicao(exit *entity.FiscalExit) string {
	beneficiamento := exit.SourceType != nil && *exit.SourceType == OrigemBeneficiamento
	switch {
	case beneficiamento && exit.SalesOrderCode == nil:
		return "esta nota de beneficiamento não está ligada a um pedido: descarte o rascunho, vincule o pedido de beneficiamento à remessa em VBEN0100 — Beneficiamento (botão Vincular pedido) e fature de novo; a condição de pagamento vem do pedido"
	case beneficiamento:
		return "informe a condição de pagamento no pedido de beneficiamento da remessa, em VVND0200 — Pedido de Venda, campo Cond. pagamento"
	default:
		return "informe a condição de pagamento no pedido em VVND0200 — Pedido de Venda, campo Cond. pagamento (dá para trocar até o pedido ser faturado)"
	}
}
