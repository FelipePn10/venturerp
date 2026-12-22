package customer_material_uc

import (
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/customer_material/entity"
)

func notaDaNF5911(t *testing.T) *NotaDeRetorno {
	t.Helper()
	nota, err := MontarNotaDeRetorno(remessaDaNF5911(), emitenteSP, "SP", servicoDaNF5911(),
		[]DevolucaoDeMaterial{{RemittanceItemID: 10, Quantidade: "3.848", Tipo: entity.MovimentoRetorno}})
	if err != nil {
		t.Fatal(err)
	}
	return nota
}

// A LC 214/2025 (art. 542) extingue PIS e COFINS em 1º/01/2027: a nota de
// beneficiamento emitida em 2027 não cobra 0,65% + 3% sobre o serviço nem
// declara o CST 49 no material que volta.
func TestNotaDeRetorno2027SemPISCOFINS(t *testing.T) {
	nota := notaDaNF5911(t)
	nota.semPISCOFINSEm(time.Date(2027, 3, 4, 10, 0, 0, 0, time.UTC))
	if !nota.ValorPIS.IsZero() || !nota.ValorCOFINS.IsZero() {
		t.Fatalf("totais de 2027 com PIS %s COFINS %s", nota.ValorPIS, nota.ValorCOFINS)
	}
	for _, l := range nota.Linhas {
		if l.CSTPIS != "" || l.CSTCOFINS != "" || !l.ValorPIS.IsZero() || !l.ValorCOFINS.IsZero() ||
			!l.AliqPIS.IsZero() || !l.AliqCOFINS.IsZero() {
			t.Fatalf("linha %d de 2027 com PIS/COFINS: %+v", l.Sequencia, l)
		}
	}
}

func TestNotaDeRetorno2026MantemPISCOFINS(t *testing.T) {
	nota := notaDaNF5911(t)
	nota.semPISCOFINSEm(time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC))
	if !nota.ValorPIS.Equal(dec("1.5")) || nota.Linhas[0].CSTPIS != CSTPISCOFINS || nota.Linhas[1].CSTPIS != CSTPISCOFINSRetorno {
		t.Fatalf("2026 muda: PIS %s CSTs %q %q", nota.ValorPIS, nota.Linhas[0].CSTPIS, nota.Linhas[1].CSTPIS)
	}
}
