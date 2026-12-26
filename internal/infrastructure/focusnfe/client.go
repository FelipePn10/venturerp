package focusnfe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/pkg/validation"
	"github.com/shopspring/decimal"
)

const (
	baseURLProducao    = "https://api.focusnfe.com.br/v2"
	baseURLHomologacao = "https://homologacao.focusnfe.com.br/v2"
)

type Client struct {
	token     string
	baseURL   string
	httpCli   *http.Client
	onRequest func(endpoint, method, reqBody, respBody string, statusCode, durationMs int)
	configErr error
}

func NewClient(token, ambiente string) *Client {
	base := baseURLHomologacao
	providerEnvironment := strings.ToLower(strings.TrimSpace(ambiente))
	if providerEnvironment == "producao" {
		base = baseURLProducao
	}
	// Endereço alternativo da emissora, para o aceite automatizado rodar contra
	// um simulador local em vez de mandar dados para fora. Só vale fora do
	// ambiente de produção da emissora: uma variável esquecida no servidor não
	// consegue desviar nota de verdade.
	if alvo := strings.TrimRight(strings.TrimSpace(os.Getenv("FOCUSNFE_BASE_URL")), "/"); alvo != "" && providerEnvironment != "producao" {
		base = alvo
	}
	client := &Client{
		token:   token,
		baseURL: base,
		httpCli: &http.Client{Timeout: 30 * time.Second},
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("DATA_ENVIRONMENT")), "training") && providerEnvironment == "producao" {
		client.configErr = fmt.Errorf("Focus NF-e production environment is forbidden while DATA_ENVIRONMENT=training")
	}
	return client
}

func (c *Client) WithLogger(fn func(endpoint, method, reqBody, respBody string, statusCode, durationMs int)) *Client {
	c.onRequest = fn
	return c
}

func (c *Client) do(ctx context.Context, method, path string, body interface{}) ([]byte, int, error) {
	if c.configErr != nil {
		return nil, 0, c.configErr
	}
	var reqBody []byte
	if body != nil {
		var err error
		reqBody, err = json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("marshaling request: %w", err)
		}
	}

	url := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(reqBody))
	if err != nil {
		return nil, 0, fmt.Errorf("creating request: %w", err)
	}
	req.SetBasicAuth(c.token, "")
	req.Header.Set("Content-Type", "application/json")

	start := time.Now()
	resp, err := c.httpCli.Do(req)
	durationMs := int(time.Since(start).Milliseconds())
	if err != nil {
		if c.onRequest != nil {
			c.onRequest(path, method, string(reqBody), err.Error(), 0, durationMs)
		}
		return nil, 0, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("reading response: %w", err)
	}

	if c.onRequest != nil {
		c.onRequest(path, method, string(reqBody), string(respBytes), resp.StatusCode, durationMs)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		var apiErr struct {
			Codigo   string `json:"codigo"`
			Mensagem string `json:"mensagem"`
		}
		_ = json.Unmarshal(respBytes, &apiErr)
		return respBytes, resp.StatusCode, &HTTPError{
			StatusCode: resp.StatusCode, Codigo: apiErr.Codigo, Mensagem: apiErr.Mensagem, Corpo: strings.TrimSpace(string(respBytes)),
		}
	}

	return respBytes, resp.StatusCode, nil
}

// NFe payload structures (subset needed for emission)

type NFEEmitente struct {
	CNPJ             string `json:"cnpj"`
	Nome             string `json:"nome"`
	Logradouro       string `json:"logradouro"`
	Numero           string `json:"numero"`
	Bairro           string `json:"bairro"`
	Municipio        string `json:"municipio"`
	UF               string `json:"uf"`
	CEP              string `json:"cep"`
	Telefone         string `json:"telefone,omitempty"`
	RegimeTributario int    `json:"regime_tributario"`
}

type NFEDestinatario struct {
	CNPJCPF     string `json:"cnpj_cpf"`
	Nome        string `json:"nome"`
	Logradouro  string `json:"logradouro,omitempty"`
	Numero      string `json:"numero,omitempty"`
	Complemento string `json:"complemento,omitempty"`
	Bairro      string `json:"bairro,omitempty"`
	Municipio   string `json:"municipio,omitempty"`
	// CodigoMunicipio (IBGE): opcional; sem ele a Focus acha pelo nome e UF.
	CodigoMunicipio string  `json:"codigo_municipio,omitempty"`
	Telefone        string  `json:"telefone,omitempty"`
	UF              string  `json:"uf,omitempty"`
	CEP             string  `json:"cep,omitempty"`
	Email           string  `json:"email,omitempty"`
	IndicadorIE     int     `json:"indicador_ie"`
	IE              *string `json:"ie,omitempty"`
	// Suframa: inscrição SUFRAMA (ISUF), só nas vendas para a Zona Franca e ALC.
	Suframa string `json:"suframa,omitempty"`
}

// NFETransportador é o grupo transporta (campos *_transportador da Focus).
type NFETransportador struct {
	CNPJCPF, Nome, IE, Endereco, Municipio, UF string
}

// NFELocalEntrega é o grupo entrega (campos *_entrega da Focus); o código do
// município a Focus acha pelo nome e UF.
type NFELocalEntrega struct {
	CNPJCPF, Nome, Logradouro, Numero, Complemento, Bairro, Municipio, UF, CEP string
}

type NFEItem struct {
	NumeroItem                   int      `json:"numero_item"`
	CodigoProduto                string   `json:"codigo_produto"`
	Descricao                    string   `json:"descricao"`
	CodigoNCM                    string   `json:"codigo_ncm"`
	CFOP                         string   `json:"cfop"`
	UnidadeComercial             string   `json:"unidade_comercial"`
	QuantidadeComercial          float64  `json:"quantidade_comercial"`
	ValorUnitarioComercial       float64  `json:"valor_unitario_comercial"`
	ValorBruto                   float64  `json:"valor_bruto"`
	CodigoSituacaoTributariaICMS string   `json:"codigo_situacao_tributaria_icms"`
	ModalidadeBaseCalculoICMS    int      `json:"modalidade_determinacao_bc_icms"`
	ValorBaseCalculoICMS         float64  `json:"valor_base_calculo_icms"`
	AliquotaICMS                 float64  `json:"aliquota_icms"`
	ValorICMS                    float64  `json:"valor_icms"`
	PercentualDiferimento        *float64 `json:"percentual_diferimento,omitempty"`
	// PercentualReducaoBC é o pRedBC (CST 20, 51, 70 e 90); nil = sem redução.
	PercentualReducaoBC *float64 `json:"-"`
	// PercentualReducaoBCST é o pRedBCST da ST; nil = sem redução.
	PercentualReducaoBCST *float64 `json:"-"`
	// Simples Nacional (CSOSN 101 e 201): pCredSN e vCredICMSSN.
	AliquotaCreditoSimples *float64 `json:"-"`
	ValorCreditoSimples    *float64 `json:"-"`
	// UFDest é o grupo ICMSUFDest (DIFAL da venda interestadual a consumidor
	// final não contribuinte, EC 87/2015); nil = a nota não leva o grupo.
	UFDest *NFEItemUFDest `json:"-"`
	// CodigoBeneficioFiscal é o cBenef (PR, RS, RJ, SC, GO e DF o exigem nos CSTs
	// com benefício). Vazio não vai no payload.
	CodigoBeneficioFiscal string `json:"codigo_beneficio_fiscal,omitempty"`
	// InformacoesAdicionaisItem é o infAdProd: aqui vão os números de série.
	InformacoesAdicionaisItem string `json:"informacoes_adicionais_item,omitempty"`
	// PedidoCompra: det/prod/xPed (até 15 caracteres; "pedido_compra" na Focus).
	PedidoCompra                string   `json:"-"`
	ValorICMSDiferido           *float64 `json:"valor_icms_diferido,omitempty"`
	ModalidadeBaseCalculoICMSST *int     `json:"modalidade_determinacao_bc_icms_st,omitempty"`
	BaseCalculoICMSST           *float64 `json:"valor_base_calculo_icms_st,omitempty"`
	AliquotaICMSST              *float64 `json:"aliquota_icms_st,omitempty"`
	ValorICMSST                 *float64 `json:"valor_icms_st,omitempty"`
	PercentualMVAICMSST         *float64 `json:"percentual_margem_valor_adicionado_icms_st,omitempty"`
	CodigoSituacaoTributariaIPI string   `json:"codigo_situacao_tributaria_ipi"`
	// Zona Franca: ICMS desonerado (vICMSDeson), motivo (motDesICMS; 7 = SUFRAMA)
	// e o código de enquadramento do IPI (cEnq; vazio = 999).
	ValorICMSDesonerado            float64 `json:"-"`
	MotivoDesoneracao              string  `json:"-"`
	EnquadramentoIPI               string  `json:"-"`
	AliquotaIPI                    float64 `json:"aliquota_ipi"`
	ValorIPI                       float64 `json:"valor_ipi"`
	CodigoSituacaoTributariaPIS    string  `json:"codigo_situacao_tributaria_pis"`
	AliquotaPIS                    float64 `json:"aliquota_pis"`
	ValorPIS                       float64 `json:"valor_pis"`
	CodigoSituacaoTributariaCOFINS string  `json:"codigo_situacao_tributaria_cofins"`
	AliquotaCOFINS                 float64 `json:"aliquota_cofins"`
	ValorCOFINS                    float64 `json:"valor_cofins"`
	OrigemMercadoria               int     `json:"origem_mercadoria"`
	CEST                           string  `json:"cest,omitempty"`
	// GTIN comercial e tributável (cEAN, cEANTrib). Vazio não vai no payload e a
	// nota sai como sempre saiu.
	CodigoBarrasComercial  string `json:"-"`
	CodigoBarrasTributavel string `json:"-"`
	// EXTIPI, CNPJFab, nFCI e indEscala do cadastro. Vazios não vão no payload.
	CodigoExTIPI    string `json:"-"`
	CNPJFabricante  string `json:"-"`
	NumeroFCI       string `json:"-"`
	EscalaRelevante *bool  `json:"-"`
	// Unidade tributável própria do item (uTrib, qTrib, vUnTrib). Vazia repete a
	// comercial.
	UnidadeTributavel       string  `json:"-"`
	QuantidadeTributavel    float64 `json:"-"`
	ValorUnitarioTributavel float64 `json:"-"`
	// Rateio do frete, seguro e desconto da nota (a SEFAZ soma os itens).
	ValorFrete    float64 `json:"valor_frete,omitempty"`
	ValorSeguro   float64 `json:"valor_seguro,omitempty"`
	ValorDesconto float64 `json:"valor_desconto,omitempty"`
	BaseIPI       float64 `json:"ipi_base_calculo,omitempty"`
	// Reforma tributária (grupo IBSCBS, obrigatório desde 2026).
	IBSCBS *NFEItemIBSCBS `json:"-"`
	// AtividadeSimples: cAtivSN do emitente do Simples (NT 2026.005); vazio
	// nos demais regimes.
	AtividadeSimples string `json:"-"`
	// SoIBSCBS: linha de nota de crédito/débito (finNFe 5/6), que leva só o
	// IBS/CBS — sem os grupos de ICMS, IPI, PIS e COFINS (NT 2025.002, B25-80).
	SoIBSCBS bool `json:"-"`
	// DFeReferenciado (por item): na devolução, a chave da nota de origem e o
	// número do item nela — a SEFAZ rejeita a devolução sem ele (321).
	DFeRefChave string `json:"-"`
	DFeRefItem  int    `json:"-"`
	// ValorTotalItem é o vItem (VB01): o total do item com todos os tributos —
	// a partir de 2027, IBS e CBS inclusive. nil = não vai (2026).
	ValorTotalItem *float64 `json:"-"`
}

