//go:build integration

package supplier_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

// Dupla confirmação da conta bancária/PIX (VSUP0500): quem inclui ou altera a
// conta não a confirma; outra pessoa da empresa confirma; mudar banco,
// agência, conta, titular ou PIX volta a pedir confirmação; trocar só a
// principal não. A empresa B não confirma a conta da A.
func TestIntegration_ContaBancariaPedeConfirmacaoDeOutraPessoa(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	outro := uuid.New()
	testutil.Exec(t, pool, `INSERT INTO users(id,name,email,password) VALUES($1,'Conferente do financeiro',$2,'x')`, outro, outro.String()+"@teste.local")
	t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM users WHERE id=$1`, outro) })
	como := func(base context.Context, e testutil.Empresa, u uuid.UUID) context.Context {
		return context.WithValue(base, contextkey.UserKey, &security.AuthUser{ID: u.String(), Role: "ADMIN", EnterpriseID: e.ID, EnterpriseCode: e.Code})
	}
	conferenteA, conferenteB := como(a.Ctx, a, outro), como(b.Ctx, b, outro)

	uc := supplier_uc.NewSupplierUseCase(supplierrepo.New(sqlc.New(pool), pool))
	f, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste))
	if err != nil {
		t.Fatal(err)
	}
	dto := request.SupplierBankAccountDTO{SupplierCode: f.Code, BankCode: sp("001"), Agency: sp("1234"), Account: sp("5678"),
		AccountType: sp("CORRENTE"), IsDefault: true}
	c, err := uc.AddBankAccount(a.Ctx, dto)
	if err != nil {
		t.Fatal(err)
	}
	if !c.AwaitingConfirmation {
		t.Fatal("conta incluída já nasceu confirmada")
	}
	if _, err := uc.ConfirmBankAccount(a.Ctx, c.ID); err == nil || !strings.Contains(err.Error(), "outra pessoa") {
		t.Fatalf("quem incluiu confirmou a própria conta: %v", err)
	}
	if _, err := uc.ConfirmBankAccount(conferenteB, c.ID); err == nil {
		t.Fatal("a empresa B confirmou a conta da A")
	}
	ok, err := uc.ConfirmBankAccount(conferenteA, c.ID)
	if err != nil || ok.AwaitingConfirmation || ok.ConfirmedAt == nil {
		t.Fatalf("outra pessoa deveria confirmar: %+v %v", ok, err)
	}
	if _, err := uc.ConfirmBankAccount(conferenteA, c.ID); err == nil {
		t.Fatal("confirmou duas vezes a mesma conta")
	}

	// Trocar só a principal (mesmos dados) não pede nova confirmação.
	dto.ID = c.ID
	if s, err := uc.UpdateBankAccount(a.Ctx, dto); err != nil || s.AwaitingConfirmation {
		t.Fatalf("regravar os mesmos dados derrubou a confirmação: %+v %v", s, err)
	}
	// Mudar a conta volta a pedir confirmação — e agora o conferente que
	// alterou é quem não pode confirmar.
	dto.Account = sp("9999")
	s, err := uc.UpdateBankAccount(conferenteA, dto)
	if err != nil || !s.AwaitingConfirmation {
		t.Fatalf("alterar a conta não pediu nova confirmação: %+v %v", s, err)
	}
	if _, err := uc.ConfirmBankAccount(conferenteA, c.ID); err == nil {
		t.Fatal("quem alterou confirmou a própria alteração")
	}
	if _, err := uc.ConfirmBankAccount(a.Ctx, c.ID); err != nil {
		t.Fatalf("quem não alterou deveria confirmar: %v", err)
	}
	// Nem por fora do sistema: o banco recusa a confirmação de quem alterou.
	testutil.Exec(t, pool, `UPDATE supplier_bank_accounts SET agency='4321', alterada_por=$2 WHERE id=$1`, c.ID, outro)
	if _, err := pool.Exec(bg, `UPDATE supplier_bank_accounts SET confirmada_em=NOW(), confirmada_por=$2 WHERE id=$1`, c.ID, outro); err == nil {
		t.Fatal("o banco aceitou a confirmação de quem alterou")
	}
}

// A inclui a conta (com o número que quiser), B só corrige o titular e A
// confirma: "quem alterou por último" era B, e A confirmava sozinho o número
// que ele mesmo digitou. Quem mexeu na conta desde a última confirmação —
// qualquer um — não confirma.
func TestIntegration_QuemDigitouAContaNaoConfirmaDepoisDeOutroCorrigir(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	var usuarios []uuid.UUID
	for _, nome := range []string{"Corrige o titular", "Terceiro conferente"} {
		u := uuid.New()
		testutil.Exec(t, pool, `INSERT INTO users(id,name,email,password) VALUES($1,$2,$3,'x')`, u, nome, u.String()+"@teste.local")
		t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM users WHERE id=$1`, u) })
		usuarios = append(usuarios, u)
	}
	como := func(u uuid.UUID) context.Context {
		return context.WithValue(a.Ctx, contextkey.UserKey, &security.AuthUser{ID: u.String(), Role: "ADMIN", EnterpriseID: a.ID, EnterpriseCode: a.Code})
	}
	corrige, terceiro := como(usuarios[0]), como(usuarios[1])

	uc := supplier_uc.NewSupplierUseCase(supplierrepo.New(sqlc.New(pool), pool))
	f, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste))
	if err != nil {
		t.Fatal(err)
	}
	dto := request.SupplierBankAccountDTO{SupplierCode: f.Code, BankCode: sp("001"), Agency: sp("1234"), Account: sp("5678"),
		AccountType: sp("CORRENTE"), IsDefault: true}
	c, err := uc.AddBankAccount(a.Ctx, dto)
	if err != nil {
		t.Fatal(err)
	}
	dto.ID = c.ID
	dto.HolderName, dto.HolderDocument = sp("TITULAR CORRIGIDO"), sp(cnpjTeste)
	if _, err := uc.UpdateBankAccount(corrige, dto); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.ConfirmBankAccount(a.Ctx, c.ID); func() bool {
		var v *domainerr.ValidationError
		return !errors.As(err, &v) || !strings.Contains(v.Msg, "outra pessoa")
	}() {
		t.Fatalf("quem digitou a conta confirmou depois que outro corrigiu só o titular (ou o motivo não aparece): %v", err)
	}
	if _, err := uc.ConfirmBankAccount(corrige, c.ID); err == nil {
		t.Fatal("quem corrigiu o titular confirmou a própria correção")
	}
	if _, err := uc.ConfirmBankAccount(terceiro, c.ID); err != nil {
		t.Fatalf("quem não mexeu na conta deveria confirmar: %v", err)
	}
	// Confirmada, a próxima alteração recomeça a conta de quem mexeu: quem
	// digitou no começo pode conferir a mudança do outro.
	dto.Account = sp("7777")
	if _, err := uc.UpdateBankAccount(corrige, dto); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.ConfirmBankAccount(a.Ctx, c.ID); err != nil {
		t.Fatalf("depois da confirmação, quem incluiu antes deveria conferir a mudança nova: %v", err)
	}
}
