package employee

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
)

// LGPDStore: acessos, relatório e anonimização (migração 544).
type LGPDStore interface {
	Titular(ctx context.Context, codigo int64) (*entity.Titular, error)
	Acessos(ctx context.Context, t *entity.Titular, limite int) ([]entity.Acesso, error)
	Relatorio(ctx context.Context, t *entity.Titular) ([]entity.Secao, error)
	Anonimizar(ctx context.Context, codigo int64, motivo string, hoje time.Time, by uuid.UUID) error
}

// LGPDUseCase: direitos do titular (art. 18) e eliminação depois da guarda
// legal (art. 16). Ler é do RH; anonimizar exige excluir no RH.
type LGPDUseCase struct {
	Store   LGPDStore
	Auth    ports.AuthService
	Acesso  PermissaoExplicita
	Now     func() time.Time
	Timbre  TimbreDaEmpresa
	Desenho DesenhoDoRH
}

func (uc *LGPDUseCase) hoje() time.Time {
	agora := time.Now()
	if uc.Now != nil {
		agora = uc.Now()
	}
	return time.Date(agora.Year(), agora.Month(), agora.Day(), 0, 0, 0, 0, time.UTC)
}

func (uc *LGPDUseCase) exige(ctx context.Context, a acesso.Acao) error {
	p := PayrollUseCase{Acesso: uc.Acesso}
	return p.exige(ctx, a)
}

// Situacao: guarda legal e os acessos (os 200 mais recentes).
type SituacaoLGPD struct {
	Codigo  int64           `json:"code"`
	Nome    string          `json:"name"`
	Guarda  entity.Guarda   `json:"retention"`
	Acessos []entity.Acesso `json:"accesses"`
}

func (uc *LGPDUseCase) Situacao(ctx context.Context, codigo int64) (*SituacaoLGPD, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	t, err := uc.Store.Titular(ctx, codigo)
	if err != nil {
		return nil, err
	}
	a, err := uc.Store.Acessos(ctx, t, 200)
	if err != nil {
		return nil, err
	}
	return &SituacaoLGPD{Codigo: t.Codigo, Nome: t.Nome, Guarda: entity.CalcularGuarda(t.Desligamento, t.TemExame, uc.hoje(), t.Anonimizado), Acessos: a}, nil
}

// RelatorioDoTitular: tudo que a empresa guarda da pessoa, em formato
// estruturado (acesso e portabilidade, art. 18 II e V).
type RelatorioDoTitular struct {
	GeradoEm time.Time       `json:"generated_at"`
	Codigo   int64           `json:"employee_code"`
	Nome     string          `json:"name"`
	Guarda   entity.Guarda   `json:"retention"`
	Dados    []entity.Secao  `json:"data"`
	Acessos  []entity.Acesso `json:"accesses"`
	Nota     string          `json:"note"`
}

func (uc *LGPDUseCase) Relatorio(ctx context.Context, codigo int64) (*RelatorioDoTitular, error) {
	if err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	t, err := uc.Store.Titular(ctx, codigo)
	if err != nil {
		return nil, err
	}
	d, err := uc.Store.Relatorio(ctx, t)
	if err != nil {
		return nil, err
	}
	a, err := uc.Store.Acessos(ctx, t, 1000)
	if err != nil {
		return nil, err
	}
	return &RelatorioDoTitular{GeradoEm: time.Now().UTC(), Codigo: t.Codigo, Nome: t.Nome, Guarda: entity.CalcularGuarda(t.Desligamento, t.TemExame, uc.hoje(), t.Anonimizado),
		Dados: d, Acessos: a,
		Nota: "Cadastros com os dados da pessoa saem inteiros; nos registros da operação (cargas, ordens, chamados) sai só quantos citam a pessoa, porque trazem dados de terceiros."}, nil
}

func (uc *LGPDUseCase) Anonimizar(ctx context.Context, codigo int64, motivo string) error {
	if err := uc.exige(ctx, acesso.Excluir); err != nil {
		return err
	}
	motivo = strings.TrimSpace(motivo)
	if len(motivo) < 10 || len(motivo) > 200 {
		return errorsuc.NewValidationError("informe o motivo da anonimização (10 a 200 caracteres), ex.: pedido do titular de 10/01/2027")
	}
	by, err := uc.Auth.UserID(ctx)
	if err != nil {
		return err
	}
	return uc.Store.Anonimizar(ctx, codigo, motivo, uc.hoje(), by)
}
