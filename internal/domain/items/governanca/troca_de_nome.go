package governanca

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/shopspring/decimal"
)

// Trocar o nome do item muda o que ele aparenta ser em todo lugar que o mostra
// (estrutura, OF, pedido, busca, romaneio); os documentos já emitidos guardam a
// descrição da época. Corrigir a grafia ou completar o nome é seguro. Usar a
// troca para transformar o item em OUTRO produto ("Parafuso M8" → "Porca M10")
// não é: o saldo, as ordens e as estruturas continuariam apontando para ele.

// LimiteIdentidade: fração mínima das palavras do nome atual que o nome novo
// precisa manter (igual, com a grafia corrigida ou abreviada). Abaixo disso o
// nome novo descreve outro produto.
const LimiteIdentidade = 0.8

// CampoNome é o campo do impacto da troca de nome.
const CampoNome = "name"

var numeroNoNome = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

// numerosDoNome são as medidas do nome (M8, 3,00 mm, 1200x3000), como valor:
// "3" e "3,00" são o mesmo número.
func numerosDoNome(s string) []string {
	out := []string{}
	for _, n := range numeroNoNome.FindAllString(s, -1) {
		d, err := decimal.NewFromString(strings.ReplaceAll(n, ",", "."))
		if err != nil {
			continue
		}
		out = append(out, d.String())
	}
	sort.Strings(out)
	return out
}

// medidasPerdidas são os números do nome antigo que não estão no novo
// (contados com repetição): número alterado ou retirado muda o produto.
func medidasPerdidas(antes, depois string) []string {
	novos := map[string]int{}
	for _, n := range numerosDoNome(depois) {
		novos[n]++
	}
	perdidas := []string{}
	for _, n := range numerosDoNome(antes) {
		if novos[n] > 0 {
			novos[n]--
			continue
		}
		perdidas = append(perdidas, n)
	}
	return perdidas
}

// palavrasSemMedida são as palavras significativas do nome sem as que têm
// número (as medidas são conferidas à parte, por valor).
func palavrasSemMedida(s string) []string {
	out := []string{}
	for _, p := range Palavras(s) {
		if !strings.ContainsAny(p, "0123456789") {
			out = append(out, p)
		}
	}
	return out
}

// mesmaPalavra: igual, abreviada (uma começa com a outra, com 3 letras ou mais)
// ou com a grafia corrigida (no máximo 1 letra diferente a cada 5).
func mesmaPalavra(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) >= 3 && len(b) >= 3 && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a)) {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	maior := max(len(ra), len(rb))
	return maior >= 4 && float64(levenshtein(ra, rb)) <= float64(maior)/5
}

// palavrasPerdidas são as palavras do nome atual que o novo não mantém, e a
// fração das que ele mantém.
func palavrasPerdidas(antes, depois string) ([]string, float64) {
	velhas, novas := palavrasSemMedida(antes), palavrasSemMedida(depois)
	if len(velhas) == 0 {
		return nil, 1
	}
	perdidas := []string{}
	for _, v := range velhas {
		achou := false
		for _, n := range novas {
			if mesmaPalavra(v, n) {
				achou = true
				break
			}
		}
		if !achou {
			perdidas = append(perdidas, v)
		}
	}
	return perdidas, float64(len(velhas)-len(perdidas)) / float64(len(velhas))
}

