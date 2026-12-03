// Package of_documento_uc conduz os documentos da OF: conferência e
// congelamento na liberação, ciência do operador antes da etapa, atualização
// de revisão pelo PCP e entrega dos arquivos ao posto.
package of_documento_uc

import (
	"context"
	"io"

	"github.com/google/uuid"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	dom "github.com/FelipePn10/panossoerp/internal/domain/ofdocumento"
)

type autenticacao interface {
	UserID(ctx context.Context) (uuid.UUID, error)
}

type leitorDeArquivos interface {
	Abrir(ctx context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error)
}

type UseCase struct {
	Repo     dom.Repository
	Auth     autenticacao
	Arquivos leitorDeArquivos
}

func (uc *UseCase) usuario(ctx context.Context) (uuid.UUID, error) {
	u, err := uc.Auth.UserID(ctx)
	if err != nil || u == uuid.Nil {
		return uuid.Nil, errorsuc.ErrUnauthorized
	}
	return u, nil
}

// ConferirLiberacao recusa a liberação sem revisão vigente nos documentos que
// a exigem (chamado pelo início da OF).
func (uc *UseCase) ConferirLiberacao(ctx context.Context, ordem int64) error {
	cs, err := uc.Repo.Candidatos(ctx, ordem)
	if err != nil {
		return err
	}
	return dom.ConferirLiberacao(cs)
}

// Congelar grava as revisões vigentes na OF (chamado pelo início da OF, antes
// de a OF sair de aberta).
func (uc *UseCase) Congelar(ctx context.Context, ordem int64) error {
	u, err := uc.usuario(ctx)
	if err != nil {
		return err
	}
	cs, err := uc.Repo.Candidatos(ctx, ordem)
	if err != nil {
		return err
	}
	return uc.Repo.Congelar(ctx, ordem, dom.Consolidar(cs), u)
}

func (uc *UseCase) Listar(ctx context.Context, ordem int64) ([]dom.Documento, error) {
	u, err := uc.usuario(ctx)
	if err != nil {
		return nil, err
	}
	return uc.Repo.Listar(ctx, ordem, u)
}

func (uc *UseCase) Eventos(ctx context.Context, ordem int64) ([]dom.Evento, error) {
	if _, err := uc.usuario(ctx); err != nil {
		return nil, err
	}
	return uc.Repo.Eventos(ctx, ordem)
}

// Ciencia: o operador confirma a leitura da revisão congelada.
func (uc *UseCase) Ciencia(ctx context.Context, ordem, linha int64) ([]dom.Documento, error) {
	u, err := uc.usuario(ctx)
	if err != nil {
		return nil, err
	}
	if err := uc.Repo.Ciencia(ctx, ordem, linha, u); err != nil {
		return nil, err
	}
	return uc.Repo.Listar(ctx, ordem, u)
}

// ConferirInicioDaEtapa: chamado antes de a etapa entrar em andamento.
func (uc *UseCase) ConferirInicioDaEtapa(ctx context.Context, etapa int64) error {
	u, err := uc.usuario(ctx)
	if err != nil {
		return err
	}
	docs, err := uc.Repo.DaEtapa(ctx, etapa, u)
	if err != nil {
		return err
	}
	return dom.ConferirInicioDaEtapa(docs, etapa)
}

type AtualizacaoDTO struct {
	Motivo string `json:"motivo"`
}

type ResultadoDaAtualizacao struct {
	Atualizados int             `json:"atualizados"`
	Documentos  []dom.Documento `json:"documentos"`
}

// Atualizar (PCP): troca para a revisão vigente os documentos da OF que
// ficaram para trás, com motivo.
func (uc *UseCase) Atualizar(ctx context.Context, ordem int64, dto AtualizacaoDTO) (*ResultadoDaAtualizacao, error) {
	u, err := uc.usuario(ctx)
	if err != nil {
		return nil, err
	}
	motivo, err := dom.MotivoDaAtualizacao(dto.Motivo)
	if err != nil {
		return nil, err
	}
	cs, err := uc.Repo.Candidatos(ctx, ordem)
	if err != nil {
		return nil, err
	}
	n, err := uc.Repo.Atualizar(ctx, ordem, dom.Consolidar(cs), motivo, u)
	if err != nil {
		return nil, err
	}
	docs, err := uc.Repo.Listar(ctx, ordem, u)
	if err != nil {
		return nil, err
	}
	return &ResultadoDaAtualizacao{Atualizados: n, Documentos: docs}, nil
}

// AbrirArquivo entrega um arquivo de documento desta OF (da revisão congelada,
// ou da vigente na prévia). Arquivo que não é da OF não sai.
func (uc *UseCase) AbrirArquivo(ctx context.Context, ordem, documentoID int64, arquivoID uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if uc.Arquivos == nil {
		return nil, nil, errorsuc.NewValidationError("o armazenamento de arquivos não está configurado")
	}
	docs, err := uc.Listar(ctx, ordem)
	if err != nil {
		return nil, nil, err
	}
	for _, d := range docs {
		if d.DocumentoID != documentoID {
			continue
		}
		for _, a := range d.Arquivos {
			if a.ID == arquivoID {
				return uc.Arquivos.Abrir(ctx, arquivoID)
			}
		}
	}
	return nil, nil, errorsuc.NewNotFoundError("arquivo do documento da OF")
}
