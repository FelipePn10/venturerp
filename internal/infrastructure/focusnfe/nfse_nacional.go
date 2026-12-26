package focusnfe

import (
	"strconv"
	"strings"
)

// PrefixoRefNFSeNacional marca a referência da NFS-e emitida pelo padrão
// nacional. A consulta e o cancelamento usam o endpoint pela referência
// gravada na nota — mudar o padrão da empresa depois não manda a consulta de
// uma nota nacional para o endpoint municipal.
const PrefixoRefNFSeNacional = "nfsen"

// RefNFSeNacional: a referência é de NFS-e Nacional (/v2/nfsen).
func RefNFSeNacional(ref string) bool { return strings.HasPrefix(ref, PrefixoRefNFSeNacional) }

func rotaNFSe(ref string) string {
	if RefNFSeNacional(ref) {
		return "/nfsen"
	}
	return "/nfse"
}

// NFSeNacional é a DPS da NFS-e Nacional (leiaute da NT 004 SE/CGNFS-e, com
// o grupo IBS/CBS). Campos: campos.focusnfe.com.br/nfse_nacional/EmissaoDPSXml.html.
type NFSeNacional struct {
	DataEmissao       string // dhEmi
	DataCompetencia   string // dCompet AAAA-MM-DD
	Serie             string
	Numero            int64
	MunicipioEmissora string // cLocEmi: município do prestador

	PrestadorCNPJ, PrestadorIM string
	// OpcaoSimples: 1 não optante, 2 MEI, 3 ME/EPP.
	OpcaoSimples int

	TomadorCNPJ, TomadorCPF, TomadorNome, TomadorEmail   string
	TomadorLogradouro, TomadorNumero, TomadorComplemento string
	TomadorBairro, TomadorCodigoMunicipio, TomadorCEP    string

	MunicipioPrestacao string // cLocPrestacao
	CodigoTributacao   string // cTribNac (6)
	CodigoNBS          string // cNBS (9)
	Descricao          string
	ValorServico       float64
	ValorDeducao       float64
	ISSRetido          bool
	AliquotaISS        float64 // percentual; só vai no Simples (ME/EPP)

	// TributosAproximados (totTrib, Lei 12.741/2012): fora do Simples a DPS
	// tem de trazer valores ou percentuais — o indicador "não informar" é
	// rejeitado para não optante. Nil = não envia o grupo.
	TributosAproximados *NFSeTributosAproximados

	// IBSCBS: vazio no Simples (sem grupo do regime regular).
	IBSCBS *NFSeNacionalIBSCBS
}

// NFSeTributosAproximados: valores aproximados (R$) por esfera.
type NFSeTributosAproximados struct {
	Federal, Estadual, Municipal float64
}

// NFSeNacionalIBSCBS: na DPS vão só os códigos; base, alíquotas e valores o
// ambiente nacional calcula e devolve na NFS-e.
type NFSeNacionalIBSCBS struct {
	CST, ClassTrib, IndicadorOperacao string
	ConsumidorFinal                   bool
}

// Campos monta o JSON plano da Focus.
func (n NFSeNacional) Campos() map[string]any {
	m := map[string]any{
		"data_emissao":                   n.DataEmissao,
		"data_competencia":               n.DataCompetencia,
		"serie_dps":                      n.Serie,
		"numero_dps":                     strconv.FormatInt(n.Numero, 10),
		"emitente_dps":                   "1",
		"codigo_municipio_emissora":      n.MunicipioEmissora,
		"cnpj_prestador":                 soDocumento(n.PrestadorCNPJ),
		"codigo_opcao_simples_nacional":  strconv.Itoa(n.OpcaoSimples),
		"regime_especial_tributacao":     "0",
		"codigo_municipio_prestacao":     n.MunicipioPrestacao,
		"codigo_tributacao_nacional_iss": n.CodigoTributacao,
		"descricao_servico":              n.Descricao,
		"valor_servico":                  dinheiro(n.ValorServico),
		"tributacao_iss":                 "1",
		"tipo_retencao_iss":              "1",
	}
	opcional := map[string]string{
		"inscricao_municipal_prestador": n.PrestadorIM, "cnpj_tomador": soDocumento(n.TomadorCNPJ), "cpf_tomador": soDigitos(n.TomadorCPF),
		"razao_social_tomador": n.TomadorNome, "email_tomador": n.TomadorEmail, "logradouro_tomador": n.TomadorLogradouro,
		"numero_tomador": n.TomadorNumero, "complemento_tomador": n.TomadorComplemento, "bairro_tomador": n.TomadorBairro,
		"codigo_municipio_tomador": n.TomadorCodigoMunicipio, "cep_tomador": soDigitos(n.TomadorCEP), "codigo_nbs": n.CodigoNBS,
	}
	for k, v := range opcional {
		if v != "" {
			m[k] = v
		}
	}
	if n.ValorDeducao > 0 {
		m["valor_deducao_servico"] = dinheiro(n.ValorDeducao)
	}
	if n.ISSRetido {
		m["tipo_retencao_iss"] = "2"
	}
	// pAliq: só o optante do Simples (ME/EPP) informa. Fora dele a alíquota vem
	// da parametrização do município no Sistema Nacional, e informá-la é
	// rejeição (visto na homologação de 10/12/2026).
	if n.OpcaoSimples == 3 && n.AliquotaISS > 0 {
		m["percentual_aliquota_relativa_municipio"] = dinheiro(n.AliquotaISS)
	}
	if t := n.TributosAproximados; t != nil {
		m["valor_total_tributos_federais"] = dinheiro(t.Federal)
		m["valor_total_tributos_estaduais"] = dinheiro(t.Estadual)
		m["valor_total_tributos_municipais"] = dinheiro(t.Municipal)
	}
	if g := n.IBSCBS; g != nil {
		m["finalidade_emissao"] = "0"
		m["consumidor_final"] = "0"
		if g.ConsumidorFinal {
			m["consumidor_final"] = "1"
		}
		m["indicador_destinatario"] = "0"
		m["codigo_indicador_operacao"] = g.IndicadorOperacao
		m["ibs_cbs_situacao_tributaria"] = g.CST
		m["ibs_cbs_classificacao_tributaria"] = g.ClassTrib
	}
	return m
}
