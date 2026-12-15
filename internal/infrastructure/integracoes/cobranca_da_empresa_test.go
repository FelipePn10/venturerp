package integracoes

import (
	"context"
	"errors"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/application/security"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

func emp(id int64) context.Context {
	return context.WithValue(context.Background(), contextkey.UserKey, &security.AuthUser{EnterpriseID: id})
}

type cobrancaFalsa struct {
	CobrancaDesligada
	chamadas int
}

func (c *cobrancaFalsa) RegistrarWebhook(context.Context, string) error { c.chamadas++; return nil }

func TestCobrancaSoDaEmpresaDona(t *testing.T) {
	inner := &cobrancaFalsa{}
	c := CobrancaDaEmpresa{Inner: inner, Empresa: 7}
	if err := c.RegistrarWebhook(emp(8), "https://x"); !errors.Is(err, ports.ErrIntegracaoDesligada) || inner.chamadas != 0 {
		t.Fatalf("empresa 8 usou a conta da 7: %v", err)
	}
	if err := c.RegistrarWebhook(context.Background(), "https://x"); !errors.Is(err, ports.ErrIntegracaoDesligada) {
		t.Fatal("sem empresa na sessão passou")
	}
	if err := c.RegistrarWebhook(emp(7), "https://x"); err != nil || inner.chamadas != 1 {
		t.Fatalf("a dona não conseguiu: %v", err)
	}
	if (CobrancaDaEmpresa{Inner: inner}).Atende(emp(7)) {
		t.Fatal("sem INTER_EMPRESA_ID a conta atende qualquer um")
	}
}
