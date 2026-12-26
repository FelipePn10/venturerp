package purchase_order_uc

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
)

// resolverFornecedorDoTenant confirma que o fornecedor do pedido é da empresa
// autenticada, está ativo e não está bloqueado para pedido, e devolve os padrões do cadastro dele.
//
// O cadastro de fornecedor é por empresa (suppliers.enterprise_id), mas
// suppliers.code é único no banco inteiro e a chave estrangeira do pedido não
// olha a empresa. Sem esta conferência, informar o código de um fornecedor de
// OUTRA empresa gravava o pedido: o leitor do documento (que filtra por
// empresa) devolvia fornecedor em branco, não havia e-mail para enviar, e o
// pedido ainda assim podia receber material.
//
// Só "não existe nesta empresa" vira recusa de validação. Uma falha de banco
// sobe como é: calar a diferença transformaria indisponibilidade em "cadastre
// o fornecedor".
func resolverFornecedorDoTenant(ctx context.Context, fonte ports.SupplierPurchasingDefaultsProvider, supplierCode, enterpriseCode int64) (*ports.SupplierPurchasingDefaults, error) {
	return conferirFornecedor(ctx, fonte, supplierCode, enterpriseCode, true)
}

// conferirFornecedor: valeIQF=false é o pedido que já existe com o mesmo
// fornecedor — a classe D do IQF bloqueia NOVOS pedidos, não a edição do
// pedido já digitado (a aprovação dele continua conferindo a classe).
func conferirFornecedor(ctx context.Context, fonte ports.SupplierPurchasingDefaultsProvider, supplierCode, enterpriseCode int64, valeIQF bool) (*ports.SupplierPurchasingDefaults, error) {
	def, err := fonte.GetPurchasingDefaults(ctx, supplierCode, enterpriseCode)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("fornecedor %d não encontrado no cadastro desta empresa", supplierCode))
		}
		return nil, err
	}
	if def == nil {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("fornecedor %d não encontrado no cadastro desta empresa", supplierCode))
	}
	// Inativo ou bloqueado para pedido (abrangência PEDIDO/TUDO na VSUP0500).
	conferido := *def
	if !valeIQF {
		conferido.BloqueadoPeloIQF = false
	}
	if motivo := conferido.ImpedimentoParaCompra(); motivo != "" {
		return nil, errorsuc.NewValidationError(motivo)
	}
	return def, nil
}
