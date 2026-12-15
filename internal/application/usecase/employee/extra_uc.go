package employee

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
)

// MyEmployeeUseCase devolve o funcionário vinculado ao usuário da sessão — é o
// que as telas usam para preencher "quem pediu", "quem apontou"…
type MyEmployeeUseCase struct {
	Repo repository.EmployeeRepository
	Auth ports.AuthService
}

func (uc *MyEmployeeUseCase) Execute(ctx context.Context) (*response.EmployeeResponse, error) {
	uid, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	e, err := uc.Repo.GetByUserID(ctx, uid)
	if err != nil {
		return nil, err
	}
	return toEmployeeResponse(e), nil
}

// CompanyUsers lista os logins da empresa para o vínculo com o funcionário.
func (uc *MyEmployeeUseCase) CompanyUsers(ctx context.Context) ([]response.EmployeeCompanyUserResponse, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	list, err := uc.Repo.CompanyUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]response.EmployeeCompanyUserResponse, 0, len(list))
	for _, u := range list {
		out = append(out, response.EmployeeCompanyUserResponse{UserID: u.UserID.String(), Name: u.Name, Email: u.Email,
			Active: u.Active, EmployeeCode: u.EmployeeCode, EmployeeName: u.EmployeeName})
	}
	return out, nil
}

type EmployeeHistoryUseCase struct {
	Repo repository.EmployeeRepository
	Auth ports.AuthService
}

func (uc *EmployeeHistoryUseCase) Execute(ctx context.Context, code int64) ([]response.EmployeeAssignmentResponse, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	list, err := uc.Repo.History(ctx, code)
	if err != nil {
		return nil, err
	}
	out := make([]response.EmployeeAssignmentResponse, 0, len(list))
	for _, h := range list {
		r := response.EmployeeAssignmentResponse{ChangedAt: h.ChangedAt, ChangedByEmail: h.ChangedByEmail,
			ContractType: h.ContractType, JobPositionName: h.JobPositionName, DepartmentName: h.DepartmentName,
			CostCenterCode: h.CostCenterCode, ManagerName: h.ManagerName, Situation: h.Situation}
		// Custo-hora fora do histórico: deixa deduzir o salário (só o RH vê, nos dados pessoais).
		out = append(out, r)
	}
	return out, nil
}

// PermissaoExplicita responde se o usuário recebeu a ação no módulo por perfil
// (ou é ADMIN). Dado pessoal não segue a regra geral de "sem perfil vale o
// papel": quem não recebeu o módulo de RH não vê CPF, salário nem conta.
type PermissaoExplicita interface {
	PodeExplicitamente(ctx context.Context, m acesso.Modulo, a acesso.Acao) (bool, error)
}

// PersonalDataUseCase lê e grava dados pessoais e dependentes (módulo RH).
type PersonalDataUseCase struct {
	Repo   repository.EmployeeRepository
	Auth   ports.AuthService
	Acesso PermissaoExplicita
}

func (uc *PersonalDataUseCase) exige(ctx context.Context, a acesso.Acao) error {
	if uc.Acesso == nil {
		return errorsuc.ErrUnauthorized
	}
	ok, err := uc.Acesso.PodeExplicitamente(ctx, acesso.RH, a)
	if err != nil {
		return err
	}
	if !ok {
		return errorsuc.ErrUnauthorized
	}
	return nil
}

func (uc *PersonalDataUseCase) Get(ctx context.Context, code int64) (*response.EmployeePersonalDataResponse, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	p, err := uc.Repo.GetPersonalData(ctx, code)
	if err != nil {
		return nil, err
	}
	e, err := uc.Repo.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	r := toPersonalResponse(p)
	r.HourlyCost = e.HourlyCost.StringFixed(4)
	return r, nil
}

