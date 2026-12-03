package production_order_uc

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/production_order/repository"
)

type inicioRepo struct {
	repository.ProductionOrderRepository
	modo      string
	pend      entity.PendenciasDoInicio
	iniciada  bool
	conferida bool
}

func (*inicioRepo) GetByCode(_ context.Context, id int64) (*entity.ProductionOrder, error) {
	return &entity.ProductionOrder{ID: id, Status: entity.StatusOpen}, nil
}
func (*inicioRepo) HasProductionOperations(context.Context, int64) (bool, error) { return true, nil }
func (r *inicioRepo) ModoConferenciaInicio(context.Context) (string, error)      { return r.modo, nil }
func (r *inicioRepo) PendenciasDoInicio(context.Context, int64) (entity.PendenciasDoInicio, error) {
	r.conferida = true
	return r.pend, nil
}
func (r *inicioRepo) Start(_ context.Context, id int64, _ time.Time) (*entity.ProductionOrder, error) {
	r.iniciada = true
	return &entity.ProductionOrder{ID: id, Status: entity.StatusInProgress}, nil
}

// O parâmetro 52 decide: BLOQUEAR recusa com a OF filha aberta, AVISAR inicia e
// devolve o aviso, NAO nem confere.
func TestInicioDaOFConfereOsComponentes(t *testing.T) {
	pend := entity.PendenciasDoInicio{Filhas: []entity.OrdemFilhaPendente{{
		PlannedOrderCode: 7, ProductionOrderID: 31, OrderNumber: 1201, ItemCode: 99, BusinessCode: "BU-120/50",
		Planejada: dq(20), Produzida: dq(5),
	}}}
	for _, c := range []struct {
		modo                 string
		recusa, inicia, avis bool
	}{
		{entity.ConferenciaInicioBloquear, true, false, false},
		{entity.ConferenciaInicioAvisar, false, true, true},
		{entity.ConferenciaInicioNao, false, true, false},
	} {
		repo := &inicioRepo{modo: c.modo, pend: pend}
		uc := &StartProductionOrderUseCase{Repo: repo, Auth: scannerAuth{}}
		order, err := uc.Execute(context.Background(), request.StartProductionOrderDTO{ID: 5})
		if (err != nil) != c.recusa {
			t.Fatalf("%s: erro = %v, recusa esperada = %v", c.modo, err, c.recusa)
		}
		if c.recusa && !strings.Contains(err.Error(), "OF 31") {
			t.Fatalf("%s: a recusa não diz qual OF filha falta: %v", c.modo, err)
		}
		if repo.iniciada != c.inicia {
			t.Fatalf("%s: iniciada = %v, esperado %v", c.modo, repo.iniciada, c.inicia)
		}
		if c.modo == entity.ConferenciaInicioNao && repo.conferida {
			t.Fatal("NAO não deveria conferir as pendências")
		}
		if order != nil && (len(order.AvisosDoInicio) > 0) != c.avis {
			t.Fatalf("%s: avisos = %v", c.modo, order.AvisosDoInicio)
		}
	}
}

// A peça reservada para a OF conta como dela; o comprometido das OFs da frente
// sai só do livre.
func TestDisponivelSomaAReservaDaOF(t *testing.T) {
	l := entity.MaterialAvailabilityLine{Required: dq(20), Issued: dq(2), FreeStock: dq(3), CommittedEarlier: dq(5), ReservedForOrder: dq(12)}
	if got := l.Disponivel(); !got.Equal(dq(12)) {
		t.Fatalf("disponível = %s, esperado 12 (livre 3 − 5 da frente = 0, + 12 reservados)", got)
	}
	if got := l.Falta(); !got.Equal(dq(6)) {
		t.Fatalf("falta = %s, esperado 6 (18 a baixar − 12)", got)
	}
	if entity.ModoConferenciaDoParametro(" bloquear ") != entity.ConferenciaInicioBloquear ||
		entity.ModoConferenciaDoParametro("talvez") != entity.ConferenciaInicioAvisar {
		t.Fatal("leitura do parâmetro 52 errada")
	}
}

type inicioRepetidoRepo struct{ inicioRepo }

func (*inicioRepetidoRepo) HasProductionOperations(context.Context, int64) (bool, error) {
	return false, nil // OF sem etapas: a situação tem de vir antes dessa recusa
}
func (*inicioRepetidoRepo) GetByCode(_ context.Context, id int64) (*entity.ProductionOrder, error) {
	return &entity.ProductionOrder{ID: id, OrderNumber: 1201, Status: entity.StatusInProgress}, nil
}

// Iniciar de novo a OF em andamento diz que ela já foi iniciada, não 404.
func TestIniciarOFJaIniciadaExplicaASituacao(t *testing.T) {
	uc := &StartProductionOrderUseCase{Repo: &inicioRepetidoRepo{inicioRepo{modo: entity.ConferenciaInicioBloquear}}, Auth: scannerAuth{}}
	_, err := uc.Execute(context.Background(), request.StartProductionOrderDTO{ID: 5})
	var conflito *domainerr.ConflictError
	if !errors.As(err, &conflito) || !strings.Contains(err.Error(), "OF 1201 já está em andamento") {
		t.Fatalf("erro = %v, esperado conflito dizendo que a OF 1201 já está em andamento", err)
	}
	if uc.Repo.(*inicioRepetidoRepo).iniciada {
		t.Fatal("não deveria tentar iniciar")
	}
}

type docsDaLiberacao struct {
	recusa    error
	congelada bool
}

func (d *docsDaLiberacao) ConferirLiberacao(context.Context, int64) error { return d.recusa }
func (d *docsDaLiberacao) Congelar(context.Context, int64) error {
	d.congelada = true
	return nil
}

// Documento sem revisão vigente (exigida) recusa o início sem tocar na OF;
// com tudo em ordem, congela antes de iniciar.
func TestInicioDaOFConfereECongelaOsDocumentos(t *testing.T) {
	repo := &inicioRepo{modo: entity.ConferenciaInicioNao}
	docs := &docsDaLiberacao{recusa: domainerr.NewValidation("sem revisão vigente em DES-1")}
	uc := &StartProductionOrderUseCase{Repo: repo, Auth: scannerAuth{}, Documentos: docs}
	if _, err := uc.Execute(context.Background(), request.StartProductionOrderDTO{ID: 5}); err == nil || !strings.Contains(err.Error(), "DES-1") {
		t.Fatalf("erro = %v", err)
	}
	if repo.iniciada || docs.congelada {
		t.Fatal("OF iniciada ou documentos congelados apesar da recusa")
	}
	docs.recusa = nil
	if _, err := uc.Execute(context.Background(), request.StartProductionOrderDTO{ID: 5}); err != nil {
		t.Fatal(err)
	}
	if !repo.iniciada || !docs.congelada {
		t.Fatalf("iniciada=%v congelada=%v", repo.iniciada, docs.congelada)
	}
}
