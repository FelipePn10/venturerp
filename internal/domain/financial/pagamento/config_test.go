package pagamento

import "testing"

func TestConfigCNAB(t *testing.T) {
	c := ConfigCNAB{Convenio: " 123456 ", AgenciaDV: "x", UltimoNSACobranca: 41}
	if err := c.Normalizar(); err != nil || c.Convenio != "123456" || c.AgenciaDV != "X" || c.Carteira != "1" || c.Especie != "02" || c.ProximoNSACobranca != 42 {
		t.Fatalf("%v %+v", err, c)
	}
	for _, ruim := range []ConfigCNAB{{Convenio: "12-34"}, {AgenciaDV: "12"}, {Carteira: "1234"}, {Especie: "99"}, {UltimoNSACobranca: -1}, {UltimoNSACobranca: 1_000_000}} {
		if err := ruim.Normalizar(); err == nil {
			t.Errorf("aceitou %+v", ruim)
		}
	}
}
