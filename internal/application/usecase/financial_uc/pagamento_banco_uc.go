package financial_uc

import (
	"context"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/pkg/datetime"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/pagamento"
)

// PagamentoBancoStore: remessas de pagamento CNAB 240 (migração 542).
type PagamentoBancoStore interface {
	Titulos(ctx context.Context, conta int64, ate time.Time) ([]pagamento.Titulo, error)
	SalvarCodigoBarras(ctx context.Context, id int64, cb string) error
	GerarRemessa(ctx context.Context, conta int64, convenio, agenciaDV string, data time.Time, ids []int64, by uuid.UUID) (*pagamento.Remessa, error)
	Remessas(ctx context.Context, ano int) ([]pagamento.Remessa, error)
	Remessa(ctx context.Context, id int64, arquivo bool) (*pagamento.Remessa, error)
	CancelarRemessa(ctx context.Context, id int64, by uuid.UUID) error
	ItemDoRetorno(ctx context.Context, id int64) (*pagamento.ItemRetorno, error)
	MarcarItem(ctx context.Context, id int64, status, ocorrencia string, pagoEm *time.Time, valor *decimal.Decimal) error
	ConfigCNAB(ctx context.Context, conta int64) (*pagamento.ConfigCNAB, error)
	SalvarConfigCNAB(ctx context.Context, c *pagamento.ConfigCNAB, by uuid.UUID) error
	ReservarNSACobranca(ctx context.Context, conta int64, minimo int, by uuid.UUID) (int, error)
}

