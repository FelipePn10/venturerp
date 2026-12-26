//go:build integration

package procurement_uc_test

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	procurementRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// "Percentual fixo combinado" é uma opção da VCON0200 que não é índice do
// Banco Central: a chave estrangeira para economic_indices recusava o FIXO e
// a programação nunca gravava. O índice que não existe continua recusado, e a
// empresa B não grava termos no contrato da A.
func TestReajusteFixoGravaNaProgramacao(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM supplier_contracts WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	forn := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F REAJUSTE FIXO','12345678000195',$2,$3)`, forn, uid, a.ID)
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, forn)

	authSvc := &auth.AuthService{}
	proc := &procurement_uc.UseCase{Repo: procurementRepo.New(pool), Auth: authSvc}
	cp := &procurement_uc.ContratoProgramadoUseCase{Repo: procurementRepo.NewContratoProgramado(pool), Auth: authSvc}
	c, err := proc.CreateSupplierContract(a.Ctx, request.CreateSupplierContractDTO{SupplierCode: forn, ContractNumber: "CT-FIXO", Status: "DRAFT",
		ValidFrom: "2026-01-01", Items: []request.SupplierContractItemInputDTO{{ItemCode: item, ContractedQty: decimal.NewFromInt(100), UnitPrice: decimal.NewFromInt(10)}}})
	if err != nil {
		t.Fatal(err)
	}
	pct := decimal.RequireFromString("3.5")
	fixo := request.SupplierContractTermsDTO{ContractKind: "MATERIAL", AdjustmentIndex: "FIXO", AdjustmentFixedPct: &pct, AdjustmentEveryMonths: 12}
	if _, err := cp.SalvarTermos(b.Ctx, c.ID, fixo); err == nil {
		t.Fatal("a empresa B gravou termos no contrato da A")
	}
	if _, err := cp.SalvarTermos(a.Ctx, c.ID, fixo); err != nil {
		t.Fatalf("reajuste por percentual fixo não grava: %v", err)
	}
	lido, err := cp.Termos(a.Ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if lido.AdjustmentIndex != "FIXO" || lido.AdjustmentFixedPct == nil || !lido.AdjustmentFixedPct.Equal(pct) {
		t.Fatalf("termos lidos: índice %q percentual %v", lido.AdjustmentIndex, lido.AdjustmentFixedPct)
	}
	inventado := request.SupplierContractTermsDTO{ContractKind: "MATERIAL", AdjustmentIndex: "XYZQ", AdjustmentEveryMonths: 12}
	if _, err := cp.SalvarTermos(a.Ctx, c.ID, inventado); err == nil || !strings.Contains(err.Error(), "não existe") {
		t.Fatalf("índice que não existe passou: %v", err)
	}
}
