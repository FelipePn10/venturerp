package nfse_uc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	nfseentity "github.com/FelipePn10/panossoerp/internal/domain/nfse/entity"
)

// repoTransmissao imita o UPDATE condicional do banco: só uma reserva passa.
type repoTransmissao struct {
	fakeNFSeRepo
	mu sync.Mutex
}

func (r *repoTransmissao) GetByID(_ context.Context, _ int64) (*nfseentity.NFSe, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := *r.created
	return &c, nil
}

func (r *repoTransmissao) ReservarTransmissao(_ context.Context, _ int64, ref string, refAnterior *string) (*nfseentity.NFSe, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.created
	livre := n.Status == nfseentity.NFSeStatusRascunho || n.Status == nfseentity.NFSeStatusRejeitada ||
		(n.Status == nfseentity.NFSeStatusProcessando && refAnterior != nil && n.FocusRef != nil && *n.FocusRef == *refAnterior)
	if !livre {
		return nil, errorsuc.NewConflictError("já está sendo transmitida")
	}
	n.Status, n.FocusRef = nfseentity.NFSeStatusProcessando, &ref
	c := *n
	return &c, nil
}

func (r *repoTransmissao) UpdateStatus(_ context.Context, _ int64, st nfseentity.NFSeStatus) (*nfseentity.NFSe, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.created.Status = st
	c := *r.created
	return &c, nil
}

func (r *repoTransmissao) UpdateAuthorization(_ context.Context, _ int64, num, _, _, ref string) (*nfseentity.NFSe, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.created.Status, r.created.NumeroNFSe, r.created.FocusRef = nfseentity.NFSeStatusAutorizada, &num, &ref
	c := *r.created
	return &c, nil
}

func (r *repoTransmissao) SaveXML(context.Context, int64, string) error { return nil }

type cfgTeste struct{}

func (cfgTeste) GetFiscalConfig(context.Context) (*fiscalentity.FiscalConfig, error) {
	tok := "tok"
	return &fiscalentity.FiscalConfig{FocusNfeToken: &tok, FocusNfeAmbiente: "homologacao"}, nil
}

type authAutoriza struct{ fakeNFSeAuth }

func (authAutoriza) CanAuthorizeFiscalExit(context.Context) bool { return true }

func novaTransmissao(t *testing.T, st nfseentity.NFSeStatus, ref *string, focus http.HandlerFunc) (*AuthorizeNFSeUseCase, *repoTransmissao) {
	t.Helper()
	srv := httptest.NewServer(focus)
	t.Cleanup(srv.Close)
	t.Setenv("FOCUSNFE_BASE_URL", srv.URL)
	repo := &repoTransmissao{}
	repo.created = &nfseentity.NFSe{ID: 7, Status: st, FocusRef: ref, DataEmissao: time.Now(), ItemListaServico: "14.01", CodigoNBS: func() *string { s := "118040000"; return &s }(), ValorServicos: decimal.NewFromInt(100)}
	return &AuthorizeNFSeUseCase{Repo: repo, Config: cfgTeste{}, Auth: &authAutoriza{}}, repo
}

func conflito(err error) bool {
	var c *domainerr.ConflictError
	return errors.As(err, &c)
}

