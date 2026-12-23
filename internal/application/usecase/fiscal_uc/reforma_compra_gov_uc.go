package fiscal_uc

import (
	"context"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
)

type ClienteEnteResponse struct {
	Code     int64  `json:"code"`
	Nome     string `json:"nome"`
	Ente     int    `json:"ente"`
	NomeEnte string `json:"nome_ente"`
}

type RedutorCompraGovResponse struct {
	Ano          int     `json:"ano"`
	Redutor      string  `json:"redutor"`
	Observacao   *string `json:"observacao,omitempty"`
	AtualizadoEm string  `json:"atualizado_em"`
}

type CompraGovResponse struct {
	Clientes  []ClienteEnteResponse      `json:"clientes"`
	Redutores []RedutorCompraGovResponse `json:"redutores"`
}

type SalvarRedutorCompraGovDTO struct {
	Redutor    string  `json:"redutor"`
	Observacao *string `json:"observacao,omitempty"`
}

type DefinirEnteDoClienteDTO struct {
	// Ente 1 União, 2 Estado, 3 Distrito Federal, 4 Município; nulo retira.
	Ente *int `json:"ente"`
}

// CompraGov lista o cadastro da venda a ente governamental.
func (uc *ReformaTributariaUseCase) CompraGov(ctx context.Context) (*CompraGovResponse, error) {
	if !uc.Auth.CanListFiscalExits(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	clientes, err := uc.Repo.ClientesEntesGovernamentais(ctx)
	if err != nil {
		return nil, err
	}
	redutores, err := uc.Repo.ListarRedutoresCompraGov(ctx)
	if err != nil {
		return nil, err
	}
	out := &CompraGovResponse{Clientes: []ClienteEnteResponse{}, Redutores: []RedutorCompraGovResponse{}}
	for _, c := range clientes {
		out.Clientes = append(out.Clientes, ClienteEnteResponse{Code: c.Code, Nome: c.Nome, Ente: c.Ente, NomeEnte: reforma.NomeDoEnte(c.Ente)})
	}
	for _, r := range redutores {
		out.Redutores = append(out.Redutores, RedutorCompraGovResponse{Ano: r.Ano, Redutor: r.Redutor.String(), Observacao: r.Observacao, AtualizadoEm: r.AtualizadoEm.Format(time.RFC3339)})
	}
	return out, nil
}

func (uc *ReformaTributariaUseCase) SalvarRedutorCompraGov(ctx context.Context, ano int, dto SalvarRedutorCompraGovDTO) error {
	if !uc.Auth.CanManageFiscalConfig(ctx) {
		return errorsuc.ErrUnauthorized
	}
	if ano < 2027 || ano > 2100 {
		return errorsuc.NewValidationError("o redutor das compras governamentais vale de 2027 em diante")
	}
	redutor, err := decimal.NewFromString(strings.ReplaceAll(strings.TrimSpace(dto.Redutor), ",", "."))
	if err != nil || !redutor.IsPositive() || redutor.GreaterThanOrEqual(decimal.NewFromInt(100)) {
		return errorsuc.NewValidationError("o redutor é um percentual maior que 0 e menor que 100")
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return err
	}
	var obs *string
	if dto.Observacao != nil && strings.TrimSpace(*dto.Observacao) != "" {
		o := strings.TrimSpace(*dto.Observacao)
		obs = &o
	}
	return uc.Repo.SalvarRedutorCompraGov(ctx, ano, redutor.Round(4), obs, actor)
}

func (uc *ReformaTributariaUseCase) DefinirEnteDoCliente(ctx context.Context, code int64, dto DefinirEnteDoClienteDTO) error {
	if !uc.Auth.CanManageFiscalConfig(ctx) {
		return errorsuc.ErrUnauthorized
	}
	if dto.Ente != nil && (*dto.Ente < reforma.EnteUniao || *dto.Ente > reforma.EnteMunicipio) {
		return errorsuc.NewValidationError("ente governamental: 1 União, 2 Estado, 3 Distrito Federal ou 4 Município")
	}
	return uc.Repo.DefinirEnteDoCliente(ctx, code, dto.Ente)
}
