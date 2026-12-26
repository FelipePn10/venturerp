package focusnfe

import (
	"fmt"
	"strconv"
	"strings"
)

// CamposFocus monta o JSON plano do CT-e que a Focus espera (POST /v2/cte):
// cada parte vira campos com sufixo (_emitente, _remetente…), o ICMS vira
// icms_*, o IBS/CBS vira ibs_cbs_*/ibs_*/cbs_* e o RNTRC vai em
// modal_rodoviario. Valores em texto com as casas da Focus ("2935.80").
//
// Campos: campos.focusnfe.com.br/cte/ConhecimentoTransporteXML.html.
func (p CTePayload) CamposFocus() map[string]any {
	m := map[string]any{
		"cfop":              p.CFOP,
		"natureza_operacao": p.NaturezaOperacao,
		"data_emissao":      p.DataEmissao,
		"tipo_documento":    strconv.Itoa(p.TipoCte),
		"modal":             p.Modal,
		"tipo_servico":      strconv.Itoa(p.TipoServico),
		// Local de emissão: o do emitente.
		"codigo_municipio_envio":  p.Emitente.CodigoMunicipio,
		"municipio_envio":         p.Emitente.Municipio,
		"uf_envio":                p.Emitente.UF,
		"codigo_municipio_inicio": p.CodigoMunicipioInicio,
		"municipio_inicio":        p.MunicipioInicio,
		"uf_inicio":               p.MunicipioInicioUF,
		"codigo_municipio_fim":    p.CodigoMunicipioFim,
		"municipio_fim":           p.MunicipioFim,
		"uf_fim":                  p.MunicipioFimUF,
		// retira: 0 = o recebedor retira no aeroporto/filial/porto; 1 = não.
		"retirar_mercadoria":       "1",
		"valor_total":              dinheiro(p.ValorTotalPrestacao),
		"valor_receber":            dinheiro(p.ValorReceber),
		"icms_situacao_tributaria": p.ICMS.SituacaoTributaria,
	}
	if p.RetirarMercadoria != nil && *p.RetirarMercadoria {
		m["retirar_mercadoria"] = "0"
	}
	tomador := 0
	if p.TomadorServico != nil {
		tomador = *p.TomadorServico
	}
	m["tomador"] = strconv.Itoa(tomador)
	m["indicador_inscricao_estadual_tomador"] = indicadorIE(p.parteTomadora(tomador))

	parte(m, "emitente", &p.Emitente, false)
	parte(m, "remetente", &p.Remetente, true)
	parte(m, "expedidor", p.Expedidor, true)
	parte(m, "recebedor", p.Recebedor, true)
	parte(m, "destinatario", &p.Destinatario, true)
	if tomador == 4 {
		parte(m, "tomador", p.Tomador, true)
	}

	if p.ICMS.BaseCalculo > 0 || p.ICMS.Valor > 0 {
		m["icms_base_calculo"] = dinheiro(p.ICMS.BaseCalculo)
		m["icms_aliquota"] = dinheiro(p.ICMS.Aliquota)
		m["icms_valor"] = dinheiro(p.ICMS.Valor)
	}
	if p.ValorCarga > 0 {
		m["valor_total_carga"] = dinheiro(p.ValorCarga)
	}
	if p.ProdutoPredominante != "" {
		m["produto_predominante"] = p.ProdutoPredominante
	}
	if p.Observacao != "" {
		m["observacao"] = p.Observacao
	}
	if len(p.Quantidades) > 0 {
		qs := make([]map[string]any, len(p.Quantidades))
		for i, q := range p.Quantidades {
			qs[i] = map[string]any{"codigo_unidade_medida": q.CodigoUnidade, "tipo_medida": q.TipoMedida,
				"quantidade": strconv.FormatFloat(q.Quantidade, 'f', 4, 64)}
		}
		m["quantidades"] = qs
	}
	if len(p.ChavesNFe) > 0 {
		ns := make([]map[string]any, len(p.ChavesNFe))
		for i, c := range p.ChavesNFe {
			ns[i] = map[string]any{"chave_nfe": c}
		}
		m["nfes"] = ns
	}
	if p.RNTRC != "" {
		m["modal_rodoviario"] = map[string]any{"rntrc": p.RNTRC}
	}
	if g := p.IBSCBS; g != nil && g.CST != "" {
		m["ibs_cbs_situacao_tributaria"] = g.CST
		m["ibs_cbs_classificacao_tributaria"] = g.ClassTrib
		if !g.SemValores {
			m["ibs_cbs_base_calculo"] = dinheiro(g.Base)
			m["ibs_uf_aliquota"] = aliquota(g.AliqIBSUF)
			m["ibs_uf_valor"] = dinheiro(g.ValorIBSUF)
			m["ibs_mun_aliquota"] = aliquota(g.AliqIBSMun)
			m["ibs_mun_valor"] = dinheiro(g.ValorIBSMun)
			m["ibs_valor_total"] = dinheiro(g.ValorIBS)
			m["cbs_aliquota"] = aliquota(g.AliqCBS)
			m["cbs_valor"] = dinheiro(g.ValorCBS)
			if g.ComReducao {
				m["ibs_uf_percentual_reducao_aliquota"] = aliquota(g.RedIBSUF)
				m["ibs_uf_aliquota_efetiva"] = aliquota(g.EfetIBSUF)
				m["ibs_mun_percentual_reducao_aliquota"] = aliquota(g.RedIBSMun)
				m["ibs_mun_aliquota_efetiva"] = aliquota(g.EfetIBSMun)
				m["cbs_percentual_reducao_aliquota"] = aliquota(g.RedCBS)
				m["cbs_aliquota_efetiva"] = aliquota(g.EfetCBS)
			}
		}
		if g.TotalDFe != nil {
			m["valor_total_dfe"] = dinheiro(*g.TotalDFe)
		}
	}
	return m
}

