// Package documento_uc conduz o documento controlado: cadastro, vínculos,
// distribuição, revisões com arquivos e aprovação.
package documento_uc

import (
	"context"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	dom "github.com/FelipePn10/panossoerp/internal/domain/quality/documento"
)

// leitorDeArquivos é o serviço de arquivos (arquivo_uc).
type leitorDeArquivos interface {
	Abrir(ctx context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error)
}

type UseCase struct {
	Repo     dom.Repository
	Auth     ports.AuthService
	Arquivos leitorDeArquivos
}

// DocumentoDTO. item_code/route_operation_id são do contrato antigo (um item e
// uma etapa no próprio documento) e viram vínculos quando "vinculos" não vem.
// Os parâmetros de distribuição omitidos ficam como estão (na criação, o padrão
// do tipo).
type DocumentoDTO struct {
	Codigo             string        `json:"codigo"`
	Titulo             string        `json:"titulo"`
	Tipo               string        `json:"tipo"`
	ItemCode           *int64        `json:"item_code,omitempty"`
	RouteOperationID   *int64        `json:"route_operation_id,omitempty"`
	Vinculos           []dom.Vinculo `json:"vinculos,omitempty"`
	Area               *string       `json:"area,omitempty"`
	Ativo              *bool         `json:"ativo,omitempty"`
	MostrarNoPosto     *bool         `json:"mostrar_no_posto,omitempty"`
	ImprimirComOF      *bool         `json:"imprimir_com_of,omitempty"`
	ExigeCiencia       *bool         `json:"exige_ciencia,omitempty"`
	ExigeVigenteParaOF *bool         `json:"exige_vigente_para_of,omitempty"`
}

type RascunhoDTO struct {
	DescricaoMudanca string  `json:"descricao_mudanca"`
	Conteudo         *string `json:"conteudo,omitempty"`
	ArquivoNome      *string `json:"-"`
	ArquivoTipo      *string `json:"-"`
	Arquivo          []byte  `json:"-"`
	// ArquivoIDs: lista completa dos arquivos da revisão, já enviados pelo
	// serviço de arquivos. Omitida mantém os atuais.
	ArquivoIDs []uuid.UUID `json:"arquivo_ids,omitempty"`
}

func (uc *UseCase) ator(ctx context.Context) (uuid.UUID, error) {
	a, err := uc.Auth.UserID(ctx)
	if err != nil || a == uuid.Nil {
		return uuid.Nil, errorsuc.ErrUnauthorized
	}
	return a, nil
}

func vinculosDoDTO(dto DocumentoDTO) []dom.Vinculo {
	if dto.Vinculos != nil {
		return dto.Vinculos
	}
	if dto.ItemCode == nil && dto.RouteOperationID == nil {
		return nil // não mexe nos vínculos
	}
	v := []dom.Vinculo{}
	if dto.ItemCode != nil {
		v = append(v, dom.Vinculo{Alvo: dom.AlvoItem, ItemCode: dto.ItemCode})
	}
	if dto.RouteOperationID != nil {
		v = append(v, dom.Vinculo{Alvo: dom.AlvoEtapa, RouteOperationID: dto.RouteOperationID})
	}
	return v
}

func (uc *UseCase) Salvar(ctx context.Context, id int64, dto DocumentoDTO) (*dom.Documento, error) {
	ator, err := uc.ator(ctx)
	if err != nil {
		return nil, err
	}
	dist := dom.DistribuicaoPadrao(dto.Tipo)
	if id > 0 {
		atual, err := uc.Repo.Obter(ctx, id)
		if err != nil {
			return nil, err
		}
		dist = atual.Distribuicao
	}
	for _, p := range []struct {
		de   *bool
		para *bool
	}{{dto.MostrarNoPosto, &dist.MostrarNoPosto}, {dto.ImprimirComOF, &dist.ImprimirComOF}, {dto.ExigeCiencia, &dist.ExigeCiencia},
		{dto.ExigeVigenteParaOF, &dist.ExigeVigenteParaOF}} {
		if p.de != nil {
			*p.para = *p.de
		}
	}
	d := &dom.Documento{ID: id, Codigo: dto.Codigo, Titulo: dto.Titulo, Tipo: dto.Tipo, Area: dto.Area,
		Ativo: dto.Ativo == nil || *dto.Ativo, Distribuicao: dist, Vinculos: vinculosDoDTO(dto)}
	if err := d.Validar(); err != nil {
		return nil, err
	}
	if err := uc.Repo.Salvar(ctx, d, ator); err != nil {
		return nil, err
	}
	return uc.Repo.Obter(ctx, d.ID)
}

func (uc *UseCase) Obter(ctx context.Context, id int64) (*dom.Documento, error) {
	return uc.Repo.Obter(ctx, id)
}

func (uc *UseCase) Listar(ctx context.Context, f dom.Filtro) ([]dom.Documento, error) {
	return uc.Repo.Listar(ctx, f)
}

func (uc *UseCase) GravarRascunho(ctx context.Context, docID int64, dto RascunhoDTO) (*dom.Documento, error) {
	ator, err := uc.ator(ctx)
	if err != nil {
		return nil, err
	}
	r := &dom.Revisao{DescricaoMudanca: dto.DescricaoMudanca, Conteudo: dto.Conteudo, ArquivoNome: dto.ArquivoNome, ArquivoTipo: dto.ArquivoTipo,
		Arquivo: dto.Arquivo, ArquivoIDs: dto.ArquivoIDs, ElaboradoPor: ator}
	if r.Conteudo != nil && strings.TrimSpace(*r.Conteudo) == "" {
		r.Conteudo = nil
	}
	if err := r.ValidarRascunho(); err != nil {
		return nil, err
	}
	if err := uc.Repo.GravarRascunho(ctx, docID, r); err != nil {
		return nil, err
	}
	return uc.Repo.Obter(ctx, docID)
}

// Aprovar (rota APROVAR) torna o rascunho vigente.
func (uc *UseCase) Aprovar(ctx context.Context, docID int64) (*dom.Documento, error) {
	ator, err := uc.ator(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uc.Repo.Aprovar(ctx, docID, ator); err != nil {
		return nil, err
	}
	return uc.Repo.Obter(ctx, docID)
}

func (uc *UseCase) DescartarRascunho(ctx context.Context, docID int64) (*dom.Documento, error) {
	if err := uc.Repo.DescartarRascunho(ctx, docID); err != nil {
		return nil, err
	}
	return uc.Repo.Obter(ctx, docID)
}

// Arquivo legado (bytea na própria revisão).
func (uc *UseCase) Arquivo(ctx context.Context, revID int64) (*dom.Revisao, error) {
	return uc.Repo.Arquivo(ctx, revID)
}

// AbrirArquivo entrega um arquivo da revisão, depois de conferir que ele é
// daquela revisão (e da empresa). O chamador fecha o conteúdo.
func (uc *UseCase) AbrirArquivo(ctx context.Context, revID int64, arquivoID uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if uc.Arquivos == nil {
		return nil, nil, errorsuc.NewValidationError("o armazenamento de arquivos não está configurado")
	}
	ok, err := uc.Repo.ArquivoPertence(ctx, revID, arquivoID)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, errorsuc.NewNotFoundError("arquivo da revisão")
	}
	return uc.Arquivos.Abrir(ctx, arquivoID)
}
