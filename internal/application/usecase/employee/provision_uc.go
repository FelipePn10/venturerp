package employee

import (
	"context"
	"github.com/FelipePn10/panossoerp/internal/pkg/datetime"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
)

// ProvisionStore: provisão mensal de férias e 13º (migração 541).
type ProvisionStore interface {
	Preview(ctx context.Context, c time.Time) (*entity.PayrollProvision, error)
	Post(ctx context.Context, c time.Time, by uuid.UUID) (*entity.PayrollProvision, error)
	List(ctx context.Context, year int) ([]entity.PayrollProvision, error)
	Get(ctx context.Context, id int64) (*entity.PayrollProvision, error)
	Balance(ctx context.Context) (*entity.ProvisionBalance, error)
	Cancel(ctx context.Context, id int64, by uuid.UUID) error
}

// ProvisionUseCase: só o módulo RH (é cálculo sobre salário). A competência
// só pode ser provisionada depois de começar: provisão é do que já correu.
type ProvisionUseCase struct {
	Store  ProvisionStore
	Auth   ports.AuthService
	Acesso PermissaoExplicita
	Now    func() time.Time
}

func (uc *ProvisionUseCase) exige(ctx context.Context, a acesso.Acao) error {
	p := PayrollUseCase{Acesso: uc.Acesso}
	return p.exige(ctx, a)
}

func (uc *ProvisionUseCase) mes(ctx context.Context, comp string) (time.Time, error) {
	c, err := competencia(comp)
	if err != nil {
		return c, err
	}
	agora := time.Now()
	if uc.Now != nil {
		agora = uc.Now()
	}
	if c.After(entity.MonthStart(datetime.HojeNaEmpresa(ctx, uc.Store, agora))) {
		return c, errorsuc.NewValidationError("não dá para provisionar um mês que ainda não começou")
	}
	return c, nil
}

func (uc *ProvisionUseCase) Preview(ctx context.Context, comp string) (*entity.PayrollProvision, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	c, err := uc.mes(ctx, comp)
	if err != nil {
		return nil, err
	}
	return uc.Store.Preview(ctx, c)
}

func (uc *ProvisionUseCase) Post(ctx context.Context, comp string) (*entity.PayrollProvision, error) {
	if err := uc.exige(ctx, acesso.IncluirAlterar); err != nil {
		return nil, err
	}
	c, err := uc.mes(ctx, comp)
	if err != nil {
		return nil, err
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	return uc.Store.Post(ctx, c, actor)
}

// ProvisionOverview: as provisões do ano e o saldo acumulado.
type ProvisionOverview struct {
	Provisions []entity.PayrollProvision `json:"provisions"`
	Balance    *entity.ProvisionBalance  `json:"balance"`
}

func (uc *ProvisionUseCase) List(ctx context.Context, year int) (*ProvisionOverview, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	l, err := uc.Store.List(ctx, year)
	if err != nil {
		return nil, err
	}
	b, err := uc.Store.Balance(ctx)
	if err != nil {
		return nil, err
	}
	return &ProvisionOverview{Provisions: l, Balance: b}, nil
}

func (uc *ProvisionUseCase) Get(ctx context.Context, id int64) (*entity.PayrollProvision, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	return uc.Store.Get(ctx, id)
}

func (uc *ProvisionUseCase) Cancel(ctx context.Context, id int64) error {
	if err := uc.exige(ctx, acesso.Excluir); err != nil {
		return err
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return err
	}
	return uc.Store.Cancel(ctx, id, actor)
}