// ConfigCNAB: o combinado com o banco para a conta (cobrança e pagamento).
func (uc *PagamentoBancoUseCase) ConfigCNAB(ctx context.Context, conta int64) (*pagamento.ConfigCNAB, error) {
	if !uc.Auth.CanListContasBancarias(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	return uc.Store.ConfigCNAB(ctx, conta)
}

// SalvarConfigCNAB grava o combinado e o último número de remessa de cobrança.
func (uc *PagamentoBancoUseCase) SalvarConfigCNAB(ctx context.Context, conta int64, c pagamento.ConfigCNAB) (*pagamento.ConfigCNAB, error) {
	if !uc.Auth.CanListContasBancarias(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	c.ContaBancariaID = conta
	if err := c.Normalizar(); err != nil {
		return nil, errorsuc.NewValidationError(err.Error())
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := uc.Store.SalvarConfigCNAB(ctx, &c, actor); err != nil {
		return nil, err
	}
	return uc.Store.ConfigCNAB(ctx, conta)
}

// ReservarNSACobranca: o número da remessa de cobrança que vai sair agora.
func (uc *PagamentoBancoUseCase) ReservarNSACobranca(ctx context.Context, conta int64, minimo int) (int, error) {
	if !uc.Auth.CanListContasBancarias(ctx) {
		return 0, errorsuc.ErrUnauthorized
	}
	if minimo < 0 || minimo > 999999 {
		return 0, errorsuc.NewValidationError("o número da remessa vai de 1 a 999999")
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return 0, err
	}
	return uc.Store.ReservarNSACobranca(ctx, conta, minimo, actor)
}

// PagamentoBancoUseCase gera a remessa de pagamento (folha e fornecedores) e
// baixa os títulos pelo retorno do banco, com a baixa normal do contas a pagar
// (contabilização inclusa). Ler: listar contas a pagar; gerar e processar: baixar.
type PagamentoBancoUseCase struct {
	Store PagamentoBancoStore
	Auth  ports.AuthService
	Baixa *BaixarContaPagarUseCase
	Now   func() time.Time
}

func (uc *PagamentoBancoUseCase) hoje(ctx context.Context) time.Time {
	t := time.Now()
	if uc.Now != nil {
		t = uc.Now()
	}
	return datetime.HojeNaEmpresa(ctx, uc.Store, t)
}

func (uc *PagamentoBancoUseCase) Titulos(ctx context.Context, conta int64, ate string) ([]pagamento.Titulo, error) {
	if !uc.Auth.CanListContasPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if conta <= 0 {
		return nil, errorsuc.NewValidationError("escolha a conta bancária que vai pagar")
	}
	var limite time.Time
	if ate != "" {
		d, err := time.Parse("2006-01-02", ate)
		if err != nil {
			return nil, errorsuc.NewValidationError("data limite inválida: use AAAA-MM-DD")
		}
		limite = d
	}
	return uc.Store.Titulos(ctx, conta, limite)
}

// CodigoBarras grava a linha digitável (convertida e conferida) no título.
// Linha vazia apaga.
func (uc *PagamentoBancoUseCase) CodigoBarras(ctx context.Context, id int64, linha string) (string, error) {
	if !uc.Auth.CanBaixarContaPagar(ctx) {
		return "", errorsuc.ErrUnauthorized
	}
	cb := ""
	if linha != "" {
		var err error
		if cb, err = pagamento.CodigoDeBarras(linha); err != nil {
			return "", errorsuc.NewValidationError(err.Error())
		}
	}
	return cb, uc.Store.SalvarCodigoBarras(ctx, id, cb)
}

// GerarRemessaDTO: a conta que paga, o que o banco exige e os títulos.
type GerarRemessaDTO struct {
	ContaBancariaID int64   `json:"conta_bancaria_id"`
	Convenio        string  `json:"convenio"`
	AgenciaDV       string  `json:"agencia_dv"`
	DataPagamento   string  `json:"data_pagamento"`
	Titulos         []int64 `json:"titulos"`
}

func (uc *PagamentoBancoUseCase) Gerar(ctx context.Context, dto GerarRemessaDTO) (*pagamento.Remessa, error) {
	if !uc.Auth.CanBaixarContaPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if dto.ContaBancariaID <= 0 {
		return nil, errorsuc.NewValidationError("escolha a conta bancária que vai pagar")
	}
	if len(dto.Titulos) == 0 {
		return nil, errorsuc.NewValidationError("marque ao menos um título")
	}
	vistos := map[int64]bool{}
	for _, id := range dto.Titulos {
		if vistos[id] {
			return nil, errorsuc.NewValidationError("título repetido na remessa")
		}
		vistos[id] = true
	}
	data, err := time.Parse("2006-01-02", dto.DataPagamento)
	if err != nil {
		return nil, errorsuc.NewValidationError("data de pagamento inválida: use AAAA-MM-DD")
	}
	if data.Before(uc.hoje(ctx)) {
		return nil, errorsuc.NewValidationError("a data de pagamento não pode ser anterior a hoje: o banco recusa")
	}
	if len(dto.Convenio) > 20 || len(dto.AgenciaDV) > 1 {
		return nil, errorsuc.NewValidationError("convênio tem até 20 posições e o DV da agência, 1")
	}
	by, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	return uc.Store.GerarRemessa(ctx, dto.ContaBancariaID, dto.Convenio, dto.AgenciaDV, data, dto.Titulos, by)
}

func (uc *PagamentoBancoUseCase) Remessas(ctx context.Context, ano int) ([]pagamento.Remessa, error) {
	if !uc.Auth.CanListContasPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	return uc.Store.Remessas(ctx, ano)
}

func (uc *PagamentoBancoUseCase) Remessa(ctx context.Context, id int64, arquivo bool) (*pagamento.Remessa, error) {
	if !uc.Auth.CanListContasPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	return uc.Store.Remessa(ctx, id, arquivo)
}

func (uc *PagamentoBancoUseCase) Cancelar(ctx context.Context, id int64) error {
	if !uc.Auth.CanBaixarContaPagar(ctx) {
		return errorsuc.ErrUnauthorized
	}
	by, err := uc.Auth.UserID(ctx)
	if err != nil {
		return err
	}
	return uc.Store.CancelarRemessa(ctx, id, by)
}

// ResultadoRetornoPagamento: o que aconteceu com cada pagamento do arquivo.
// Reprocessar o mesmo arquivo não baixa de novo.
type ResultadoRetornoPagamento struct {
	Pagos          []string `json:"paid"`
	JaBaixados     []string `json:"already_paid"`
	Agendados      []string `json:"scheduled"`
	Rejeitados     []string `json:"rejected"`
	NaoEncontrados []string `json:"not_found"`
	Falhas         []string `json:"failures"`
}

func (uc *PagamentoBancoUseCase) Retorno(ctx context.Context, conteudo string) (*ResultadoRetornoPagamento, error) {
	if !uc.Auth.CanBaixarContaPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	ocs, err := pagamento.LerRetorno(conteudo)
	if err != nil {
		return nil, errorsuc.NewValidationError("arquivo de retorno inválido: " + err.Error())
	}
	if len(ocs) == 0 {
		return nil, errorsuc.NewValidationError("o arquivo não tem pagamentos (segmentos A, J ou O): é um retorno de cobrança?")
	}
	out := &ResultadoRetornoPagamento{Pagos: []string{}, JaBaixados: []string{}, Agendados: []string{}, Rejeitados: []string{}, NaoEncontrados: []string{}, Falhas: []string{}}
	for _, o := range ocs {
		rotulo := fmt.Sprintf("linha %d (seu número %s)", o.Linha, o.SeuNumero)
		id, err := strconv.ParseInt(o.SeuNumero, 10, 64)
		var it *pagamento.ItemRetorno
		if err == nil {
			it, err = uc.Store.ItemDoRetorno(ctx, id)
			if err != nil {
				return nil, err
			}
		}
		if it == nil {
			out.NaoEncontrados = append(out.NaoEncontrados, rotulo)
			continue
		}
		rotulo = fmt.Sprintf("%s (%s)", it.Documento, it.Favorecido)
		// Remessa cancelada aqui: agendamento ou recusa atrasados não voltam a
		// valer (o título já está livre, talvez em outra remessa).
		if it.StatusRemessa == "CANCELADA" && o.Situacao != pagamento.Pago {
			out.Falhas = append(out.Falhas, rotulo+": a remessa foi cancelada aqui — se o banco ainda vai pagar, cancele o agendamento no banco")
			continue
		}
		switch o.Situacao {
		case pagamento.Pago:
			if it.Status == "PAGO" {
				out.JaBaixados = append(out.JaBaixados, rotulo)
				continue
			}
			if it.StatusRemessa == "CANCELADA" {
				out.Falhas = append(out.Falhas, rotulo+": a remessa foi cancelada aqui, mas o banco pagou: confira o extrato e baixe à mão")
				continue
			}
			if it.StatusTitulo != "PAGO" {
				err := uc.Baixa.Execute(ctx, it.ContaPagarID, request.BaixarContaPagarDTO{ContaBancariaID: it.ContaBancariaID, ValorPago: o.Valor,
					DataPagamento: o.Data.Format("2006-01-02"), ValorTotalDoBanco: true})
				if err != nil {
					out.Falhas = append(out.Falhas, fmt.Sprintf("%s: %v", rotulo, err))
					continue
				}
			}
			d, v := o.Data, o.Valor
			if err := uc.Store.MarcarItem(ctx, it.ID, "PAGO", o.Motivo(), &d, &v); err != nil {
				return nil, err
			}
			out.Pagos = append(out.Pagos, rotulo)
		case pagamento.Agendado:
			if it.Status != "PAGO" {
				if err := uc.Store.MarcarItem(ctx, it.ID, "AGENDADO", o.Motivo(), nil, nil); err != nil {
					return nil, err
				}
			}
			out.Agendados = append(out.Agendados, rotulo)
		default:
			if it.Status == "PAGO" {
				out.Falhas = append(out.Falhas, rotulo+": o banco rejeitou um pagamento que já consta como pago: confira com o banco")
				continue
			}
			if err := uc.Store.MarcarItem(ctx, it.ID, "REJEITADO", o.Motivo(), nil, nil); err != nil {
				return nil, err
			}
			out.Rejeitados = append(out.Rejeitados, rotulo+": "+o.Motivo())
		}
	}
	return out, nil
}
