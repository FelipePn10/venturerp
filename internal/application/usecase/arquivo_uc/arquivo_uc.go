// Package arquivo_uc conduz o envio de arquivos em partes e a entrega do
// conteúdo aos módulos donos (documento, OF…). Não há download genérico: quem
// entrega o arquivo é o dono, depois de conferir a própria permissão.
package arquivo_uc

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	dom "github.com/FelipePn10/panossoerp/internal/domain/arquivo"
)

type autenticacao interface {
	UserID(ctx context.Context) (uuid.UUID, error)
	EnterpriseID(ctx context.Context) (int64, error)
}

type UseCase struct {
	Repo  dom.Repository
	Disco ports.Armazenamento
	Auth  autenticacao
	Agora func() time.Time
}

func (uc *UseCase) agora() time.Time {
	if uc.Agora != nil {
		return uc.Agora()
	}
	return time.Now()
}

func (uc *UseCase) ator(ctx context.Context) (uuid.UUID, error) {
	a, err := uc.Auth.UserID(ctx)
	if err != nil || a == uuid.Nil {
		return uuid.Nil, errorsuc.ErrUnauthorized
	}
	return a, nil
}

func (uc *UseCase) empresa(ctx context.Context) (int64, error) {
	e, err := uc.Auth.EnterpriseID(ctx)
	if err != nil || e <= 0 {
		return 0, errorsuc.ErrUnauthorized
	}
	return e, nil
}

// conferirDisco aplica a reserva do disco. Sem como medir o disco, não trava:
// a gravação falha sozinha se faltar espaço.
func (uc *UseCase) conferirDisco(ctx context.Context, gravar int64) error {
	livre, total, err := uc.Disco.Espaco(ctx)
	if err != nil {
		return nil
	}
	return dom.ConferirDisco(livre, total, gravar)
}

func (uc *UseCase) disponivel() error {
	if uc.Disco == nil {
		return errorsuc.NewValidationError("o armazenamento de arquivos não está configurado neste servidor (ARQUIVOS_DIR)")
	}
	return nil
}

type IniciarEnvioDTO struct {
	Nome    string `json:"nome"`
	Tamanho int64  `json:"tamanho"`
	SHA256  string `json:"sha256,omitempty"`
}

func (uc *UseCase) IniciarEnvio(ctx context.Context, dto IniciarEnvioDTO) (*dom.Envio, error) {
	if err := uc.disponivel(); err != nil {
		return nil, err
	}
	ator, err := uc.ator(ctx)
	if err != nil {
		return nil, err
	}
	p, err := uc.Repo.Parametros(ctx)
	if err != nil {
		return nil, err
	}
	e, err := dom.NovoEnvio(dto.Nome, dto.Tamanho, dto.SHA256, p, ator, uc.agora())
	if err != nil {
		return nil, err
	}
	// Cota é por empresa; o disco é de todas. O arquivo inteiro tem de caber
	// deixando a reserva livre.
	if err := uc.conferirDisco(ctx, dto.Tamanho); err != nil {
		return nil, err
	}
	if err := uc.Repo.CriarEnvio(ctx, e); err != nil {
		return nil, err
	}
	return e, nil
}

// Envio mostra quanto já chegou (para retomar depois de uma queda).
func (uc *UseCase) Envio(ctx context.Context, id uuid.UUID) (*dom.Envio, error) {
	ator, err := uc.ator(ctx)
	if err != nil {
		return nil, err
	}
	e, err := uc.Repo.Envio(ctx, id)
	if err != nil {
		return nil, err
	}
	if e.CriadoPor != ator {
		return nil, errorsuc.NewNotFoundError("envio de arquivo não encontrado")
	}
	return e, nil
}

// EnviarParte grava a parte que começa em inicio, com tamanho bytes.
func (uc *UseCase) EnviarParte(ctx context.Context, id uuid.UUID, inicio, tamanho int64, corpo io.Reader) (*dom.Envio, error) {
	if err := uc.disponivel(); err != nil {
		return nil, err
	}
	ator, err := uc.ator(ctx)
	if err != nil {
		return nil, err
	}
	e, err := uc.Envio(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := e.ConferirParte(inicio, tamanho, ator, uc.agora()); err != nil {
		return nil, err
	}
	// Envios simultâneos (de várias empresas) passaram na abertura juntos: a
	// parte confere de novo, para o disco nunca passar da reserva.
	if err := uc.conferirDisco(ctx, tamanho); err != nil {
		return nil, err
	}
	ok, err := uc.Repo.ReservarEnvio(ctx, id, inicio, uc.agora().Add(2*time.Minute))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errorsuc.NewConflictError("outra parte deste arquivo está sendo gravada; consulte o envio e continue de onde parou")
	}
	n, err := uc.Disco.GravarParte(ctx, id, inicio, corpo, tamanho)
	if err == nil && n != tamanho {
		err = errorsuc.NewValidationError(fmt.Sprintf("a parte chegou com %d bytes e deveria ter %d", n, tamanho))
	}
	if err != nil {
		_ = uc.Repo.LiberarEnvio(ctx, id, inicio, inicio) // solta a reserva sem avançar
		return nil, err
	}
	if err := uc.Repo.LiberarEnvio(ctx, id, inicio, inicio+n); err != nil {
		return nil, err
	}
	e.Recebido = inicio + n
	return e, nil
}

