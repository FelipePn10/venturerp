package entity

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestCheckCrew(t *testing.T) {
	ok := CrewMember{EmployeeID: 1, Name: "ANA", Active: true}
	sem := CrewMember{EmployeeID: 2, Name: "BETO", Active: true, Missing: []string{"NR-12"}}

	if _, err := CheckCrew(QualificationWarn, nil); err == nil {
		t.Fatal("equipe vazia passou")
	}
	if _, err := CheckCrew(QualificationWarn, []CrewMember{ok, ok}); err == nil {
		t.Fatal("pessoa repetida passou")
	}
	if _, err := CheckCrew(QualificationWarn, []CrewMember{{EmployeeID: 3, Name: "X"}}); err == nil {
		t.Fatal("inativo passou")
	}
	if _, err := CheckCrew(QualificationWarn, []CrewMember{{EmployeeID: 3, Name: "X", Active: true, Hours: decimal.NewFromInt(-1)}}); err == nil {
		t.Fatal("hora negativa passou")
	}
	avisos, err := CheckCrew(QualificationWarn, []CrewMember{ok, sem})
	if err != nil || len(avisos) != 1 || !strings.Contains(avisos[0], "BETO") || !strings.Contains(avisos[0], "NR-12") {
		t.Fatalf("WARN: %v %v", avisos, err)
	}
	if _, err := CheckCrew(QualificationBlock, []CrewMember{ok, sem}); err == nil {
		t.Fatal("BLOCK deixou passar quem não tem habilitação")
	}
	if avisos, err := CheckCrew(QualificationNone, []CrewMember{sem}); err != nil || avisos != nil {
		t.Fatalf("NONE: %v %v", avisos, err)
	}
	// Ausência no dia: férias e afastamentos barram; atestado, falta e folga avisam.
	for _, k := range []string{"FERIAS", "LICENCA_MATERNIDADE", "LICENCA_PATERNIDADE", "AFASTAMENTO_INSS", "ACIDENTE_TRABALHO"} {
		if _, err := CheckCrew(QualificationNone, []CrewMember{ok, {EmployeeID: 4, Name: "CAIO", Active: true, Absence: k}}); err == nil || !strings.Contains(err.Error(), "CAIO") {
			t.Errorf("%s: apontou por quem estava ausente (%v)", k, err)
		}
	}
	avisos, err = CheckCrew(QualificationNone, []CrewMember{{EmployeeID: 4, Name: "CAIO", Active: true, Absence: "ATESTADO"}})
	if err != nil || len(avisos) != 1 || !strings.Contains(avisos[0], "atestado") {
		t.Fatalf("atestado devia só avisar: %v %v", avisos, err)
	}
}

func TestEmployeeQualificationValidity(t *testing.T) {
	doze := 12
	g := EmployeeQualification{QualificationID: 1, ObtainedOn: time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)}
	if err := g.Normalize(&doze); err != nil {
		t.Fatal(err)
	}
	if g.ValidUntil == nil || !g.ValidUntil.Equal(time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("validade do catálogo não aplicada: %v", g.ValidUntil)
	}
	if !g.ValidOn(time.Date(2027, 1, 10, 23, 0, 0, 0, time.Local)) || g.ValidOn(time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)) || g.ValidOn(time.Date(2026, 1, 9, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("vigência errada")
	}
	antes := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := (&EmployeeQualification{QualificationID: 1, ObtainedOn: g.ObtainedOn, ValidUntil: &antes}).Normalize(nil); err == nil {
		t.Fatal("validade antes da obtenção passou")
	}
}

func TestPINAndBadge(t *testing.T) {
	for _, ruim := range []string{"123", "123456789", "12a4", "1111", "1234", "4321", "56789"} {
		if ValidatePIN(ruim) == nil {
			t.Errorf("PIN %q aceito", ruim)
		}
	}
	for _, bom := range []string{"2580", "731904"} {
		if err := ValidatePIN(bom); err != nil {
			t.Errorf("PIN %q recusado: %v", bom, err)
		}
	}
	if b, err := NormalizeBadge("  "); err != nil || b != nil {
		t.Fatal("crachá vazio deveria limpar")
	}
	if _, err := NormalizeBadge("FUN 01"); err == nil {
		t.Fatal("crachá com espaço aceito")
	}
	if s := (&ShopFloorSettings{QualificationPolicy: "x"}).Normalize(); s == nil {
		t.Fatal("política inválida aceita")
	}
}
