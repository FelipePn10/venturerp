//go:build integration

package item

import (
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/items/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/items/valueobject"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Planejador e comprador novos do item têm de estar ativos e ser da empresa.
func TestResponsavelDesligadoNaoEntraNoItem(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	ator := testutil.Actor(t, pool)
	cod := 1_693_000_000 + testutil.UniqueCode()%10_000_000
	testutil.Exec(t, pool, `INSERT INTO employees(code,name,created_by,enterprise_id,situation) VALUES($1,'PCP ativo',$3,$2,'ACTIVE'),($1+1,'PCP desligado',$3,$2,'INACTIVE')`, cod, a.ID, ator)
	r := &RepositoryItemSQLC{q: sqlc.New(pool), pool: pool}
	ativo, desligado := cod, cod+1
	item := func(empresa int64, planejador, comprador *int64) *entity.Item {
		it := &entity.Item{EnterpriseID: empresa, BusinessCode: valueobject.BusinessCode("ITEM-SEM-CADASTRO")}
		it.Planning.PlannerEmployeeCode, it.Planning.BuyerEmployeeCode = planejador, comprador
		return it
	}
	if err := r.conferirGTINeResponsaveis(a.Ctx, item(a.ID, &ativo, &ativo)); err != nil {
		t.Fatalf("ativos recusados: %v", err)
	}
	if err := r.conferirGTINeResponsaveis(a.Ctx, item(a.ID, &desligado, nil)); err == nil || !strings.Contains(err.Error(), "planejador") || !strings.Contains(err.Error(), "desligado") {
		t.Fatalf("planejador desligado aceito: %v", err)
	}
	if err := r.conferirGTINeResponsaveis(a.Ctx, item(a.ID, nil, &desligado)); err == nil || !strings.Contains(err.Error(), "comprador") || !strings.Contains(err.Error(), "desligado") {
		t.Fatalf("comprador desligado aceito: %v", err)
	}
	if err := r.conferirGTINeResponsaveis(b.Ctx, item(b.ID, &ativo, nil)); err == nil || !strings.Contains(err.Error(), "não é funcionário desta empresa") {
		t.Fatalf("a empresa B usou o funcionário da A: %v", err)
	}
}
