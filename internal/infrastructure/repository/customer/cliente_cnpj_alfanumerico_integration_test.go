//go:build integration

package customer_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/domain/customer/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	customerpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/customer"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Cliente com CNPJ alfanumérico (IN RFB 2.229/2024) gravado com máscara é achado
// pelo documento sem máscara, em minúscula — e só na empresa dele.
func TestIntegration_ClientePorCNPJAlfanumerico(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(t.Context(), `DELETE FROM customers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := customerpg.New(sqlc.New(pool), pool)
	code, err := repo.NextCustomerCode(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateCustomer(a.Ctx, &entity.Customer{Code: code, Name: "CLIENTE NOVO", DocumentType: "CNPJ",
		DocumentNumber: "12.ABC.345/01DE-35", IsActive: true, CreatedBy: uuid.UUID(ator)}); err != nil {
		t.Fatal(err)
	}
	c, err := repo.GetCustomerByDocument(a.Ctx, "12abc34501de35")
	if err != nil || c.Code != code {
		t.Fatalf("cliente com CNPJ alfanumérico não achado: %v %+v", err, c)
	}
	if _, err := repo.GetCustomerByDocument(b.Ctx, "12ABC34501DE35"); err == nil {
		t.Fatal("empresa B achou o cliente da A")
	}
	// Um CNPJ que só difere nas letras não é o mesmo cliente.
	if _, err := repo.GetCustomerByDocument(a.Ctx, "12XYZ34501DE35"); err == nil {
		t.Fatal("documento diferente achou o cliente")
	}
}
