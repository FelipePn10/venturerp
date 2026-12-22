package reforma

import (
	"testing"
	"time"
)

// STF, ADIs 8.053/8.071 (acordo homologado em 21/12/2026): até 28/02/2027 vale
// integralmente o regime de 31/12/2026; a cobrança da CBS/IBS começa em 1º/03.
func TestInicioDaCobrancaEmMarcoDe2027(t *testing.T) {
	dia := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	for _, c := range []struct {
		data    string
		iniciou bool
		ano     int
	}{{"2026-12-31", false, 2026}, {"2027-01-04", false, 2026}, {"2027-02-28", false, 2026}, {"2027-03-01", true, 2027}, {"2028-01-10", true, 2028}} {
		d := dia(c.data)
		if CobrancaIniciada(d) != c.iniciou || PISCOFINSExtintos(d) != c.iniciou || IPIReduzidoAZero(d) != c.iniciou ||
			SomaNoTotalDoItem(d) != c.iniciou || Recolhivel(d) != c.iniciou || ModoSomenteAtual.DesligaGrupoEm(d) == c.iniciou {
			t.Fatalf("%s: cobrança iniciada deveria ser %v", c.data, c.iniciou)
		}
		if AnoDasAliquotas(d) != c.ano {
			t.Fatalf("%s: alíquotas de %d, quer %d", c.data, AnoDasAliquotas(d), c.ano)
		}
	}
	// 23h de 28/02 em Brasília ainda é fevereiro (a data vale no fuso em que foi gravada).
	if CobrancaIniciada(time.Date(2027, 2, 28, 23, 0, 0, 0, time.FixedZone("BRT", -3*3600))) {
		t.Fatal("28/02 23h BRT ainda não cobra")
	}
	if RecolhivelNaCompetencia("02/2027") || !RecolhivelNaCompetencia("03/2027") {
		t.Fatal("apuração recolhível a partir da competência 03/2027")
	}
}
