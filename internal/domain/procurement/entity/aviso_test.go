package entity

import "testing"

// O aviso de recebimento anda em ordem: liberado só pela conferência, e
// liberado e cancelado são finais.
func TestTransicaoDoAviso(t *testing.T) {
	casos := []struct {
		de, para string
		ok       bool
	}{
		{"SCHEDULED", "ARRIVED", true},
		{"SCHEDULED", "CANCELLED", true},
		{"SCHEDULED", "BLOCKED", true},
		{"SCHEDULED", "IN_CONFERENCE", false},
		{"ARRIVED", "SCHEDULED", true},
		{"ARRIVED", "IN_CONFERENCE", true},
		{"ARRIVED", "CANCELLED", true},
		{"IN_CONFERENCE", "ARRIVED", true},
		{"IN_CONFERENCE", "BLOCKED", true},
		{"IN_CONFERENCE", "CANCELLED", false},
		{"BLOCKED", "ARRIVED", true},
		{"BLOCKED", "CANCELLED", true},
		{"ARRIVED", "RELEASED", false},
		{"BLOCKED", "RELEASED", false},
		{"RELEASED", "ARRIVED", false},
		{"RELEASED", "CANCELLED", false},
		{"CANCELLED", "SCHEDULED", false},
		{"ARRIVED", "ARRIVED", false},
	}
	for _, c := range casos {
		if got := TransicaoDoAvisoPermitida(c.de, c.para); got != c.ok {
			t.Errorf("%s → %s: %v (quer %v)", c.de, c.para, got, c.ok)
		}
	}
}
