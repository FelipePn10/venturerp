package procurement_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/entity"
	procrepo "github.com/FelipePn10/panossoerp/internal/domain/procurement/repository"
)

type authCompras struct{ ports.AuthService }

func (authCompras) CanUpdatePurchaseOrder(context.Context) bool { return true }

type registrosEmMemoria struct {
	procrepo.Repository
	r       *entity.Record
	gravado bool
}

func (m *registrosEmMemoria) GetRecord(context.Context, int64) (*entity.Record, error) {
	return m.r, nil
}
func (m *registrosEmMemoria) UpdateRecordStatus(_ context.Context, _ int64, s entity.RecordStatus) (*entity.Record, error) {
	m.gravado = true
	m.r.Status = s
	return m.r, nil
}

// A situação da inspeção de recebimento é a da decisão de uso do lote (VINS0300,
// com aprovar em Qualidade). Pela troca genérica de situação, quem tinha só
// incluir/alterar em Suprimentos marcava a inspeção como aprovada sem decisão.
func TestSituacaoDaInspecaoNaoMudaPelaTrocaGenerica(t *testing.T) {
	repo := &registrosEmMemoria{r: &entity.Record{ID: 9, RecordType: entity.RecordReceivingInspection, Status: entity.StatusOpen}}
	uc := &UseCase{Repo: repo, Auth: authCompras{}}
	_, err := uc.UpdateStatus(context.Background(), 9, request.UpdateProcurementRecordStatusDTO{Status: "APPROVED"})
	if err == nil || !strings.Contains(err.Error(), "decisão") {
		t.Fatalf("a inspeção mudou de situação por fora da decisão do lote: %v", err)
	}
	if repo.gravado {
		t.Fatal("a situação da inspeção foi gravada")
	}
	outro := &registrosEmMemoria{r: &entity.Record{ID: 3, RecordType: entity.RecordSupplierEDI, Status: entity.StatusOpen}}
	uc.Repo = outro
	if _, err := uc.UpdateStatus(context.Background(), 3, request.UpdateProcurementRecordStatusDTO{Status: "CLOSED"}); err != nil || !outro.gravado {
		t.Fatalf("os demais registros continuam mudando de situação: %v", err)
	}
}
