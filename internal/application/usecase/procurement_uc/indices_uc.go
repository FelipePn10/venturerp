package procurement_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
)

// IndiceEconomico é o índice do catálogo (público, igual para todas as empresas).
type IndiceEconomico struct {
	Codigo    string
	Nome      string
	SerieBCB  *int
	Descricao string
}

// ValorDoIndice é a variação de um mês: a oficial e, se houver, a lançada à
// mão nesta empresa (que vale no lugar da oficial).
type ValorDoIndice struct {
	Competencia time.Time
	Oficial     *decimal.Decimal
	Manual      *decimal.Decimal
}

// ValorOficial é um mês publicado pelo Banco Central.
type ValorOficial struct {
	Competencia time.Time
	Percentual  decimal.Decimal
}

type IndicesRepo interface {
	Catalogo(ctx context.Context) ([]IndiceEconomico, error)
	// Valores da empresa da sessão entre as competências.
	Valores(ctx context.Context, indice string, de, ate time.Time) ([]ValorDoIndice, error)
	SalvarManual(ctx context.Context, indice string, competencia time.Time, pct decimal.Decimal, ator uuid.UUID) error
	RemoverManual(ctx context.Context, indice string, competencia time.Time) error
	// GravarOficiais grava os valores do Banco Central (globais).
	GravarOficiais(ctx context.Context, indice string, valores []ValorOficial) (int, error)
}

// FonteDeIndices busca a série mensal no Banco Central.
type FonteDeIndices interface {
	Serie(ctx context.Context, serie int, de, ate time.Time) ([]ValorOficial, error)
}

type IndicesUseCase struct {
	Repo  IndicesRepo
	Fonte FonteDeIndices
	Auth  ports.AuthService
	Agora func() time.Time
}

func (uc *IndicesUseCase) agora() time.Time {
	if uc.Agora != nil {
		return uc.Agora()
	}
	return time.Now()
}

// Listar devolve o catálogo com os últimos 24 meses de cada índice.
func (uc *IndicesUseCase) Listar(ctx context.Context) ([]response.EconomicIndexResponse, error) {
	cat, err := uc.Repo.Catalogo(ctx)
	if err != nil {
		return nil, err
	}
	hoje := uc.agora()
	ate := time.Date(hoje.Year(), hoje.Month(), 1, 0, 0, 0, 0, time.UTC)
	de := ate.AddDate(0, -23, 0)
	out := make([]response.EconomicIndexResponse, 0, len(cat))
	for _, i := range cat {
		r := response.EconomicIndexResponse{Code: i.Codigo, Name: i.Nome, BCBSeries: i.SerieBCB, Description: i.Descricao, Values: []response.EconomicIndexValueResponse{}}
		vals, err := uc.Repo.Valores(ctx, i.Codigo, de, ate)
		if err != nil {
			return nil, err
		}
		for _, v := range vals {
			x := response.EconomicIndexValueResponse{Competence: v.Competencia.Format("2006-01"), Official: v.Oficial}
			switch {
			case v.Manual != nil:
				x.Percent, x.Source = *v.Manual, "MANUAL"
			case v.Oficial != nil:
				x.Percent, x.Source = *v.Oficial, "BCB"
			default:
				continue
			}
			r.Values = append(r.Values, x)
		}
		out = append(out, r)
	}
	return out, nil
}

// SalvarManual lança (ou corrige) o valor de um mês só para esta empresa.
func (uc *IndicesUseCase) SalvarManual(ctx context.Context, indice, competencia string, pct decimal.Decimal) error {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return errorsuc.ErrUnauthorized
	}
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return errorsuc.ErrUnauthorized
	}
	comp, err := lerCompetencia(competencia)
	if err != nil {
		return err
	}
	if pct.LessThanOrEqual(decimal.NewFromInt(-100)) || pct.GreaterThan(decimal.NewFromInt(1000)) {
		return errorsuc.NewValidationError("percentual do mês fora do razoável")
	}
	return uc.Repo.SalvarManual(ctx, strings.ToUpper(strings.TrimSpace(indice)), comp, pct, ator)
}

func (uc *IndicesUseCase) RemoverManual(ctx context.Context, indice, competencia string) error {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return errorsuc.ErrUnauthorized
	}
	comp, err := lerCompetencia(competencia)
	if err != nil {
		return err
	}
	return uc.Repo.RemoverManual(ctx, strings.ToUpper(strings.TrimSpace(indice)), comp)
}

// AtualizarDoBancoCentral busca os últimos 24 meses de cada índice com série
// no Banco Central. Um índice que falha não impede os outros.
func (uc *IndicesUseCase) AtualizarDoBancoCentral(ctx context.Context) (int, error) {
	if uc.Fonte == nil {
		return 0, errorsuc.NewValidationError("busca no Banco Central indisponível")
	}
	cat, err := uc.Repo.Catalogo(ctx)
	if err != nil {
		return 0, err
	}
	hoje := uc.agora()
	ate := time.Date(hoje.Year(), hoje.Month(), 1, 0, 0, 0, 0, time.UTC)
	de := ate.AddDate(0, -24, 0)
	total := 0
	var falhas []string
	for _, i := range cat {
		if i.SerieBCB == nil {
			continue
		}
		vals, err := uc.Fonte.Serie(ctx, *i.SerieBCB, de, ate)
		if err != nil {
			falhas = append(falhas, fmt.Sprintf("%s: %v", i.Codigo, err))
			continue
		}
		n, err := uc.Repo.GravarOficiais(ctx, i.Codigo, vals)
		if err != nil {
			return total, err
		}
		total += n
	}
	if len(falhas) > 0 {
		return total, fmt.Errorf("índices não atualizados: %s", strings.Join(falhas, "; "))
	}
	return total, nil
}

// AtualizarPelaTela é o botão "buscar no Banco Central" (exige permissão).
func (uc *IndicesUseCase) AtualizarPelaTela(ctx context.Context) (int, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return 0, errorsuc.ErrUnauthorized
	}
	return uc.AtualizarDoBancoCentral(ctx)
}
