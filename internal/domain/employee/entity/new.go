package entity

import (
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// NewEmployee monta um funcionário ativo e confere o cadastro. Código 0 deixa
// o repositório numerar.
func NewEmployee(e Employee, createdBy uuid.UUID) (*Employee, error) {
	e.Situation = EmployeeActive
	e.CreatedBy = createdBy
	if err := e.Normalize(time.Now()); err != nil {
		return nil, err
	}
	return &e, nil
}

// Normalize limpa os campos e aplica as regras do cadastro.
func (e *Employee) Normalize(today time.Time) error {
	e.Name = strings.TrimSpace(e.Name)
	e.SocialName = strings.TrimSpace(e.SocialName)
	e.WorkEmail = strings.TrimSpace(strings.ToLower(e.WorkEmail))
	e.WorkPhone = strings.TrimSpace(e.WorkPhone)
	e.Notes = strings.TrimSpace(e.Notes)
	e.TerminationNotes = strings.TrimSpace(e.TerminationNotes)
	e.ContractType = strings.ToUpper(strings.TrimSpace(e.ContractType))
	e.WorkShift = strings.ToUpper(strings.TrimSpace(e.WorkShift))
	e.TerminationReason = strings.ToUpper(strings.TrimSpace(e.TerminationReason))

	if e.Name == "" {
		return domainerr.NewValidation("informe o nome do funcionário")
	}
	if len([]rune(e.Name)) > 200 || len([]rune(e.SocialName)) > 200 {
		return domainerr.NewValidation("o nome tem no máximo 200 caracteres")
	}
	if e.Code < 0 {
		return domainerr.NewValidation("o código do funcionário deve ser maior que zero")
	}
	if e.ContractType == "" {
		e.ContractType = "CLT"
	}
	if !slices.Contains(ContractTypes, e.ContractType) {
		return domainerr.NewValidation(fmt.Sprintf("tipo de vínculo inválido: %s", e.ContractType))
	}
	if e.WorkShift != "" && !slices.Contains(WorkShifts, e.WorkShift) {
		return domainerr.NewValidation(fmt.Sprintf("turno inválido: %s", e.WorkShift))
	}
	if e.WorkEmail != "" {
		if _, err := mail.ParseAddress(e.WorkEmail); err != nil {
			return domainerr.NewValidation("e-mail de trabalho inválido")
		}
	}
	if e.HourlyCost.IsNegative() {
		return domainerr.NewValidation("o custo-hora não pode ser negativo")
	}
	if e.WeeklyHours != nil && (!e.WeeklyHours.IsPositive() || e.WeeklyHours.GreaterThan(decimal.NewFromInt(168))) {
		return domainerr.NewValidation("a jornada semanal deve estar entre 0 e 168 horas")
	}
	if e.ID != 0 && e.ManagerEmployeeID != nil && *e.ManagerEmployeeID == e.ID {
		return domainerr.NewValidation("o funcionário não pode ser gestor de si mesmo")
	}

	// Desligamento: data e motivo andam juntos, e o desligado sai das buscas.
	if e.TerminationReason != "" && !slices.Contains(TerminationReasons, e.TerminationReason) {
		return domainerr.NewValidation(fmt.Sprintf("motivo de desligamento inválido: %s", e.TerminationReason))
	}
	if e.TerminationDate == nil && e.TerminationReason != "" {
		return domainerr.NewValidation("informe a data do desligamento")
	}
	if e.TerminationDate != nil {
		if e.TerminationReason == "" {
			return domainerr.NewValidation("informe o motivo do desligamento")
		}
		if e.AdmissionDate != nil && e.TerminationDate.Before(*e.AdmissionDate) {
			return domainerr.NewValidation("o desligamento não pode ser antes da admissão")
		}
		if !dateOf(*e.TerminationDate).After(dateOf(today)) {
			e.Situation = EmployeeInactive
		}
	}

	roles, err := NormalizeRoles(e.Roles)
	if err != nil {
		return err
	}
	e.Roles = roles
	return nil
}