// Concluir confere o conteúdo (assinatura do formato e sha256 informado) e
// registra o arquivo. Conteúdo recusado é descartado na hora.
func (uc *UseCase) Concluir(ctx context.Context, id uuid.UUID) (*dom.Arquivo, error) {
	if err := uc.disponivel(); err != nil {
		return nil, err
	}
	ator, err := uc.ator(ctx)
	if err != nil {
		return nil, err
	}
	empresa, err := uc.empresa(ctx)
	if err != nil {
		return nil, err
	}
	e, err := uc.Envio(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := e.PodeConcluir(ator, uc.agora()); err != nil {
		return nil, err
	}
	ok, err := uc.Repo.ReservarEnvio(ctx, id, e.Tamanho, uc.agora().Add(5*time.Minute))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errorsuc.NewConflictError("este envio já está sendo concluído")
	}
	descartar := func(motivo error) (*dom.Arquivo, error) {
		_ = uc.Disco.DescartarEnvio(ctx, id)
		_ = uc.Repo.ApagarEnvio(ctx, id)
		return nil, motivo
	}
	cab, err := uc.Disco.Cabecalho(ctx, id, dom.TamanhoDoCabecalho)
	if err != nil {
		_ = uc.Repo.LiberarEnvio(ctx, id, e.Tamanho, e.Tamanho)
		return nil, err
	}
	cls, err := dom.Classificar(e.Nome, cab, e.Tamanho)
	if err != nil {
		return descartar(err)
	}
	sha, n, err := uc.Disco.Calcular(ctx, id)
	if err != nil {
		_ = uc.Repo.LiberarEnvio(ctx, id, e.Tamanho, e.Tamanho)
		return nil, err
	}
	if n != e.Tamanho {
		return descartar(errorsuc.NewValidationError("o arquivo recebido não tem o tamanho declarado; envie de novo"))
	}
	if e.SHA256Informado != "" && e.SHA256Informado != sha {
		return descartar(errorsuc.NewValidationError("o arquivo chegou corrompido (sha256 diferente do informado); envie de novo"))
	}
	a := &dom.Arquivo{Nome: e.Nome, MIME: cls.MIME, Formato: cls.Formato, Tamanho: n, SHA256: sha, CriadoPor: ator}
	if err := uc.Repo.Criar(ctx, a, func() error { return uc.Disco.Mover(ctx, id, empresa, sha) }); err != nil {
		_ = uc.Repo.LiberarEnvio(ctx, id, e.Tamanho, e.Tamanho)
		return nil, err
	}
	_ = uc.Repo.ApagarEnvio(ctx, id)
	return a, nil
}

func (uc *UseCase) Cancelar(ctx context.Context, id uuid.UUID) error {
	if _, err := uc.Envio(ctx, id); err != nil {
		return err
	}
	if uc.Disco != nil {
		if err := uc.Disco.DescartarEnvio(ctx, id); err != nil {
			return err
		}
	}
	return uc.Repo.ApagarEnvio(ctx, id)
}

// ─── Para os módulos donos ─────────────────────────────────────────────────

// Metadados confere que todos os arquivos existem na empresa do contexto e os
// devolve na ordem pedida.
func (uc *UseCase) Metadados(ctx context.Context, ids []uuid.UUID) ([]dom.Arquivo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	achados, err := uc.Repo.ObterVarios(ctx, ids)
	if err != nil {
		return nil, err
	}
	porID := make(map[uuid.UUID]dom.Arquivo, len(achados))
	for _, a := range achados {
		porID[a.ID] = a
	}
	out := make([]dom.Arquivo, 0, len(ids))
	for _, id := range ids {
		a, ok := porID[id]
		if !ok {
			return nil, errorsuc.NewNotFoundError("arquivo " + id.String() + " não encontrado")
		}
		out = append(out, a)
	}
	return out, nil
}

