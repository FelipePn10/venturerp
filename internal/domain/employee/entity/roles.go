package entity

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

// Papéis: o que a pessoa faz no sistema. Cada tela oferece só quem tem o papel
// (comprador do pedido, técnico da OS, operador do apontamento…).
const (
	RoleOperador   = "OPERADOR"
	RolePlanejador = "PLANEJADOR"
	RoleComprador  = "COMPRADOR"
	RoleTecnico    = "TECNICO"
	RoleInspetor   = "INSPETOR"
	RoleManutentor = "MANUTENTOR"
	RoleMotorista  = "MOTORISTA"
	RoleConferente = "CONFERENTE"
)

var Roles = []string{RoleOperador, RolePlanejador, RoleComprador, RoleTecnico, RoleInspetor,
	RoleManutentor, RoleMotorista, RoleConferente}

// Nomes antigos que telas e integrações ainda mandam.
var roleAliases = map[string]string{
	"OPERATOR": RoleOperador, "PLANNER": RolePlanejador, "BUYER": RoleComprador,
	"MECANICO": RoleManutentor, "MANUTENCAO": RoleManutentor, "INSPECTOR": RoleInspetor,
	"DRIVER": RoleMotorista, "TECHNICIAN": RoleTecnico,
}

// CanonicalRole traduz o nome antigo e confere o papel.
func CanonicalRole(role string) (string, error) {
	r := strings.ToUpper(strings.TrimSpace(role))
	if a, ok := roleAliases[r]; ok {
		r = a
	}
	if !slices.Contains(Roles, r) {
		return "", domainerr.NewValidation(fmt.Sprintf("papel inválido: %s", role))
	}
	return r, nil
}

type EmployeeRole struct {
	Role       string
	ValidFrom  *time.Time
	ValidUntil *time.Time
}

// ValidOn: papel sem início vale desde sempre; sem fim, para sempre.
func (r EmployeeRole) ValidOn(on time.Time) bool {
	d := dateOf(on)
	if r.ValidFrom != nil && d.Before(dateOf(*r.ValidFrom)) {
		return false
	}
	return r.ValidUntil == nil || !d.After(dateOf(*r.ValidUntil))
}

// dateOf compara só o dia do calendário, cada data no fuso em que veio (DATE do
// banco chega à meia-noite UTC; "hoje" vem no fuso do processo).
func dateOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// NormalizeRoles traduz, confere e recusa papel repetido.
func NormalizeRoles(in []EmployeeRole) ([]EmployeeRole, error) {
	out := make([]EmployeeRole, 0, len(in))
	seen := map[string]bool{}
	for _, r := range in {
		c, err := CanonicalRole(r.Role)
		if err != nil {
			return nil, err
		}
		if seen[c] {
			return nil, domainerr.NewValidation(fmt.Sprintf("papel %s informado duas vezes", c))
		}
		seen[c] = true
		if r.ValidFrom != nil && r.ValidUntil != nil && r.ValidUntil.Before(*r.ValidFrom) {
			return nil, domainerr.NewValidation(fmt.Sprintf("o papel %s termina antes de começar", c))
		}
		r.Role = c
		out = append(out, r)
	}
	return out, nil
}