func (uc *PersonalDataUseCase) Save(ctx context.Context, code int64, dto request.EmployeePersonalDataDTO) (*response.EmployeePersonalDataResponse, error) {
	if err := uc.exige(ctx, acesso.IncluirAlterar); err != nil {
		return nil, err
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	p, err := fromPersonalDTO(dto)
	if err != nil {
		return nil, err
	}
	if err := p.Normalize(); err != nil {
		return nil, err
	}
	if err := uc.Repo.SavePersonalData(ctx, code, p, actor); err != nil {
		return nil, err
	}
	e, err := uc.Repo.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if err := uc.Repo.SetHourlyCost(ctx, code, entity.HourlyCostOf(p.Salary, p.SalaryType, e.WeeklyHours)); err != nil {
		return nil, err
	}
	return uc.Get(ctx, code)
}

func (uc *PersonalDataUseCase) ListDependents(ctx context.Context, code int64) ([]response.EmployeeDependentResponse, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	list, err := uc.Repo.ListDependents(ctx, code)
	if err != nil {
		return nil, err
	}
	out := make([]response.EmployeeDependentResponse, 0, len(list))
	for _, d := range list {
		out = append(out, toDependentResponse(d))
	}
	return out, nil
}

func (uc *PersonalDataUseCase) SaveDependent(ctx context.Context, code int64, dto request.EmployeeDependentDTO) (*response.EmployeeDependentResponse, error) {
	if err := uc.exige(ctx, acesso.IncluirAlterar); err != nil {
		return nil, err
	}
	birth, err := optDate("data de nascimento", dto.BirthDate)
	if err != nil {
		return nil, err
	}
	d := entity.Dependent{ID: dto.ID, Name: dto.Name, Relationship: dto.Relationship, BirthDate: birth, CPF: dto.CPF,
		IncomeTax: dto.IncomeTax, FamilyAllowance: dto.FamilyAllowance, HealthPlan: dto.HealthPlan}
	if err := d.Normalize(); err != nil {
		return nil, err
	}
	saved, err := uc.Repo.SaveDependent(ctx, code, &d)
	if err != nil {
		return nil, err
	}
	r := toDependentResponse(*saved)
	return &r, nil
}

func (uc *PersonalDataUseCase) DeleteDependent(ctx context.Context, code, id int64) error {
	if err := uc.exige(ctx, acesso.Excluir); err != nil {
		return err
	}
	return uc.Repo.DeleteDependent(ctx, code, id)
}

// JobPositionUseCase mantém o catálogo de cargos.
type JobPositionUseCase struct {
	Repo repository.EmployeeRepository
	Auth ports.AuthService
}

func (uc *JobPositionUseCase) List(ctx context.Context) ([]response.EmployeeJobPositionResponse, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	list, err := uc.Repo.ListJobPositions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]response.EmployeeJobPositionResponse, 0, len(list))
	for _, j := range list {
		out = append(out, toJobPositionResponse(j))
	}
	return out, nil
}

func (uc *JobPositionUseCase) Save(ctx context.Context, dto request.EmployeeJobPositionDTO) (*response.EmployeeJobPositionResponse, error) {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	j := entity.JobPosition{ID: dto.ID, Code: dto.Code, Name: dto.Name, CBO: dto.CBO, Description: dto.Description, Active: true}
	if dto.Active != nil {
		j.Active = *dto.Active
	}
	if err := j.Normalize(); err != nil {
		return nil, err
	}
	saved, err := uc.Repo.SaveJobPosition(ctx, &j)
	if err != nil {
		return nil, err
	}
	r := toJobPositionResponse(*saved)
	return &r, nil
}

func (uc *JobPositionUseCase) Delete(ctx context.Context, id int64) error {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return errorsuc.ErrUnauthorized
	}
	return uc.Repo.DeleteJobPosition(ctx, id)
}

func toJobPositionResponse(j entity.JobPosition) response.EmployeeJobPositionResponse {
	return response.EmployeeJobPositionResponse{ID: j.ID, Code: j.Code, Name: j.Name, CBO: j.CBO, Description: j.Description, Active: j.Active}
}

func toDependentResponse(d entity.Dependent) response.EmployeeDependentResponse {
	return response.EmployeeDependentResponse{ID: d.ID, Name: d.Name, Relationship: d.Relationship,
		BirthDate: deref(fmtDate(d.BirthDate)), CPF: d.CPF, IncomeTax: d.IncomeTax,
		FamilyAllowance: d.FamilyAllowance, HealthPlan: d.HealthPlan}
}
