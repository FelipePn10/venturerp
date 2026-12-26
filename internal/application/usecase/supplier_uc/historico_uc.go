package supplier_uc

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
)

// History devolve o histórico do cadastro do fornecedor, do mais recente ao
// mais antigo (padrão 200 eventos, no máximo 1000).
func (uc *SupplierUseCase) History(ctx context.Context, supplierCode int64, limit int) ([]*response.SupplierHistoryResponse, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	lista, err := uc.repo.ListHistory(ctx, supplierCode, limit)
	if err != nil {
		return nil, err
	}
	out := make([]*response.SupplierHistoryResponse, 0, len(lista))
	for _, h := range lista {
		out = append(out, &response.SupplierHistoryResponse{ID: h.ID, Evento: h.Evento, Campo: h.Campo, Antes: h.Antes,
			Depois: h.Depois, Motivo: h.Motivo, Por: h.Por, PorNome: h.PorNome, OcorridoEm: h.OcorridoEm})
	}
	return out, nil
}
