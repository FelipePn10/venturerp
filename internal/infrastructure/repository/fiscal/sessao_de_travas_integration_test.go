//go:build integration

package fiscal_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-042: faturar uma carga com 4 romaneios e 2 pedidos num pool de 2
// conexões. Antes cada trava segurava uma conexão e a requisição esperava por
// si mesma até o tempo esgotar.
func TestTravasDaCargaNumaConexaoSo(t *testing.T) {
	testutil.Pool(t) // pula sem TEST_DATABASE_URL
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	base, _ := empresaFiscal(t)
	ctx, cancel := context.WithTimeout(base, 5*time.Second)
	defer cancel()
	type travas interface {
		SessaoDeTravas(context.Context) (context.Context, func(), error)
		TravarRomaneio(context.Context, int64) (func(), error)
		TravarPedido(context.Context, int64) (func(), error)
	}
	r := fiscalpg.NewFiscalRepositoryPG(pool).(travas)

	ctxTrava, fim, err := r.SessaoDeTravas(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, rom := range []int64{901, 902, 903, 904} {
		if _, err := r.TravarRomaneio(ctxTrava, rom); err != nil {
			t.Fatalf("romaneio %d: %v", rom, err)
		}
	}
	for _, ped := range []int64{801, 802} {
		if _, err := r.TravarPedido(ctxTrava, ped); err != nil {
			t.Fatalf("pedido %d: %v", ped, err)
		}
	}
	// Com as 6 travas seguras ainda sobra conexão para o resto do faturamento.
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("pool esgotado pelas travas: %v", err)
	}
	// Outro usuário não fatura o mesmo romaneio enquanto isso.
	if _, err := r.TravarRomaneio(ctx, 902); err == nil {
		t.Fatal("o mesmo romaneio travado duas vezes ao mesmo tempo")
	}
	fim()
	solta, err := r.TravarRomaneio(ctx, 902)
	if err != nil {
		t.Fatalf("fim da sessão não soltou as travas: %v", err)
	}
	solta()
}