// NFEItemIBSCBS é o grupo IBS/CBS do item (NT 2025.002).
//
// SemValores: CST que não exige tributo (isenção, imunidade, não incidência)
// leva só CST e cClassTrib — o grupo de valores (gIBSCBS) não vai. ComReducao
// leva, em cada tributo, o percentual de redução (pRedAliq) e a alíquota
// efetiva (pAliqEfet) que de fato incide sobre a base.
type NFEItemIBSCBS struct {
	CST, ClassTrib                           string
	SemValores                               bool
	Base                                     float64
	AliqIBSUF, ValorIBSUF, AliqIBSMun        float64
	ValorIBSMun, ValorIBS, AliqCBS, ValorCBS float64
	ComReducao                               bool
	RedIBSUF, EfetIBSUF                      float64
	RedIBSMun, EfetIBSMun                    float64
	RedCBS, EfetCBS                          float64
	// Simples: gTribSN do Simples sem regime regular (no lugar do gIBSCBS).
	Simples *NFEItemSimplesSN
	// Gov: gTribCompraGov (venda a ente governamental).
	Gov *NFEItemCompraGov
}

// NFEItemCompraGov é o gTribCompraGov do item: alíquota efetiva e valor que
// caberiam a cada ente sem o art. 473 da LC 214/2025.
type NFEItemCompraGov struct {
	AliqIBSUF, ValorIBSUF, AliqIBSMun, ValorIBSMun, AliqCBS, ValorCBS float64
}

// NFECompraGov é o gCompraGov da nota (tpEnteGov, pRedutor, tpOperGov).
type NFECompraGov struct {
	Ente     int
	Redutor  float64
	Operacao int
}

// NFEItemSimplesSN é o gTribSN do item: alíquota efetiva (%) e valor do IBS e
// da CBS recolhidos no DAS. Os totais (W59h) a Focus calcula.
type NFEItemSimplesSN struct {
	AliqIBS, ValorIBS, AliqCBS, ValorCBS float64
}

type NFEFormaPagamento struct {
	FormaPagamento string  `json:"forma_pagamento"`
	Valor          float64 `json:"valor"`
}

// NFEDuplicata e a parcela da fatura que viaja na NF-e (grupo cobr/dup).
//
// Uma venda a prazo sem duplicata sai da SEFAZ como se fosse a vista: o cliente
// recebe a nota sem saber quanto paga em cada vencimento, e o boleto emitido
// depois nao casa com o documento fiscal.
type NFEDuplicata struct {
	Numero         string  `json:"numero"`
	DataVencimento string  `json:"data_vencimento"`
	Valor          float64 `json:"valor"`
}

type NFEPayload struct {
	NaturezaOperacao  string              `json:"natureza_operacao"`
	DataEmissao       string              `json:"data_emissao"`
	TipoDocumento     int                 `json:"tipo_documento"`
	LocalDestino      int                 `json:"local_destino"`
	FinalidadeEmissao int                 `json:"finalidade_emissao"`
	ConsumidorFinal   int                 `json:"consumidor_final"`
	PresencaComprador int                 `json:"presenca_comprador"`
	Emitente          NFEEmitente         `json:"emitente"`
	Destinatario      NFEDestinatario     `json:"destinatario"`
	Items             []NFEItem           `json:"items"`
	FormaPagamento    []NFEFormaPagamento `json:"forma_pagamento"`
	Duplicatas        []NFEDuplicata      `json:"duplicatas,omitempty"`
	// NotasReferenciadas: a nota de origem (devolução, complementar, ajuste).
	NotasReferenciadas []NFERef `json:"notas_referenciadas,omitempty"`
	// Totais e frete da nota.
	ModalidadeFrete int `json:"modalidade_frete"`
	// Transportador (grupo transporta) e Entrega (local de entrega diferente do
	// endereço do destinatário). nil = não vão na nota.
	Transportador                      *NFETransportador `json:"-"`
	Entrega                            *NFELocalEntrega  `json:"-"`
	ValorProdutos, ValorTotal          float64           `json:"-"`
	ValorFrete, ValorSeguro, ValorDesc float64           `json:"-"`
	InformacoesAdicionais              string            `json:"-"`
	// PedidoCompra: número do pedido de compra do cliente (compra/xPed,
	// campo "pedido_compra" da Focus).
	PedidoCompra string `json:"-"`
	// TotaisIBSCBS: grupo IBSCBSTot e vNFTot (W34 a W60). nil = a Focus
	// totaliza (2026, quando o IBS/CBS não soma no total).
	TotaisIBSCBS *NFETotaisIBSCBS `json:"-"`
	// RegimeIBSCBS: tpRegimeIBSCBS (1 = Simples com opção pelo regime regular
	// do IBS/CBS). 0 = não vai.
	RegimeIBSCBS int `json:"-"`
	// TipoNotaCredito (tpNFCredito, finNFe 5) e TipoNotaDebito (tpNFDebito,
	// finNFe 6): "01" a "09"; vazio = não vai.
	TipoNotaCredito, TipoNotaDebito string `json:"-"`
	// CompraGov: venda a ente governamental; nil = não vai.
	CompraGov *NFECompraGov `json:"-"`
}

// NFETotaisIBSCBS são os totais da reforma no cabeçalho: base (vBCIBSCBS),
// IBS estadual, municipal e total, CBS e o total da nota com IBS/CBS/IS
// (vNFTot = Σ vItem; NT 2025.002, regra W60-10).
type NFETotaisIBSCBS struct {
	Base, IBSUF, IBSMun, IBS, CBS, TotalNota float64
}

