//go:build integration

package shipment_test

import (
	"context"
	"testing"

	shiprepo "github.com/FelipePn10/panossoerp/internal/domain/shipment/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/shipment"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Motorista da casa: a carga guarda o funcionário e copia o nome do cadastro;
// funcionário de outra empresa é recusado.
func TestIntegration_Carga_MotoristaFuncionarioDaEmpresa(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	repo := shipment.NewShipmentRepositoryPG(pool)
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, "DELETE FROM shipment_loads WHERE enterprise_id = ANY($1)", []int64{a.ID, b.ID})
		testutil.Exec(t, pool, "DELETE FROM employee_assignment_history WHERE enterprise_id = ANY($1)", []int64{a.ID, b.ID})
		testutil.Exec(t, pool, "DELETE FROM employees WHERE enterprise_id = ANY($1)", []int64{a.ID, b.ID})
	})
	motorista := func(empresa int64, nome string) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO employees(code,name,created_by,enterprise_id) VALUES($1,$2,$3,$4) RETURNING id`,
			testutil.UniqueCode(), nome, actor, empresa).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	daA, daB := motorista(a.ID, "JOAO MOTORISTA"), motorista(b.ID, "PEDRO DE B")

	texto := "digitado"
	carga, err := repo.CreateLoad(a.Ctx, shiprepo.CreateLoadInput{DriverEmployeeID: &daA, DriverName: &texto, CreatedBy: actor})
	if err != nil {
		t.Fatal(err)
	}
	if carga.DriverEmployeeID == nil || *carga.DriverEmployeeID != daA || carga.DriverName == nil || *carga.DriverName != "JOAO MOTORISTA" {
		t.Fatalf("motorista da casa não gravado: %+v %v", carga.DriverEmployeeID, carga.DriverName)
	}
	terceiro := "TERCEIRO DA TRANSPORTADORA"
	carga, err = repo.CreateLoad(a.Ctx, shiprepo.CreateLoadInput{DriverName: &terceiro, CreatedBy: actor})
	if err != nil || carga.DriverName == nil || *carga.DriverName != terceiro || carga.DriverEmployeeID != nil {
		t.Fatalf("motorista terceiro: %v %+v", err, carga)
	}
	if _, err := repo.CreateLoad(a.Ctx, shiprepo.CreateLoadInput{DriverEmployeeID: &daB, CreatedBy: actor}); err == nil {
		t.Fatal("carga da empresa A aceitou motorista da empresa B")
	}
	_ = b
}