// parteTomadora: quem paga o frete, pelo código do tomador.
func (p CTePayload) parteTomadora(tomador int) *CTeParte {
	switch tomador {
	case 1:
		return p.Expedidor
	case 2:
		return p.Recebedor
	case 3:
		return &p.Destinatario
	case 4:
		return p.Tomador
	}
	return &p.Remetente
}

// indicadorIE (indIEToma): 1 contribuinte, 2 isento de inscrição, 9 não
// contribuinte.
func indicadorIE(t *CTeParte) string {
	if t == nil {
		return "9"
	}
	switch ie := strings.ToUpper(strings.TrimSpace(t.IE)); {
	case ie == "ISENTO":
		return "2"
	case ie != "":
		return "1"
	}
	return "9"
}

// parte grava os campos da parte com o sufixo. Remetente, destinatário e
// demais são brasileiros aqui: país 1058.
func parte(m map[string]any, sufixo string, p *CTeParte, comPais bool) {
	if p == nil {
		return
	}
	campos := map[string]string{
		"cnpj": soDocumento(p.CNPJ), "cpf": soDigitos(p.CPF), "inscricao_estadual": p.IE, "nome": p.Nome,
		"nome_fantasia": p.Fantasia, "logradouro": p.Logradouro, "numero": p.Numero, "complemento": p.Complemento,
		"bairro": p.Bairro, "codigo_municipio": p.CodigoMunicipio, "municipio": p.Municipio, "uf": p.UF,
		"cep": soDigitos(p.CEP), "telefone": soDigitos(p.Telefone), "email": p.Email,
	}
	if comPais {
		campos["codigo_pais"], campos["pais"] = "1058", "BRASIL"
	}
	for k, v := range campos {
		if v != "" {
			m[k+"_"+sufixo] = v
		}
	}
}

func dinheiro(v float64) string { return fmt.Sprintf("%.2f", v) }
func aliquota(v float64) string { return fmt.Sprintf("%.4f", v) }