// MarshalJSON escreve a nota no formato da API v2 da Focus: campos planos
// (cnpj_emitente, nome_destinatario, formas_pagamento...), não objetos
// aninhados. O emitente vai só pelo CNPJ — nome, endereço, IE e regime vêm do
// cadastro da empresa no painel da Focus, que é o mesmo da SEFAZ.
func (p NFEPayload) MarshalJSON() ([]byte, error) {
	m := map[string]any{
		"natureza_operacao":  p.NaturezaOperacao,
		"data_emissao":       p.DataEmissao,
		"tipo_documento":     p.TipoDocumento,
		"local_destino":      p.LocalDestino,
		"finalidade_emissao": p.FinalidadeEmissao,
		"consumidor_final":   p.ConsumidorFinal,
		"presenca_comprador": p.PresencaComprador,
		"modalidade_frete":   p.ModalidadeFrete,
		"cnpj_emitente":      soDocumento(p.Emitente.CNPJ),
	}
	if p.ModalidadeFrete == 0 && p.ValorFrete == 0 {
		m["modalidade_frete"] = 9 // sem ocorrência de transporte
	}
	d := p.Destinatario
	doc := soDocumento(d.CNPJCPF)
	if len(doc) == 11 {
		m["cpf_destinatario"] = doc
	} else {
		m["cnpj_destinatario"] = doc
	}
	m["nome_destinatario"] = d.Nome
	m["indicador_inscricao_estadual_destinatario"] = d.IndicadorIE
	if d.IndicadorIE == 1 && d.IE != nil {
		m["inscricao_estadual_destinatario"] = soDigitos(*d.IE)
	}
	if isuf := soDigitos(d.Suframa); isuf != "" {
		m["inscricao_suframa_destinatario"] = isuf
	}
	for k, v := range map[string]string{"logradouro_destinatario": d.Logradouro, "numero_destinatario": d.Numero,
		"bairro_destinatario": d.Bairro, "municipio_destinatario": d.Municipio, "uf_destinatario": d.UF,
		"cep_destinatario": soDigitos(d.CEP), "email_destinatario": d.Email,
		"complemento_destinatario": d.Complemento, "codigo_municipio_destinatario": soDigitos(d.CodigoMunicipio),
		"telefone_destinatario": soDigitos(d.Telefone)} {
		if strings.TrimSpace(v) != "" {
			m[k] = strings.TrimSpace(v)
		}
	}
	if t := p.Transportador; t != nil {
		if doc := soDocumento(t.CNPJCPF); len(doc) == 11 {
			m["cpf_transportador"] = doc
		} else if doc != "" {
			m["cnpj_transportador"] = doc
		}
		for k, v := range map[string]string{"nome_transportador": t.Nome, "inscricao_estadual_transportador": soDigitos(t.IE),
			"endereco_transportador": t.Endereco, "municipio_transportador": t.Municipio, "uf_transportador": t.UF} {
			if v = strings.TrimSpace(v); v != "" {
				m[k] = truncar(v, 60)
			}
		}
	}
	if e := p.Entrega; e != nil {
		if doc := soDocumento(e.CNPJCPF); len(doc) == 11 {
			m["cpf_entrega"] = doc
		} else if doc != "" {
			m["cnpj_entrega"] = doc
		}
		for k, v := range map[string]string{"nome_entrega": e.Nome, "logradouro_entrega": e.Logradouro, "numero_entrega": e.Numero,
			"complemento_entrega": e.Complemento, "bairro_entrega": e.Bairro, "municipio_entrega": e.Municipio, "uf_entrega": e.UF,
			"cep_entrega": soDigitos(e.CEP)} {
			if v = strings.TrimSpace(v); v != "" {
				m[k] = v
			}
		}
	}
	if p.ValorProdutos > 0 {
		m["valor_produtos"] = p.ValorProdutos
	}
	if p.ValorTotal > 0 {
		m["valor_total"] = p.ValorTotal
	}
	if p.ValorFrete > 0 {
		m["valor_frete"] = p.ValorFrete
	}
	if p.ValorSeguro > 0 {
		m["valor_seguro"] = p.ValorSeguro
	}
	if p.ValorDesc > 0 {
		m["valor_desconto"] = p.ValorDesc
	}
	if strings.TrimSpace(p.InformacoesAdicionais) != "" {
		m["informacoes_adicionais_contribuinte"] = p.InformacoesAdicionais
	}
	if po := strings.TrimSpace(p.PedidoCompra); po != "" {
		m["pedido_compra"] = po
	}
	if p.RegimeIBSCBS > 0 {
		m["regime_apuracao_ibs_cbs_emitente"] = p.RegimeIBSCBS
	}
	if p.TipoNotaCredito != "" {
		m["tipo_nota_credito"] = p.TipoNotaCredito
	}
	if p.TipoNotaDebito != "" {
		m["tipo_nota_debito"] = p.TipoNotaDebito
	}
	if g := p.CompraGov; g != nil {
		m["tipo_compra_governamental"] = g.Ente
		m["perc_reducao_aliquota_compra_governamental"] = g.Redutor
		m["tipo_operacao_governamental"] = g.Operacao
	}
	if t := p.TotaisIBSCBS; t != nil {
		m["ibs_cbs_base_calculo"] = t.Base
		m["ibs_uf_valor_total"] = t.IBSUF
		m["ibs_mun_valor_total"] = t.IBSMun
		m["ibs_valor_total"] = t.IBS
		m["cbs_valor_total"] = t.CBS
		m["ibs_cbs_is_valor_total"] = t.TotalNota
	}
	itens := make([]map[string]any, 0, len(p.Items))
	for _, it := range p.Items {
		itens = append(itens, it.campos())
	}
	m["items"] = itens
	formas := make([]map[string]any, 0, len(p.FormaPagamento))
	for _, f := range p.FormaPagamento {
		formas = append(formas, map[string]any{"forma_pagamento": f.FormaPagamento, "valor_pagamento": f.Valor})
	}
	m["formas_pagamento"] = formas
	if len(p.Duplicatas) > 0 {
		m["duplicatas"] = p.Duplicatas
	}
	// A referência vai num nível só (rejeição 1010): com o DFeReferenciado nos
	// itens (devolução, desde a reforma), o grupo da nota não vai.
	refPorItem := false
	for _, it := range p.Items {
		if it.DFeRefChave != "" {
			refPorItem = true
		}
	}
	if len(p.NotasReferenciadas) > 0 && !refPorItem {
		m["notas_referenciadas"] = p.NotasReferenciadas
	}
	return json.Marshal(m)
}

// NFEItemUFDest é o grupo ICMSUFDest. Alíquotas em %; a partilha é 100% para a
// UF de destino desde 2019 (EC 87/2015, art. 99 do ADCT).
type NFEItemUFDest struct {
	Base, AliquotaInterna, AliquotaInterestadual, ValorDestino float64
	PercentualFCP, ValorFCP                                    float64
}

// cstComReducaoBC: CSTs que levam pRedBC.
var cstComReducaoBC = map[string]bool{"20": true, "51": true, "70": true, "90": true, "900": true}

// csosnComCredito: CSOSN que levam pCredSN e vCredICMSSN.
var csosnComCredito = map[string]bool{"101": true, "201": true, "900": true}

// campoDeduzDesoneracao: o campo da Focus para indDeduzDeson (NT 2023.004).
// A documentação pública não o lista; confirmado em homologação (Tecnofer,
// 16/11/2026): sem ele a SEFAZ recusa com 652, com ele a NF-e 69 saiu cStat 100.
const campoDeduzDesoneracao = "icms_deducao_desoneracao"

// cstComICMS: CSTs (e CSOSN) que destacam base, alíquota e valor do ICMS.
var cstComICMS = map[string]bool{"00": true, "10": true, "20": true, "51": true, "70": true, "90": true, "900": true}

