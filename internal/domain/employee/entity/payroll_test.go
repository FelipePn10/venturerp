package entity

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestDefaultDueDate(t *testing.T) {
	casos := []struct{ kind, comp, quer string }{
		// dez/2026 → jan/2027: 1 sex, 2 sáb, 3 dom, 4 seg, 5 ter, 6 qua → 5º dia útil = 06/01
		{PayrollNet, "2026-12-01", "2027-01-06"},
		// dia 20/12/2026 é domingo → antecipa para sexta 18/12
		{PayrollFGTS, "2026-11-01", "2026-12-18"},
		{PayrollIRRF, "2026-12-15", "2027-01-20"},
	}
	for _, c := range casos {
		if got := DefaultDueDate(c.kind, dia(c.comp)).Format("2006-01-02"); got != c.quer {
			t.Errorf("%s %s: %s, quer %s", c.kind, c.comp, got, c.quer)
		}
	}
}

func TestPayrollValidate(t *testing.T) {
	um, dois := int64(1), int64(2)
	ok := PayrollRun{Competence: dia("2026-11-17"), Lines: []PayrollLine{
		{Kind: PayrollNet, EmployeeID: &um, Amount: decimal.RequireFromString("2500.10")},
		{Kind: PayrollFGTS, EmployeeID: &dois, Amount: decimal.RequireFromString("300")},
	}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if ok.Competence.Day() != 1 || ok.Lines[1].EmployeeID != nil || ok.Lines[0].DueDate.IsZero() {
		t.Fatalf("normalização: %+v", ok)
	}
	ruins := map[string]PayrollRun{
		"sem linhas":    {Competence: dia("2026-11-01")},
		"zero":          {Competence: dia("2026-11-01"), Lines: []PayrollLine{{Kind: PayrollINSS, Amount: decimal.Zero}}},
		"3 casas":       {Competence: dia("2026-11-01"), Lines: []PayrollLine{{Kind: PayrollINSS, Amount: decimal.RequireFromString("1.005")}}},
		"líquido s/ fn": {Competence: dia("2026-11-01"), Lines: []PayrollLine{{Kind: PayrollNet, Amount: decimal.NewFromInt(1)}}},
		"repetido": {Competence: dia("2026-11-01"), Lines: []PayrollLine{
			{Kind: PayrollNet, EmployeeID: &um, Amount: decimal.NewFromInt(1)}, {Kind: PayrollNet, EmployeeID: &um, Amount: decimal.NewFromInt(2)}}},
		"outro s/ desc": {Competence: dia("2026-11-01"), Lines: []PayrollLine{{Kind: PayrollOther, Amount: decimal.NewFromInt(1)}}},
		"tipo":          {Competence: dia("2026-11-01"), Lines: []PayrollLine{{Kind: "VR", Amount: decimal.NewFromInt(1)}}},
		"venc. antes":   {Competence: dia("2026-11-01"), Lines: []PayrollLine{{Kind: PayrollINSS, Amount: decimal.NewFromInt(1), DueDate: dia("2026-10-31")}}},
	}
	for nome, r := range ruins {
		if err := r.Validate(); err == nil {
			t.Errorf("%s: devia recusar", nome)
		}
	}
}

func TestSplitByCostCenter(t *testing.T) {
	a, b := int64(10), int64(20)
	nets := []PayrollLine{
		{Kind: PayrollNet, CostCenterID: &a, Amount: decimal.NewFromInt(100)},
		{Kind: PayrollNet, CostCenterID: &b, Amount: decimal.NewFromInt(100)},
		{Kind: PayrollNet, CostCenterID: &b, Amount: decimal.NewFromInt(100)},
		{Kind: PayrollNet, Amount: decimal.NewFromInt(999)}, // sem centro: fora
	}
	got := SplitByCostCenter(decimal.NewFromInt(100), nets)
	if len(got) != 2 || got[0].CostCenterID != b || got[0].Amount.String() != "66.67" || got[1].Amount.String() != "33.33" {
		t.Fatalf("rateio: %+v", got)
	}
	got = SplitByCostCenter(decimal.RequireFromString("0.10"), nets[:3])
	if s := got[0].Amount.Add(got[1].Amount); s.String() != "0.1" {
		t.Fatalf("centavos perdidos: %+v", got)
	}
	if SplitByCostCenter(decimal.NewFromInt(5), nets[3:]) != nil {
		t.Fatal("sem centro não rateia")
	}
}
