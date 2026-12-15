package entity

import (
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/FelipePn10/panossoerp/internal/pkg/validation"
	"github.com/shopspring/decimal"
)

// PersonalData são os dados pessoais, documentos, endereço, salário e conta do
// funcionário. Ficam fora do cadastro principal porque só quem tem o módulo de
// RH os vê (LGPD).
type PersonalData struct {
	CPF, RG, RGIssuer, RGUF         string
	RGIssueDate, BirthDate          *time.Time
	Gender, MaritalStatus           string
	Nationality, BirthCity, BirthUF string
	// Estrangeiro: países pela sigla do cadastro de países; RNM = Registro
	// Nacional Migratório (antigo RNE).
	NationalityCountry, BirthCountry string
	Passport, RNM                    string
	ArrivalDate                      *time.Time
	MotherName, FatherName           string
	PIS, CTPSNumber, CTPSSeries      string
	CTPSUF, VoterTitle, MilitaryCert string
	CNHNumber, CNHCategory           string
	CNHExpiry                        *time.Time
	EducationLevel, Race             string
	HasDisability                    bool
	DisabilityNotes                  string
	ZipCode, Street, StreetNumber    string
	Complement, District, City, UF   string
	PersonalEmail, PersonalPhone     string
	EmergencyName, EmergencyPhone    string
	Salary                           *decimal.Decimal
	SalaryType                       string
	BankCode, BankAgency             string
	BankAccount, BankAccountType     string
	PixKey                           string
	// PayrollRegistration: matrícula no sistema de folha do contador (vazio = o código do funcionário).
	PayrollRegistration string
	UpdatedAt           time.Time
}

var (
	MaritalStatuses = []string{"SOLTEIRO", "CASADO", "DIVORCIADO", "SEPARADO", "VIUVO", "UNIAO_ESTAVEL"}
	EducationLevels = []string{"FUNDAMENTAL_INCOMPLETO", "FUNDAMENTAL", "MEDIO_INCOMPLETO", "MEDIO", "TECNICO",
		"SUPERIOR_INCOMPLETO", "SUPERIOR", "POS_GRADUACAO", "MESTRADO", "DOUTORADO"}
	Races         = []string{"BRANCA", "PRETA", "PARDA", "AMARELA", "INDIGENA", "NAO_INFORMADO"}
	CNHCategories = []string{"ACC", "A", "B", "C", "D", "E", "AB", "AC", "AD", "AE"}
	Relationships = []string{"CONJUGE", "COMPANHEIRO", "FILHO", "ENTEADO", "PAI", "MAE", "TUTELADO", "OUTRO"}
)

var naoDigito = regexp.MustCompile(`\D`)

var documentoEstrangeiro = regexp.MustCompile(`^[A-Z0-9]+$`)

func digits(s string) string { return naoDigito.ReplaceAllString(s, "") }