func (it NFEItem) campos() map[string]any {
	m := map[string]any{
		"numero_item": it.NumeroItem, "codigo_produto": it.CodigoProduto, "descricao": it.Descricao, "cfop": it.CFOP,
		"codigo_ncm": it.CodigoNCM, "unidade_comercial": it.UnidadeComercial, "quantidade_comercial": it.QuantidadeComercial,
		"valor_unitario_comercial": it.ValorUnitarioComercial, "valor_bruto": it.ValorBruto,
		"unidade_tributavel": it.UnidadeComercial, "quantidade_tributavel": it.QuantidadeComercial,
		"valor_unitario_tributavel": it.ValorUnitarioComercial, "inclui_no_total": 1,
		"icms_origem": it.OrigemMercadoria, "icms_situacao_tributaria": it.CodigoSituacaoTributariaICMS,
	}
	// CST vazio: PIS e COFINS extintos (emissão a partir de 2027, LC 214/2025,
	// art. 542) — a NF-e não leva os grupos (NT 2025.002, Q01-20 e S01-20).
	if it.CodigoSituacaoTributariaPIS != "" {
		m["pis_situacao_tributaria"] = it.CodigoSituacaoTributariaPIS
	}
	if it.CodigoSituacaoTributariaCOFINS != "" {
		m["cofins_situacao_tributaria"] = it.CodigoSituacaoTributariaCOFINS
	}
	if it.ValorTotalItem != nil {
		m["valor_total_item"] = *it.ValorTotalItem
	}
	if it.CEST != "" {
		m["cest"] = it.CEST
	}
	for campo, valor := range map[string]string{"codigo_ex_tipi": it.CodigoExTIPI, "cnpj_fabricante": it.CNPJFabricante, "numero_fci": it.NumeroFCI} {
		if valor != "" {
			m[campo] = valor
		}
	}
	if it.EscalaRelevante != nil {
		m["escala_relevante"] = *it.EscalaRelevante
	}
	if it.CodigoBarrasComercial != "" {
		m["codigo_barras_comercial"] = it.CodigoBarrasComercial
	}
	if it.CodigoBarrasTributavel != "" {
		m["codigo_barras_tributavel"] = it.CodigoBarrasTributavel
	}
	if it.UnidadeTributavel != "" {
		m["unidade_tributavel"] = it.UnidadeTributavel
		m["quantidade_tributavel"] = it.QuantidadeTributavel
		m["valor_unitario_tributavel"] = it.ValorUnitarioTributavel
	}
	for k, v := range map[string]float64{"valor_frete": it.ValorFrete, "valor_seguro": it.ValorSeguro, "valor_desconto": it.ValorDesconto} {
		if v > 0 {
			m[k] = v
		}
	}
	if cstComICMS[it.CodigoSituacaoTributariaICMS] {
		m["icms_modalidade_base_calculo"] = it.ModalidadeBaseCalculoICMS
		m["icms_base_calculo"] = it.ValorBaseCalculoICMS
		m["icms_aliquota"] = it.AliquotaICMS
		m["icms_valor"] = it.ValorICMS
	}
	if it.PercentualDiferimento != nil {
		m["icms_percentual_diferimento"] = *it.PercentualDiferimento
	}
	if it.ValorICMSDiferido != nil {
		m["icms_valor_diferido"] = *it.ValorICMSDiferido
		// CST 51: a SEFAZ confere vICMS = vICMSOp − vICMSDif (rejeição 353). O
		// ValorICMS da linha é o da operação; o destacado é a diferença.
		if *it.ValorICMSDiferido > 0 && it.CodigoSituacaoTributariaICMS == "51" {
			m["icms_valor_operacao"] = it.ValorICMS
			m["icms_valor"] = math.Round((it.ValorICMS-*it.ValorICMSDiferido)*100) / 100
		}
	}
	if it.PercentualReducaoBC != nil && *it.PercentualReducaoBC > 0 && cstComReducaoBC[it.CodigoSituacaoTributariaICMS] {
		m["icms_reducao_base_calculo"] = *it.PercentualReducaoBC
	}
	if it.AliquotaCreditoSimples != nil && it.ValorCreditoSimples != nil && csosnComCredito[it.CodigoSituacaoTributariaICMS] {
		m["icms_aliquota_credito_simples"] = *it.AliquotaCreditoSimples
		m["icms_valor_credito_simples"] = *it.ValorCreditoSimples
	}
	if g := it.UFDest; g != nil {
		m["icms_base_calculo_uf_destino"] = g.Base
		m["icms_aliquota_interna_uf_destino"] = g.AliquotaInterna
		m["icms_aliquota_interestadual"] = g.AliquotaInterestadual
		m["icms_percentual_partilha"] = 100
		m["icms_valor_uf_destino"] = g.ValorDestino
		m["icms_valor_uf_remetente"] = 0
		if g.PercentualFCP > 0 {
			m["fcp_base_calculo_uf_destino"] = g.Base
			m["fcp_percentual_uf_destino"] = g.PercentualFCP
			m["fcp_valor_uf_destino"] = g.ValorFCP
		}
	}
	if strings.TrimSpace(it.InformacoesAdicionaisItem) != "" {
		m["informacoes_adicionais_item"] = strings.TrimSpace(it.InformacoesAdicionaisItem)
	}
	if po := strings.TrimSpace(it.PedidoCompra); po != "" {
		m["pedido_compra"] = po
	}
	if strings.TrimSpace(it.CodigoBeneficioFiscal) != "" {
		m["codigo_beneficio_fiscal"] = strings.TrimSpace(it.CodigoBeneficioFiscal)
	}
	if it.ValorICMSST != nil {
		if it.ModalidadeBaseCalculoICMSST != nil {
			m["icms_modalidade_base_calculo_st"] = *it.ModalidadeBaseCalculoICMSST
		}
		if it.PercentualMVAICMSST != nil {
			m["icms_margem_valor_adicionado_st"] = *it.PercentualMVAICMSST
		}
		if it.BaseCalculoICMSST != nil {
			m["icms_base_calculo_st"] = *it.BaseCalculoICMSST
		}
		if it.AliquotaICMSST != nil {
			m["icms_aliquota_st"] = *it.AliquotaICMSST
		}
		m["icms_valor_st"] = *it.ValorICMSST
		if it.PercentualReducaoBCST != nil && *it.PercentualReducaoBCST > 0 {
			m["icms_reducao_base_calculo_st"] = *it.PercentualReducaoBCST
		}
	}
	if it.MotivoDesoneracao != "" && it.ValorICMSDesonerado > 0 {
		// Grupo inteiro ou nada: a Focus recusa grupo opcional pela metade. Com o
		// motivo 7 (SUFRAMA) a SEFAZ exige indDeduzDeson = 1 (rejeição 652): o
		// desonerado sai do valor da nota.
		m["icms_valor_desonerado"] = it.ValorICMSDesonerado
		m["icms_motivo_desoneracao"] = it.MotivoDesoneracao
		m[campoDeduzDesoneracao] = 1
	}
	if it.CodigoSituacaoTributariaIPI != "" {
		m["ipi_situacao_tributaria"] = it.CodigoSituacaoTributariaIPI
		enq := soDigitos(it.EnquadramentoIPI)
		if enq == "" {
			enq = "999"
		}
		m["ipi_codigo_enquadramento_legal"] = enq
		if it.ValorIPI > 0 {
			base := it.BaseIPI
			if base == 0 {
				base = it.ValorBruto
			}
			m["ipi_base_calculo"] = base
			m["ipi_aliquota"] = it.AliquotaIPI
			m["ipi_valor"] = it.ValorIPI
		}
	}
	// Base do PIS/COFINS = a do motor de tributos, em decimal e com centavos:
	// base × alíquota tem de bater com o valor enviado. Ver basePISCOFINS.
	baseContrib := basePISCOFINS(it)
	if it.ValorPIS > 0 {
		m["pis_base_calculo"] = baseContrib
		m["pis_aliquota_porcentual"] = it.AliquotaPIS
		m["pis_valor"] = it.ValorPIS
	}
	if it.ValorCOFINS > 0 {
		m["cofins_base_calculo"] = baseContrib
		m["cofins_aliquota_porcentual"] = it.AliquotaCOFINS
		m["cofins_valor"] = it.ValorCOFINS
	}
	if it.DFeRefChave != "" && it.DFeRefItem > 0 {
		m["chave_acesso_dfe_referenciado"] = it.DFeRefChave
		m["numero_item_dfe_referenciado"] = fmt.Sprint(it.DFeRefItem)
	}
	if it.SoIBSCBS {
		for k := range m {
			if strings.HasPrefix(k, "icms_") || strings.HasPrefix(k, "ipi_") || strings.HasPrefix(k, "pis_") || strings.HasPrefix(k, "cofins_") {
				delete(m, k)
			}
		}
	}
	if it.AtividadeSimples != "" {
		m["codigo_atividade_simples_nacional"] = it.AtividadeSimples
	}
	if g := it.IBSCBS; g != nil {
		m["ibs_cbs_situacao_tributaria"] = g.CST
		m["ibs_cbs_classificacao_tributaria"] = g.ClassTrib
		if sn := g.Simples; sn != nil {
			m["ibs_aliquota_simples_nacional"] = sn.AliqIBS
			m["ibs_valor_simples_nacional"] = sn.ValorIBS
			m["cbs_aliquota_simples_nacional"] = sn.AliqCBS
			m["cbs_valor_simples_nacional"] = sn.ValorCBS
		}
		if g.SemValores {
			return m
		}
		if g.ComReducao {
			m["ibs_uf_percentual_reducao_aliquota"] = g.RedIBSUF
			m["ibs_uf_aliquota_efetiva"] = g.EfetIBSUF
			m["ibs_mun_percentual_reducao_aliquota"] = g.RedIBSMun
			m["ibs_mun_aliquota_efetiva"] = g.EfetIBSMun
			m["cbs_percentual_reducao_aliquota"] = g.RedCBS
			m["cbs_aliquota_efetiva"] = g.EfetCBS
		}
		m["ibs_cbs_base_calculo"] = g.Base
		m["ibs_uf_aliquota"] = g.AliqIBSUF
		m["ibs_uf_valor"] = g.ValorIBSUF
		m["ibs_mun_aliquota"] = g.AliqIBSMun
		m["ibs_mun_valor"] = g.ValorIBSMun
		m["ibs_valor_total"] = g.ValorIBS
		m["cbs_aliquota"] = g.AliqCBS
		m["cbs_valor"] = g.ValorCBS
		if gv := g.Gov; gv != nil {
			m["ibs_aliquota_competencia_uf"] = gv.AliqIBSUF
			m["ibs_valor_tributo_calculado_uf"] = gv.ValorIBSUF
			m["ibs_aliquota_competencia_municipio"] = gv.AliqIBSMun
			m["ibs_valor_tributo_calculado_municipio"] = gv.ValorIBSMun
			m["cbs_aliquota_compra_governamental"] = gv.AliqCBS
			m["cbs_valor_tributo_calculado"] = gv.ValorCBS
		}
	}
	return m
}

