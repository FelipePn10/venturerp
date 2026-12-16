//go:build integration

package supplier_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

const cnpjTeste = "52454668000102"

func novoFornecedorDTO(doc string) request.CreateSupplierDTO {
	ie := "1234567890"
	return request.CreateSupplierDTO{
		Name: "Fornecedor CNPJ", PersonType: "JURIDICA", DocumentType: "CNPJ",
		DocumentNumber: doc, StateRegistration: &ie,
	}
}

// Com ou sem máscara é o mesmo CNPJ: a segunda tentativa é recusada, a busca
// sem máscara acha o cadastro feito com máscara, e a outra empresa pode ter o
// seu próprio cadastro desse CNPJ.
func TestIntegration_Supplier_DocumentoComMascaraEhOMesmo(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := supplierrepo.New(sqlc.New(pool), pool)
	uc := supplier_uc.NewSupplierUseCase(repo)

	primeiro, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO("52.454.668/0001-02"))
	if err != nil {
		t.Fatalf("cadastro com máscara: %v", err)
	}
	if _, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste)); err == nil || !strings.Contains(err.Error(), "já existe um fornecedor") {
		t.Fatalf("o mesmo CNPJ sem máscara foi aceito de novo na mesma empresa: %v", err)
	}
	achado, err := repo.GetSupplierByDocument(a.Ctx, cnpjTeste)
	if err != nil || achado == nil || achado.Code != primeiro.Code {
		t.Fatalf("busca sem máscara não achou o cadastro feito com máscara: %+v %v", achado, err)
	}
	// Na ordem inversa (sem máscara antes), a recusa também é a do cadastro,
	// com o código do existente — não um erro cru do banco.
	if _, err := uc.CreateSupplier(b.Ctx, novoFornecedorDTO(cnpjTeste)); err != nil {
		t.Fatalf("a empresa B não conseguiu cadastrar o mesmo CNPJ: %v", err)
	}
	if _, err := uc.CreateSupplier(b.Ctx, novoFornecedorDTO("52.454.668/0001-02")); err == nil || !strings.Contains(err.Error(), "já existe um fornecedor") {
		t.Fatalf("o CNPJ com máscara foi aceito sobre o cadastro sem máscara: %v", err)
	}
	// Cadastro antigo gravado com máscara (antes da normalização) também é achado.
	if _, err := pool.Exec(bg, `UPDATE suppliers SET document_number='52.454.668/0001-02' WHERE code=$1`, primeiro.Code); err != nil {
		t.Fatal(err)
	}
	if achado, err := repo.GetSupplierByDocument(a.Ctx, cnpjTeste); err != nil || achado == nil || achado.Code != primeiro.Code {
		t.Fatalf("cadastro legado com máscara não foi achado pelo CNPJ sem máscara: %+v %v", achado, err)
	}
}

// O banco também recusa dois cadastros ativos do mesmo CNPJ na mesma empresa,
// mesmo gravados direto e com máscaras diferentes.
func TestIntegration_Supplier_IndiceUnicoDoDocumento(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	ins := `INSERT INTO suppliers(code,name,document_type,document_number,enterprise_id,created_by) VALUES ($1,'F','CNPJ',$2,$3,$4)`
	if _, err := pool.Exec(bg, ins, testutil.UniqueCode(), "52.454.668/0001-02", a.ID, ator); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(bg, ins, testutil.UniqueCode(), cnpjTeste, a.ID, ator)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23505" {
		t.Fatalf("segundo cadastro ativo do mesmo CNPJ não foi recusado pelo banco: %v", err)
	}
	// Inativo não conta.
	if _, err := pool.Exec(bg, `INSERT INTO suppliers(code,name,document_type,document_number,enterprise_id,created_by,is_active) VALUES ($1,'F','CNPJ',$2,$3,$4,FALSE)`,
		testutil.UniqueCode(), cnpjTeste, a.ID, ator); err != nil {
		t.Fatalf("cadastro inativo do mesmo CNPJ foi recusado: %v", err)
	}
}

// Alterar o documento para o CNPJ de outro fornecedor ativo da empresa é
// recusado com o código do outro; o documento alterado é gravado sem máscara.
func TestIntegration_Supplier_AlterarDocumentoParaOutroExistente(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := supplierrepo.New(sqlc.New(pool), pool)
	uc := supplier_uc.NewSupplierUseCase(repo)
	if _, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste)); err != nil {
		t.Fatal(err)
	}
	outro, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO("11.222.333/0001-81"))
	if err != nil {
		t.Fatal(err)
	}
	ie := "1234567890"
	upd := request.UpdateSupplierDTO{Code: outro.Code, Name: "Outro", PersonType: "JURIDICA", DocumentType: "CNPJ",
		DocumentNumber: "52.454.668/0001-02", StateRegistration: &ie}
	if _, err := uc.UpdateSupplier(a.Ctx, upd); err == nil || !strings.Contains(err.Error(), "já existe um fornecedor") {
		t.Fatalf("alteração para o CNPJ de outro fornecedor foi aceita: %v", err)
	}
	upd.DocumentNumber = "11.222.333/0001-81"
	if _, err := uc.UpdateSupplier(a.Ctx, upd); err != nil {
		t.Fatalf("alteração mantendo o próprio CNPJ foi recusada: %v", err)
	}
	var gravado string
	if err := pool.QueryRow(bg, `SELECT document_number FROM suppliers WHERE code=$1`, outro.Code).Scan(&gravado); err != nil || gravado != "11222333000181" {
		t.Fatalf("documento gravado %q (%v), quer só dígitos", gravado, err)
	}
}

// Dois cadastros ao mesmo tempo passam pela conferência do caso de uso; o
// índice único segura o segundo — e o erro tem de ser o do cadastro (conflito),
// não o cru do banco.
func TestIntegration_Supplier_DuplicadoSimultaneoViraConflito(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := supplierrepo.New(sqlc.New(pool), pool)
	uc := supplier_uc.NewSupplierUseCase(repo)
	primeiro, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste))
	if err != nil {
		t.Fatal(err)
	}
	segundo, err := repo.GetSupplierByCode(a.Ctx, primeiro.Code)
	if err != nil {
		t.Fatal(err)
	}
	segundo.ID, segundo.Code = 0, testutil.UniqueCode()
	_, err = repo.CreateSupplier(a.Ctx, segundo)
	var conflito *domainerr.ConflictError
	if !errors.As(err, &conflito) || !strings.Contains(err.Error(), "já existe um fornecedor") {
		t.Fatalf("duplicado simultâneo: %v (%T), quer conflito do cadastro", err, err)
	}
	// Documento que não existe: nil sem erro (não "não encontrado" disfarçado de falha).
	if f, err := repo.GetSupplierByDocument(a.Ctx, "11444777000161"); err != nil || f != nil {
		t.Fatalf("documento sem cadastro: %+v %v, quer nil, nil", f, err)
	}
}
