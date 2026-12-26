package item_supplier_uc

import (
	"context"
	"io"

	"github.com/google/uuid"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
)

// LeitorDeArquivos abre o laudo guardado no módulo de arquivos (o laudo que
// veio com a entrega ou foi juntado na inspeção).
type LeitorDeArquivos interface {
	Abrir(ctx context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error)
}

// UsarArquivos liga a leitura dos laudos guardados no módulo de arquivos.
func (uc *ItemSupplierUseCase) UsarArquivos(l LeitorDeArquivos) *ItemSupplierUseCase {
	uc.arquivos = l
	return uc
}

// AbrirArquivoDoLaudo abre o arquivo do laudo desta empresa (o laudo é
// conferido pela empresa antes de o arquivo ser lido).
func (uc *ItemSupplierUseCase) AbrirArquivoDoLaudo(ctx context.Context, id int64) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	q, err := uc.GetQualityReport(ctx, id)
	if err != nil {
		return nil, nil, errorsuc.NewNotFoundError("laudo não encontrado")
	}
	l := uc.arquivos
	if q.ArquivoID == nil || l == nil {
		return nil, nil, errorsuc.NewNotFoundError("laudo sem anexo")
	}
	return l.Abrir(ctx, *q.ArquivoID)
}
