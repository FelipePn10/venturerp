package supplier

import (
	"context"
	"fmt"
	"strings"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// PendenciasParaInativar lê, na empresa do contexto, o que impede inativar o
// fornecedor (o que ainda gera compra: contrato ativo ou suspenso, pedido
// aguardando aprovação ou com saldo a receber) e o que só merece aviso (título
// a pagar e reclamação em aberto, que o financeiro e a qualidade continuam).
func (r *SupplierRepositorySQLC) PendenciasParaInativar(ctx context.Context, code int64) ([]string, []string, error) {
	empresaID, err := tenant.ID(ctx)
	if err != nil {
		return nil, nil, err
	}
	empresaCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, nil, err
	}
	var contratos, aprovar, saldo []string
	var titulos, reclamacoes int64
	err = r.pool.QueryRow(ctx, `
		SELECT
		  COALESCE((SELECT array_agg(c.contract_number ORDER BY c.contract_number) FROM supplier_contracts c
		             WHERE c.enterprise_code = $2 AND c.supplier_code = $3 AND c.status IN ('ACTIVE','SUSPENDED')), '{}'),
		  COALESCE((SELECT array_agg(po.order_number::text ORDER BY po.order_number) FROM purchase_orders po
		             WHERE po.enterprise_code = $2 AND po.supplier_code = $3 AND po.status = 'REQUESTED'), '{}'),
		  COALESCE((SELECT array_agg(DISTINCT po.order_number::text) FROM purchase_orders po
		              JOIN purchase_order_items i ON i.purchase_order_code = po.code
		             WHERE po.enterprise_code = $2 AND po.supplier_code = $3 AND po.status IN ('APPROVED','PARTIAL')
		               AND i.is_active IS NOT FALSE AND i.status <> 'CANCELLED'
		               AND i.requested_qty - COALESCE(i.received_qty,0) - COALESCE(i.cancelled_qty,0) > 0), '{}'),
		  (SELECT count(*) FROM contas_pagar cp WHERE cp.enterprise_id = $1 AND cp.fornecedor_id = $3
		      AND cp.is_active AND cp.status IN ('PENDENTE','APROVADO','VENCIDO')),
		  (SELECT count(*) FROM recuperacoes_fornecedor rf WHERE rf.enterprise_id = $1 AND rf.supplier_code = $3
		      AND rf.situacao IN ('RECLAMADA','ACEITA'))`,
		empresaID, empresaCode, code).Scan(&contratos, &aprovar, &saldo, &titulos, &reclamacoes)
	if err != nil {
		return nil, nil, fmt.Errorf("conferindo as pendências do fornecedor: %w", err)
	}
	var bloqueios, avisos []string
	if len(contratos) > 0 {
		bloqueios = append(bloqueios, "contrato ativo ou suspenso "+strings.Join(contratos, ", ")+" (encerre na VCON0200)")
	}
	if len(aprovar) > 0 {
		bloqueios = append(bloqueios, "pedido aguardando aprovação "+strings.Join(aprovar, ", "))
	}
	if len(saldo) > 0 {
		bloqueios = append(bloqueios, "pedido com saldo a receber "+strings.Join(saldo, ", ")+" (receba ou cancele o saldo)")
	}
	if titulos > 0 {
		avisos = append(avisos, fmt.Sprintf("o fornecedor tem %d título(s) a pagar em aberto: o financeiro segue normalmente", titulos))
	}
	if reclamacoes > 0 {
		avisos = append(avisos, fmt.Sprintf("o fornecedor tem %d reclamação(ões) em aberto na VATC0320: continue a cobrança", reclamacoes))
	}
	return bloqueios, avisos, nil
}
