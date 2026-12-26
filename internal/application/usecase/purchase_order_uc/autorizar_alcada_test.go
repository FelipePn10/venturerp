package purchase_order_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
)

// autorizacaoFixa responde se o usuário pode explicitamente (administrador ou
// perfil que dê a ação) — o usuário sem perfil NÃO pode autorizar.
type autorizacaoFixa bool

func (a autorizacaoFixa) PodeExplicitamente(context.Context, acesso.Modulo, acesso.Acao) (bool, error) {
	return bool(a), nil
}

// Autorizar a alçada é do administrador ou de quem tem "autorizar" em
// Suprimentos num perfil. Sem perfil não basta: antes só o ADMIN autorizava, e
// abrir para todo USER sem perfil autorizaria qualquer pedido acima do limite.
func TestAutorizarAlcadaExigePermissaoExplicita(t *testing.T) {
	novo := func(pode bool) (*ApprovePurchaseOrderUseCase, *repoMemoria) {
		repo := &repoMemoria{pedidos: map[int64]*entity.PurchaseOrder{7: {Code: 7, AlcadaStatus: alcadaBlocked, Status: entity.PurchaseOrderStatusREQUESTED}}}
		return &ApprovePurchaseOrderUseCase{Repo: repo, Auth: authLivre{}, Autorizacao: autorizacaoFixa(pode)}, repo
	}
	uc, repo := novo(false)
	if _, err := uc.Authorize(context.Background(), 7); err == nil || !strings.Contains(err.Error(), "autorizar") {
		t.Fatalf("quem não pode autorizou o pedido acima da alçada: %v", err)
	}
	if repo.pedidos[7].Status != entity.PurchaseOrderStatusREQUESTED {
		t.Fatal("o pedido mudou de situação sem autorização")
	}
	uc, _ = novo(true)
	if _, err := uc.Authorize(context.Background(), 7); err != nil && strings.Contains(err.Error(), "exige") {
		t.Fatalf("quem pode foi recusado: %v", err)
	}
}
