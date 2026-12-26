//go:build integration

package procurement_uc_test

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	procurementRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Os parâmetros de compras são da empresa de quem pergunta: a empresa B não lê
// os da A, nem pedindo pelo código dela (o código vinha da consulta e, sem ele,
// caía na empresa 1). É o parâmetro que decide se a nota exige conferência.
func TestParametrosDeComprasSaoDaEmpresa(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM procurement_parameters WHERE enterprise_code=$1`, e.Code)
		}
	})
	uc := &procurement_uc.UseCase{Repo: procurementRepo.New(pool), Auth: &auth.AuthService{}}
	if _, err := uc.UpsertParameter(a.Ctx, request.UpsertProcurementParameterDTO{Domain: "NF_ENTRY", Key: "EXIGE_CONFERENCIA_ANTES_DA_NOTA", Value: "true", ValueType: "BOOL"}); err != nil {
		t.Fatal(err)
	}
	tem := func(ctx context.Context, empresa int64) bool {
		ps, err := uc.ListParameters(ctx, empresa, "NF_ENTRY")
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if p.Key == "EXIGE_CONFERENCIA_ANTES_DA_NOTA" {
				return true
			}
		}
		return false
	}
	if !tem(a.Ctx, 0) {
		t.Fatal("a empresa A não leu o próprio parâmetro")
	}
	if tem(b.Ctx, 0) || tem(b.Ctx, a.Code) {
		t.Fatal("a empresa B leu o parâmetro da A")
	}
}

// A regra "quem lança o título à mão não o aprova" (VFIN0200) é ligada pelo
// mesmo cadastro de parâmetros, no grupo do contas a pagar.
func TestParametroDaAprovacaoDoTituloSeGrava(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM procurement_parameters WHERE enterprise_code=$1`, e.Code)
		}
	})
	uc := &procurement_uc.UseCase{Repo: procurementRepo.New(pool), Auth: &auth.AuthService{}}
	if _, err := uc.UpsertParameter(a.Ctx, request.UpsertProcurementParameterDTO{Domain: "PAYABLE", Key: "APROVADOR_DIFERENTE_DO_LANCADOR", Value: "true", ValueType: "BOOL"}); err != nil {
		t.Fatal(err)
	}
	ps, err := uc.ListParameters(a.Ctx, 0, "PAYABLE")
	if err != nil || len(ps) != 1 || ps[0].Value != "true" {
		t.Fatalf("parâmetro do contas a pagar: %v %+v", err, ps)
	}
}