// basePISCOFINS: produtos + frete − desconto da linha − ICMS destacado (STF,
// Tema 69), como o motor calcula. O destacado é o vICMS da nota: no CST 51, o
// da operação menos o diferido. Nota gravada antes da exclusão (rascunho com
// PIS/COFINS sobre a base cheia) mantém a base cheia: a base enviada é sempre
// a que reproduz (ou mais se aproxima de) o valor da linha, para o XML não
// sair incoerente.
func basePISCOFINS(it NFEItem) float64 {
	cheia := decimal.NewFromFloat(it.ValorBruto).Add(decimal.NewFromFloat(it.ValorFrete)).
		Sub(decimal.NewFromFloat(it.ValorDesconto)).Round(2)
	destacado := decimal.Zero
	if cstComICMS[it.CodigoSituacaoTributariaICMS] {
		destacado = decimal.NewFromFloat(it.ValorICMS)
		if it.CodigoSituacaoTributariaICMS == "51" && it.ValorICMSDiferido != nil {
			destacado = destacado.Sub(decimal.NewFromFloat(*it.ValorICMSDiferido))
		}
	}
	if !destacado.IsPositive() {
		return cheia.InexactFloat64()
	}
	semICMS := cheia.Sub(destacado).Round(2)
	if semICMS.IsNegative() {
		semICMS = decimal.Zero
	}
	aliq, valor := it.AliquotaPIS, it.ValorPIS
	if valor <= 0 {
		aliq, valor = it.AliquotaCOFINS, it.ValorCOFINS
	}
	// Distância entre o valor gravado e o que a base produz. Linha copiada de
	// outra nota (devolução, retorno) pode trazer valor proporcional com
	// arredondamento próprio: vale a base mais próxima; no empate, sem o ICMS.
	distancia := func(base decimal.Decimal) decimal.Decimal {
		return base.Mul(decimal.NewFromFloat(aliq)).Div(decimal.NewFromInt(100)).
			Sub(decimal.NewFromFloat(valor)).Abs()
	}
	if valor > 0 && aliq > 0 && distancia(cheia).LessThan(distancia(semICMS)) {
		return cheia.InexactFloat64()
	}
	return semICMS.InexactFloat64()
}

// soDocumento limpa CNPJ/CPF e chave de acesso guardando as letras do CNPJ
// alfanumérico (IN RFB 2.229/2024). soDigitos fica para CEP, IE, telefone etc.
func soDocumento(s string) string { return validation.LimparDocumento(s) }

func soDigitos(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NFERef referencia uma NF-e pela chave (grupo NFref do XML).
type NFERef struct {
	ChaveNFe string `json:"chave_nfe"`
}

// NFEResponse é a resposta da Focus (emissão, consulta e cancelamento). A API
// v2 responde "autorizado", "erro_autorizacao", "denegado", "cancelado",
// "erro_cancelamento" e "processando_autorizacao"; a chave vem com o prefixo
// "NFe" (use Chave()).
type NFEResponse struct {
	Status        string `json:"status"`
	Ref           string `json:"ref"`
	ChaveNFe      string `json:"chave_nfe,omitempty"`
	Numero        string `json:"numero,omitempty"`
	Serie         string `json:"serie,omitempty"`
	Protocolo     string `json:"protocolo,omitempty"`
	PathXML       string `json:"caminho_xml_nota_fiscal,omitempty"`
	PathDANFE     string `json:"caminho_danfe,omitempty"`
	PathXMLCancel string `json:"caminho_xml_cancelamento,omitempty"`
	MensagemSEFAZ string `json:"mensagem_sefaz,omitempty"`
	CodigoSEFAZ   string `json:"status_sefaz,omitempty"`
	Mensagem      string `json:"mensagem,omitempty"`
	Erros         []struct {
		Code    string `json:"codigo"`
		Message string `json:"mensagem"`
	} `json:"erros,omitempty"`
}

// Chave devolve a chave de acesso só com os 44 dígitos.
func (r *NFEResponse) Chave() string { return strings.TrimPrefix(strings.TrimSpace(r.ChaveNFe), "NFe") }

// Autorizada diz se a SEFAZ autorizou o uso (a API v2 diz "autorizado").
func (r *NFEResponse) Autorizada() bool { return r.Status == "autorizado" || r.Status == "autorizada" }

// EmProcessamento: a SEFAZ ainda não deu o resultado.
func (r *NFEResponse) EmProcessamento() bool {
	return r.Status == "processando_autorizacao" || r.Status == "processando"
}

// Motivo é a mensagem da SEFAZ (ou da Focus) com o código, quando houver.
func (r *NFEResponse) Motivo() string { return r.motivo() }

func (r *NFEResponse) motivo() string {
	msg := r.MensagemSEFAZ
	if msg == "" {
		msg = r.Mensagem
	}
	if msg == "" && len(r.Erros) > 0 {
		msg = r.Erros[0].Message
	}
	if r.CodigoSEFAZ != "" {
		msg = r.CodigoSEFAZ + " — " + msg
	}
	return msg
}

// EmitirNFe sends POST /nfe?ref={ref} and polls until authorized or error.
func (c *Client) EmitirNFe(ctx context.Context, ref string, payload NFEPayload) (*NFEResponse, error) {
	path := fmt.Sprintf("/nfe?ref=%s", ref)
	body, statusCode, err := c.do(ctx, http.MethodPost, path, payload)
	if err != nil {
		// 4xx: a Focus recusou a nota (dado inválido) — é rejeição, o usuário
		// corrige. Rede e 5xx seguem como falha do serviço.
		if statusCode >= 400 && statusCode < 500 {
			return nil, recusaDaFocus(statusCode, body)
		}
		return nil, err
	}

	var resp NFEResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling response (status %d): %w", statusCode, err)
	}

	// Poll until terminal state
	for i := 0; i < 30; i++ {
		if resp.Autorizada() || strings.HasPrefix(resp.Status, "erro") || resp.Status == "denegado" || resp.Status == "denegada" ||
			resp.Status == "cancelado" || resp.Status == "cancelada" {
			break
		}
		select {
		case <-ctx.Done():
			return &resp, &EmProcessamentoError{Ref: ref}
		case <-time.After(2 * time.Second):
		}
		pollBody, _, pollErr := c.do(ctx, http.MethodGet, fmt.Sprintf("/nfe/%s", ref), nil)
		if pollErr != nil {
			slog.WarnContext(ctx, "consulta da NF-e na Focus falhou durante a espera da autorização", "ref", ref, "erro", pollErr)
			continue
		}
		if err := json.Unmarshal(pollBody, &resp); err != nil {
			slog.WarnContext(ctx, "resposta ilegível da Focus durante a espera da autorização", "ref", ref, "erro", err)
		}
	}

	if resp.EmProcessamento() {
		// A SEFAZ ainda não respondeu: NÃO é rejeição. Antes a nota era marcada
		// rejeitada e, autorizada depois, ficava sem os efeitos.
		return &resp, &EmProcessamentoError{Ref: ref}
	}
	if !resp.Autorizada() {
		return &resp, &RejeicaoError{Status: resp.Status, Motivo: resp.Motivo()}
	}
	resp.ChaveNFe = resp.Chave()
	return &resp, nil
}

// recusaDaFocus separa o que vai para o usuário (a mensagem) do que é diagnóstico
// (status HTTP e código): o motivo fica gravado na nota e aparece na tela.
func recusaDaFocus(statusCode int, body []byte) *RejeicaoError {
	var corpo struct {
		Codigo   string `json:"codigo"`
		Mensagem string `json:"mensagem"`
		Erros    []struct {
			Mensagem string `json:"mensagem"`
		} `json:"erros"`
	}
	_ = json.Unmarshal(body, &corpo)
	status := fmt.Sprintf("HTTP %d", statusCode)
	if corpo.Codigo != "" {
		status += " (" + corpo.Codigo + ")"
	}
	motivo := strings.TrimSpace(corpo.Mensagem)
	if len(corpo.Erros) > 0 && strings.TrimSpace(corpo.Erros[0].Mensagem) != "" {
		motivo = strings.TrimSpace(corpo.Erros[0].Mensagem)
	}
	if motivo == "" {
		motivo = "o motivo não foi informado"
	}
	if statusCode == http.StatusUnauthorized {
		motivo = "o token não foi aceito: confira-o na tela Configuração Fiscal (VFIS0100)"
	}
	return &RejeicaoError{Status: status, Motivo: motivo}
}

// DocumentURL builds the absolute URL for a path returned by Focus NF-e
// (path_danfe / path_xml_nota_fiscal). Focus returns these relative to the API
// domain root, so the "/v2" suffix is stripped from the base URL. An already
// absolute URL is returned unchanged.
func (c *Client) DocumentURL(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	origin := strings.TrimSuffix(c.baseURL, "/v2")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return origin + path
}

// BaixarArquivo baixa um arquivo da nota (XML, DANFE) pelo caminho que a
// consulta devolve. O token só vai para a própria Focus: o caminho absoluto
// pode apontar para o armazenamento externo dela (S3), que não deve recebê-lo.
// Não passa pelo registro de comunicação: o corpo é o arquivo inteiro.
// limiteArquivo: teto de um arquivo da nota (o XML real tem poucos KB). Variável para o teste.
var limiteArquivo = 20 << 20

func (c *Client) BaixarArquivo(ctx context.Context, path string) ([]byte, error) {
	if c.configErr != nil {
		return nil, c.configErr
	}
	url := c.DocumentURL(path)
	if url == "" {
		return nil, fmt.Errorf("caminho do arquivo vazio")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	if strings.HasPrefix(url, strings.TrimSuffix(c.baseURL, "/v2")+"/") {
		req.SetBasicAuth(c.token, "")
	}
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limiteArquivo)+1))
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	// Cortado no limite, o arquivo seria guardado incompleto para sempre.
	if len(body) > limiteArquivo {
		return nil, fmt.Errorf("o arquivo %s passa de %d MiB", path, limiteArquivo>>20)
	}
	if resp.StatusCode != http.StatusOK {
		corpo := strings.TrimSpace(string(body[:min(len(body), 300)]))
		return nil, &HTTPError{StatusCode: resp.StatusCode, Corpo: corpo}
	}
	return body, nil
}

