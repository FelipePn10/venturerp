package estoque_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/domain/stock/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/stock/repository"
)

type authConsig struct{ ports.AuthService }

func (authConsig) CanCreateStockMovement(context.Context) bool   { return true }
func (authConsig) UserID(context.Context) (uuid.UUID, error)     { return uuid.New(), nil }
func (authConsig) EnterpriseCode(context.Context) (int64, error) { return 1, nil }

type opsConsig struct {
	repository.OperacoesEstoque
	gravou bool
}

func (o *opsConsig) ReceberConsignacao(_ context.Context, c entity.Consignacao) (*entity.Consignacao, error) {
	o.gravou = true
	return &c, nil
}

type fornConsig struct {
	ports.SupplierPurchasingDefaultsProvider
	def ports.SupplierPurchasingDefaults
}

func (f fornConsig) GetPurchasingDefaults(context.Context, int64, int64) (*ports.SupplierPurchasingDefaults, error) {
	d := f.def
	return &d, nil
}

// Receber em consignação é receber material do fornecedor: fornecedor inativo
// ou bloqueado para recebimento (VSUP0500) não entra, como no recebimento
// pelo pedido e na nota de entrada.
func TestConsignacaoRecusaFornecedorBloqueadoParaReceber(t *testing.T) {
	dto := request.ReceberConsignacaoDTO{SupplierCode: 7, ItemCode: 9, Quantity: "2", UnitValue: "10", IssueDate: "2026-12-10"}
	for nome, caso := range map[string]struct {
		def  ports.SupplierPurchasingDefaults
		erro string
	}{
		"ativo":                  {ports.SupplierPurchasingDefaults{SupplierCode: 7, SupplierName: "F", IsActive: true}, ""},
		"inativo":                {ports.SupplierPurchasingDefaults{SupplierCode: 7, SupplierName: "F"}, "inativo"},
		"bloqueado p/ receber":   {ports.SupplierPurchasingDefaults{SupplierCode: 7, SupplierName: "F", IsActive: true, BloqueadoParaRecebimento: true}, "bloqueado"},
		"bloqueado só p/ pedido": {ports.SupplierPurchasingDefaults{SupplierCode: 7, SupplierName: "F", IsActive: true, BloqueadoParaPedido: true}, ""},
	} {
		ops := &opsConsig{}
		uc := &UseCase{Ops: ops, Auth: authConsig{}, Fornecedores: fornConsig{def: caso.def}}
		_, err := uc.ReceberConsignacao(context.Background(), dto)
		if caso.erro == "" {
			if err != nil || !ops.gravou {
				t.Fatalf("%s: %v", nome, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), caso.erro) || ops.gravou {
			t.Fatalf("%s: queria recusa com %q, veio %v (gravou %v)", nome, caso.erro, err, ops.gravou)
		}
	}
}
