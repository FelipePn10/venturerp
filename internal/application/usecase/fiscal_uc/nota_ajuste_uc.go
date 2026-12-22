package fiscal_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
)

// NotaDeAjusteUseCase: nota de crédito e nota de débito da reforma tributária
// (NT 2025.002, finNFe 5 e 6). Em 2027 o IBS/CBS destacado numa venda só se
// reduz pela nota de crédito (desconto concedido depois da nota: tipo 04,
// redução de valores) e só se acrescenta pela de débito (multa e juros
// cobrados do cliente: tipo 04). As duas levam só o IBS/CBS, referenciam a
// venda na capa e são transmitidas pela tela da NF-e como as outras.
//
// Crédito é nota de entrada (tpNF 0, CFOP 1949/2949); débito, de saída (tpNF
// 1, CFOP 5949/6949). Cada linha leva o cClassTrib que a linha da venda levou
// e o valor ajustado como base.
type NotaDeAjusteUseCase struct {
	Fiscal  repository.FiscalRepository
	Ajustes repository.NotaAjusteRepository
	Auth    ports.AuthService
	Agora   func() time.Time
	// Contabil lança a nota autorizada (sem ele, só o fiscal e o financeiro).
	Contabil SaidaContabil
}

type NotaDeAjusteDTO struct {
	FiscalExitID int64 `json:"fiscal_exit_id"`
	// Tipo: CREDITO ou DEBITO. Codigo: tpNFCredito/tpNFDebito ("04").
	Tipo   string                `json:"tipo"`
	Codigo string                `json:"codigo"`
	Motivo string                `json:"motivo"`
	Itens  []NotaDeAjusteItemDTO `json:"itens"`
	// DataFato: crédito 01, data em que a multa/os juros foram pagos ao
	// cliente (AAAA-MM-DD) — vira a data de emissão (NT 2025.002).
	DataFato *string `json:"data_fato,omitempty"`
}

type NotaDeAjusteItemDTO struct {
	FiscalExitItemID int64           `json:"fiscal_exit_item_id"`
	Valor            decimal.Decimal `json:"valor"`
}

// tiposDeAjuste: os tipos que o sistema emite. Os demais (cooperativa,
// sucessão, perda em estoque, Zona Franca, desenquadramento do Simples) são
// recusados com mensagem.
var tiposDeAjuste = map[int]map[string]string{
	entity.FinalidadeNotaCredito: {
		"01": "multa e juros",
		"03": "retorno por recusa total na entrega",
		"04": "redução de valores",
		"06": "retorno por recusa parcial na entrega",
	},
	entity.FinalidadeNotaDebito: {"04": "multa e juros"},
}

const (
	creditoMultaJuros  = "01"
	creditoRecusaTotal = "03"
)

func (uc *NotaDeAjusteUseCase) agora() time.Time {
	if uc.Agora != nil {
		return uc.Agora()
	}
	return time.Now()
}