// ConsultarNFe returns current status of a NF-e.
func (c *Client) ConsultarNFe(ctx context.Context, ref string) (*NFEResponse, error) {
	body, statusCode, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/nfe/%s", ref), nil)
	if statusCode == http.StatusNotFound {
		return nil, &NaoEncontradaError{Ref: ref}
	}
	if err != nil {
		return nil, err
	}
	var resp NFEResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling consult response: %w", err)
	}
	resp.ChaveNFe = resp.Chave()
	return &resp, nil
}

// CancelarNFe sends DELETE /nfe/{ref} with justificativa.
func (c *Client) CancelarNFe(ctx context.Context, ref, justificativa string) (*NFEResponse, error) {
	payload := map[string]string{"justificativa": justificativa}
	body, _, err := c.do(ctx, http.MethodDelete, fmt.Sprintf("/nfe/%s", ref), payload)
	if err != nil {
		return nil, err
	}
	var resp NFEResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling cancel response: %w", err)
	}
	// A Focus responde 200 também quando a SEFAZ recusa o cancelamento
	// ("erro_cancelamento", por exemplo fora do prazo): só "cancelado" vale.
	if resp.Status != "cancelado" && resp.Status != "cancelada" {
		return &resp, &RejeicaoError{Status: resp.Status, Motivo: resp.motivo()}
	}
	return &resp, nil
}

// ─── NF-e de Entrada (Compra) ─────────────────────────────────────────────────

// NFeEntradaItem represents one line in an incoming NF-e (purchase/entry).
type NFeEntradaItem struct {
	NumeroItem          int     `json:"numero_item"`
	CodigoProduto       string  `json:"codigo_produto"`
	Descricao           string  `json:"descricao"`
	CFOP                string  `json:"cfop"`
	UnidadeComercial    string  `json:"unidade_comercial"`
	QuantidadeComercial float64 `json:"quantidade_comercial"`
	ValorUnitario       float64 `json:"valor_unitario_comercial"`
	ValorTotal          float64 `json:"valor_total"`
}

// NFeEntradaResponse is the Focus response for a consulted purchase NF-e.
type NFeEntradaResponse struct {
	Status       string           `json:"status"`
	ChaveNFe     string           `json:"chave_nfe"`
	NumeroNF     string           `json:"numero"`
	Serie        string           `json:"serie"`
	DataEmissao  string           `json:"data_emissao"`
	CnpjEmitente string           `json:"cnpj_emitente"`
	NomeEmitente string           `json:"nome_emitente"`
	ValorTotal   float64          `json:"valor_total"`
	Items        []NFeEntradaItem `json:"items"`
}

// ConsultarNFePorChave fetches an incoming NF-e by its 44-digit access key (chave de acesso).
// Uses Focus NF-e endpoint GET /v2/nfe_entrada/{chave}.
// Returns a parsed structure with line items for stock entry automation.
func (c *Client) ConsultarNFePorChave(ctx context.Context, chaveAcesso string) (*NFeEntradaResponse, error) {
	path := fmt.Sprintf("/nfe_entrada/%s", chaveAcesso)
	body, statusCode, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, fmt.Errorf("consulting NF-e entrada: %w", err)
	}
	if statusCode == 404 {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("NF-e com chave %s não encontrada", chaveAcesso))
	}
	var resp NFeEntradaResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling NF-e entrada response (status %d): %w", statusCode, err)
	}
	return &resp, nil
}

// BaixarXMLNFeRecebida baixa o XML de uma NF-e emitida CONTRA a empresa
// (GET /nfes_recebidas/{chave}.xml). É o mesmo arquivo que o fornecedor
// mandaria: a importação por chave segue o mesmo caminho da importação do
// arquivo. Requer a manifestação do destinatário habilitada na Focus.
func (c *Client) BaixarXMLNFeRecebida(ctx context.Context, chaveAcesso string) ([]byte, error) {
	chave := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, chaveAcesso)
	body, statusCode, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/nfes_recebidas/%s.xml", chave), nil)
	if statusCode == http.StatusNotFound {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf(
			"a NF-e de chave %s não foi encontrada entre as notas recebidas na Focus NF-e: confira a chave ou importe o arquivo XML", chave))
	}
	if err != nil {
		return nil, fmt.Errorf("baixando XML da NF-e recebida: %w", err)
	}
	return body, nil
}

// CadastroResponse holds the relevant fields of Focus's registration query.
type CadastroResponse struct {
	CNPJ              string `json:"cnpj"`
	Nome              string `json:"nome"`
	UF                string `json:"uf"`
	SituacaoCadastral string `json:"situacao_cadastral"`
	Habilitado        bool   `json:"habilitado"`
}

// ConsultarCadastro queries the registration data for a CNPJ/CPF on SEFAZ/Receita
// via Focus (GET /cnpjs/{cnpj}).
func (c *Client) ConsultarCadastro(ctx context.Context, documento string) (*CadastroResponse, error) {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, documento)
	path := fmt.Sprintf("/cnpjs/%s", digits)
	body, statusCode, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, fmt.Errorf("consulting cadastro: %w", err)
	}
	if statusCode == 404 {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("documento %s não encontrado na SEFAZ/Receita", documento))
	}
	var resp CadastroResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling cadastro response (status %d): %w", statusCode, err)
	}
	return &resp, nil
}

// ManifestacaoPayload is the body for a recipient manifestation (manifestação
// do destinatário). Tipo is one of: ciencia, confirmacao, desconhecimento,
// nao_realizada (a justificativa is required for the last two).
type ManifestacaoPayload struct {
	CNPJ          string `json:"cnpj"`
	ChaveNFe      string `json:"chave_nfe"`
	Tipo          string `json:"tipo"`
	Justificativa string `json:"justificativa,omitempty"`
}

// ManifestarDestinatario registra a manifestação do destinatário sobre uma
// NF-e recebida: POST /nfes_recebidas/{chave}/manifesto com o tipo
// (ciencia, confirmacao, desconhecimento, nao_realizada) e, nos dois
// últimos, a justificativa. (Antes chamava /nfe/manifesto, que não existe
// na API da Focus — a manifestação nunca chegava à SEFAZ.)
func (c *Client) ManifestarDestinatario(ctx context.Context, p ManifestacaoPayload) (map[string]interface{}, error) {
	chave := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, p.ChaveNFe)
	corpo := map[string]string{"tipo": p.Tipo}
	if strings.TrimSpace(p.Justificativa) != "" {
		corpo["justificativa"] = p.Justificativa
	}
	body, statusCode, err := c.do(ctx, http.MethodPost, fmt.Sprintf("/nfes_recebidas/%s/manifesto", chave), corpo)
	if err != nil {
		return nil, fmt.Errorf("manifestação destinatário: %w", err)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling manifestação response (status %d): %w", statusCode, err)
	}
	return resp, nil
}

// NFeRecebida é uma NF-e emitida contra o CNPJ da empresa, como a Focus
// devolve na distribuição DF-e.
type NFeRecebida struct {
	ChaveNFe                 string      `json:"chave_nfe"`
	NomeEmitente             string      `json:"nome_emitente"`
	DocumentoEmitente        string      `json:"documento_emitente"`
	ValorTotal               json.Number `json:"valor_total"`
	DataEmissao              string      `json:"data_emissao"`
	Situacao                 string      `json:"situacao"`
	ManifestacaoDestinatario *string     `json:"manifestacao_destinatario"`
	NFeCompleta              bool        `json:"nfe_completa"`
	Versao                   json.Number `json:"versao"`
}

// ListarNFesRecebidas devolve as NF-e recebidas com versão maior que a
// informada (até 100 por chamada) e a maior versão devolvida (cabeçalho
// X-Max-Version), para a próxima busca continuar de onde parou.
func (c *Client) ListarNFesRecebidas(ctx context.Context, cnpj string, versao int64) ([]NFeRecebida, int64, error) {
	if c.configErr != nil {
		return nil, 0, c.configErr
	}
	digitos := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, cnpj)
	path := fmt.Sprintf("/nfes_recebidas?cnpj=%s&versao=%d", digitos, versao)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.SetBasicAuth(c.token, "")
	start := time.Now()
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("consultando NF-e recebidas: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, err
	}
	if c.onRequest != nil {
		c.onRequest(path, http.MethodGet, "", string(body), resp.StatusCode, int(time.Since(start).Milliseconds()))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Erro tipado, como nas outras chamadas: o 401 (token recusado) chega à
		// tela como "confira o token" e não como "tente de novo em instantes".
		var apiErr struct {
			Codigo   string `json:"codigo"`
			Mensagem string `json:"mensagem"`
		}
		_ = json.Unmarshal(body, &apiErr)
		return nil, 0, &HTTPError{StatusCode: resp.StatusCode, Codigo: apiErr.Codigo, Mensagem: apiErr.Mensagem, Corpo: strings.TrimSpace(string(body))}
	}
	var lista []NFeRecebida
	if err := json.Unmarshal(body, &lista); err != nil {
		return nil, 0, fmt.Errorf("lendo NF-e recebidas: %w", err)
	}
	maxVersao := versao
	if v := resp.Header.Get("X-Max-Version"); v != "" {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && n > maxVersao {
			maxVersao = n
		}
	}
	for _, n := range lista {
		if v, err := n.Versao.Int64(); err == nil && v > maxVersao {
			maxVersao = v
		}
	}
	return lista, maxVersao, nil
}