// ondeEstaEmUso descreve o uso do item; vazio quando ele não está em uso.
func ondeEstaEmUso(uso Uso) []string {
	onde := []string{}
	if saldo, err := decimal.NewFromString(strings.TrimSpace(uso.Saldo)); err == nil && !saldo.IsZero() {
		onde = append(onde, fmt.Sprintf("saldo de %s em estoque", strings.Replace(saldo.String(), ".", ",", 1)))
	}
	conta := func(n int64, um, varios string) {
		if n == 1 {
			onde = append(onde, "1 "+um)
		} else if n > 1 {
			onde = append(onde, fmt.Sprintf("%d %s", n, varios))
		}
	}
	conta(uso.OrdensFabricacao, "ordem de fabricação aberta do item", "ordens de fabricação abertas do item")
	conta(uso.OrdensComoMaterial, "ordem de fabricação aberta que consome o item", "ordens de fabricação abertas que consomem o item")
	conta(uso.PedidosVenda, "pedido de venda aberto", "pedidos de venda abertos")
	conta(uso.PedidosCompra, "pedido de compra aberto", "pedidos de compra abertos")
	conta(int64(len(uso.EstruturasPai)), "estrutura ("+strings.Join(uso.EstruturasPai, ", ")+")",
		"estruturas ("+strings.Join(uso.EstruturasPai, ", ")+")")
	return onde
}

// AvaliarTrocaDeNome confere a troca do nome do item. Bloqueia quando ela não é
// segura e, com o item em uso, avisa onde o nome novo vai aparecer e exige o
// motivo (que vai ao histórico do item).
func AvaliarTrocaDeNome(antes, depois string, uso Uso) []Impacto {
	a, d := strings.TrimSpace(antes), strings.TrimSpace(depois)
	if a == d {
		return nil
	}
	impacto := func(sev, msg string, exige bool) Impacto {
		return Impacto{Campo: CampoNome, Rotulo: "Nome", Antes: a, Depois: d, Severidade: sev, Mensagem: msg, ExigeMotivo: exige}
	}
	out := []Impacto{}
	if d == "" {
		return append(out, impacto(ImpactoBloqueia, "O nome do item não pode ficar vazio.", false))
	}
	if uso.MesmoNome != "" {
		out = append(out, impacto(ImpactoBloqueia,
			fmt.Sprintf("Já existe o item %s ativo com o nome %q nesta empresa. Use esse item ou diferencie o nome.", uso.MesmoNome, d), false))
	}
	if uso.NotasEmAndamento > 0 {
		out = append(out, impacto(ImpactoBloqueia,
			fmt.Sprintf("O item está em %d nota(s) de saída em andamento (rascunho, aguardando autorização ou rejeitada). Transmita ou cancele a nota antes de trocar o nome, para ela não sair com uma descrição diferente da do cadastro.", uso.NotasEmAndamento), false))
	}
	// Item sem nome (cadastro que só tinha a descrição técnica) ganhando nome
	// não é troca de identidade.
	onde := ondeEstaEmUso(uso)
	if a == "" || len(onde) == 0 {
		return out
	}
	emUso := strings.Join(onde, ", ")
	if perdidas := medidasPerdidas(a, d); len(perdidas) > 0 {
		out = append(out, impacto(ImpactoBloqueia,
			fmt.Sprintf("O nome novo muda ou retira a(s) medida(s) %s do nome atual, e o item está em uso (%s). Medida diferente é outro produto: cadastre um item novo.", strings.Join(perdidas, ", "), emUso), false))
	} else if perdidas, mantidas := palavrasPerdidas(a, d); mantidas < LimiteIdentidade {
		out = append(out, impacto(ImpactoBloqueia,
			fmt.Sprintf("O nome novo descreve outro produto (não mantém %q do nome atual), e o item está em uso (%s). Cadastre um item novo: trocar o nome mudaria o que o saldo, as ordens e as estruturas representam.", strings.Join(perdidas, " "), emUso), false))
	}
	if TemBloqueio(out) != nil {
		return out
	}
	return append(out, impacto(ImpactoAtencao,
		fmt.Sprintf("O nome novo passa a aparecer em: %s. Documentos já emitidos mantêm o nome da época. Informe o motivo da troca.", emUso), true))
}

// FaltaMotivo recusa a alteração que exige motivo quando ele não veio.
func FaltaMotivo(impactos []Impacto, motivo string) error {
	if strings.TrimSpace(motivo) != "" {
		return nil
	}
	for _, i := range impactos {
		if i.ExigeMotivo {
			return domainerr.NewValidation(i.Rotulo + ": " + i.Mensagem + " O motivo é obrigatório.")
		}
	}
	return nil
}
