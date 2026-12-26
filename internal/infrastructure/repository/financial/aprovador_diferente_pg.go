package financial

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// AprovadorDiferenteDoLancador lê a regra opcional da empresa "quem lança o
// título à mão não o aprova" (parâmetro PAYABLE/APROVADOR_DIFERENTE_DO_LANCADOR,
// desligado quando não existe). Os parâmetros são da empresa pelo código.
func (r *FinancialRepositoryPG) AprovadorDiferenteDoLancador(ctx context.Context) (bool, error) {
	codigo, err := tenant.Code(ctx)
	if err != nil {
		return false, err
	}
	var v string
	err = r.pool.QueryRow(ctx, `SELECT param_value FROM procurement_parameters
		WHERE enterprise_code = $1 AND domain = 'PAYABLE' AND param_key = 'APROVADOR_DIFERENTE_DO_LANCADOR'`, codigo).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lendo a regra de aprovação do título: %w", err)
	}
	return v == "true" || v == "1" || v == "S", nil
}

// TituloLancadoAMao diz se o título foi digitado no contas a pagar, e não
// gerado pela nota de entrada, pelo pedido de compra, pelo frete ou pelo contrato.
func (r *FinancialRepositoryPG) TituloLancadoAMao(ctx context.Context, id int64) (bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var manual bool
	// O título que o contrato programado gera fica na liberação do contrato.
	err = r.pool.QueryRow(ctx, `SELECT cp.fiscal_entry_id IS NULL AND cp.purchase_order_id IS NULL AND cp.freight_document_id IS NULL
		       AND NOT EXISTS (SELECT 1 FROM supplier_contract_releases l WHERE l.payable_id = cp.id)
		  FROM contas_pagar cp WHERE cp.id = $1 AND cp.enterprise_id = $2`, id, empresa).Scan(&manual)
	if err != nil {
		return false, fmt.Errorf("lendo a origem do título %d: %w", id, err)
	}
	return manual, nil
}
