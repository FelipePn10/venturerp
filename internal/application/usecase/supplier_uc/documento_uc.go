package supplier_uc

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	"github.com/google/uuid"
)

func dataDoDTO(campo string, v *string) (*time.Time, error) {
	if v == nil || *v == "" {
		return nil, nil
	}
	d, err := time.Parse("2006-01-02", *v)
	if err != nil {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("%s inválida: use AAAA-MM-DD", campo))
	}
	return &d, nil
}

func documentoDoDTO(dto request.SupplierDocumentDTO) (*entity.SupplierDocument, error) {
	emissao, err := dataDoDTO("data de emissão", dto.IssuedAt)
	if err != nil {
		return nil, err
	}
	validade, err := dataDoDTO("validade", dto.ValidUntil)
	if err != nil {
		return nil, err
	}
	d, err := entity.NewSupplierDocument(entity.SupplierDocumentInput{DocType: dto.DocType, Description: dto.Description,
		Number: dto.Number, IssuedAt: emissao, ValidUntil: validade, ArquivoID: dto.ArquivoID})
	if err != nil {
		return nil, err
	}
	d.ID = dto.ID
	return d, nil
}

func dataTexto(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

func toDocumentResponse(d *entity.SupplierDocument, hoje time.Time, diasAviso int) *response.SupplierDocumentResponse {
	return &response.SupplierDocumentResponse{ID: d.ID, SupplierID: d.SupplierID, DocType: d.DocType,
		Description: d.Description, Number: d.Number, IssuedAt: dataTexto(d.IssuedAt), ValidUntil: dataTexto(d.ValidUntil),
		ArquivoID: d.ArquivoID, ArquivoNome: d.ArquivoNome, Situacao: entity.SituacaoDocumento(d.ValidUntil, hoje, diasAviso), CreatedAt: d.CreatedAt}
}

func (uc *SupplierUseCase) respostaDocumento(ctx context.Context, d *entity.SupplierDocument) (*response.SupplierDocumentResponse, error) {
	dias, err := uc.repo.DocumentAlertDays(ctx)
	if err != nil {
		return nil, err
	}
	return toDocumentResponse(d, time.Now(), dias), nil
}

// AddDocument grava uma certidão, certificação ou licença do fornecedor.
func (uc *SupplierUseCase) AddDocument(ctx context.Context, dto request.SupplierDocumentDTO) (*response.SupplierDocumentResponse, error) {
	if dto.SupplierCode <= 0 {
		return nil, errorsuc.NewValidationError("informe o fornecedor do documento")
	}
	d, err := documentoDoDTO(dto)
	if err != nil {
		return nil, err
	}
	if uc.auth != nil {
		if u, err := uc.auth.UserID(ctx); err == nil {
			d.CreatedBy = &u
		}
	}
	salvo, err := uc.repo.AddDocument(ctx, dto.SupplierCode, d)
	if err != nil {
		return nil, err
	}
	return uc.respostaDocumento(ctx, salvo)
}

// UpdateDocument altera o documento; ele tem de ser do fornecedor informado.
func (uc *SupplierUseCase) UpdateDocument(ctx context.Context, dto request.SupplierDocumentDTO) (*response.SupplierDocumentResponse, error) {
	if dto.ID <= 0 || dto.SupplierCode <= 0 {
		return nil, errorsuc.NewValidationError("informe o documento e o fornecedor")
	}
	d, err := documentoDoDTO(dto)
	if err != nil {
		return nil, err
	}
	salvo, err := uc.repo.UpdateDocument(ctx, dto.SupplierCode, d)
	if err != nil {
		return nil, err
	}
	return uc.respostaDocumento(ctx, salvo)
}

// ListDocuments lista os documentos ativos com a situação da validade.
func (uc *SupplierUseCase) ListDocuments(ctx context.Context, supplierCode int64) ([]*response.SupplierDocumentResponse, error) {
	lista, err := uc.repo.ListDocuments(ctx, supplierCode)
	if err != nil {
		return nil, err
	}
	dias, err := uc.repo.DocumentAlertDays(ctx)
	if err != nil {
		return nil, err
	}
	hoje := time.Now()
	out := make([]*response.SupplierDocumentResponse, 0, len(lista))
	for _, d := range lista {
		out = append(out, toDocumentResponse(d, hoje, dias))
	}
	return out, nil
}

// DeactivateDocument tira o documento da lista (o anexo continua guardado).
func (uc *SupplierUseCase) DeactivateDocument(ctx context.Context, id int64) error {
	if id <= 0 {
		return errorsuc.NewValidationError(fmt.Sprintf("documento %d inválido", id))
	}
	return uc.repo.DeactivateDocument(ctx, id)
}

// LeitorDeArquivos abre o conteúdo de um arquivo da empresa.
type LeitorDeArquivos interface {
	Abrir(ctx context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error)
}

// OpenDocumentFile abre o anexo do documento do fornecedor. O download vai
// pelo módulo dono do arquivo: a conferência de empresa é a do documento.
func (uc *SupplierUseCase) OpenDocumentFile(ctx context.Context, id int64) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if id <= 0 {
		return nil, nil, errorsuc.NewValidationError(fmt.Sprintf("documento %d inválido", id))
	}
	f, err := uc.repo.DocumentFile(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if f == nil {
		return nil, nil, errorsuc.NewNotFoundError("documento sem arquivo anexado")
	}
	if uc.Arquivos == nil {
		return nil, nil, errorsuc.NewValidationError("o armazenamento de arquivos não está configurado")
	}
	return uc.Arquivos.Abrir(ctx, *f)
}