// Criar grava a nota de crédito/débito em rascunho.
func (uc *NotaDeAjusteUseCase) Criar(ctx context.Context, dto NotaDeAjusteDTO) (*response.FiscalExitResponse, error) {
	if !uc.Auth.CanCreateFiscalExit(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	por, err := uc.Auth.UserID(ctx)
	if err != nil || por == uuid.Nil {
		return nil, errorsuc.ErrUnauthorized
	}
	finalidade := map[string]int{"CREDITO": entity.FinalidadeNotaCredito, "DEBITO": entity.FinalidadeNotaDebito}[strings.ToUpper(strings.TrimSpace(dto.Tipo))]
	codigo := strings.TrimSpace(dto.Codigo)
	descricao, ok := tiposDeAjuste[finalidade][codigo]
	if finalidade == 0 || !ok {
		return nil, errorsuc.NewValidationError("tipo de nota de ajuste não emitido pelo sistema: use crédito 01 (multa e juros), 03 (recusa total), 04 (redução de valores) ou 06 (recusa parcial), ou débito 04 (multa e juros)")
	}
	credito := finalidade == entity.FinalidadeNotaCredito
	if credito && codigo == creditoRecusaTotal {
		dto.Itens = nil // recusa total: todas as linhas, pelo que resta (abaixo)
	} else if len(dto.Itens) == 0 {
		return nil, errorsuc.NewValidationError("informe ao menos uma linha da venda com o valor ajustado")
	}
	venda, err := uc.Fiscal.GetExitByID(ctx, dto.FiscalExitID)
	if err != nil {
		return nil, err
	}
	if err := conferirVendaAjustavel(venda); err != nil {
		return nil, err
	}
	emissao := uc.agora()
	if credito && codigo == creditoMultaJuros {
		if emissao, err = dataDoPagamento(dto.DataFato, venda.DataEmissao, emissao); err != nil {
			return nil, err
		}
	}
	linhas, err := uc.Fiscal.GetExitItems(ctx, venda.ID)
	if err != nil {
		return nil, err
	}
	porID := make(map[int64]*entity.FiscalExitItem, len(linhas))
	for _, l := range linhas {
		porID[l.ID] = l
	}
	anteriores, err := uc.Ajustes.AjustadoPorLinha(ctx, venda.ID, finalidade)
	if err != nil {
		return nil, err
	}
	var devolvido map[int64]decimal.Decimal
	if credito {
		if devolvido, err = uc.Ajustes.DevolvidoPorLinha(ctx, venda.ID); err != nil {
			return nil, err
		}
	}
	if credito && codigo == creditoRecusaTotal {
		for _, l := range linhas {
			if resta := l.TotalPrice.Sub(anteriores[l.ID]).Sub(devolvido[l.ID]); resta.IsPositive() {
				dto.Itens = append(dto.Itens, NotaDeAjusteItemDTO{FiscalExitItemID: l.ID, Valor: resta})
			}
		}
		if len(dto.Itens) == 0 {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("a NF-e %d já foi toda creditada: não resta valor para a recusa total", venda.NumeroNF))
		}
	}
	var total decimal.Decimal
	itens := make([]*entity.FiscalExitItem, 0, len(dto.Itens))
	vistas := map[int64]bool{}
	for i, d := range dto.Itens {
		o := porID[d.FiscalExitItemID]
		if o == nil || vistas[d.FiscalExitItemID] {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("a linha %d não é da NF-e %d (ou foi informada duas vezes)", d.FiscalExitItemID, venda.NumeroNF))
		}
		vistas[d.FiscalExitItemID] = true
		valor := d.Valor.Round(2)
		if !valor.IsPositive() {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("linha %d: informe o valor do ajuste, maior que zero", o.Sequence))
		}
		if credito && codigo != creditoMultaJuros {
			if resta := o.TotalPrice.Sub(anteriores[o.ID]).Sub(devolvido[o.ID]); valor.GreaterThan(resta) {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("linha %d: o crédito de %s passa do que resta da linha (%s de %s, já descontados devoluções e créditos)",
					o.Sequence, reais(valor), reais(decimal.Max(resta, decimal.Zero)), reais(o.TotalPrice)))
			}
		}
		cfop, err := cfopDoAjuste(o.Cfop, credito)
		if err != nil {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("linha %d: %s", o.Sequence, err.Error()))
		}
		qtd, unit := o.Quantity, valor
		if qtd.IsPositive() {
			unit = valor.Div(qtd).Round(10)
		} else {
			qtd = decimal.NewFromInt(1)
		}
		origem := o.ID
		it := &entity.FiscalExitItem{Sequence: i + 1, ItemCode: o.ItemCode, Ncm: o.Ncm, Cfop: cfop, Quantity: qtd, UnitPrice: unit, TotalPrice: valor,
			OrigemMercadoria: o.OrigemMercadoria, Description: o.Description, UnidadeComercial: o.UnidadeComercial, CodigoProduto: o.CodigoProduto,
			FiscalExitItemOrigemID: &origem, ClassTribIBSCBS: classTribDaVenda(o)}
		itens = append(itens, it)
		total = total.Add(valor)
	}
	tipoDoc := 1
	if credito {
		tipoDoc = 0
	}
	natureza := map[bool]string{true: "Nota de crédito - " + descricao, false: "Nota de débito - " + descricao}[credito]
	info := fmt.Sprintf("%s referente à NF-e %d, chave %s (LC 214/2025; NT 2025.002).", natureza, venda.NumeroNF, *venda.ChaveAcesso)
	if m := strings.TrimSpace(dto.Motivo); m != "" {
		info += " Motivo: " + m
	}
	src, vendaID := "NOTA_AJUSTE", venda.ID
	nota := &entity.FiscalExit{
		Serie: venda.Serie, DataEmissao: emissao, Cfop: itens[0].Cfop, NaturezaOperacao: natureza,
		CnpjDestinatario: venda.CnpjDestinatario, RazaoSocialDestinatario: venda.RazaoSocialDestinatario, IEDestinatario: venda.IEDestinatario, UFDestinatario: venda.UFDestinatario,
		DestLogradouro: venda.DestLogradouro, DestNumero: venda.DestNumero, DestComplemento: venda.DestComplemento, DestBairro: venda.DestBairro,
		DestMunicipio: venda.DestMunicipio, DestCodigoMunicipio: venda.DestCodigoMunicipio, DestCEP: venda.DestCEP, DestEmail: venda.DestEmail, DestTelefone: venda.DestTelefone,
		CustomerCode: venda.CustomerCode, Finalidade: finalidade, NFeReferenciada: venda.ChaveAcesso,
		TipoNotaAjuste: &codigo, NotaAjustadaID: &vendaID, TipoDocumento: &tipoDoc, SourceType: &src, Status: entity.ExitStatusDraft, CreatedBy: por,
		ValorProdutos: total, ValorTotal: total, InformacoesComplementares: &info,
	}
	criada, err := uc.Ajustes.GravarNotaDeAjuste(ctx, nota, itens)
	if err != nil {
		return nil, err
	}
	return toFiscalExitResponse(criada), nil
}

