package entity

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func day(s string) *time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return &t
}

func TestNewEmployeeDefaultsAndValidation(t *testing.T) {
	e, err := NewEmployee(Employee{Name: "  Ana  "}, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if e.Name != "Ana" || e.ContractType != "CLT" || e.Situation != EmployeeActive {
		t.Fatalf("padrões errados: %+v", e)
	}
	for name, bad := range map[string]Employee{
		"sem nome":           {Name: " "},
		"vínculo":            {Name: "A", ContractType: "XYZ"},
		"turno":              {Name: "A", WorkShift: "MADRUGADA"},
		"email":              {Name: "A", WorkEmail: "não-é-email"},
		"custo negativo":     {Name: "A", HourlyCost: decimal.NewFromInt(-1)},
		"jornada":            {Name: "A", WeeklyHours: ptr(decimal.NewFromInt(200))},
		"motivo sem data":    {Name: "A", TerminationReason: "ACORDO"},
		"data sem motivo":    {Name: "A", TerminationDate: day("2026-01-10")},
		"antes da admissão":  {Name: "A", AdmissionDate: day("2026-02-01"), TerminationDate: day("2026-01-10"), TerminationReason: "ACORDO"},
		"papel inválido":     {Name: "A", Roles: []EmployeeRole{{Role: "ASTRONAUTA"}}},
		"papel repetido":     {Name: "A", Roles: []EmployeeRole{{Role: "OPERADOR"}, {Role: "OPERATOR"}}},
		"papel ao contrário": {Name: "A", Roles: []EmployeeRole{{Role: "TECNICO", ValidFrom: day("2026-02-01"), ValidUntil: day("2026-01-01")}}},
	} {
		if _, err := NewEmployee(bad, uuid.New()); err == nil {
			t.Errorf("%s: deveria recusar", name)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestTerminationInactivatesOnlyWhenReached(t *testing.T) {
	today, _ := time.Parse("2006-01-02", "2026-12-10")
	past := Employee{Name: "A", Situation: EmployeeActive, TerminationDate: day("2026-12-10"), TerminationReason: "ACORDO"}
	if err := past.Normalize(today); err != nil || past.Situation != EmployeeInactive {
		t.Fatalf("desligado hoje deve ficar inativo: %v %s", err, past.Situation)
	}
	future := Employee{Name: "A", Situation: EmployeeActive, TerminationDate: day("2026-12-31"), TerminationReason: "ACORDO"}
	if err := future.Normalize(today); err != nil || future.Situation != EmployeeActive {
		t.Fatalf("aviso prévio: segue ativo até a data: %v %s", err, future.Situation)
	}
}

func TestRolesAliasesAndValidity(t *testing.T) {
	for in, want := range map[string]string{"mecanico": RoleManutentor, "PLANNER": RolePlanejador, " Operador ": RoleOperador} {
		if got, err := CanonicalRole(in); err != nil || got != want {
			t.Errorf("%q → %q (%v), queria %q", in, got, err, want)
		}
	}
	r := EmployeeRole{Role: RoleTecnico, ValidFrom: day("2026-01-01"), ValidUntil: day("2026-06-30")}
	// "Hoje" às 23h em São Paulo já é o dia seguinte em UTC: vale o dia do calendário.
	sp := time.FixedZone("BRT", -3*3600)
	if !r.ValidOn(time.Date(2026, 6, 30, 23, 0, 0, 0, sp)) {
		t.Error("o último dia do papel deve valer até o fim do dia local")
	}
	if r.ValidOn(time.Date(2026, 7, 1, 0, 30, 0, 0, sp)) || r.ValidOn(time.Date(2025, 12, 31, 12, 0, 0, 0, sp)) {
		t.Error("fora da vigência não vale")
	}
	e := Employee{Roles: []EmployeeRole{r}}
	if !e.HasRole(RoleTecnico, time.Date(2026, 3, 1, 0, 0, 0, 0, sp)) || e.HasRole(RoleOperador, time.Now()) {
		t.Error("HasRole")
	}
}

func TestPersonalDataDocuments(t *testing.T) {
	ok := PersonalData{CPF: "529.982.247-25", PIS: "120.5655.461-7", ZipCode: "89.010-000", UF: "sc", Gender: "f",
		CNHNumber: "02650306461", CNHCategory: "ab", BankCode: "001", PersonalEmail: "Ana@Mail.com"}
	if err := ok.Normalize(); err != nil {
		t.Fatal(err)
	}
	if ok.CPF != "52998224725" || ok.PIS != "12056554617" || ok.UF != "SC" || ok.CNHCategory != "AB" || ok.PersonalEmail != "ana@mail.com" {
		t.Fatalf("máscara não saiu: %+v", ok)
	}
	for name, bad := range map[string]PersonalData{
		"cpf":        {CPF: "111.111.111-11"},
		"pis":        {PIS: "12056554610"},
		"cep":        {ZipCode: "123"},
		"uf":         {UF: "XX"},
		"cnh":        {CNHNumber: "123"},
		"categoria":  {CNHCategory: "Z"},
		"salário":    {Salary: ptr(decimal.NewFromInt(-5))},
		"nascimento": {BirthDate: ptr(time.Now().AddDate(1, 0, 0))},
	} {
		if err := bad.Normalize(); err == nil {
			t.Errorf("%s: deveria recusar", name)
		}
	}
}

func TestDependentAndJobPosition(t *testing.T) {
	if err := (&Dependent{Name: "Bia"}).Normalize(); err == nil {
		t.Error("dependente sem parentesco")
	}
	if err := (&Dependent{Name: "Bia", Relationship: "filho", CPF: "529.982.247-25"}).Normalize(); err != nil {
		t.Error(err)
	}
	j := JobPosition{Code: " sol-1 ", Name: "Soldador", CBO: "7243-15"}
	if err := j.Normalize(); err != nil || j.Code != "SOL-1" || j.CBO != "724315" {
		t.Fatalf("%v %+v", err, j)
	}
	if err := (&JobPosition{Code: "X", Name: "Y", CBO: "12"}).Normalize(); err == nil {
		t.Error("CBO curto")
	}
}
