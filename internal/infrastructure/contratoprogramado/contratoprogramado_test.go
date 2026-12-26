package contratoprogramado

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/iqffoto"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
	"github.com/google/uuid"
)

func TestBancoCentralLeASerieMensal(t *testing.T) {
	var chamadas atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if chamadas.Add(1) == 1 {
			w.WriteHeader(http.StatusOK) // primeira resposta vazia: tenta de novo
			return
		}
		if !strings.Contains(r.URL.Path, "bcdata.sgs.433") || r.URL.Query().Get("dataInicial") != "01/01/2026" || r.URL.Query().Get("dataFinal") != "31/12/2026" {
			t.Errorf("consulta inesperada: %s", r.URL.String())
		}
		_, _ = w.Write([]byte(`[{"data":"01/01/2026","valor":"0.16"},{"data":"01/02/2026","valor":"-0.05"}]`))
	}))
	defer srv.Close()
	b := &BancoCentral{Base: srv.URL, Cliente: srv.Client()}
	de := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	vals, err := b.Serie(context.Background(), 433, de, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(vals) != 2 || !vals[0].Competencia.Equal(de) || vals[0].Percentual.String() != "0.16" || vals[1].Percentual.String() != "-0.05" {
		t.Fatalf("valores = %+v", vals)
	}
}

func TestBancoCentralRecusaValorIlegivel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"data":"01/01/2026","valor":"abc"}]`))
	}))
	defer srv.Close()
	b := &BancoCentral{Base: srv.URL, Cliente: srv.Client()}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := b.Serie(ctx, 433, time.Now(), time.Now()); err == nil {
		t.Fatal("valor ilegível passou")
	}
}

type empresasFalsas []iqffoto.Empresa

func (e empresasFalsas) Empresas(context.Context) ([]iqffoto.Empresa, error) { return e, nil }

type indicesFalsos struct {
	n   int
	err error
}

func (i *indicesFalsos) AtualizarDoBancoCentral(context.Context) (int, error) {
	i.n++
	return 1, i.err
}

type contratosFalsos struct{ empresas []int64 }

func (c *contratosFalsos) Processar(ctx context.Context, apenas int64) (*response.ContractProcessingResponse, error) {
	u := ctx.Value(contextkey.UserKey).(*security.AuthUser)
	c.empresas = append(c.empresas, u.EnterpriseCode)
	return &response.ContractProcessingResponse{PurchaseOrders: 1}, nil
}

type nada struct{}

func (nada) Info(string, ...any)  {}
func (nada) Error(string, ...any) {}

func TestSchedulerRodaCadaEmpresaEAtualizaIndicesUmaVezPorDia(t *testing.T) {
	idx := &indicesFalsos{}
	ct := &contratosFalsos{}
	s := NewScheduler(empresasFalsas{{ID: 1, Code: 10}, {ID: 2, Code: 20}}, idx, ct, nada{})
	agora := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	s.agora = func() time.Time { return agora }
	if n := s.Ciclo(context.Background()); n != 2 {
		t.Fatalf("documentos = %d, quer 2", n)
	}
	s.Ciclo(context.Background())
	if idx.n != 1 {
		t.Fatalf("índices atualizados %d vezes no mesmo dia", idx.n)
	}
	if len(ct.empresas) != 4 || ct.empresas[0] != 10 || ct.empresas[1] != 20 {
		t.Fatalf("empresas processadas = %v", ct.empresas)
	}
	agora = agora.AddDate(0, 0, 1)
	s.Ciclo(context.Background())
	if idx.n != 2 {
		t.Fatal("no dia seguinte os índices não foram atualizados")
	}
}

func TestSchedulerTentaOsIndicesDeNovoDepoisDeFalhar(t *testing.T) {
	idx := &indicesFalsos{err: errors.New("fora do ar")}
	s := NewScheduler(empresasFalsas{}, idx, &contratosFalsos{}, nada{})
	s.Ciclo(context.Background())
	s.Ciclo(context.Background())
	if idx.n != 2 {
		t.Fatalf("depois de falhar tentou %d vezes, quer 2", idx.n)
	}
}

func TestSessaoDoResponsavelMantemAEmpresa(t *testing.T) {
	ctx := context.WithValue(context.Background(), contextkey.UserKey, &security.AuthUser{Role: "ADMIN", EnterpriseID: 7, EnterpriseCode: 70})
	u := uuid.New()
	got := SessaoDoResponsavel(ctx, u).Value(contextkey.UserKey).(*security.AuthUser)
	if got.ID != u.String() || got.EnterpriseID != 7 || got.EnterpriseCode != 70 {
		t.Fatalf("sessão = %+v", got)
	}
}
