//go:build integration

package quality_test

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/lote_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/quality_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/quality/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	amostragempg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/amostragem"
	lotepg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/lote"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/quality"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-091: o registro que falha depois de abrir o lote (medição de
// característica de outro plano) não deixa lote ABERTO órfão na fila.
func TestRegistroDeQualidadeQueFalhaNaoDeixaLoteAberto(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	actor := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		pool.Exec(base, `DELETE FROM quality_inspection_lots WHERE enterprise_id=$1`, a.ID)
		pool.Exec(base, `DELETE FROM inspection_plan_characteristics WHERE plan_id IN (SELECT id FROM inspection_plans WHERE item_code IN (SELECT code FROM items WHERE enterprise_id=$1))`, a.ID)
		pool.Exec(base, `DELETE FROM inspection_plans WHERE item_code IN (SELECT code FROM items WHERE enterprise_id=$1)`, a.ID)
		pool.Exec(base, `DELETE FROM items WHERE enterprise_id=$1`, a.ID)
	})
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, actor)
	repo := quality.New(sqlc.New(pool))
	plano, err := repo.CreatePlan(a.Ctx, &entity.InspectionPlan{ItemCode: item, PointType: entity.PointShipping, Description: "Final", SampleSize: decimal.NewFromInt(1), CreatedBy: actor})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddCharacteristic(a.Ctx, &entity.InspectionCharacteristic{PlanID: plano.ID, Name: "Diâmetro"}); err != nil {
		t.Fatal(err)
	}
	uc := quality_uc.New(repo)
	uc.Lotes = &lote_uc.UseCase{Repo: lotepg.New(pool), Fontes: lotepg.NewFontes(pool), Amostragem: amostragempg.New(pool), Auth: &auth.AuthService{}}
	_, err = uc.CreateRecord(a.Ctx, request.CreateQualityRecordDTO{PlanID: plano.ID, ItemCode: item, InspectedQty: decimal.NewFromInt(5), Result: "PENDENTE",
		Measurements: []request.AddMeasurementDTO{{CharacteristicID: 999_999_999, MeasuredValue: decimal.NewFromInt(1), IsConformant: true}}})
	if err == nil {
		t.Fatal("aceitou característica de outro plano")
	}
	var abertos int
	if err := pool.QueryRow(base, `SELECT count(*) FROM quality_inspection_lots WHERE enterprise_id=$1 AND item_code=$2 AND status<>'CANCELADO'`, a.ID, item).Scan(&abertos); err != nil {
		t.Fatal(err)
	}
	if abertos != 0 {
		t.Fatalf("%d lote(s) órfão(s) depois do registro que falhou", abertos)
	}
}