// Abrir entrega o conteúdo; o chamador fecha. Só o módulo dono chama, depois
// de conferir que o arquivo pertence ao registro que o usuário pode ver.
func (uc *UseCase) Abrir(ctx context.Context, id uuid.UUID) (*dom.Arquivo, io.ReadSeekCloser, error) {
	if err := uc.disponivel(); err != nil {
		return nil, nil, err
	}
	empresa, err := uc.empresa(ctx)
	if err != nil {
		return nil, nil, err
	}
	a, err := uc.Repo.Obter(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if a.ConteudoRemovidoEm != nil {
		return nil, nil, errorsuc.NewNotFoundError("o conteúdo deste arquivo foi removido em " + a.ConteudoRemovidoEm.Format("02/01/2006") + " para liberar espaço")
	}
	r, tamanho, err := uc.Disco.Abrir(ctx, empresa, a.SHA256)
	if err != nil {
		return nil, nil, err
	}
	if tamanho != a.Tamanho {
		_ = r.Close()
		return nil, nil, fmt.Errorf("arquivo %s com tamanho divergente no armazenamento (%d × %d)", a.ID, tamanho, a.Tamanho)
	}
	return a, r, nil
}

// ─── Parâmetros (administração) ────────────────────────────────────────────

func (uc *UseCase) Parametros(ctx context.Context) (dom.Parametros, error) {
	if _, err := uc.ator(ctx); err != nil {
		return dom.Parametros{}, err
	}
	return uc.parametrosComDisco(ctx)
}

// parametrosComDisco completa os parâmetros com o que a tela precisa mostrar:
// limites aceitos, padrões e o disco (quando o armazenamento está ligado).
func (uc *UseCase) parametrosComDisco(ctx context.Context) (dom.Parametros, error) {
	p, err := uc.Repo.Parametros(ctx)
	if err != nil {
		return p, err
	}
	p.CotaMinima, p.CotaMaxima = dom.CotaMinima, dom.CotaMaxima
	p.TamanhoMaximoMinimo, p.TamanhoMaximoTeto = dom.TamanhoMaximoMinimo, dom.TamanhoMaximoTeto
	p.CotaPadrao, p.TamanhoMaximoPadrao = dom.CotaPadrao, dom.TamanhoMaximoPadrao
	if uc.Disco != nil {
		p.ArmazenamentoAtivo = true
		// Disco indisponível não impede ver nem ajustar a cota.
		if livre, total, err := uc.Disco.Espaco(ctx); err == nil && total > 0 {
			p.DiscoLivre, p.DiscoTotal, p.DiscoReserva = livre, total, dom.ReservaDoDisco(total)
		}
	}
	return p, nil
}

// ─── Espaço (VADM0300) ─────────────────────────────────────────────────────
// Os limites são da VentureERP (limite-arquivos.sh): aqui só se consulta o uso
// e se libera espaço removendo conteúdo que o sistema não usa mais.

// Espaco detalha o uso: por situação, por tipo de documento, os maiores e o
// que pode ser removido.
func (uc *UseCase) Espaco(ctx context.Context) (dom.Uso, error) {
	if _, err := uc.ator(ctx); err != nil {
		return dom.Uso{}, err
	}
	vinculos, soltos, enviosBytes, enviosQtd, err := uc.Repo.Espaco(ctx)
	if err != nil {
		return dom.Uso{}, err
	}
	return dom.MontarUso(vinculos, soltos, enviosBytes, enviosQtd, 10), nil
}

type RemoverConteudoDTO struct {
	Vinculos []int64 `json:"vinculos"`
	Motivo   string  `json:"motivo"`
}

type RemocaoDeConteudo struct {
	Removidos     int   `json:"removidos"`
	LiberadoBytes int64 `json:"liberado_bytes"`
}

// RemoverConteudo tira do disco o conteúdo de revisões obsoletas que nenhuma
// OF usa. A revisão continua no histórico, marcada com quem, quando e por quê.
func (uc *UseCase) RemoverConteudo(ctx context.Context, dto RemoverConteudoDTO) (RemocaoDeConteudo, error) {
	if err := uc.disponivel(); err != nil {
		return RemocaoDeConteudo{}, err
	}
	ator, err := uc.ator(ctx)
	if err != nil {
		return RemocaoDeConteudo{}, err
	}
	empresa, err := uc.empresa(ctx)
	if err != nil {
		return RemocaoDeConteudo{}, err
	}
	motivo, err := dom.MotivoDaRemocao(dto.Motivo)
	if err != nil {
		return RemocaoDeConteudo{}, err
	}
	vistos := map[int64]bool{}
	var ids []int64
	for _, id := range dto.Vinculos {
		if id > 0 && !vistos[id] {
			vistos[id] = true
			ids = append(ids, id)
		}
	}
	switch {
	case len(ids) == 0:
		return RemocaoDeConteudo{}, errorsuc.NewValidationError("escolha os arquivos a remover")
	case len(ids) > 500:
		return RemocaoDeConteudo{}, errorsuc.NewValidationError("remova no máximo 500 arquivos por vez")
	}
	n, liberado, err := uc.Repo.RemoverConteudo(ctx, ids, motivo, ator, func(sha string) error {
		return uc.Disco.Remover(ctx, empresa, sha)
	})
	if err != nil {
		return RemocaoDeConteudo{}, err
	}
	return RemocaoDeConteudo{Removidos: n, LiberadoBytes: liberado}, nil
}
