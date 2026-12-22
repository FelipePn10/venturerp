//go:build integration

package enterprise_test

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/enterprise/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/enterprise"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	"github.com/shopspring/decimal"
)

// A configuração fiscal criada pela identificação da empresa (VEMP0100) nasce
// SEM diferimento de ICMS. O padrão da coluna (38,46%, o do Paraná) fazia toda
// venda interna entre contribuintes sair com CST 51 sem ninguém ter escolhido —
// e sem cBenef a SEFAZ/PR rejeita (930). Quem já configurou o diferimento não
// perde o valor quando a identificação é regravada. Duas empresas: a B não
// recebe nada da A.
func TestIdentificacaoNovaNasceSemDiferimento(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	limpar := func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM fiscal_configs WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	}
	a, b := testutil.DuasEmpresas(t, pool, limpar)
	repo := enterprise.NewRepositoryEnterpriseSQLC(sqlc.New(pool)).ComPool(pool)
	actor := testutil.Actor(t, pool)
	dados := func(razao string) *entity.DadosFiscais {
		return &entity.DadosFiscais{CNPJ: "11222333000181", RazaoSocial: razao, RegimeTributario: "3", UF: "PR",
			Municipio: "Curitiba", CodigoMunicipio: "4106902", CEP: "81450000", Logradouro: "Rua A", Numero: "1", Bairro: "CIC"}
	}
	diferimento := func(empresa int64) (decimal.Decimal, int) {
		var d decimal.Decimal
		var n int
		_ = pool.QueryRow(bg, `SELECT COALESCE(max(icms_diferimento_percentual),0), count(*) FROM fiscal_configs WHERE enterprise_id=$1`, empresa).Scan(&d, &n)
		return d, n
	}

	if err := repo.AtualizarIdentificacao(a.Ctx, dados("EMPRESA A"), actor); err != nil {
		t.Fatal(err)
	}
	if d, n := diferimento(a.ID); n != 1 || !d.IsZero() {
		t.Fatalf("configuração nova com diferimento %s (linhas %d): devia nascer zerado", d, n)
	}
	if _, n := diferimento(b.ID); n != 0 {
		t.Fatal("a identificação da A criou configuração na B")
	}

	// A empresa configura o diferimento do PR; regravar a identificação mantém.
	testutil.Exec(t, pool, `UPDATE fiscal_configs SET icms_diferimento_percentual=0.3846 WHERE enterprise_id=$1`, a.ID)
	if err := repo.AtualizarIdentificacao(a.Ctx, dados("EMPRESA A LTDA"), actor); err != nil {
		t.Fatal(err)
	}
	if d, _ := diferimento(a.ID); !d.Equal(decimal.RequireFromString("0.3846")) {
		t.Fatalf("regravar a identificação apagou o diferimento escolhido: %s", d)
	}
}
