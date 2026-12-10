//go:build integration

package fiscal_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/google/uuid"

	appsecurity "github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	fiscalrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

func strptr(s string) *string { return &s }

// Round-trips a fiscal exit with ICMS-ST values through the hand-written SQL,
// confirming the new ST columns (migration 000147) persist and read back.
func TestIntegration_FiscalExit_STPersistence(t *testing.T) {
	pool := testutil.Pool(t)
	repo := fiscalrepo.NewFiscalRepositoryPG(pool)
	var enterpriseID int64
	enterpriseCode := int64(1_700_000_000 + testutil.UniqueCode()%100_000_000)
	if err := pool.QueryRow(context.Background(), `INSERT INTO enterprise(code,name) VALUES($1,'Fiscal Exit Integration') RETURNING id`, enterpriseCode).Scan(&enterpriseID); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), contextkey.UserKey, &appsecurity.AuthUser{EnterpriseID: enterpriseID})
	t.Cleanup(func() { testutil.Exec(t, pool, "DELETE FROM enterprise WHERE id=$1", enterpriseID) })
	user := uuid.New()
	if _, err := pool.Exec(context.Background(), `INSERT INTO users(id,name,email,password) VALUES($1,'Fiscal Integration',$2,'x')`, user, user.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, pool, "DELETE FROM notification_outbox WHERE originator_user_id=$1", user)
		testutil.Exec(t, pool, "DELETE FROM users WHERE id=$1", user)
	})

	exit := &entity.FiscalExit{
		NumeroNF:         testutil.UniqueCode(),
		Serie:            "TST",
		DataEmissao:      time.Now(),
		Cfop:             "5401",
		NaturezaOperacao: "Venda com ST",
		ValorProdutos:    decimal.NewFromFloat(1000),
		ValorIPI:         decimal.NewFromFloat(50),
		ValorICMS:        decimal.NewFromFloat(120),
		BaseICMSST:       decimal.NewFromFloat(1470),
		ValorICMSST:      decimal.NewFromFloat(56.40),
		ValorTotal:       decimal.NewFromFloat(1106.40),
		Status:           entity.ExitStatusDraft,
		CreatedBy:        user,
	}
	created, err := repo.CreateExit(ctx, exit)
	if err != nil {
		t.Fatalf("CreateExit: %v", err)
	}
	defer func() {
		testutil.Exec(t, pool, "DELETE FROM fiscal_exit_items WHERE fiscal_exit_id=$1", created.ID)
		testutil.Exec(t, pool, "DELETE FROM fiscal_exits WHERE id=$1", created.ID)
	}()

	item := &entity.FiscalExitItem{
		FiscalExitID: created.ID,
		Sequence:     1,
		Cfop:         "5401",
		Quantity:     decimal.NewFromFloat(1),
		UnitPrice:    decimal.NewFromFloat(1000),
		TotalPrice:   decimal.NewFromFloat(1000),
		BaseICMS:     decimal.NewFromFloat(1000),
		AliqICMS:     decimal.NewFromFloat(0.12),
		ValorICMS:    decimal.NewFromFloat(120),
		BaseICMSST:   decimal.NewFromFloat(1470),
		AliqICMSST:   decimal.NewFromFloat(0.12),
		ValorICMSST:  decimal.NewFromFloat(56.40),
		MVA:          decimal.NewFromFloat(0.40),
		CstICMS:      strptr("10"),
	}
	if _, err := repo.CreateExitItem(ctx, item); err != nil {
		t.Fatalf("CreateExitItem: %v", err)
	}

	// Header round-trip.
	got, err := repo.GetExitByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetExitByID: %v", err)
	}
	if !got.BaseICMSST.Equal(decimal.NewFromFloat(1470)) || !got.ValorICMSST.Equal(decimal.RequireFromString("56.40")) {
		t.Errorf("exit ST header = base %v valor %v, want 1470/56.40", got.BaseICMSST, got.ValorICMSST)
	}

	// Item round-trip.
	items, err := repo.GetExitItems(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetExitItems: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	it := items[0]
	if !it.ValorICMSST.Equal(decimal.RequireFromString("56.40")) || !it.BaseICMSST.Equal(decimal.NewFromFloat(1470)) || !it.AliqICMSST.Equal(decimal.NewFromFloat(0.12)) || !it.MVA.Equal(decimal.RequireFromString("0.40")) {
		t.Errorf("item ST = base %v aliq %v valor %v mva %v, want 1470/0.12/56.40/0.40",
			it.BaseICMSST, it.AliqICMSST, it.ValorICMSST, it.MVA)
	}
	if it.CstICMS == nil || *it.CstICMS != "10" {
		t.Errorf("item CST = %v, want 10", it.CstICMS)
	}
}

