package devolucao_venda_uc

import "testing"

// QA-028: a NF-e de devolução de venda é de entrada e leva CST de entrada.
func TestCSTDaDevolucaoEhDeEntrada(t *testing.T) {
	s := func(v string) *string { return &v }
	for saida, quer := range map[string]string{"50": "00", "53": "03", "99": "49", "02": "02"} {
		if got := *cstIPIDeEntrada(s(saida)); got != quer {
			t.Fatalf("IPI %s virou %s, quer %s", saida, got, quer)
		}
	}
	for saida, quer := range map[string]string{"01": "98", "06": "73", "07": "71", "08": "74", "09": "72", "49": "99", "98": "98"} {
		if got := *cstPisCofinsDeEntrada(s(saida)); got != quer {
			t.Fatalf("PIS/COFINS %s virou %s, quer %s", saida, got, quer)
		}
	}
	if cstIPIDeEntrada(nil) != nil || cstPisCofinsDeEntrada(nil) != nil {
		t.Fatal("sem CST na venda tem de continuar sem CST")
	}
}
