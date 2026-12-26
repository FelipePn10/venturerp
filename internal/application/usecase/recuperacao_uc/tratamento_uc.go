package recuperacao_uc

import (
	"context"
	"strings"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	dom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/recuperacao"
)

// TratamentoDTO: o que a empresa decide sobre a recusa do fornecedor.
type TratamentoDTO struct {
	Tipo              string `json:"tipo"`
	Causa             string `json:"causa,omitempty"`
	Texto             string `json:"texto"`
	Prazo             string `json:"prazo,omitempty"`
	ShippingCarrierID *int64 `json:"shipping_carrier_id,omitempty"`
}

// PrazoDaTransportadora: dias úteis para a transportadora responder quando a
// pessoa não informa o prazo.
const PrazoDaTransportadora = 5

// TratarRecusa grava o desfecho (ou a contestação) da reclamação recusada.
func (uc *UseCase) TratarRecusa(ctx context.Context, id int64, dto TratamentoDTO) (*dom.Reclamacao, error) {
	t := dom.Tratamento{
		Tipo: strings.ToUpper(strings.TrimSpace(dto.Tipo)), Causa: strings.ToUpper(strings.TrimSpace(dto.Causa)),
		Texto: strings.TrimSpace(dto.Texto), TransportadoraID: dto.ShippingCarrierID, Por: uc.ator(ctx),
	}
	if s := strings.TrimSpace(dto.Prazo); s != "" {
		p, err := time.ParseInLocation("2006-01-02", s, time.Local)
		if err != nil {
			return nil, errorsuc.NewValidationError("prazo inválido (use AAAA-MM-DD)")
		}
		t.Prazo = &p
	}
	if t.Tipo == dom.Transportadora && t.Prazo == nil {
		p, err := uc.Repo.DiaUtil(ctx, uc.hoje(), PrazoDaTransportadora)
		if err != nil {
			return nil, err
		}
		t.Prazo = &p
	}
	if err := uc.Repo.TratarRecusa(ctx, id, t, uc.hoje()); err != nil {
		return nil, err
	}
	return uc.Repo.Obter(ctx, id)
}
