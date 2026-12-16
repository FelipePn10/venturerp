package supplier_uc

import (
	"context"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
)

// Saneamento lista os fornecedores ativos com pendência no cadastro (todos,
// quando todos=true), cada pendência com o nível e como resolver.
func (uc *SupplierUseCase) Saneamento(ctx context.Context, todos bool) ([]*response.SupplierSaneamentoResponse, error) {
	return uc.saneamento(ctx, 0, todos)
}

func (uc *SupplierUseCase) saneamento(ctx context.Context, code int64, todos bool) ([]*response.SupplierSaneamentoResponse, error) {
	lista, err := uc.repo.ListSaneamento(ctx, code)
	if err != nil {
		return nil, err
	}
	dias, err := uc.repo.DocumentAlertDays(ctx)
	if err != nil {
		return nil, err
	}
	hoje := time.Now()
	out := []*response.SupplierSaneamentoResponse{}
	for _, f := range lista {
		pend := entity.PendenciasDoFornecedor(f, hoje, dias)
		if len(pend) == 0 && !todos {
			continue
		}
		r := &response.SupplierSaneamentoResponse{Code: f.Code, Name: f.Name, DocumentNumber: f.DocumentNumber,
			Blocked: f.Blocked, Pendencias: make([]response.SupplierPendenciaResponse, 0, len(pend))}
		for _, p := range pend {
			r.Pendencias = append(r.Pendencias, response.SupplierPendenciaResponse{Codigo: p.Codigo, Nivel: p.Nivel,
				Mensagem: p.Mensagem, ComoResolver: p.ComoResolver})
		}
		out = append(out, r)
	}
	return out, nil
}

// Pendencias devolve as pendências de um fornecedor (painel da VSUP0500).
func (uc *SupplierUseCase) Pendencias(ctx context.Context, code int64) ([]response.SupplierPendenciaResponse, error) {
	lista, err := uc.saneamento(ctx, code, true)
	if err != nil {
		return nil, err
	}
	if len(lista) == 0 {
		return []response.SupplierPendenciaResponse{}, nil
	}
	return lista[0].Pendencias, nil
}
