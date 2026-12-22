package employee

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
)

// HandoverStore lista e transfere as pendências (repositório pgx).
type HandoverStore interface {
	Pendencies(ctx context.Context, p entity.HandoverPerson) ([]entity.Pendency, error)
	Transfer(ctx context.Context, de, para entity.HandoverPerson, kinds []entity.HandoverKind, by uuid.UUID) (map[entity.HandoverKind]int64, error)
	HasRoleToday(ctx context.Context, employeeID int64, role string) (bool, error)
	// ManagesIndirectly: o funcionário está abaixo de managerID na cadeia, a
	// partir do 2º nível (subordinado do subordinado em diante).
	ManagesIndirectly(ctx context.Context, managerID, employeeID int64) (bool, error)
	Leavers(ctx context.Context) ([]entity.Leaver, error)
}

// LeaverResponse: desligado (ou com saída marcada) que ainda tem pendências.
type LeaverResponse struct {
	Code            int64              `json:"code"`
	Name            string             `json:"name"`
	TerminationDate string             `json:"termination_date"`
	Scheduled       bool               `json:"scheduled"`
	Total           int64              `json:"total"`
	Pendencies      []PendencyResponse `json:"pendencies"`
}

// Leavers: o desligamento não espera as pendências (sair é direito da
// pessoa), então o RH vê aqui o que ainda precisa passar a alguém.
func (uc *HandoverUseCase) Leavers(ctx context.Context) ([]LeaverResponse, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	lista, err := uc.Store.Leavers(ctx)
	if err != nil {
		return nil, err
	}
	out := []LeaverResponse{}
	for _, l := range lista {
		pend, err := uc.Store.Pendencies(ctx, l.HandoverPerson)
		if err != nil {
			return nil, err
		}
		if len(pend) == 0 {
			continue
		}
		r := LeaverResponse{Code: l.Code, Name: l.Name, TerminationDate: l.TerminationDate.Format("2006-01-02"), Scheduled: l.Scheduled}
		for _, p := range pend {
			info, _ := entity.HandoverInfo(p.Kind)
			r.Total += p.Count
			r.Pendencies = append(r.Pendencies, PendencyResponse{Kind: string(p.Kind), Label: p.Label, RequiredRole: p.Role,
				NeedsLogin: info.NeedsLogin, ReturnOnly: info.ReturnOnly, Count: p.Count, Samples: p.Samples})
		}
		out = append(out, r)
	}
	return out, nil
}

// HandoverUseCase é o desligamento assistido: o que está com o funcionário e a
// passagem, em lote, para outro.
type HandoverUseCase struct {
	Store     HandoverStore
	Employees repository.EmployeeRepository
	Auth      ports.AuthService
}

// HandoverDTO: para quem passar e quais tipos (vazio = todos os que houver).
type HandoverDTO struct {
	ToCode int64    `json:"to_code"`
	Kinds  []string `json:"kinds"`
}

// PendencyResponse é um grupo de pendências para a tela.
type PendencyResponse struct {
	Kind         string   `json:"kind"`
	Label        string   `json:"label"`
	RequiredRole string   `json:"required_role,omitempty"`
	NeedsLogin   bool     `json:"needs_login,omitempty"`
	ReturnOnly   bool     `json:"return_only,omitempty"`
	Count        int64    `json:"count"`
	Samples      []string `json:"samples"`
}

// HandoverResponse: quantas linhas cada tipo passou.
type HandoverResponse struct {
	Moved map[string]int64 `json:"moved"`
}

func pessoa(e *entity.Employee) entity.HandoverPerson {
	return entity.HandoverPerson{ID: e.ID, Code: e.Code, UserID: e.UserID}
}

// Pendencies lista o que está com o funcionário (só os tipos com alguma coisa).
func (uc *HandoverUseCase) Pendencies(ctx context.Context, code int64) ([]PendencyResponse, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	lista, err := uc.Store.Pendencies(ctx, pessoa(e))
	if err != nil {
		return nil, err
	}
	out := make([]PendencyResponse, 0, len(lista))
	for _, p := range lista {
		info, _ := entity.HandoverInfo(p.Kind)
		out = append(out, PendencyResponse{Kind: string(p.Kind), Label: p.Label, RequiredRole: p.Role, NeedsLogin: info.NeedsLogin, ReturnOnly: info.ReturnOnly, Count: p.Count, Samples: p.Samples})
	}
	return out, nil
}

