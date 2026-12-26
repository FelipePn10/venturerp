//go:build integration

package supplier_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Toda alteração do cadastro — inclusive a troca da conta de pagamento, o
// vetor clássico de fraude — fica no histórico, com o autor; o histórico não
// se altera e a empresa B não o lê.
func TestIntegration_SupplierHistory(t *testing.T) {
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
	ie := "1234567890"
	if _, err := uc.UpdateSupplier(a.Ctx, request.UpdateSupplierDTO{Code: f.Code, Name: "Aço Novo Ltda", PersonType: "JURIDICA",
		DocumentType: "CNPJ", DocumentNumber: cnpjTeste, StateRegistration: &ie, TaxRegime: "SIMPLES"}); err != nil {
		t.Fatal(err)
	}
	if err := uc.BlockSupplier(a.Ctx, request.BlockSupplierDTO{Code: f.Code, Reason: "certidão vencida", Scope: "PAGAMENTO"}); err != nil {
		t.Fatal(err)
	}
	conta, err := uc.AddBankAccount(a.Ctx, request.SupplierBankAccountDTO{SupplierCode: f.Code,
		PixKeyType: sp("EMAIL"), PixKey: sp("financeiro@aco.com.br"), IsDefault: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.UpdateBankAccount(a.Ctx, request.SupplierBankAccountDTO{ID: conta.ID, SupplierCode: f.Code,
		PixKeyType: sp("EMAIL"), PixKey: sp("golpe@outro.com"), IsDefault: true}); err != nil {
		t.Fatal(err)
	}

	hist, err := uc.History(a.Ctx, f.Code, 200)
	if err != nil {
		t.Fatal(err)
	}
	eventos := map[string]int{}
	campos := map[string]bool{}
	for _, h := range hist {
		eventos[h.Evento]++
		if h.Campo != nil {
			campos[*h.Campo] = true
		}
		if h.Por == nil {
			t.Errorf("evento %s %v sem autor", h.Evento, h.Campo)
		}
	}
	if eventos["CRIACAO"] != 1 || eventos["BLOQUEIO"] != 1 {
		t.Fatalf("eventos %v: quer 1 criação e 1 bloqueio", eventos)
	}
	for _, c := range []string{"name", "tax_regime", "conta_bancaria:" + itoa(conta.ID)} {
		if !campos[c] {
			t.Errorf("sem alteração do campo %s no histórico (campos: %v)", c, campos)
		}
	}
	for _, ignorado := range []string{"updated_at", "document_digits"} {
		if campos[ignorado] {
			t.Errorf("campo de sistema %s entrou no histórico", ignorado)
		}
	}
	for _, h := range hist {
		if h.Evento == "BLOQUEIO" && (h.Motivo == nil || *h.Motivo != "certidão vencida") {
			t.Errorf("bloqueio sem o motivo: %+v", h)
		}
	}
	if hist[0].Evento == "CRIACAO" {
		t.Error("histórico não vem do mais recente para o mais antigo")
	}

	if _, err := pool.Exec(bg, `UPDATE supplier_history SET motivo = 'x' WHERE supplier_code = $1`, f.Code); err == nil {
		t.Fatal("o histórico foi alterado")
	}
	if l, err := uc.History(b.Ctx, f.Code, 200); err != nil || len(l) != 0 {
		t.Fatalf("B leu %d eventos do histórico da A (%v)", len(l), err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// A consulta à Receita grava situação, data e regime só no fornecedor da
// empresa do contexto, e fica no histórico com o motivo.
func TestIntegration_Supplier_GravarConsultaReceita(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := supplierrepo.New(sqlc.New(pool), pool)
	f, err := supplier_uc.NewSupplierUseCase(repo).CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.GravarConsultaReceita(b.Ctx, f.Code, "BAIXADA", "NORMAL"); err == nil {
		t.Fatal("B gravou a consulta no fornecedor da A")
	}
	if err := repo.GravarConsultaReceita(a.Ctx, f.Code, "ATIVA", "MEI"); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetSupplierByCode(a.Ctx, f.Code)
	if err != nil || got.RegistrationStatus == nil || *got.RegistrationStatus != "ATIVA" || got.RegistrationCheckedAt == nil ||
		got.TaxRegime != "MEI" || !got.IsMEI {
		t.Fatalf("gravado: %+v (%v)", got, err)
	}
	var motivo string
	if err := pool.QueryRow(bg, `SELECT motivo FROM supplier_history WHERE enterprise_id = $1 AND supplier_code = $2
		AND campo = 'registration_status'`, a.ID, f.Code).Scan(&motivo); err != nil || motivo != "consulta à Receita" {
		t.Fatalf("histórico da consulta: %q (%v)", motivo, err)
	}
}

// Fornecedor excluído e outro cadastrado depois com o mesmo código: o
// histórico do novo começa no cadastro dele, sem as alterações do anterior.
func TestIntegration_SupplierHistory_CodigoReaproveitado(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := supplierrepo.New(sqlc.New(pool), pool)
	uc := supplier_uc.NewSupplierUseCase(repo)
	f, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste))
	if err != nil {
		t.Fatal(err)
	}
	if err := uc.BlockSupplier(a.Ctx, request.BlockSupplierDTO{Code: f.Code, Reason: "golpe", Scope: "TUDO"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteSupplier(a.Ctx, f.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(bg, `INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id)
		VALUES($1,'Outro','CNPJ','11444777000161',$2,$3)`, f.Code, ator, a.ID); err != nil {
		t.Fatal(err)
	}
	h, err := repo.ListHistory(a.Ctx, f.Code, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range h {
		if e.Evento != "CRIACAO" {
			t.Fatalf("o fornecedor novo herdou o histórico do excluído: %+v", e)
		}
	}
	if len(h) != 1 {
		t.Fatalf("histórico do novo: %d linhas, quer só a criação", len(h))
	}
}
