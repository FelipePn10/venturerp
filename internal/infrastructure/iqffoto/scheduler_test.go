package iqffoto

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/security"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

type listaFixa []Empresa

func (l listaFixa) Empresas(context.Context) ([]Empresa, error) { return l, nil }

type fotografoFalso struct {
	chamadas []string
	falhaNa  int64
}

func (f *fotografoFalso) FotoMensalAutomatica(ctx context.Context, mes time.Time) (int, error) {
	u, _ := ctx.Value(contextkey.UserKey).(*security.AuthUser)
	f.chamadas = append(f.chamadas, mes.Format("2006-01"))
	if u == nil {
		return 0, errors.New("sem sessão")
	}
	if u.EnterpriseID == f.falhaNa {
		return 0, errors.New("falhou")
	}
	return 2, nil
}

type logMudo struct{}

func (logMudo) Info(string, ...any)  {}
func (logMudo) Error(string, ...any) {}

func TestFotoMensalUmaVezPorMesEmCadaEmpresa(t *testing.T) {
	f := &fotografoFalso{falhaNa: 2}
	s := NewScheduler(listaFixa{{ID: 1, Code: 10}, {ID: 2, Code: 20}}, f, logMudo{})
	// 01/12 00:30 em Brasília (03:30 UTC): o mês anterior é novembro.
	s.agora = func() time.Time { return time.Date(2026, 12, 1, 3, 30, 0, 0, time.UTC) }

	if n := s.Ciclo(context.Background()); n != 2 || len(f.chamadas) != 2 || f.chamadas[0] != "2026-11" {
		t.Fatalf("1º ciclo: %d %v", n, f.chamadas)
	}
	// A empresa 2 falhou: o próximo ciclo tenta de novo.
	f.falhaNa = 0
	if n := s.Ciclo(context.Background()); n != 4 || len(f.chamadas) != 4 {
		t.Fatalf("2º ciclo (nova tentativa): %d %v", n, f.chamadas)
	}
	// Tudo certo: não repete no mesmo mês.
	if n := s.Ciclo(context.Background()); n != 0 || len(f.chamadas) != 4 {
		t.Fatalf("3º ciclo repetiu: %d %v", n, f.chamadas)
	}
	// Virou o mês: fotografa dezembro.
	s.agora = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) }
	if s.Ciclo(context.Background()); f.chamadas[len(f.chamadas)-1] != "2026-12" {
		t.Fatalf("janeiro fotografa dezembro: %v", f.chamadas)
	}
}

// 30/11 23:30 em Brasília já é 01/12 em UTC: o mês é o de Brasília.
func TestFotoMensalUsaOMesDeBrasilia(t *testing.T) {
	f := &fotografoFalso{}
	s := NewScheduler(listaFixa{{ID: 1, Code: 10}}, f, logMudo{})
	s.agora = func() time.Time { return time.Date(2026, 12, 1, 2, 30, 0, 0, time.UTC) }
	s.Ciclo(context.Background())
	if f.chamadas[0] != "2026-10" {
		t.Fatalf("em 30/11 (Brasília) o mês anterior é outubro: %v", f.chamadas)
	}
}
