// Package iqffoto grava sozinho, no começo de cada mês, a foto do IQF do mês
// anterior de cada fornecedor (o histórico mensal da VAVF0300).
package iqffoto

import (
	"context"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/security"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

// Empresa é a empresa em cuja sessão a foto roda.
type Empresa struct {
	ID   int64
	Code int64
}

type empresas interface {
	Empresas(ctx context.Context) ([]Empresa, error)
}

type fotografo interface {
	FotoMensalAutomatica(ctx context.Context, mes time.Time) (int, error)
}

type registrador interface {
	Info(msg string, args ...any)
	Error(msg string, args ...any)
}

var fusoBR = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*60*60)
}()

// Scheduler acorda de hora em hora; na primeira vez de cada mês (e a cada
// reinício, sem duplicar: a foto existente fica) fotografa o mês anterior.
type Scheduler struct {
	empresas empresas
	uc       fotografo
	logger   registrador
	interval time.Duration
	agora    func() time.Time
	feito    string // AAAA-MM já fotografado nesta execução
}

func NewScheduler(e empresas, uc fotografo, logger registrador) *Scheduler {
	return &Scheduler{empresas: e, uc: uc, logger: logger, interval: time.Hour, agora: time.Now}
}

func (s *Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	s.Ciclo(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Ciclo(ctx)
		}
	}
}

// Ciclo fotografa o mês anterior em todas as empresas, uma vez por mês.
// Devolve quantas fotos novas gravou.
func (s *Scheduler) Ciclo(ctx context.Context) int {
	hoje := s.agora().In(fusoBR)
	anterior := time.Date(hoje.Year(), hoje.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
	chave := anterior.Format("2006-01")
	if s.feito == chave {
		return 0
	}
	lista, err := s.empresas.Empresas(ctx)
	if err != nil {
		s.logger.Error("falha ao listar as empresas para a foto mensal do IQF", "error", err)
		return 0
	}
	total, falhas := 0, 0
	for _, e := range lista {
		if ctx.Err() != nil {
			return total
		}
		// Sessão da empresa: o IQF lê a empresa da sessão (isolamento).
		ectx := context.WithValue(ctx, contextkey.UserKey, &security.AuthUser{
			Role: "ADMIN", EnterpriseID: e.ID, EnterpriseCode: e.Code,
		})
		n, err := s.uc.FotoMensalAutomatica(ectx, anterior)
		total += n
		if err != nil {
			falhas++
			s.logger.Error("foto mensal do IQF falhou", "empresa", e.ID, "mes", chave, "error", err)
		}
	}
	if falhas == 0 {
		s.feito = chave
	}
	if total > 0 {
		s.logger.Info("foto mensal do IQF gravada", "mes", chave, "fotos", total)
	}
	return total
}
