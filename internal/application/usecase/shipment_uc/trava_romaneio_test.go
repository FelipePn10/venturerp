package shipment_uc

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/shipment/entity"
)

// repoTravado devolve, na trava, a situação gravada por quem chegou antes.
type repoTravado struct {
	*fakeShipmentRepo
	situacaoNoBanco entity.ShipmentStatus
}

func (r *repoTravado) TravarRomaneio(context.Context, int64) (entity.ShipmentStatus, error) {
	return r.situacaoNoBanco, nil
}

// QA-041: duas separações ao mesmo tempo liam OPEN e as duas reservavam.
// Sob a trava, a segunda vê SEPARATED e recebe conflito sem gravar nada.
func TestSeparacaoConcorrenteRecusaASegunda(t *testing.T) {
	fake := &fakeShipmentRepo{getByCodeResp: &entity.Shipment{ID: 1, Code: 1001, Status: entity.ShipmentStatusOpen,
		Items: []*entity.ShipmentItem{{ItemCode: 1, Quantity: decimal.NewFromInt(5)}}}}
	repo := &repoTravado{fakeShipmentRepo: fake, situacaoNoBanco: entity.ShipmentStatusSeparated}
	uc := &ShipmentUseCase{Repo: repo}
	if err := uc.Separate(context.Background(), 1001, uuid.New()); err == nil {
		t.Fatal("a segunda separação passou")
	}
	if fake.statusUpdated {
		t.Fatal("gravou a situação mesmo com o romaneio já separado")
	}
	repo.situacaoNoBanco = entity.ShipmentStatusOpen
	if err := uc.Separate(context.Background(), 1001, uuid.New()); err != nil {
		t.Fatalf("sem concorrência devia separar: %v", err)
	}
}

// QA-052: volume de outro romaneio, ou romaneio expedido, não se mexe.
func TestVolumeDeOutroRomaneioOuExpedido(t *testing.T) {
	repo := &fakeShipmentRepo{getByCodeResp: &entity.Shipment{ID: 1, Code: 1001, Status: entity.ShipmentStatusOpen,
		Volumes: []*entity.ShipmentVolume{{ID: 5}}}}
	uc := &ShipmentUseCase{Repo: repo}
	if err := uc.DeleteVolume(context.Background(), 1001, 99); err == nil {
		t.Fatal("apagou volume de outro romaneio")
	}
	repo.getByCodeResp.Status = entity.ShipmentStatusShipped
	if err := uc.DeleteVolume(context.Background(), 1001, 5); err == nil {
		t.Fatal("apagou volume de romaneio expedido")
	}
	if _, err := uc.AddVolume(context.Background(), AddVolumeInput{ShipmentCode: 1001}); err == nil {
		t.Fatal("incluiu volume em romaneio expedido")
	}
	repo.getByCodeResp.Status = entity.ShipmentStatusSeparated
	if _, err := uc.AddItem(context.Background(), AddShipmentItemInput{ShipmentCode: 1001, ItemCode: 1, Quantity: decimal.NewFromInt(1)}); err == nil {
		t.Fatal("incluiu item em romaneio já separado (ficaria sem reserva)")
	}
}
