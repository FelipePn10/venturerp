package entity

import (
	"strings"
	"testing"
)

func periodo(right int, fracoes ...int) AcquisitionPeriod {
	p := AcquisitionPeriod{Start: dia("2025-03-01"), End: dia("2026-02-28"), Limit: dia("2027-02-28"), Right: right, Fractions: fracoes}
	for _, f := range fracoes {
		p.Used += f
	}
	return p
}

func TestCheckVacationPart(t *testing.T) {
	casos := []struct {
		nome   string
		p      AcquisitionPeriod
		inicio string
		dias   int
		erro   string
	}{
		{"30 de uma vez", periodo(30), "2026-06-01", 30, ""},
		{"antes de completar", periodo(30), "2026-02-28", 10, "só se completa"},
		{"14 + 16", periodo(30), "2026-06-01", 14, ""},
		{"5 sem 14 e sobra 25", periodo(30), "2026-06-01", 5, ""},
		{"10 + 10 sem parte de 14", periodo(30, 10), "2026-06-01", 10, "14 dias ou mais"},
		{"10 + 14 + 6", periodo(30, 10, 14), "2026-06-01", 6, ""},
		{"3ª parte sem fechar o saldo", periodo(30, 5, 14), "2026-06-01", 5, "3ª e última"},
		{"sobra de 3", periodo(30), "2026-06-01", 27, "sobrariam 3"},
		{"acima do saldo", periodo(30, 20), "2026-06-01", 15, "10 dia(s) de saldo"},
		{"quatro partes", periodo(30, 10, 14, 6), "2026-06-01", 5, "saldo"},
		{"direito 12 de uma vez", periodo(12), "2026-06-01", 12, ""},
		{"direito 12 em partes", periodo(12), "2026-06-01", 6, "uma vez só"},
		{"sem direito", periodo(0), "2026-06-01", 5, "sem direito"},
	}
	for _, c := range casos {
		_, err := CheckVacationPart(c.p, dia(c.inicio), c.dias)
		if c.erro == "" && err != nil || c.erro != "" && (err == nil || !strings.Contains(err.Error(), c.erro)) {
			t.Errorf("%s: %v (esperado %q)", c.nome, err, c.erro)
		}
	}
	// Depois do prazo para gozo: aceita e avisa da dobra.
	aviso, err := CheckVacationPart(periodo(30), dia("2027-02-20"), 20)
	if err != nil || !strings.Contains(aviso, "11 dia(s)") || !strings.Contains(aviso, "dobro") {
		t.Fatalf("dobra: %q %v", aviso, err)
	}
}

func TestPeriodForVacationEFill(t *testing.T) {
	ps := []AcquisitionPeriod{
		{Start: dia("2024-03-01"), End: dia("2025-02-28"), Limit: dia("2026-02-28"), Right: 30, Used: 30},
		{Start: dia("2025-03-01"), End: dia("2026-02-28"), Limit: dia("2027-02-28"), Right: 30, Used: 10},
		{Start: dia("2026-03-01"), End: dia("2027-02-28"), Limit: dia("2028-02-29"), Right: 30},
	}
	p, err := PeriodForVacation(ps, dia("2026-12-01"), nil)
	if err != nil || !p.Start.Equal(dia("2025-03-01")) {
		t.Fatalf("mais antigo com saldo: %v %+v", err, p)
	}
	if _, err := PeriodForVacation(ps[:1], dia("2026-12-01"), nil); err == nil || !strings.Contains(err.Error(), "nenhum período") {
		t.Fatalf("sem saldo: %v", err)
	}
	w := dia("2026-03-01")
	if p, err := PeriodForVacation(ps, dia("2027-04-01"), &w); err != nil || !p.Start.Equal(w) {
		t.Fatalf("informado: %v", err)
	}
	if _, err := PeriodForVacation(nil, dia("2027-04-01"), nil); err == nil || !strings.Contains(err.Error(), "admissão") {
		t.Fatalf("sem admissão: %v", err)
	}
	for _, c := range []struct {
		i      int
		hoje   string
		status string
	}{{0, "2026-12-15", PeriodDone}, {1, "2027-01-15", PeriodExpiring}, {1, "2026-06-01", PeriodOpen}, {1, "2027-03-01", PeriodExpired}, {2, "2026-12-15", PeriodAcquiring}} {
		p := ps[c.i]
		p.Fill(dia(c.hoje))
		if p.Status != c.status {
			t.Errorf("período %d em %s: %s, esperado %s", c.i, c.hoje, p.Status, c.status)
		}
	}
}
