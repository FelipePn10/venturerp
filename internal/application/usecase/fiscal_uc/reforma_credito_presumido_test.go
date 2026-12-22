package fiscal_uc

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
)

type creditoPresumidoFake struct {
	reformaFake
	pedido [2]int
}

func (f *creditoPresumidoFake) CreditoPresumidoResiduos(_ context.Context, ano, mes int) ([]reforma.LinhaCreditoPresumido, error) {
	f.pedido = [2]int{ano, mes}
	d := decimal.RequireFromString
	return []reforma.LinhaCreditoPresumido{
		{Origem: "PROPRIA", Data: time.Date(ano, time.Month(mes), 3, 0, 0, 0, 0, time.UTC), Valor: d("1000"), PercCBS: d("7"), CreditoCBS: d("70")},
		{Origem: "RECEBIDA", Data: time.Date(ano, time.Month(mes), 4, 0, 0, 0, 0, time.UTC), Valor: d("200"), PercCBS: d("7"), CreditoCBS: d("14")},
	}, nil
}

func TestCreditoPresumidoResiduosTotalizaACompetencia(t *testing.T) {
	repo := &creditoPresumidoFake{}
	uc := &ReformaTributariaUseCase{Repo: repo, Auth: authReforma{}}
	out, err := uc.CreditoPresumidoResiduos(context.Background(), "3/2027")
	if err != nil {
		t.Fatal(err)
	}
	if repo.pedido != [2]int{2027, 3} || out.Competencia != "03/2027" || out.TotalCBS != "84.00" || out.TotalIBS != "0.00" || len(out.Linhas) != 2 {
		t.Fatalf("resposta: %+v (pedido %v)", out, repo.pedido)
	}
	for _, c := range []string{"", "13/2027", "2027-03", "abc"} {
		if _, err := uc.CreditoPresumidoResiduos(context.Background(), c); err == nil {
			t.Fatalf("competência %q devia ser recusada", c)
		}
	}
}
