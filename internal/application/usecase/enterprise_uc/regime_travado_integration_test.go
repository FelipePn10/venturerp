//go:build integration

package enterprise_uc_test

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/enterprise_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/fiscal_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	mapper "github.com/FelipePn10/panossoerp/internal/infrastructure/mapper/enterprise"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/enterprise"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

// O regime tributário é livre na implantação e trava no primeiro movimento
// (migração 548): nem a VEMP0100 nem a rota antiga da VFIS0100 trocam; o
// movimento de uma empresa não trava a outra; a troca do suporte fica registrada.
func TestRegimeTravaNoPrimeiroMovimento(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	repo := enterprise.NewRepositoryEnterpriseSQLC(sqlc.New(pool)).ComPool(pool)
	az := &auth.AuthService{}
	ident := &enterprise_uc.IdentificacaoUseCase{Repo: repo, Auth: az}
	cfgUC := &fiscal_uc.UpdateFiscalConfigUseCase{Repo: fiscal.NewFiscalRepositoryPG(pool), Auth: az}

	nova := func(cnpj string) (context.Context, int64) {
		code := int(1_700_000_000 + testutil.UniqueCode()%100_000_000)
		t.Cleanup(func() {
			for _, q := range []string{`DELETE FROM payroll_provisions WHERE enterprise_id IN (SELECT id FROM enterprise WHERE code=$1)`,
				`DELETE FROM fiscal_regime_changes WHERE enterprise_id IN (SELECT id FROM enterprise WHERE code=$1)`,
				`DELETE FROM fiscal_configs WHERE enterprise_id IN (SELECT id FROM enterprise WHERE code=$1)`,
				`DELETE FROM user_enterprises WHERE enterprise_id IN (SELECT id FROM enterprise WHERE code=$1)`,
				`DELETE FROM enterprise WHERE code=$1`} {
				_, _ = pool.Exec(bg, q, code)
			}
		})
		e, err := mapper.ToEnterpriseEntity(request.CreateEnterpriseDTO{Code: code, CreatedBy: actor, CNPJ: cnpj,
			RazaoSocial: "REGIME TESTE LTDA", RegimeTributario: "3", UF: "PR", CodigoMunicipio: "4106902"})
		if err != nil {
			t.Fatal(err)
		}
		criada, err := repo.Create(bg, e)
		if err != nil {
			t.Fatal(err)
		}
		return context.WithValue(bg, contextkey.UserKey, &security.AuthUser{ID: actor.String(), Role: "ADMIN",
			EnterpriseID: int64(criada.ID), EnterpriseCode: int64(code)}), int64(criada.ID)
	}
	ctxA, a := nova("11222333000181")
	ctxB, b := nova("11444777000161")
	ident1 := func(regime string) request.IdentificacaoEmpresaDTO {
		return request.IdentificacaoEmpresaDTO{CNPJ: "11222333000181", RazaoSocial: "REGIME TESTE LTDA", RegimeTributario: regime, UF: "PR", CodigoMunicipio: "4106902"}
	}

	// Implantação: sem movimento, troca livre (e registrada).
	out, err := ident.Atualizar(ctxA, ident1("1"))
	if err != nil || out.RegimeTributario != "1" || out.RegimeTravado {
		t.Fatalf("sem movimento o regime é livre: %v %+v", err, out)
	}

	// Primeiro movimento da A: a provisão de férias e 13º.
	testutil.Exec(t, pool, `INSERT INTO payroll_provisions (enterprise_id, competence, regime, charges_pct, created_by) VALUES ($1, DATE '2026-11-01', 'SIMPLES', 0, $2)`, a, actor)
	if out, _ = ident.Obter(ctxA); !out.RegimeTravado {
		t.Fatal("com movimento a tela tem de saber que o regime está travado")
	}
	if _, err := ident.Atualizar(ctxA, ident1("3")); err == nil || !strings.Contains(err.Error(), "não pode ser alterado") {
		t.Fatalf("VEMP0100 trocou o regime com movimento: %v", err)
	}
	full := request.UpdateFiscalConfigDTO{CnpjEmpresa: "11222333000181", RazaoSocial: "REGIME TESTE LTDA", RegimeTributario: "2", UFEmpresa: "PR",
		CodigoMunicipio: "4106902", IcmsInternoAliquota: decimal.NewFromFloat(0.195), FocusNfeAmbiente: "homologacao",
		VencimentoIcmsDia: 10, VencimentoIPIDia: 15, VencimentoPisCofinsDia: 25}
	if _, err := cfgUC.Execute(ctxA, full); err == nil || !strings.Contains(err.Error(), "não pode ser alterado") {
		t.Fatalf("a rota antiga da VFIS0100 trocou o regime com movimento: %v", err)
	}
	// O resto da identificação continua editável com o mesmo regime.
	mesmo := ident1("1")
	mesmo.Bairro = "Centro"
	if out, err = ident.Atualizar(ctxA, mesmo); err != nil || out.Bairro != "Centro" || out.RegimeTributario != "1" {
		t.Fatalf("com o mesmo regime a identificação grava: %v %+v", err, out)
	}

	// O movimento da A não trava a B.
	if out, err = ident.Atualizar(ctxB, request.IdentificacaoEmpresaDTO{CNPJ: "11444777000161", RazaoSocial: "REGIME TESTE LTDA",
		RegimeTributario: "2", UF: "PR", CodigoMunicipio: "4106902"}); err != nil || out.RegimeTravado || out.RegimeTributario != "2" {
		t.Fatalf("a empresa B, sem movimento, ficou travada pela A: %v %+v", err, out)
	}

	// Suporte: troca autorizada na transação, registrada com o movimento.
	tx, err := pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = tx.Exec(bg, `SET LOCAL erp.troca_de_regime = 'autorizada'`)
	if _, err := tx.Exec(bg, `UPDATE fiscal_configs SET regime_tributario = '3' WHERE enterprise_id = $1`, a); err != nil {
		t.Fatalf("troca do suporte: %v", err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	var log string
	_ = pool.QueryRow(bg, `SELECT string_agg(old_regime||'>'||new_regime||':'||had_movement, ',' ORDER BY id) FROM fiscal_regime_changes WHERE enterprise_id = $1`, a).Scan(&log)
	if log != "REAL>SIMPLES:false,SIMPLES>REAL:true" {
		t.Fatalf("registro das trocas da A: %q", log)
	}
	_ = pool.QueryRow(bg, `SELECT count(*)::text FROM fiscal_regime_changes WHERE enterprise_id = $1`, b).Scan(&log)
	if log != "1" {
		t.Fatalf("registro das trocas da B: %q", log)
	}

	// Sem configuração fiscal, folha e tributos usam o mesmo padrão: Real.
	var padrao string
	_ = pool.QueryRow(bg, `SELECT erp_regime_da_empresa(-1)`).Scan(&padrao)
	if padrao != "REAL" {
		t.Fatalf("padrão do regime sem cadastro: %s", padrao)
	}
}
