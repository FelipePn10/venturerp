package entrada

import (
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
)

// Optante do Simples não sofre retenção de PIS, COFINS, CSLL nem de IR na
// nota de serviço: a nota com essas retenções pede atenção antes de aprovar.
// INSS e ISS podem ser retidos de optante e não entram no aviso.
func TestRetencaoIndevidaDeOptanteDoSimples(t *testing.T) {
	comPCC := &entity.FiscalEntry{ValorRetPIS: d("6.50"), ValorRetCOFINS: d("30"), ValorRetCSLL: d("10"), ValorIRRF: d("15")}
	for _, regime := range []string{"SIMPLES", "MEI", "simples"} {
		p := RetencaoIndevidaDoSimples(comPCC, regime)
		if len(p) != 1 || p[0].Nivel != NivelAtencao || p[0].Campo != "retencoes" {
			t.Fatalf("%s: pendências %+v", regime, p)
		}
		for _, trecho := range []string{"Simples Nacional", "PIS", "COFINS", "CSLL", "IR", "R$ 61,50"} {
			if !strings.Contains(p[0].Mensagem, trecho) {
				t.Fatalf("%s: mensagem sem %q: %s", regime, trecho, p[0].Mensagem)
			}
		}
	}
	if p := RetencaoIndevidaDoSimples(comPCC, "NORMAL"); len(p) != 0 {
		t.Fatalf("regime normal: %+v", p)
	}
	if p := RetencaoIndevidaDoSimples(comPCC, ""); len(p) != 0 {
		t.Fatalf("regime desconhecido não avisa: %+v", p)
	}
	soINSSeISS := &entity.FiscalEntry{ValorRetPrev: d("110"), ValorISSRet: d("50")}
	if p := RetencaoIndevidaDoSimples(soINSSeISS, "SIMPLES"); len(p) != 0 {
		t.Fatalf("INSS e ISS de optante podem ser retidos: %+v", p)
	}
	soIR := &entity.FiscalEntry{ValorIRRF: d("15")}
	if p := RetencaoIndevidaDoSimples(soIR, "SIMPLES"); len(p) != 1 || !strings.Contains(p[0].Mensagem, "retém IR (R$ 15,00)") {
		t.Fatalf("só IR: %+v", p)
	}
}