// Covers CT-e creation with emission_data (JSONB) and the SEFAZ authorization
// persistence (migration 000149): focus_ref / protocolo / chave / status.
func TestIntegration_CTe_AuthorizationPersistence(t *testing.T) {
	pool := testutil.Pool(t)
	repo := fiscalrepo.NewFiscalRepositoryPG(pool)
	// O CT-e é da empresa da sessão (migração 380); sem empresa é recusado.
	if _, err := repo.CreateCTe(context.Background(), &entity.FiscalCTe{}); err == nil {
		t.Fatal("CT-e sem empresa na sessão deveria ser recusado")
	}
	ctx := testutil.TenantContext(t, pool)

	emission := `{"natureza_operacao":"Prestação de serviço de transporte","tipo_cte":0,"modal":"01"}`
	cte := &entity.FiscalCTe{
		NumeroCTe:           testutil.UniqueCode(),
		CreatedBy:           uuid.New(),
		Serie:               "1",
		DataEmissao:         time.Now(),
		DataEntrada:         time.Now(),
		CnpjEmitente:        "11222333000181",
		RazaoSocialEmitente: "Transportadora Teste",
		Cfop:                "1352",
		ValorFrete:          decimal.NewFromFloat(500),
		ValorTotal:          decimal.NewFromFloat(500),
		ValorICMS:           decimal.NewFromFloat(60),
		BaseICMS:            decimal.NewFromFloat(500),
		AliqICMS:            decimal.NewFromFloat(0.12),
		TipoRateio:          "VALOR",
		Status:              "PENDENTE",
		EmissionData:        &emission,
		IsActive:            true,
	}
	created, err := repo.CreateCTe(ctx, cte)
	if err != nil {
		t.Fatalf("CreateCTe: %v", err)
	}
	defer testutil.Exec(t, pool, "DELETE FROM fiscal_cte WHERE id=$1", created.ID)
	if _, err := repo.GetCTeByID(context.WithValue(context.Background(), contextkey.UserKey, &appsecurity.AuthUser{ID: uuid.NewString(), Role: "ADMIN", EnterpriseID: 999999999, EnterpriseCode: 999999999}), created.ID); err == nil {
		t.Fatal("outra empresa leu o CT-e")
	}

	got, err := repo.GetCTeByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetCTeByID: %v", err)
	}
	if got.EmissionData == nil || !strings.Contains(*got.EmissionData, "transporte") {
		t.Errorf("emission_data not persisted: %v", got.EmissionData)
	}
	if got.FocusRef != nil {
		t.Errorf("focus_ref should be nil before authorization, got %v", got.FocusRef)
	}
	if got.Status != "PENDENTE" {
		t.Errorf("status = %s, want PENDENTE", got.Status)
	}

	upd, err := repo.UpdateCTeAuthorization(ctx, created.ID, "CHAVE-CTE-001", "PROTO-001", "ref-cte-001")
	if err != nil {
		t.Fatalf("UpdateCTeAuthorization: %v", err)
	}
	if upd.Status != "AUTORIZADO" {
		t.Errorf("status = %s, want AUTORIZADO", upd.Status)
	}
	if upd.ChaveAcesso == nil || *upd.ChaveAcesso != "CHAVE-CTE-001" {
		t.Errorf("chave = %v, want CHAVE-CTE-001", upd.ChaveAcesso)
	}
	if upd.Protocolo == nil || *upd.Protocolo != "PROTO-001" {
		t.Errorf("protocolo = %v, want PROTO-001", upd.Protocolo)
	}
	if upd.FocusRef == nil || *upd.FocusRef != "ref-cte-001" {
		t.Errorf("focus_ref = %v, want ref-cte-001", upd.FocusRef)
	}

	// IBS/CBS gravado antes da transmissão: só pela empresa do CT-e.
	outra := context.WithValue(context.Background(), contextkey.UserKey, &appsecurity.AuthUser{ID: uuid.NewString(), Role: "ADMIN", EnterpriseID: 999999999, EnterpriseCode: 999999999})
	if err := repo.(*fiscalrepo.FiscalRepositoryPG).GravarIBSCBSDoCTe(outra, created.ID, decimal.NewFromInt(9), decimal.NewFromInt(99)); err == nil {
		t.Fatal("outra empresa gravou IBS/CBS no CT-e")
	}
	if err := repo.(*fiscalrepo.FiscalRepositoryPG).GravarIBSCBSDoCTe(ctx, created.ID, decimal.RequireFromString("0.88"), decimal.RequireFromString("91.52")); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetCTeByID(ctx, created.ID); err != nil || got.ValorIBS.String() != "0.88" || got.ValorCBS.String() != "91.52" {
		t.Fatalf("IBS/CBS do CT-e: %+v %v", got, err)
	}
}