// InutilizacaoPayload is the body for an NF-e numbering inutilization.
type InutilizacaoPayload struct {
	CNPJ          string `json:"cnpj"`
	Serie         int    `json:"serie"`
	NumeroInicial int    `json:"numero_inicial"`
	NumeroFinal   int    `json:"numero_final"`
	Justificativa string `json:"justificativa"`
}

// InutilizarNumeracao sends POST /nfe/inutilizacao to invalidate a range of
// unused NF-e numbers at SEFAZ.
func (c *Client) InutilizarNumeracao(ctx context.Context, p InutilizacaoPayload) (map[string]interface{}, error) {
	body, statusCode, err := c.do(ctx, http.MethodPost, "/nfe/inutilizacao", p)
	if err != nil {
		return nil, fmt.Errorf("inutilização de numeração: %w", err)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling inutilização response (status %d): %w", statusCode, err)
	}
	return resp, nil
}

// ─── NFS-e (Nota Fiscal de Serviços eletrônica) ───────────────────────────────

// NFSePrestador identifies the service provider (the company).
type NFSePrestador struct {
	CNPJ               string `json:"cnpj"`
	InscricaoMunicipal string `json:"inscricao_municipal,omitempty"`
	CodigoMunicipio    string `json:"codigo_municipio"`
}

// NFSeEndereco é o endereço do tomador, aninhado em "tomador.endereco".
type NFSeEndereco struct {
	Logradouro      string `json:"logradouro,omitempty"`
	Numero          string `json:"numero,omitempty"`
	Complemento     string `json:"complemento,omitempty"`
	Bairro          string `json:"bairro,omitempty"`
	CodigoMunicipio string `json:"codigo_municipio,omitempty"`
	UF              string `json:"uf,omitempty"`
	CEP             string `json:"cep,omitempty"`
}

// NFSeTomador identifies the service taker (customer).
type NFSeTomador struct {
	CNPJ        string        `json:"cnpj,omitempty"`
	CPF         string        `json:"cpf,omitempty"`
	RazaoSocial string        `json:"razao_social,omitempty"`
	Email       string        `json:"email,omitempty"`
	Endereco    *NFSeEndereco `json:"endereco,omitempty"`
}

// NFSeServico é o bloco "servico" da NFS-e. Aliquota vai em PERCENTUAL
// (3 = 3%), como a Focus e as prefeituras esperam.
type NFSeServico struct {
	Aliquota                  float64 `json:"aliquota"`
	Discriminacao             string  `json:"discriminacao"`
	IssRetido                 bool    `json:"iss_retido"`
	ItemListaServico          string  `json:"item_lista_servico"`
	CodigoTributarioMunicipio string  `json:"codigo_tributario_municipio,omitempty"`
	CodigoMunicipio           string  `json:"codigo_municipio,omitempty"`
	ValorServicos             float64 `json:"valor_servicos"`
	ValorDeducoes             float64 `json:"valor_deducoes,omitempty"`
	ValorIss                  float64 `json:"valor_iss,omitempty"`
}

// NFSePayload is the Focus NFS-e (ABRASF) emission payload: prestador, tomador
// (com o endereço aninhado) e servico. Antes os campos do serviço e do endereço
// iam soltos na raiz, fora do formato da API.
type NFSePayload struct {
	DataEmissao            string        `json:"data_emissao"`
	NaturezaOperacao       int           `json:"natureza_operacao"`
	OptanteSimplesNacional bool          `json:"optante_simples_nacional"`
	IncentivadorCultural   bool          `json:"incentivador_cultural"`
	Prestador              NFSePrestador `json:"prestador"`
	Tomador                NFSeTomador   `json:"tomador"`
	Servico                NFSeServico   `json:"servico"`
}

// NFSeResponse is the Focus response for an NFS-e emission/consult.
type NFSeResponse struct {
	Status            string `json:"status"`
	Ref               string `json:"ref"`
	NumeroNFSe        string `json:"numero,omitempty"`
	CodigoVerificacao string `json:"codigo_verificacao,omitempty"`
	URL               string `json:"url,omitempty"`
	CaminhoXML        string `json:"caminho_xml_nota_fiscal,omitempty"`
	MensagemSEFAZ     string `json:"mensagem_sefaz,omitempty"`
	Erros             []struct {
		Code    string `json:"codigo"`
		Message string `json:"mensagem"`
	} `json:"erros,omitempty"`
}

// EmitirNFSe sends POST /nfse?ref={ref} and polls until a terminal state.
func (c *Client) EmitirNFSe(ctx context.Context, ref string, payload NFSePayload) (*NFSeResponse, error) {
	return c.emitirNFSe(ctx, ref, payload)
}

// EmitirNFSeNacional envia a DPS (POST /v2/nfsen) e acompanha até a resposta
// final. A referência TEM de começar com PrefixoRefNFSeNacional: é por ela que
// a consulta e o cancelamento acham o endpoint nacional.
func (c *Client) EmitirNFSeNacional(ctx context.Context, ref string, dps NFSeNacional) (*NFSeResponse, error) {
	if !RefNFSeNacional(ref) {
		return nil, fmt.Errorf("referência %q da NFS-e Nacional sem o prefixo %q", ref, PrefixoRefNFSeNacional)
	}
	return c.emitirNFSe(ctx, ref, dps.Campos())
}

func (c *Client) emitirNFSe(ctx context.Context, ref string, payload any) (*NFSeResponse, error) {
	rota := rotaNFSe(ref)
	body, statusCode, err := c.do(ctx, http.MethodPost, fmt.Sprintf("%s?ref=%s", rota, ref), payload)
	if err != nil {
		return nil, err
	}
	var resp NFSeResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling NFS-e response (status %d): %w", statusCode, err)
	}

	for i := 0; i < 30; i++ {
		if resp.Status == "autorizado" || resp.Status == "erro_autorizacao" || resp.Status == "cancelado" {
			break
		}
		time.Sleep(2 * time.Second)
		pollBody, _, pollErr := c.do(ctx, http.MethodGet, fmt.Sprintf("%s/%s", rota, ref), nil)
		if pollErr == nil {
			_ = json.Unmarshal(pollBody, &resp)
		}
	}

	if resp.Status != "autorizado" {
		msg := resp.MensagemSEFAZ
		if msg == "" && len(resp.Erros) > 0 {
			msg = resp.Erros[0].Message
		}
		return &resp, &RejeicaoError{Status: resp.Status, Motivo: msg}
	}
	return &resp, nil
}

// ConsultarNFSe returns the current status of an NFS-e by ref.
func (c *Client) ConsultarNFSe(ctx context.Context, ref string) (*NFSeResponse, error) {
	body, _, err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s/%s", rotaNFSe(ref), ref), nil)
	if err != nil {
		return nil, err
	}
	var resp NFSeResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling NFS-e consult response: %w", err)
	}
	return &resp, nil
}

// CancelarNFSe sends DELETE /nfse/{ref} with a justificativa.
func (c *Client) CancelarNFSe(ctx context.Context, ref, justificativa string) (*NFSeResponse, error) {
	payload := map[string]string{"justificativa": justificativa}
	body, _, err := c.do(ctx, http.MethodDelete, fmt.Sprintf("%s/%s", rotaNFSe(ref), ref), payload)
	if err != nil {
		return nil, err
	}
	var resp NFSeResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling NFS-e cancel response: %w", err)
	}
	// Como na NF-e: a recusa também chega com HTTP 200, e só "cancelado" vale.
	if resp.Status != "" && resp.Status != "cancelado" && resp.Status != "cancelada" {
		return &resp, &RejeicaoError{Status: resp.Status, Motivo: resp.MensagemSEFAZ}
	}
	return &resp, nil
}

// ─── CT-e (Conhecimento de Transporte Eletrônico) ─────────────────────────────

