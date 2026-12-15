package integracoes

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// CobrancaDaEmpresa liga a conta de cobrança (uma por instalação, vinda do
// ambiente) à empresa dona dela. Para qualquer outra empresa da mesma base a
// integração está desligada: sem isso a empresa B emitia PIX/boleto na conta
// da A e um ADMIN da B registrava webhook próprio, recebendo o token (QA-066).
type CobrancaDaEmpresa struct {
	Inner   ports.CobrancaBancaria
	Empresa int64
}

func (c CobrancaDaEmpresa) daEmpresa(ctx context.Context) error {
	if id, err := tenant.ID(ctx); err != nil || c.Empresa == 0 || id != c.Empresa {
		return ports.ErrIntegracaoDesligada
	}
	return nil
}

// Atende diz se a cobrança está ligada para a empresa da sessão.
func (c CobrancaDaEmpresa) Atende(ctx context.Context) bool { return c.daEmpresa(ctx) == nil }

func (c CobrancaDaEmpresa) GerarPix(ctx context.Context, p ports.CobrancaPix) (*ports.PixGerado, error) {
	if err := c.daEmpresa(ctx); err != nil {
		return nil, err
	}
	return c.Inner.GerarPix(ctx, p)
}

func (c CobrancaDaEmpresa) ConsultarCobranca(ctx context.Context, id string) (*ports.PixGerado, error) {
	if err := c.daEmpresa(ctx); err != nil {
		return nil, err
	}
	return c.Inner.ConsultarCobranca(ctx, id)
}

func (c CobrancaDaEmpresa) ConsultarPagamento(ctx context.Context, id string) (*ports.PagamentoConsultado, error) {
	if err := c.daEmpresa(ctx); err != nil {
		return nil, err
	}
	return c.Inner.ConsultarPagamento(ctx, id)
}

func (c CobrancaDaEmpresa) CancelarCobranca(ctx context.Context, id, motivo string) error {
	if err := c.daEmpresa(ctx); err != nil {
		return err
	}
	return c.Inner.CancelarCobranca(ctx, id, motivo)
}

func (c CobrancaDaEmpresa) RegistrarWebhook(ctx context.Context, url string) error {
	if err := c.daEmpresa(ctx); err != nil {
		return err
	}
	return c.Inner.RegistrarWebhook(ctx, url)
}
