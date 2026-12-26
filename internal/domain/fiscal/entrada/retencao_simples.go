package entrada

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
)

// RetencaoIndevidaDoSimples avisa (sem impedir) a nota de fornecedor optante
// do Simples Nacional (regime SIMPLES ou MEI no cadastro) que traz retenção de
// PIS, COFINS, CSLL ou IR. O optante não sofre essas retenções (PIS, COFINS e
// CSLL: IN SRF 459/2004; IR: IN SRF 765/2007) — retê-las é cobrar do fornecedor
// um imposto que ele recolhe no DAS. INSS (cessão de mão de obra, anexo IV) e
// ISS podem ser retidos de optante e ficam de fora. Regime vazio (cadastro não
// conferido na Receita) não avisa.
func RetencaoIndevidaDoSimples(e *entity.FiscalEntry, regime string) []Pendencia {
	switch strings.ToUpper(strings.TrimSpace(regime)) {
	case "SIMPLES", "MEI":
	default:
		return nil
	}
	var nomes []string
	total := decimal.Zero
	for _, r := range []struct {
		nome  string
		valor decimal.Decimal
	}{{"PIS", e.ValorRetPIS}, {"COFINS", e.ValorRetCOFINS}, {"CSLL", e.ValorRetCSLL}, {"IR", e.ValorIRRF}} {
		if r.valor.IsPositive() {
			nomes = append(nomes, r.nome)
			total = total.Add(r.valor)
		}
	}
	if len(nomes) == 0 {
		return nil
	}
	return []Pendencia{{Nivel: NivelAtencao, Campo: "retencoes", Mensagem: fmt.Sprintf(
		"o fornecedor é optante do Simples Nacional e a nota retém %s (%s): optante não sofre retenção de PIS, COFINS, CSLL nem de IR — confira a nota e a declaração do fornecedor antes de aprovar, ou zere as retenções",
		juntarComE(nomes), Moeda(total))}}
}

func juntarComE(v []string) string {
	if len(v) == 1 {
		return v[0]
	}
	return strings.Join(v[:len(v)-1], ", ") + " e " + v[len(v)-1]
}