// CTePayload é o detalhe de emissão do CT-e como o ERP o guarda
// (fiscal_cte.emission_data): partes aninhadas, legíveis na tela. A Focus
// recebe um JSON PLANO (cnpj_emitente, codigo_municipio_inicio, icms_*,
// ibs_cbs_*…): a conversão é CamposFocus. Antes este struct ia direto para a
// API — emitente aninhado, sem CFOP, sem tomador e sem códigos IBGE — e a
// Focus recusava o CT-e.
type CTePayload struct {
	NaturezaOperacao      string    `json:"natureza_operacao"`
	CFOP                  string    `json:"cfop"`
	TipoCte               int       `json:"tipo_cte"`        // 0 normal, 1 complemento, 2 anulação, 3 substituto
	TipoServico           int       `json:"tipo_servico"`    // 0 normal, 1 subcontratação, 2 redespacho…
	Modal                 string    `json:"modal,omitempty"` // "01" rodoviário
	DataEmissao           string    `json:"data_emissao"`
	MunicipioInicioUF     string    `json:"uf_inicio"`
	MunicipioInicio       string    `json:"municipio_inicio"`
	CodigoMunicipioInicio string    `json:"codigo_municipio_inicio,omitempty"`
	MunicipioFimUF        string    `json:"uf_fim"`
	MunicipioFim          string    `json:"municipio_fim"`
	CodigoMunicipioFim    string    `json:"codigo_municipio_fim,omitempty"`
	TomadorServico        *int      `json:"tomador_servico,omitempty"` // 0 rem,1 exp,2 receb,3 dest,4 outros
	RetirarMercadoria     *bool     `json:"retirar_mercadoria,omitempty"`
	Emitente              CTeParte  `json:"emitente"`
	Remetente             CTeParte  `json:"remetente"`
	Expedidor             *CTeParte `json:"expedidor,omitempty"`
	Recebedor             *CTeParte `json:"recebedor,omitempty"`
	Destinatario          CTeParte  `json:"destinatario"`
	// Tomador: só com tomador_servico 4 (outros).
	Tomador             *CTeParte       `json:"tomador,omitempty"`
	ProdutoPredominante string          `json:"produto_predominante,omitempty"`
	ValorCarga          float64         `json:"valor_carga,omitempty"`
	Quantidades         []CTeQuantidade `json:"quantidades,omitempty"`
	ChavesNFe           []string        `json:"chaves_nfe,omitempty"`
	ValorTotalPrestacao float64         `json:"valor_total_prestacao"`
	ValorReceber        float64         `json:"valor_a_receber"`
	ICMS                CTeICMS         `json:"icms"`
	RNTRC               string          `json:"rntrc,omitempty"`
	Observacao          string          `json:"observacao,omitempty"`
	// IBSCBS é calculado na transmissão (não vem da tela).
	IBSCBS *CTeIBSCBS `json:"-"`
}

// CTeParte is a generic party (emitente/remetente/destinatário) for the CT-e.
type CTeParte struct {
	CNPJ            string `json:"cnpj,omitempty"`
	CPF             string `json:"cpf,omitempty"`
	IE              string `json:"inscricao_estadual,omitempty"`
	Nome            string `json:"nome,omitempty"`
	Fantasia        string `json:"nome_fantasia,omitempty"`
	Logradouro      string `json:"logradouro,omitempty"`
	Numero          string `json:"numero,omitempty"`
	Complemento     string `json:"complemento,omitempty"`
	Bairro          string `json:"bairro,omitempty"`
	Municipio       string `json:"municipio,omitempty"`
	CodigoMunicipio string `json:"codigo_municipio,omitempty"`
	UF              string `json:"uf,omitempty"`
	CEP             string `json:"cep,omitempty"`
	Telefone        string `json:"telefone,omitempty"`
	Email           string `json:"email,omitempty"`
}

// CTeQuantidade: infQ da carga. Unidade: 00 M3, 01 KG, 02 TON, 03 UNIDADE,
// 04 LITROS, 05 MMBTU.
type CTeQuantidade struct {
	CodigoUnidade string  `json:"codigo_unidade_medida"`
	TipoMedida    string  `json:"tipo_medida"`
	Quantidade    float64 `json:"quantidade"`
}

// CTeICMS carries the CT-e ICMS taxation (situação tributária + base/alíquota).
type CTeICMS struct {
	SituacaoTributaria string  `json:"situacao_tributaria"` // e.g. "00", "90"
	BaseCalculo        float64 `json:"base_calculo,omitempty"`
	Aliquota           float64 `json:"aliquota,omitempty"`
	Valor              float64 `json:"valor,omitempty"`
}

// CTeIBSCBS é o grupo IBSCBS do CT-e (NT CT-e 2025.001): o mesmo da NF-e,
// mas no nível do documento. TotalDFe (vTotDFe) só de 2027 em diante, quando
// o IBS/CBS soma ao valor da prestação.
type CTeIBSCBS struct {
	NFEItemIBSCBS
	TotalDFe *float64
}

// CTeResponse is the Focus response for a CT-e emission/consult.
type CTeResponse struct {
	Status        string `json:"status"`
	Ref           string `json:"ref"`
	ChaveCTe      string `json:"chave_cte,omitempty"`
	Protocolo     string `json:"protocolo,omitempty"`
	PathXML       string `json:"caminho_xml,omitempty"`
	PathDACTE     string `json:"caminho_dacte,omitempty"`
	MensagemSEFAZ string `json:"mensagem_sefaz,omitempty"`
	Erros         []struct {
		Code    string `json:"codigo"`
		Message string `json:"mensagem"`
	} `json:"erros,omitempty"`
}

// AutorizarCTe sends POST /cte?ref={ref} and polls until a terminal state.
func (c *Client) AutorizarCTe(ctx context.Context, ref string, payload CTePayload) (*CTeResponse, error) {
	body, statusCode, err := c.do(ctx, http.MethodPost, fmt.Sprintf("/cte?ref=%s", ref), payload.CamposFocus())
	if err != nil {
		return nil, err
	}
	var resp CTeResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling CT-e response (status %d): %w", statusCode, err)
	}

	for i := 0; i < 30; i++ {
		if resp.Status == "autorizado" || resp.Status == "erro_autorizacao" || resp.Status == "cancelado" {
			break
		}
		time.Sleep(2 * time.Second)
		pollBody, _, pollErr := c.do(ctx, http.MethodGet, fmt.Sprintf("/cte/%s", ref), nil)
		if pollErr == nil {
			_ = json.Unmarshal(pollBody, &resp)
		}
	}

	if resp.Status != "autorizado" {
		msg := resp.MensagemSEFAZ
		if msg == "" && len(resp.Erros) > 0 {
			msg = resp.Erros[0].Message
		}
		return &resp, &RejeicaoError{Status: resp.Status, Motivo: msg}
	}
	return &resp, nil
}

// ConsultarCTe returns the current status of a CT-e by ref.
func (c *Client) ConsultarCTe(ctx context.Context, ref string) (*CTeResponse, error) {
	body, _, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/cte/%s", ref), nil)
	if err != nil {
		return nil, err
	}
	var resp CTeResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling CT-e consult response: %w", err)
	}
	return &resp, nil
}

// EmitirCCe sends POST /nfe/{ref}/carta_correcao.
func (c *Client) EmitirCCe(ctx context.Context, ref, textoCorrecao string) (map[string]interface{}, error) {
	payload := map[string]string{"correcao": textoCorrecao}
	body, _, err := c.do(ctx, http.MethodPost, fmt.Sprintf("/nfe/%s/carta_correcao", ref), payload)
	if err != nil {
		return nil, err
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("unmarshaling CCe response: %w", err)
	}
	// A SEFAZ pode recusar a carta com HTTP 200: só "autorizado" vale.
	if st, _ := resp["status"].(string); st != "" && st != "autorizado" {
		msg, _ := resp["mensagem_sefaz"].(string)
		return resp, &RejeicaoError{Status: st, Motivo: msg}
	}
	return resp, nil
}

// HTTPError: a Focus respondeu fora da faixa 2xx. Mensagem é o texto dela; o
// restante é diagnóstico, para o registro da comunicação e o log.
type HTTPError struct {
	StatusCode int
	Codigo     string
	Mensagem   string
	Corpo      string
}

func (e *HTTPError) Error() string {
	switch {
	case e.Mensagem != "" && e.Codigo != "":
		return fmt.Sprintf("Focus NF-e HTTP %d (%s): %s", e.StatusCode, e.Codigo, e.Mensagem)
	case e.Mensagem != "":
		return fmt.Sprintf("Focus NF-e HTTP %d: %s", e.StatusCode, e.Mensagem)
	}
	return fmt.Sprintf("Focus NF-e HTTP %d: %s", e.StatusCode, e.Corpo)
}

// RejeicaoError: a nota foi recusada (pela SEFAZ ou pela validação da Focus).
// O motivo é para o usuário corrigir o cadastro e enviar de novo.
type RejeicaoError struct {
	Status string
	Motivo string
}

// DaFocus diz que quem recusou foi a Focus NF-e, antes de a nota chegar à SEFAZ.
func (e *RejeicaoError) DaFocus() bool { return strings.HasPrefix(e.Status, "HTTP") }

func (e *RejeicaoError) Error() string {
	return fmt.Sprintf("NF-e não autorizada (%s): %s", e.Status, e.Motivo)
}

// EmProcessamentoError: a SEFAZ não respondeu dentro da espera. A nota não foi
// rejeitada — o resultado sai na consulta de status.
type EmProcessamentoError struct {
	Ref string
}

func (e *EmProcessamentoError) Error() string {
	return "a SEFAZ ainda está processando a NF-e; consulte o status em instantes"
}

// NaoEncontradaError: a Focus não tem nota com essa referência — o envio não
// chegou, e a nota pode ser enviada de novo.
type NaoEncontradaError struct {
	Ref string
}

func (e *NaoEncontradaError) Error() string {
	return "a Focus não recebeu a NF-e com a referência " + e.Ref
}

// truncar corta em n caracteres (não bytes): o layout limita o tamanho do campo.
func truncar(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
