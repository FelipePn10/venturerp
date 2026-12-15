package entity

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestHourlyCostOf(t *testing.T) {
	d := func(s string) *decimal.Decimal { v := decimal.RequireFromString(s); return &v }
	casos := []struct {
		nome    string
		salario *decimal.Decimal
		tipo    string
		jornada *decimal.Decimal
		quer    string
	}{
		{"mensalista 44 h", d("3300"), "MENSAL", d("44"), "15"},
		{"tipo vazio = mensal", d("2000"), "", d("40"), "10"},
		{"horista", d("18.5"), "HORISTA", nil, "18.5"},
		{"sem jornada", d("3000"), "MENSAL", nil, "0"},
		{"sem salário", nil, "MENSAL", d("44"), "0"},
		{"dízima", d("1000"), "MENSAL", d("44"), "4.5455"},
	}
	for _, c := range casos {
		if got := HourlyCostOf(c.salario, c.tipo, c.jornada); !got.Equal(decimal.RequireFromString(c.quer)) {
			t.Errorf("%s: %s, quer %s", c.nome, got, c.quer)
		}
	}
}
