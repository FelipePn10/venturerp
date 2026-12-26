//go:build integration

package supplier_test

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func sp(s string) *string { return &s }

// A empresa B não lista, não altera nem inativa a conta bancária do
// fornecedor da A pelo id; e só uma conta é a padrão.
func TestIntegration_SupplierBank_TwoEnterprises(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	uc := supplier_uc.NewSupplierUseCase(supplierrepo.New(sqlc.New(pool), pool))
	f, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste))
	if err != nil {
		t.Fatal(err)
	}
	c1, err := uc.AddBankAccount(a.Ctx, request.SupplierBankAccountDTO{SupplierCode: f.Code,
		BankCode: sp("001"), Agency: sp("1234"), Account: sp("5678"), AccountType: sp("CORRENTE"), IsDefault: true})
	if err != nil {
		t.Fatalf("conta da A: %v", err)
	}
	c2, err := uc.AddBankAccount(a.Ctx, request.SupplierBankAccountDTO{SupplierCode: f.Code,
		PixKeyType: sp("CNPJ"), PixKey: sp("52.454.668/0001-02"), IsDefault: true})
	if err != nil {
		t.Fatalf("PIX da A: %v", err)
	}
	contas, err := uc.ListBankAccounts(a.Ctx, f.Code)
	if err != nil || len(contas) != 2 {
		t.Fatalf("A lista %d contas (%v), quer 2", len(contas), err)
	}
	for _, c := range contas {
		if c.ID == c1.ID && c.IsDefault {
			t.Fatal("marcar o PIX como padrão não desmarcou a conta anterior")
		}
		if c.ID == c2.ID && (!c.IsDefault || c.PixKey == nil || *c.PixKey != cnpjTeste) {
			t.Fatalf("PIX gravado errado: %+v", c)
		}
	}

	// Empresa B, mesmo código de fornecedor e o id da conta da A.
	if l, err := uc.ListBankAccounts(b.Ctx, f.Code); err == nil && len(l) > 0 {
		t.Fatalf("B listou %d contas do fornecedor da A", len(l))
	}
	if _, err := uc.UpdateBankAccount(b.Ctx, request.SupplierBankAccountDTO{ID: c1.ID, SupplierCode: f.Code,
		BankCode: sp("341"), Agency: sp("1"), Account: sp("2")}); err == nil {
		t.Fatal("B alterou a conta da A pelo id")
	}
	if err := uc.DeactivateBankAccount(b.Ctx, c1.ID); err == nil {
		t.Fatal("B inativou a conta da A pelo id")
	}
	var banco string
	if err := pool.QueryRow(bg, `SELECT bank_code FROM supplier_bank_accounts WHERE id=$1 AND is_active`, c1.ID).Scan(&banco); err != nil || banco != "001" {
		t.Fatalf("conta da A mudou: banco %q (%v)", banco, err)
	}

	// Padrão para a remessa: a conta padrão ativa.
	padrao, err := supplierrepo.New(sqlc.New(pool), pool).GetDefaultBankAccount(a.Ctx, f.Code)
	if err != nil || padrao == nil || padrao.ID != c2.ID {
		t.Fatalf("conta padrão = %+v (%v), quer o PIX", padrao, err)
	}

	// Promover a conta antiga a principal pela alteração desmarca o PIX.
	if _, err := uc.UpdateBankAccount(a.Ctx, request.SupplierBankAccountDTO{ID: c1.ID, SupplierCode: f.Code,
		BankCode: sp("001"), Agency: sp("1234"), Account: sp("5678"), AccountType: sp("CORRENTE"), IsDefault: true}); err != nil {
		t.Fatalf("promover a conta a principal: %v", err)
	}
	padrao, err = supplierrepo.New(sqlc.New(pool), pool).GetDefaultBankAccount(a.Ctx, f.Code)
	if err != nil || padrao == nil || padrao.ID != c1.ID {
		t.Fatalf("depois de promover, conta padrão = %+v (%v), quer a conta 001", padrao, err)
	}
}

// Regime, forma de pagamento padrão e escopo do bloqueio são gravados e lidos.
func TestIntegration_Supplier_CamposNovos(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	uc := supplier_uc.NewSupplierUseCase(supplierrepo.New(sqlc.New(pool), pool))
	dto := novoFornecedorDTO(cnpjTeste)
	dto.TaxRegime = "SIMPLES"
	dto.DefaultPaymentMethod = "PIX"
	f, err := uc.CreateSupplier(a.Ctx, dto)
	if err != nil {
		t.Fatal(err)
	}
	got, err := uc.GetSupplier(a.Ctx, f.Code)
	if err != nil || got.TaxRegime != "SIMPLES" || got.DefaultPaymentMethod != "PIX" || got.BlockScope != "TUDO" {
		t.Fatalf("lido: regime %q forma %q escopo %q (%v)", got.TaxRegime, got.DefaultPaymentMethod, got.BlockScope, err)
	}
	ie := "1234567890"
	upd := request.UpdateSupplierDTO{Code: f.Code, Name: "X", PersonType: "JURIDICA", DocumentType: "CNPJ",
		DocumentNumber: cnpjTeste, StateRegistration: &ie, TaxRegime: "NORMAL", DefaultPaymentMethod: "BOLETO"}
	if _, err := uc.UpdateSupplier(a.Ctx, upd); err != nil {
		t.Fatal(err)
	}
	upd.TaxRegime = "LUCRO_REAL"
	if _, err := uc.UpdateSupplier(a.Ctx, upd); err == nil {
		t.Fatal("regime inexistente foi aceito")
	}
	repo := supplierrepo.New(sqlc.New(pool), pool).(*supplierrepo.SupplierRepositorySQLC)
	if forma, err := repo.FormaDePagamentoPadrao(a.Ctx, f.Code); err != nil || forma != "BOLETO" {
		t.Fatalf("forma padrão na A = %q (%v)", forma, err)
	}
	if forma, err := repo.FormaDePagamentoPadrao(b.Ctx, f.Code); err != nil || forma != "" {
		t.Fatalf("B leu a forma padrão do fornecedor da A: %q (%v)", forma, err)
	}
	if err := uc.BlockSupplier(a.Ctx, request.BlockSupplierDTO{Code: f.Code, Reason: "certidão vencida", Scope: "PAGAMENTO"}); err != nil {
		t.Fatal(err)
	}
	got, _ = uc.GetSupplier(a.Ctx, f.Code)
	if !got.Blocked || got.BlockScope != "PAGAMENTO" || got.TaxRegime != "NORMAL" || got.DefaultPaymentMethod != "BOLETO" {
		t.Fatalf("depois do bloqueio: %+v", got)
	}
	if err := uc.UnblockSupplier(a.Ctx, f.Code); err != nil {
		t.Fatal(err)
	}
	got, _ = uc.GetSupplier(a.Ctx, f.Code)
	if got.Blocked || got.BlockScope != "TUDO" {
		t.Fatalf("desbloqueio não voltou o escopo ao padrão: %+v", got)
	}
}
