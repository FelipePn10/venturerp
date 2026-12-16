package fiscal_uc

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

// completarDadosAdicionais escreve nos dados adicionais (infCpl) o que o DANFE
// não mostra sozinho: o número da NF referenciada (o NFref só leva a chave) e o
// pedido de compra do cliente (o xPed não sai impresso). Quem já está citado no
// texto não se repete — o beneficiamento cita "RETORNO REF NF 17242" por conta.
func completarDadosAdicionais(p *focusnfe.NFEPayload) {
	txt := strings.TrimSpace(p.InformacoesAdicionais)
	var refs []string
	for _, r := range p.NotasReferenciadas {
		numero, serie, ok := numeroDaChave(r.ChaveNFe)
		if ok && !citaNumero(txt, numero) {
			refs = append(refs, fmt.Sprintf("NF-e %d série %d", numero, serie))
		}
	}
	if len(refs) > 0 {
		txt = juntarInfCpl(txt, "REF. "+strings.Join(refs, ", "))
	}
	if po := strings.TrimSpace(p.PedidoCompra); po != "" && !citaPedido(txt, po) {
		txt = juntarInfCpl(txt, "PEDIDO DE COMPRA: "+po)
	}
	// infCpl aceita até 5.000 caracteres (o mesmo corte da criação da nota): o
	// complemento não pode empurrar um texto longo para a rejeição do schema.
	if r := []rune(txt); len(r) > 5000 {
		txt = string(r[:5000])
	}
	p.InformacoesAdicionais = txt
}

// numeroDaChave: número e série que a chave de 44 dígitos carrega (nNF nas
// posições 26–34, série nas 23–25).
func numeroDaChave(chave string) (numero, serie int64, ok bool) {
	c := strings.TrimSpace(chave)
	if len(c) != 44 {
		return 0, 0, false
	}
	n, err1 := strconv.ParseInt(c[25:34], 10, 64)
	s, err2 := strconv.ParseInt(c[22:25], 10, 64)
	return n, s, err1 == nil && err2 == nil && n > 0
}

// citacoesDeNF acha "NF 17242", "NF-e nº 17242", "REF NF 17242, 17250": os
// números que vêm logo depois de NF. Número solto no texto (CAT 22/2007) não conta.
var citacoesDeNF = regexp.MustCompile(`(?i)\bNF(?:-?E)?\b\.?\s*(?:N[º°O.]?\s*)?(\d[\d.]*(?:\s*(?:,|E)\s*\d[\d.]*)*)`)
var numerosDoTexto = regexp.MustCompile(`\d[\d.]*`)

func citaNumero(txt string, numero int64) bool {
	alvo := strconv.FormatInt(numero, 10)
	for _, m := range citacoesDeNF.FindAllStringSubmatch(txt, -1) {
		for _, d := range numerosDoTexto.FindAllString(m[1], -1) {
			if strings.TrimLeft(strings.ReplaceAll(d, ".", ""), "0") == alvo {
				return true
			}
		}
	}
	return false
}

// citaPedido: o número do pedido aparece como palavra inteira, não dentro de outra.
func citaPedido(txt, po string) bool {
	return regexp.MustCompile(`(?i)(^|[^0-9A-Z])` + regexp.QuoteMeta(po) + `([^0-9A-Z]|$)`).MatchString(txt)
}

func juntarInfCpl(txt, mais string) string {
	if txt == "" {
		return mais
	}
	return txt + " - " + mais
}