// dataDoPagamento: a data em que a multa/os juros foram pagos ao cliente, entre
// a emissão da venda e hoje.
func dataDoPagamento(informada *string, venda, hoje time.Time) (time.Time, error) {
	if informada == nil || strings.TrimSpace(*informada) == "" {
		return time.Time{}, errorsuc.NewValidationError("crédito de multa e juros: informe a data em que foram pagos ao cliente")
	}
	d, err := time.Parse("2006-01-02", strings.TrimSpace(*informada))
	if err != nil {
		return time.Time{}, errorsuc.NewValidationError("data do pagamento no formato AAAA-MM-DD")
	}
	dia := func(t time.Time) string { return t.Format("2006-01-02") }
	if dia(d) > dia(hoje) || dia(d) < dia(venda) {
		return time.Time{}, errorsuc.NewValidationError(fmt.Sprintf("a data do pagamento (%s) tem de estar entre a emissão da venda (%s) e hoje",
			d.Format("02/01/2006"), venda.Format("02/01/2006")))
	}
	return d, nil
}

// conferirVendaAjustavel: só venda (saída normal) autorizada, emitida de 2027
// em diante — antes o IBS/CBS era informativo e não há o que ajustar.
func conferirVendaAjustavel(v *entity.FiscalExit) error {
	if v.Status != entity.ExitStatusAuthorized || v.ChaveAcesso == nil || len(strings.TrimSpace(*v.ChaveAcesso)) != 44 {
		return errorsuc.NewValidationError(fmt.Sprintf("a NF-e %d não está autorizada: só se ajusta nota autorizada na SEFAZ", v.NumeroNF))
	}
	if !reforma.SomaNoTotalDoItem(v.DataEmissao) {
		return errorsuc.NewValidationError("nota de crédito/débito só ajusta NF-e emitida a partir de 01/03/2027, início da cobrança do IBS/CBS (antes o destaque era informativo)")
	}
	if v.Finalidade > 1 || tipoOuSaida(v.TipoDocumento) != 1 {
		return errorsuc.NewValidationError("nota de crédito/débito só ajusta NF-e de venda (saída normal)")
	}
	return nil
}

// cfopDoAjuste: 1949/2949 (crédito, entrada) e 5949/6949 (débito, saída), pela
// UF da venda (5 interna, 6 interestadual). Exportação não tem IBS/CBS.
func cfopDoAjuste(cfopVenda string, credito bool) (string, error) {
	c := strings.TrimSpace(cfopVenda)
	if c == "" || (c[0] != '5' && c[0] != '6') {
		return "", fmt.Errorf("CFOP %s não é de venda no país (operação com o exterior não tem IBS/CBS a ajustar)", c)
	}
	inter := c[0] == '6'
	switch {
	case credito && inter:
		return "2949", nil
	case credito:
		return "1949", nil
	case inter:
		return "6949", nil
	}
	return "5949", nil
}

// classTribDaVenda: o cClassTrib que a linha da venda levou à SEFAZ (ou o
// próprio da linha); vazio deixa a precedência da emissão decidir.
func classTribDaVenda(o *entity.FiscalExitItem) *string {
	if r := o.ReformaEnviada; r != nil && strings.TrimSpace(r.ClassTrib) != "" {
		c := strings.TrimSpace(r.ClassTrib)
		return &c
	}
	return o.ClassTribIBSCBS
}

