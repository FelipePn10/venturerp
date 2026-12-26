package contratoprogramado

import (
	"context"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/iqffoto"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

type empresas interface {
	Empresas(ctx context.Context) ([]iqffoto.Empresa, error)
}

type atualizadorDeIndices interface {
	AtualizarDoBancoCentral(ctx context.Context) (int, error)
}

type processador interface {
	Processar(ctx context.Context, apenas int64) (*response.ContractProcessingResponse, error)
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

// Scheduler acorda de hora em hora. Uma vez por dia atualiza os índices do
// Banco Central e, a cada hora, roda os contratos programados de cada empresa
// (gerar de novo não duplica: cada competência tem uma liberação só). Rodar a
// cada hora cobre o fuso de cada empresa e a volta de uma falha passageira.
type Scheduler struct {
	empresas  empresas
	indices   atualizadorDeIndices
	contratos processador
	logger    registrador
	interval  time.Duration
	agora     func() time.Time
	indicesEm string // dia (AAAA-MM-DD) em que os índices já foram atualizados
}

func NewScheduler(e empresas, i atualizadorDeIndices, c processador, logger registrador) *Scheduler {
	return &Scheduler{empresas: e, indices: i, contratos: c, logger: logger, interval: time.Hour, agora: time.Now}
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

// Ciclo devolve quantos documentos (pedidos + títulos) gerou.
func (s *Scheduler) Ciclo(ctx context.Context) int {
	dia := s.agora().In(fusoBR).Format("2006-01-02")
	if s.indices != nil && s.indicesEm != dia {
		n, err := s.indices.AtualizarDoBancoCentral(ctx)
		if err != nil {
			s.logger.Error("atualização dos índices do Banco Central falhou", "error", err)
		} else {
			s.indicesEm = dia
			if n > 0 {
				s.logger.Info("índices do Banco Central atualizados", "valores", n)
			}
		}
	}
	lista, err := s.empresas.Empresas(ctx)
	if err != nil {
		s.logger.Error("falha ao listar as empresas para os contratos programados", "error", err)
		return 0
	}
	total := 0
	for _, e := range lista {
		if ctx.Err() != nil {
			return total
		}
		ectx := context.WithValue(ctx, contextkey.UserKey, &security.AuthUser{Role: "ADMIN", EnterpriseID: e.ID, EnterpriseCode: e.Code})
		r, err := s.contratos.Processar(ectx, 0)
		if err != nil {
			s.logger.Error("contratos programados falharam", "empresa", e.ID, "error", err)
			continue
		}
		total += r.PurchaseOrders + r.Payables
		for _, f := range r.Failures {
			s.logger.Error("contrato programado não processado", "empresa", e.ID, "detalhe", f)
		}
		if r.PurchaseOrders+r.Payables+r.Renewals+r.Adjustments > 0 {
			s.logger.Info("contratos programados processados", "empresa", e.ID, "pedidos", r.PurchaseOrders,
				"titulos", r.Payables, "renovacoes", r.Renewals, "reajustes", r.Adjustments)
		}
	}
	return total
}
