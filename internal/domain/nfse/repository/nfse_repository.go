package repository

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/domain/nfse/entity"
)

type NFSeRepository interface {
	Create(ctx context.Context, n *entity.NFSe) (*entity.NFSe, error)
	GetByID(ctx context.Context, id int64) (*entity.NFSe, error)
	List(ctx context.Context) ([]*entity.NFSe, error)
	UpdateStatus(ctx context.Context, id int64, status entity.NFSeStatus) (*entity.NFSe, error)
	// ReservarTransmissao passa a nota a PROCESSANDO com a referência da
	// transmissão, numa só gravação: só de RASCUNHO/REJEITADA, ou de
	// PROCESSANDO com a referência anterior (que a Focus não recebeu).
	// Quem chega depois recebe conflito — a prefeitura não recebe a nota duas vezes.
	ReservarTransmissao(ctx context.Context, id int64, ref string, refAnterior *string) (*entity.NFSe, error)
	UpdateAuthorization(ctx context.Context, id int64, numeroNFSe, codigoVerificacao, url, focusRef string) (*entity.NFSe, error)
	SaveFocusLog(ctx context.Context, endpoint, method, reqBody, respBody string, statusCode, durationMs int) error
	// XML: a cópia guardada do XML autorizado ("" quando ainda não há).
	XML(ctx context.Context, id int64) (string, error)
	SaveXML(ctx context.Context, id int64, xml string) error
}
