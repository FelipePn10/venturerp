package entity

import "testing"

// O aviso da janela de recebimento: chegada antes do início, depois do fim ou
// com a descarga terminando depois do fim. Sem janela, nada a avisar.
func TestAvisoDaJanelaDeRecebimento(t *testing.T) {
	j := JanelaDeRecebimento{Inicio: "08:00", Fim: "17:00", DescargaMin: 90}
	for _, c := range []struct {
		hora string
		j    JanelaDeRecebimento
		quer string
	}{
		{"10:00", j, ""},
		{"08:00", j, ""},
		{"15:30", j, ""},
		{"06:30", j, "chegada agendada para 06:30, antes da janela de recebimento do fornecedor (08:00 às 17:00)"},
		{"17:30", j, "chegada agendada para 17:30, depois da janela de recebimento do fornecedor (08:00 às 17:00)"},
		{"16:00", j, "a descarga de 90 min termina às 17:30, depois do fim da janela de recebimento do fornecedor (17:00)"},
		{"07:00", JanelaDeRecebimento{Inicio: "08:00"}, "chegada agendada para 07:00, antes da janela de recebimento do fornecedor (a partir das 08:00)"},
		{"23:00", JanelaDeRecebimento{Inicio: "08:00"}, ""},
		{"18:00", JanelaDeRecebimento{Fim: "17:00"}, "chegada agendada para 18:00, depois da janela de recebimento do fornecedor (até as 17:00)"},
		{"03:00", JanelaDeRecebimento{}, ""},
		{"03:00", JanelaDeRecebimento{Inicio: "xx"}, ""},
	} {
		if got := c.j.Aviso(c.hora); got != c.quer {
			t.Errorf("%s %+v: %q, quer %q", c.hora, c.j, got, c.quer)
		}
	}
}
