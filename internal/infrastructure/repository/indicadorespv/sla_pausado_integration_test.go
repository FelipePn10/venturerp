//go:build integration

package indicadorespv_test

import (
	"context"
	"testing"
	"time"

	dom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/indicadores"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/indicadorespv"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-056 (09/12/2026): o indicador não lia a pausa nem o risco do SLA, e
// chamado aguardando o cliente aparecia como vencido.
func TestIndicadorLeAPausaDoSLA(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		pool.Exec(bg, `DELETE FROM technical_assistance_calls WHERE enterprise_code = ANY($1)`, []int64{a.Code, b.Code})
	})
	agora := time.Now().UTC()
	testutil.Exec(t, pool, `INSERT INTO technical_assistance_calls(call_number,enterprise_code,customer_code,subject,created_by,opened_at,
		sla_solucao_ate,sla_resposta_ate,sla_pausado_desde,sla_horas_uteis,sla_horas_pausadas)
		VALUES(1,$1,$2,'QA',$3,$4,$5,$5,$6,TRUE,3)`, a.Code, testutil.UniqueCode(), ator,
		agora.Add(-72*time.Hour), agora.Add(-time.Hour), agora.Add(-48*time.Hour))
	cs, err := indicadorespv.New(pool).ChamadosComSLA(a.Ctx, dom.Periodo{De: agora.Add(-96 * time.Hour), Ate: agora.Add(time.Hour)})
	if err != nil || len(cs) != 1 {
		t.Fatalf("chamados=%d err=%v", len(cs), err)
	}
	c := cs[0]
	if c.PausadoDesde == nil || !c.HorasUteis || c.HorasPausadas.String() != "3" {
		t.Fatalf("pausa do SLA não lida: %+v", c)
	}
	c.Classificar(agora)
	if c.SituacaoSoluc == "VENCIDO" {
		t.Fatalf("chamado pausado antes do prazo saiu como vencido: %s", c.SituacaoSoluc)
	}
}
