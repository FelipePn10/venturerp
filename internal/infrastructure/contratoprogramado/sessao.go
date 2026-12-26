// Package contratoprogramado roda sozinho, todo dia, o que os contratos de
// fornecedor programados combinaram (VCON0200) e busca os índices de
// reajuste no Banco Central.
package contratoprogramado

import (
	"context"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/security"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

// SessaoDoResponsavel põe o responsável do contrato na sessão da empresa: o
// pedido e o título gerados saem em nome dele, na mesma empresa da sessão.
func SessaoDoResponsavel(ctx context.Context, usuario uuid.UUID) context.Context {
	u := &security.AuthUser{ID: usuario.String(), Role: "ADMIN"}
	if atual, ok := ctx.Value(contextkey.UserKey).(*security.AuthUser); ok && atual != nil {
		u.EnterpriseID, u.EnterpriseCode = atual.EnterpriseID, atual.EnterpriseCode
	}
	return context.WithValue(ctx, contextkey.UserKey, u)
}