// Duas autorizações ao mesmo tempo: a prefeitura recebe UMA transmissão.
func TestAutorizacaoConcorrenteTransmiteUmaVez(t *testing.T) {
	var posts atomic.Int32
	uc, repo := novaTransmissao(t, nfseentity.NFSeStatusRascunho, nil, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
			time.Sleep(150 * time.Millisecond)
		}
		_, _ = w.Write([]byte(`{"status":"autorizado","numero":"55"}`))
	})
	var wg sync.WaitGroup
	erros := make([]error, 2)
	for i := range erros {
		wg.Add(1)
		go func(i int) { defer wg.Done(); _, erros[i] = uc.Execute(context.Background(), 7) }(i)
	}
	wg.Wait()
	if posts.Load() != 1 {
		t.Fatalf("a prefeitura recebeu %d transmissões", posts.Load())
	}
	// A segunda chamada recebe conflito (ainda transmitindo) ou, se chega
	// depois, consulta a Focus e conclui a mesma nota — nunca transmite de novo.
	for _, err := range erros {
		if err != nil && !conflito(err) {
			t.Fatalf("esperava autorizada ou conflito: %v / %v", erros[0], erros[1])
		}
	}
	if erros[0] != nil && erros[1] != nil {
		t.Fatalf("nenhuma das duas autorizou: %v / %v", erros[0], erros[1])
	}
	if repo.created.Status != nfseentity.NFSeStatusAutorizada {
		t.Fatalf("situação %s", repo.created.Status)
	}
}

// Sem resposta final (5xx): fica PROCESSANDO com a referência; a nova
// tentativa CONSULTA e, autorizada, grava sem transmitir de novo.
func TestSemRespostaConsultaAntesDeTransmitirDeNovo(t *testing.T) {
	var posts atomic.Int32
	var falhou atomic.Bool
	uc, repo := novaTransmissao(t, nfseentity.NFSeStatusRascunho, nil, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
			if !falhou.Swap(true) {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
		}
		_, _ = w.Write([]byte(`{"status":"autorizado","numero":"56"}`))
	})
	if _, err := uc.Execute(context.Background(), 7); !conflito(err) {
		t.Fatalf("esperava conflito (sem resposta), veio %v", err)
	}
	if repo.created.Status != nfseentity.NFSeStatusProcessando || repo.created.FocusRef == nil {
		t.Fatalf("esperava PROCESSANDO com referência, ficou %s", repo.created.Status)
	}
	ref := *repo.created.FocusRef
	if _, err := uc.Execute(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if posts.Load() != 1 || *repo.created.FocusRef != ref || repo.created.Status != nfseentity.NFSeStatusAutorizada {
		t.Fatalf("posts=%d ref=%s situação=%s", posts.Load(), *repo.created.FocusRef, repo.created.Status)
	}
}

// Ainda processando na prefeitura: não transmite de novo.
func TestAindaProcessandoNaoTransmite(t *testing.T) {
	ref := "nfse7-1"
	var posts atomic.Int32
	uc, _ := novaTransmissao(t, nfseentity.NFSeStatusProcessando, &ref, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		_, _ = w.Write([]byte(`{"status":"processando_autorizacao"}`))
	})
	if _, err := uc.Execute(context.Background(), 7); !conflito(err) || posts.Load() != 0 {
		t.Fatalf("err=%v posts=%d", err, posts.Load())
	}
}

// A Focus não conhece a referência anterior (404): transmite com outra.
func TestReferenciaDesconhecidaTransmiteDeNovo(t *testing.T) {
	ref := "nfse7-1"
	uc, repo := novaTransmissao(t, nfseentity.NFSeStatusProcessando, &ref, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/"+ref) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"codigo":"nao_encontrado"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"autorizado","numero":"57"}`))
	})
	if _, err := uc.Execute(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if repo.created.Status != nfseentity.NFSeStatusAutorizada || *repo.created.FocusRef == ref {
		t.Fatalf("situação=%s ref=%s", repo.created.Status, *repo.created.FocusRef)
	}
}

// Rejeição da prefeitura: REJEITADA, pode corrigir e transmitir de novo.
func TestRejeicaoMarcaRejeitada(t *testing.T) {
	uc, repo := novaTransmissao(t, nfseentity.NFSeStatusRascunho, nil, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"erro_autorizacao","mensagem_sefaz":"CNAE inválido"}`))
	})
	if _, err := uc.Execute(context.Background(), 7); err == nil || conflito(err) {
		t.Fatalf("esperava rejeição, veio %v", err)
	}
	if repo.created.Status != nfseentity.NFSeStatusRejeitada {
		t.Fatalf("situação %s", repo.created.Status)
	}
}