// AoAutorizar: a nota de crédito autorizada abate o que o cliente deixou de
// pagar (o total com IBS/CBS) nos títulos em aberto da venda; o que sobrar
// vira crédito do cliente. A nota já está na SEFAZ: falha volta como aviso.
// A nota de débito não mexe no financeiro (multa e juros entram na baixa).
func (uc *NotaDeAjusteUseCase) AoAutorizar(ctx context.Context, exit *entity.FiscalExit, userID uuid.UUID) []string {
	if exit == nil || !exit.NotaDeAjuste() {
		return nil
	}
	if exit.Finalidade == entity.FinalidadeNotaCredito && exit.TipoNotaAjuste != nil && *exit.TipoNotaAjuste == creditoMultaJuros {
		// A multa/os juros já saíram pelo financeiro: não há título a abater.
		return []string{"crédito de multa e juros autorizado: lance o IBS/CBS recuperado contra a despesa da multa na contabilidade (o lançamento automático cobre redução de valor e recusa)"}
	}
	av := contabilizarAjuste(ctx, uc.Contabil, exit)
	if exit.Finalidade != entity.FinalidadeNotaCredito || uc.Ajustes == nil {
		return av
	}
	return append(av, uc.abater(ctx, exit, userID)...)
}

func (uc *NotaDeAjusteUseCase) abater(ctx context.Context, exit *entity.FiscalExit, userID uuid.UUID) []string {
	ab, err := uc.Ajustes.AbaterNotaDeCredito(ctx, exit.ID, uc.agora(), userID)
	if err != nil {
		return []string{"a nota de crédito foi autorizada, mas o abatimento no contas a receber falhou: " + err.Error() + " — abata o título da venda à mão"}
	}
	if ab.JaFeito {
		return nil
	}
	var av []string
	if ab.Abatido.IsPositive() {
		av = append(av, fmt.Sprintf("%s abatidos dos títulos em aberto da venda", reais(ab.Abatido)))
	}
	if ab.CreditoCliente.IsPositive() && ab.AdiantamentoID != nil {
		av = append(av, fmt.Sprintf("%s viraram crédito do cliente (adiantamento %d): a venda já estava recebida", reais(ab.CreditoCliente), *ab.AdiantamentoID))
	}
	return av
}

// PodeCancelarNF: a nota de crédito que já abateu o título não se cancela pela
// tela da NF-e (o financeiro já mudou).
// A venda com nota de crédito/débito ativa também não se cancela: a nota de
// ajuste seguiria autorizada referenciando uma NF-e cancelada.
func (uc *NotaDeAjusteUseCase) PodeCancelarNF(ctx context.Context, exit *entity.FiscalExit) error {
	if exit == nil || uc.Ajustes == nil {
		return nil
	}
	if exit.Finalidade <= 1 && tipoOuSaida(exit.TipoDocumento) == 1 {
		for _, fin := range []int{entity.FinalidadeNotaCredito, entity.FinalidadeNotaDebito} {
			aj, err := uc.Ajustes.AjustadoPorLinha(ctx, exit.ID, fin)
			if err != nil {
				return err
			}
			if len(aj) > 0 {
				return errorsuc.NewValidationError(fmt.Sprintf("a NF-e %d tem nota de crédito/débito ativa: cancele a nota de ajuste autorizada, ou exclua o rascunho dela, antes de cancelar a venda", exit.NumeroNF))
			}
		}
		return nil
	}
	if exit.Finalidade != entity.FinalidadeNotaCredito {
		return nil
	}
	feito, err := uc.Ajustes.TemAbatimento(ctx, exit.ID)
	if err != nil {
		return err
	}
	if feito {
		return errorsuc.NewValidationError("a nota de crédito já abateu o título da venda no contas a receber: não se cancela pela tela da NF-e (o financeiro já mudou)")
	}
	return nil
}

// ConferirAntesDeTransmitir refaz a conferência da venda na transmissão da nota
// de ajuste: a venda pode ter sido cancelada depois do rascunho.
func (uc *NotaDeAjusteUseCase) ConferirAntesDeTransmitir(ctx context.Context, exit *entity.FiscalExit) error {
	if exit == nil || !exit.NotaDeAjuste() {
		return nil
	}
	if exit.NotaAjustadaID == nil {
		return errorsuc.NewValidationError("nota de crédito/débito sem a NF-e de venda referenciada")
	}
	venda, err := uc.Fiscal.GetExitByID(ctx, *exit.NotaAjustadaID)
	if err != nil {
		return err
	}
	return conferirVendaAjustavel(venda)
}
