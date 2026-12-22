package reforma

import (
	"fmt"
	"strings"
	"time"
)

// Prontidão: o que falta na empresa antes da primeira nota de 2027. Sem isto a
// falta só aparece depois de autorizar (ex.: "nota não contabilizada").

// FatosDaEmpresa é o que o repositório levanta para avaliar a prontidão.
type FatosDaEmpresa struct {
	// Regime: o regime tributário como está no cadastro fiscal ("1" = Simples).
	Regime string
	// SimplesPronto: o Simples cadastrou as alíquotas efetivas do DAS ou optou
	// pelo regime regular do IBS/CBS (ParametrosSimples.Pronto).
	SimplesPronto      bool
	ParametrosGravados bool // a empresa já gravou modo/cobrança na tela da reforma
	Modo               Modo
	// ContasFaltando: nomes das contas de IBS/CBS sem cadastro na contabilização.
	ContasFaltando []string
	// CFOPsSemClassTrib: CFOPs especiais usados nos últimos 12 meses sem
	// cClassTrib padrão cadastrado pela empresa.
	CFOPsSemClassTrib []string
	// NFSeSemNBS: NFS-e dos últimos 12 meses sem o código NBS do serviço.
	NFSeSemNBS int
	// NCMsComIPI: NCMs vendidos nos últimos 12 meses com IPI destacado e sem a
	// marca da Zona Franca — em 2027 o IPI deles vai a zero.
	NCMsComIPI []string
}

// SimplesNacional: o regime do cadastro fiscal é o Simples ("1" ou o nome).
func SimplesNacional(regime string) bool {
	r := strings.ToLower(strings.TrimSpace(regime))
	return r == "1" || strings.Contains(r, "simples")
}

// Níveis da pendência.
const (
	NivelAtencao = "ATENCAO"
	NivelInfo    = "INFO"
)

// Assuntos da pendência.
const (
	AssuntoContas   = "CONTAS_IBS_CBS"
	AssuntoModo     = "MODO_SOMENTE_ATUAL"
	AssuntoCobranca = "COBRANCA"
	AssuntoCFOP     = "CFOP_SEM_CCLASSTRIB"
	AssuntoSimples  = "SIMPLES_NACIONAL"
	AssuntoNBS      = "NFSE_SEM_NBS"
	AssuntoIPIZFM   = "IPI_ZONA_FRANCA"
)

// Pendencia é um item da lista, com a tela que resolve.
type Pendencia struct {
	Nivel    string `json:"nivel"`
	Assunto  string `json:"assunto"`
	Mensagem string `json:"mensagem"`
	Tela     string `json:"tela"`
}

// AvaliarProntidao monta a lista de pendências da empresa na data.
func AvaliarProntidao(f FatosDaEmpresa, hoje time.Time) []Pendencia {
	if SimplesNacional(f.Regime) {
		// O Simples não destaca IBS/CBS do regime normal nem lança essas contas:
		// falta só o que a nota do Simples leva (NT 2026.005).
		if f.SimplesPronto {
			return nil
		}
		return []Pendencia{{Nivel: NivelAtencao, Assunto: AssuntoSimples, Tela: "VFIS0670",
			Mensagem: "Simples Nacional: cadastre as alíquotas efetivas do IBS e da CBS do DAS (informadas pelo contador). " +
				"Elas passam a ser obrigatórias na NF-e a partir de 01/03/2027 (Ato Conjunto RFB/CGIBS nº 7/2026); " +
				"sem elas, a nota é recusada a partir dessa data."}}
	}
	var ps []Pendencia
	if len(f.ContasFaltando) > 0 {
		ps = append(ps, Pendencia{Nivel: NivelAtencao, Assunto: AssuntoContas, Tela: "VCTB0200",
			Mensagem: "Cadastre as contas contábeis de " + strings.Join(f.ContasFaltando, ", ") +
				": sem elas a nota a partir de 01/03/2027 é autorizada, mas não é contabilizada"})
	}
	if f.Modo == ModoSomenteAtual {
		p := Pendencia{Nivel: NivelAtencao, Assunto: AssuntoModo, Tela: "VFIS0670",
			Mensagem: "As notas estão saindo sem o IBS/CBS (\"só o modelo atual\"). Isso vale só até 28/02/2027: volte ao automático"}
		if !ModoSomenteAtual.DesligaGrupoEm(hoje) {
			p.Nivel = NivelInfo
			p.Mensagem = "A opção \"só o modelo atual\" está gravada, mas não vale para notas a partir de 01/03/2027, início da cobrança: elas saem sempre com o IBS/CBS"
		}
		ps = append(ps, p)
	}
	if !f.ParametrosGravados {
		ps = append(ps, Pendencia{Nivel: NivelInfo, Assunto: AssuntoCobranca, Tela: "VFIS0670",
			Mensagem: "Confirme como o preço trata o IBS/CBS a partir de 01/03/2027: por fora (o cliente paga preço + IBS + CBS, o padrão) ou embutido no preço"})
	}
	if len(f.CFOPsSemClassTrib) > 0 {
		ps = append(ps, Pendencia{Nivel: NivelAtencao, Assunto: AssuntoCFOP, Tela: "VFIS0670",
			Mensagem: fmt.Sprintf("Confira a classificação do IBS/CBS (cClassTrib) dos CFOPs %s: bonificação, amostra, transferência, "+
				"remessa e exportação costumam não ter tributação integral, e hoje saem com a integral (000001)", strings.Join(f.CFOPsSemClassTrib, ", "))})
	}
	if f.NFSeSemNBS > 0 {
		ps = append(ps, Pendencia{Nivel: NivelAtencao, Assunto: AssuntoNBS, Tela: "VNFS0100",
			Mensagem: fmt.Sprintf("%d NFS-e dos últimos 12 meses saíram sem o código NBS do serviço. Com o IBS/CBS a NFS-e Nacional "+
				"exige o NBS (9 dígitos): informe-o nas próximas notas de serviço", f.NFSeSemNBS)})
	}
	if len(f.NCMsComIPI) > 0 {
		ps = append(ps, Pendencia{Nivel: NivelInfo, Assunto: AssuntoIPIZFM, Tela: "VFIS0110",
			Mensagem: fmt.Sprintf("A partir de 01/03/2027 o IPI vai a zero, salvo os produtos da Zona Franca de Manaus. Os NCMs %s tiveram IPI "+
				"nos últimos 12 meses e vão sair com IPI zero; marque \"Mantido (Zona Franca)\" só se o produto estiver na lista da Zona Franca",
				strings.Join(f.NCMsComIPI, ", "))})
	}
	return ps
}

// CFOPEspecial: CFOPs de saída que, em regra, não são fornecimento oneroso com
// tributação integral — bonificação e brinde (x910), amostra (x911), outras
// saídas (x949), transferência (x151/x152), remessas e retornos de
// industrialização e demais remessas (x901 a x925) e exportação (7xxx).
func CFOPEspecial(cfop string) bool {
	if len(cfop) != 4 {
		return false
	}
	if cfop[0] == '7' {
		return true
	}
	if cfop[0] != '5' && cfop[0] != '6' {
		return false
	}
	switch r := cfop[1:]; {
	case r == "910", r == "911", r == "949", r == "151", r == "152":
		return true
	case r >= "901" && r <= "925":
		return true
	}
	return false
}
