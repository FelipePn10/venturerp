package item_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/domain/items/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/items/governanca"
)

type repoQueGrava struct {
	updateRepo
	gravado *entity.Item
}

func (r *repoQueGrava) UpdateFolders(_ context.Context, item *entity.Item) (*entity.Item, error) {
	r.gravado = item
	return item, nil
}

func renomear(t *testing.T, nomeAtual string, uso usoFixo, corpo request.UpdateItemDTO) (*repoQueGrava, error) {
	t.Helper()
	repo := &repoQueGrava{updateRepo: updateRepo{item: itemParaRenomear(nomeAtual, "")}}
	uc := NewUpdateItemUseCase(repo, updateAuth{})
	uc.Uso = uso
	_, err := uc.Execute(context.Background(), 1, corpo)
	return repo, err
}

func texto(s string) *string { return &s }

func TestTrocaDeNomeComTravas(t *testing.T) {
	emUso := usoFixo{uso: governanca.Uso{Saldo: "12", EstruturasPai: []string{"MESA-1"}}}

	t.Run("outro produto em uso: bloqueia e não grava", func(t *testing.T) {
		repo, err := renomear(t, "Parafuso sextavado M8", emUso, request.UpdateItemDTO{Name: texto("Porca M8"), Motivo: texto("reaproveitar")})
		if err == nil || !strings.Contains(err.Error(), "outro produto") {
			t.Fatalf("deveria bloquear: %v", err)
		}
		if repo.gravado != nil {
			t.Fatal("a troca bloqueada foi gravada")
		}
	})
	t.Run("nome de outro item ativo: bloqueia", func(t *testing.T) {
		_, err := renomear(t, "Porca M8", usoFixo{uso: governanca.Uso{Saldo: "0"}, mesmoNome: "PRC-9"}, request.UpdateItemDTO{Name: texto("Porca M8 zincada")})
		if err == nil || !strings.Contains(err.Error(), "PRC-9") {
			t.Fatalf("deveria bloquear pelo homônimo: %v", err)
		}
	})
	t.Run("nota em andamento: bloqueia", func(t *testing.T) {
		_, err := renomear(t, "Porca M8", usoFixo{uso: governanca.Uso{Saldo: "0", NotasEmAndamento: 1}}, request.UpdateItemDTO{Name: texto("Porca M8 zincada")})
		if err == nil || !strings.Contains(err.Error(), "nota") {
			t.Fatalf("deveria bloquear pela nota: %v", err)
		}
	})
	t.Run("correção em uso sem motivo: recusa", func(t *testing.T) {
		repo, err := renomear(t, "Parafuzo sextavado M8", emUso, request.UpdateItemDTO{Name: texto("Parafuso sextavado M8")})
		if err == nil || !strings.Contains(err.Error(), "motivo") {
			t.Fatalf("deveria exigir o motivo: %v", err)
		}
		if repo.gravado != nil {
			t.Fatal("gravou sem motivo")
		}
	})
	t.Run("correção em uso com motivo: grava e leva o motivo", func(t *testing.T) {
		repo, err := renomear(t, "Parafuzo sextavado M8", emUso, request.UpdateItemDTO{Name: texto("Parafuso sextavado M8"), Motivo: texto("  grafia errada  ")})
		if err != nil {
			t.Fatal(err)
		}
		if repo.gravado == nil || repo.gravado.Name != "Parafuso sextavado M8" || repo.gravado.MotivoDaAlteracao != "grafia errada" {
			t.Fatalf("gravado: %+v", repo.gravado)
		}
	})
	t.Run("item sem uso: troca livre sem motivo", func(t *testing.T) {
		if _, err := renomear(t, "Parafuso M8", usoFixo{uso: governanca.Uso{Saldo: "0"}}, request.UpdateItemDTO{Name: texto("Porca M10")}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("sem conferência de uso a troca de nome é recusada", func(t *testing.T) {
		repo := &repoQueGrava{updateRepo: updateRepo{item: itemParaRenomear("X", "")}}
		_, err := NewUpdateItemUseCase(repo, updateAuth{}).Execute(context.Background(), 1, request.UpdateItemDTO{Name: texto("Y")})
		if err == nil || repo.gravado != nil {
			t.Fatalf("sem conferência a troca não pode passar: %v", err)
		}
	})
	t.Run("alteração sem trocar o nome não pede motivo", func(t *testing.T) {
		if _, err := renomear(t, "Parafuso M8", emUso, request.UpdateItemDTO{Name: texto(" Parafuso M8 ")}); err != nil {
			t.Fatal(err)
		}
	})
}