// Transfer passa as pendências escolhidas para outro funcionário ativo da
// empresa, conferindo o papel (comprador, técnico…) e o login quando o tipo exige.
func (uc *HandoverUseCase) Transfer(ctx context.Context, code int64, dto HandoverDTO) (*HandoverResponse, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	if dto.ToCode <= 0 {
		return nil, errorsuc.NewValidationError("informe para quem passar as pendências")
	}
	if dto.ToCode == code {
		return nil, errorsuc.NewValidationError("as pendências precisam ir para outro funcionário")
	}
	de, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	para, err := uc.Employees.GetByCode(ctx, dto.ToCode)
	if err != nil {
		return nil, err
	}
	if para.Situation != entity.EmployeeActive {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("%s está inativo e não pode receber pendências", para.Name))
	}
	kinds := []entity.HandoverKind{}
	if len(dto.Kinds) == 0 {
		atuais, err := uc.Store.Pendencies(ctx, pessoa(de))
		if err != nil {
			return nil, err
		}
		kinds = transferiveis(atuais)
	}
	for _, k := range dto.Kinds {
		kinds = append(kinds, entity.HandoverKind(strings.ToUpper(strings.TrimSpace(k))))
	}
	if len(kinds) == 0 {
		return &HandoverResponse{Moved: map[string]int64{}}, nil
	}
	problemas := []string{}
	for _, k := range kinds {
		info, ok := entity.HandoverInfo(k)
		if !ok {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("tipo de pendência desconhecido: %s", k))
		}
		if info.ReturnOnly {
			return nil, errorsuc.NewValidationError(info.Label + ": não passa para outra pessoa")
		}
		// Alçada, aprovação pendente e chefia decidem quem aprova: mudar é
		// governança, como a política de aprovação (só administrador).
		if governanca[k] && !ehAdmin(ctx, uc.Auth) {
			return nil, fmt.Errorf("%w: %s — só o administrador passa alçada, aprovações pendentes e subordinados", errorsuc.ErrUnauthorized, info.Label)
		}
		if k == entity.HandoverSubordinates {
			abaixo, err := uc.Store.ManagesIndirectly(ctx, de.ID, para.ID)
			if err != nil {
				return nil, err
			}
			if abaixo {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("%s está abaixo de %s na chefia: receber os subordinados fecharia um ciclo de gestão", para.Name, de.Name))
			}
		}
		if info.NeedsLogin && para.UserID == nil {
			problemas = append(problemas, fmt.Sprintf("%s: %s não tem login", info.Label, para.Name))
		}
		if info.Role != "" {
			tem, err := uc.Store.HasRoleToday(ctx, para.ID, info.Role)
			if err != nil {
				return nil, err
			}
			if !tem {
				problemas = append(problemas, fmt.Sprintf("%s: %s não tem o papel %s", info.Label, para.Name, info.Role))
			}
		}
	}
	if len(problemas) > 0 {
		return nil, errorsuc.NewValidationError("não dá para passar: " + strings.Join(problemas, "; "))
	}
	moved, err := uc.Store.Transfer(ctx, pessoa(de), pessoa(para), kinds, actor)
	if err != nil {
		return nil, err
	}
	out := &HandoverResponse{Moved: map[string]int64{}}
	for k, n := range moved {
		out.Moved[string(k)] = n
	}
	return out, nil
}

var governanca = map[entity.HandoverKind]bool{
	entity.HandoverApprovalLevel:   true,
	entity.HandoverPendingApproval: true,
	entity.HandoverSubordinates:    true,
}

func ehAdmin(ctx context.Context, auth ports.AuthService) bool {
	a, ok := auth.(interface{ IsAdmin(context.Context) bool })
	return ok && a.IsAdmin(ctx)
}

// transferiveis: "todos" é tudo o que passa a outra pessoa — EPI e ferramenta
// voltam na aba própria e não entram.
func transferiveis(atuais []entity.Pendency) []entity.HandoverKind {
	out := []entity.HandoverKind{}
	for _, p := range atuais {
		if info, ok := entity.HandoverInfo(p.Kind); ok && !info.ReturnOnly {
			out = append(out, p.Kind)
		}
	}
	return out
}
