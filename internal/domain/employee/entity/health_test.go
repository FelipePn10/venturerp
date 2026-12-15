package entity

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestAbsenceValidate(t *testing.T) {
	a := Absence{Kind: "FERIAS", StartsOn: dia("2026-12-01"), EndsOn: dia("2026-12-30")}
	if err := a.Validate(); err != nil || a.Days != 30 {
		t.Fatalf("férias de 30 dias: %v %d", err, a.Days)
	}
	for nome, x := range map[string]Absence{
		"fim antes":         {Kind: "FERIAS", StartsOn: dia("2026-12-10"), EndsOn: dia("2026-12-09")},
		"tipo":              {Kind: "XYZ", StartsOn: dia("2026-12-10"), EndsOn: dia("2026-12-10")},
		"outro sem nota":    {Kind: "OUTRO", StartsOn: dia("2026-12-10"), EndsOn: dia("2026-12-10")},
		"mais de um ano":    {Kind: "AFASTAMENTO_INSS", StartsOn: dia("2026-01-01"), EndsOn: dia("2027-01-03")},
		"férias de 4 dias":  {Kind: "FERIAS", StartsOn: dia("2026-12-01"), EndsOn: dia("2026-12-04")},
		"férias de 31 dias": {Kind: "FERIAS", StartsOn: dia("2026-12-01"), EndsOn: dia("2026-12-31")},
	} {
		if err := x.Validate(); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	if err := (&Absence{Kind: "FERIAS", StartsOn: dia("2026-12-01"), EndsOn: dia("2026-12-05")}).Validate(); err != nil {
		t.Fatalf("férias de 5 dias (fração mínima): %v", err)
	}
	if err := (&Absence{Kind: "ATESTADO", StartsOn: dia("2026-12-01"), EndsOn: dia("2026-12-01")}).Validate(); err != nil {
		t.Fatalf("atestado de 1 dia: %v", err)
	}
	b := Absence{StartsOn: dia("2026-12-30"), EndsOn: dia("2027-01-05")}
	if !a.Overlaps(b) || a.Overlaps(Absence{StartsOn: dia("2026-12-31"), EndsOn: dia("2027-01-01")}) {
		t.Fatal("sobreposição errada")
	}
}

func TestExamValidateEStatus(t *testing.T) {
	v := dia("2027-12-01")
	x := OccupationalExam{Kind: "DEMISSIONAL", Result: "APTO", ExamDate: dia("2026-12-01"), ValidUntil: &v}
	if err := x.Validate(); err != nil || x.ValidUntil != nil {
		t.Fatalf("demissional não tem validade: %v %v", err, x.ValidUntil)
	}
	if err := (&OccupationalExam{Kind: "PERIODICO", Result: "APTO_RESTRICAO", ExamDate: dia("2026-12-01")}).Validate(); err == nil {
		t.Fatal("apto com restrição sem descrever")
	}
	hoje := dia("2026-12-14")
	for validade, esperado := range map[string]string{"2026-12-13": "VENCIDO", "2026-12-14": "VENCE_EM_30", "2027-01-13": "VENCE_EM_30", "2027-01-14": "EM_DIA"} {
		d := dia(validade)
		if s := ExamStatus(&d, hoje); s != esperado {
			t.Errorf("validade %s: %s, esperado %s", validade, s, esperado)
		}
	}
}

func TestEncargosCarregamOCustoHora(t *testing.T) {
	l := LaborCharges{Pct: decimal.RequireFromString("63.39")}
	if c := l.Loaded(decimal.RequireFromString("20")); !c.Equal(decimal.RequireFromString("32.678")) {
		t.Fatalf("20 × 1,6339 = %s", c)
	}
}