func upper(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func oneOf(campo, v string, lista []string) error {
	if v != "" && !slices.Contains(lista, v) {
		return domainerr.NewValidation(fmt.Sprintf("%s inválido: %s", campo, v))
	}
	return nil
}

func uf(campo, v string) error {
	if v != "" && !validation.UFValida(v) {
		return domainerr.NewValidation(fmt.Sprintf("%s: UF inválida (%s)", campo, v))
	}
	return nil
}

// ValidPIS confere o dígito do PIS/PASEP/NIT.
func ValidPIS(pis string) bool {
	if len(pis) != 11 || strings.Count(pis, pis[:1]) == 11 {
		return false
	}
	pesos := []int{3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	soma := 0
	for i, p := range pesos {
		soma += int(pis[i]-'0') * p
	}
	dv := 11 - soma%11
	if dv >= 10 {
		dv = 0
	}
	return int(pis[10]-'0') == dv
}

// Normalize limpa máscaras e confere os documentos.
func (p *PersonalData) Normalize() error {
	p.CPF = digits(p.CPF)
	p.PIS = digits(p.PIS)
	p.CNHNumber = digits(p.CNHNumber)
	p.ZipCode = digits(p.ZipCode)
	p.BankCode = digits(p.BankCode)
	for _, s := range []*string{&p.RGUF, &p.BirthUF, &p.CTPSUF, &p.UF, &p.Gender, &p.MaritalStatus,
		&p.CNHCategory, &p.EducationLevel, &p.Race, &p.SalaryType, &p.BankAccountType,
		&p.NationalityCountry, &p.BirthCountry, &p.Passport, &p.RNM, &p.PayrollRegistration} {
		*s = upper(*s)
	}
	for _, s := range []*string{&p.RG, &p.RGIssuer, &p.Nationality, &p.BirthCity, &p.MotherName, &p.FatherName,
		&p.CTPSNumber, &p.CTPSSeries, &p.VoterTitle, &p.MilitaryCert, &p.DisabilityNotes, &p.Street,
		&p.StreetNumber, &p.Complement, &p.District, &p.City, &p.PersonalPhone, &p.EmergencyName,
		&p.EmergencyPhone, &p.BankAgency, &p.BankAccount, &p.PixKey} {
		*s = strings.TrimSpace(*s)
	}
	p.PersonalEmail = strings.ToLower(strings.TrimSpace(p.PersonalEmail))

	if p.CPF != "" && !validation.ValidateCPF(p.CPF) {
		return domainerr.NewValidation("CPF inválido")
	}
	if p.PIS != "" && !ValidPIS(p.PIS) {
		return domainerr.NewValidation("PIS/NIS inválido")
	}
	if p.CNHNumber != "" && len(p.CNHNumber) != 11 {
		return domainerr.NewValidation("a CNH tem 11 dígitos")
	}
	if p.ZipCode != "" && len(p.ZipCode) != 8 {
		return domainerr.NewValidation("o CEP tem 8 dígitos")
	}
	if p.BankCode != "" && len(p.BankCode) != 3 {
		return domainerr.NewValidation("o código do banco tem 3 dígitos")
	}
	if p.PersonalEmail != "" {
		if _, err := mail.ParseAddress(p.PersonalEmail); err != nil {
			return domainerr.NewValidation("e-mail pessoal inválido")
		}
	}
	if p.Gender != "" && p.Gender != "M" && p.Gender != "F" && p.Gender != "O" {
		return domainerr.NewValidation("sexo inválido")
	}
	if p.Salary != nil && p.Salary.IsNegative() {
		return domainerr.NewValidation("o salário não pode ser negativo")
	}
	if p.SalaryType != "" && p.SalaryType != "MENSAL" && p.SalaryType != "HORISTA" {
		return domainerr.NewValidation("tipo de salário inválido")
	}
	if p.BankAccountType != "" && !slices.Contains([]string{"CORRENTE", "POUPANCA", "SALARIO"}, p.BankAccountType) {
		return domainerr.NewValidation("tipo de conta inválido")
	}
	for _, c := range []struct {
		campo, v string
		lista    []string
	}{
		{"estado civil", p.MaritalStatus, MaritalStatuses},
		{"escolaridade", p.EducationLevel, EducationLevels},
		{"raça/cor", p.Race, Races},
		{"categoria da CNH", p.CNHCategory, CNHCategories},
	} {
		if err := oneOf(c.campo, c.v, c.lista); err != nil {
			return err
		}
	}
	for _, c := range [][2]string{{"RG", p.RGUF}, {"naturalidade", p.BirthUF}, {"CTPS", p.CTPSUF}, {"endereço", p.UF}} {
		if err := uf(c[0], c[1]); err != nil {
			return err
		}
	}
	if p.BirthCountry != "" && p.BirthCountry != "BRA" && p.BirthUF != "" {
		return domainerr.NewValidation("UF de nascimento só para quem nasceu no Brasil: para o estrangeiro, informe o país e a cidade")
	}
	for _, c := range []struct {
		campo, v, invalido string
		max                int
	}{{"passaporte", p.Passport, "inválido", 20}, {"RNM", p.RNM, "inválido", 15}, {"matrícula no contador", p.PayrollRegistration, "inválida", 20}} {
		if c.v != "" && !documentoEstrangeiro.MatchString(c.v) || len(c.v) > c.max {
			return domainerr.NewValidation(fmt.Sprintf("%s %s: use só letras e números (até %d)", c.campo, c.invalido, c.max))
		}
	}
	if p.BirthDate != nil && p.BirthDate.After(time.Now()) {
		return domainerr.NewValidation("a data de nascimento está no futuro")
	}
	return nil
}

// Dependent é dependente do funcionário (IR, salário-família, plano de saúde).
type Dependent struct {
	ID              int64
	Name            string
	Relationship    string
	BirthDate       *time.Time
	CPF             string
	IncomeTax       bool
	FamilyAllowance bool
	HealthPlan      bool
}

func (d *Dependent) Normalize() error {
	d.Name = strings.TrimSpace(d.Name)
	d.Relationship = upper(d.Relationship)
	d.CPF = digits(d.CPF)
	if d.Name == "" {
		return domainerr.NewValidation("informe o nome do dependente")
	}
	if d.Relationship == "" {
		return domainerr.NewValidation("informe o parentesco do dependente")
	}
	if err := oneOf("parentesco", d.Relationship, Relationships); err != nil {
		return err
	}
	if d.CPF != "" && !validation.ValidateCPF(d.CPF) {
		return domainerr.NewValidation("CPF do dependente inválido")
	}
	if d.BirthDate != nil && d.BirthDate.After(time.Now()) {
		return domainerr.NewValidation("a data de nascimento do dependente está no futuro")
	}
	return nil
}

// Normalize do cargo.
func (j *JobPosition) Normalize() error {
	j.Code = upper(j.Code)
	j.Name = strings.TrimSpace(j.Name)
	j.CBO = digits(j.CBO)
	j.Description = strings.TrimSpace(j.Description)
	if j.Code == "" || len(j.Code) > 20 {
		return domainerr.NewValidation("informe o código do cargo (até 20 caracteres)")
	}
	if j.Name == "" {
		return domainerr.NewValidation("informe o nome do cargo")
	}
	if j.CBO != "" && len(j.CBO) != 6 {
		return domainerr.NewValidation("o CBO tem 6 dígitos")
	}
	return nil
}

// HoursPerWeekToMonth: a convenção da CLT para o divisor do salário-hora
// (jornada semanal × 5: 44 h → 220 h; 40 h → 200 h).
var HoursPerWeekToMonth = decimal.NewFromInt(5)

// HourlyCostOf é o custo-hora da pessoa, calculado (ninguém digita): horista,
// o próprio salário; mensalista, salário ÷ horas do mês pela jornada semanal.
// Sem salário ou sem jornada, zero: o custo da OF usa a taxa do centro de trabalho.
// shortcut: sem encargos (INSS patronal, FGTS, férias, 13º); se o custo da OF
// precisar do custo cheio, somar um percentual de encargos por empresa aqui.
func HourlyCostOf(salary *decimal.Decimal, salaryType string, weeklyHours *decimal.Decimal) decimal.Decimal {
	if salary == nil || !salary.IsPositive() {
		return decimal.Zero
	}
	if salaryType == "HORISTA" {
		return salary.Round(4)
	}
	if weeklyHours == nil || !weeklyHours.IsPositive() {
		return decimal.Zero
	}
	return salary.Div(weeklyHours.Mul(HoursPerWeekToMonth)).Round(4)
}
