//go:build integration

package nfse_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/nfse/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/nfse"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// TestNFSeIsIsolatedByTenant: a NFS-e não tinha empresa — pelo id, uma
// empresa lia, autorizava e cancelava (com o próprio token Focus) a nota da
// outra.
func TestNFSeIsIsolatedByTenant(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(context.Background(), `DELETE FROM nfse WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := nfse.NewNFSeRepositoryPG(pool)
	nota, err := repo.Create(a.Ctx, &entity.NFSe{TipoRPS: 1, NaturezaOperacao: 1, DataEmissao: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC),
		Status: "RASCUNHO", ItemListaServico: "14.01", Discriminacao: "SERVICO", CodigoMunicipio: "4106902", ValorServicos: decimal.NewFromFloat(100)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetByID(b.Ctx, nota.ID); err == nil {
		t.Fatal("empresa B leu a NFS-e da A")
	}
	if l, err := repo.List(b.Ctx); err != nil || len(l) != 0 {
		t.Fatalf("empresa B listou %d NFS-e da A (%v)", len(l), err)
	}
	if _, err := repo.UpdateStatus(b.Ctx, nota.ID, "CANCELADA"); err == nil {
		t.Fatal("empresa B cancelou a NFS-e da A")
	}
	if _, err := repo.UpdateAuthorization(b.Ctx, nota.ID, "1", "X", "u", "ref"); err == nil {
		t.Fatal("empresa B gravou autorização na NFS-e da A")
	}
	if err := repo.SaveXML(a.Ctx, nota.ID, "<CompNfse>A</CompNfse>"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.XML(b.Ctx, nota.ID); err == nil {
		t.Fatal("empresa B leu o XML da NFS-e da A")
	}
	if err := repo.SaveXML(b.Ctx, nota.ID, "<CompNfse>B</CompNfse>"); err == nil {
		t.Fatal("empresa B gravou XML na NFS-e da A")
	}
	if x, err := repo.XML(a.Ctx, nota.ID); err != nil || x != "<CompNfse>A</CompNfse>" {
		t.Fatalf("XML da A: %q %v", x, err)
	}
	if err := repo.GravarIBSCBS(b.Ctx, nota.ID, decimal.NewFromInt(9), decimal.NewFromInt(99)); err == nil {
		t.Fatal("empresa B gravou IBS/CBS na NFS-e da A")
	}
	if err := repo.GravarIBSCBS(a.Ctx, nota.ID, decimal.RequireFromString("0.10"), decimal.RequireFromString("10.09")); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetByID(a.Ctx, nota.ID)
	if err != nil || got.Status != "RASCUNHO" {
		t.Fatalf("a NFS-e da A mudou: %+v %v", got, err)
	}
	if got.ValorIBS.String() != "0.1" || got.ValorCBS.String() != "10.09" {
		t.Fatalf("IBS/CBS da A: %s / %s", got.ValorIBS, got.ValorCBS)
	}
}

// TestReservaDaTransmissaoSoPassaUmaVez: a referência é gravada antes de
// chamar a Focus e só uma tentativa reserva; a outra empresa não reserva.
func TestReservaDaTransmissaoSoPassaUmaVez(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(context.Background(), `DELETE FROM nfse WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := nfse.NewNFSeRepositoryPG(pool)
	nota, err := repo.Create(a.Ctx, &entity.NFSe{TipoRPS: 1, NaturezaOperacao: 1, DataEmissao: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC),
		Status: "RASCUNHO", ItemListaServico: "14.01", Discriminacao: "SERVICO", CodigoMunicipio: "4106902", ValorServicos: decimal.NewFromFloat(100)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ReservarTransmissao(b.Ctx, nota.ID, "refB", nil); err == nil {
		t.Fatal("empresa B reservou a NFS-e da A")
	}
	n, err := repo.ReservarTransmissao(a.Ctx, nota.ID, "ref1", nil)
	if err != nil || n.Status != "PROCESSANDO" || n.FocusRef == nil || *n.FocusRef != "ref1" {
		t.Fatalf("primeira reserva: %+v %v", n, err)
	}
	if _, err := repo.ReservarTransmissao(a.Ctx, nota.ID, "ref2", nil); err == nil {
		t.Fatal("segunda reserva passou: a prefeitura receberia a nota duas vezes")
	}
	outra := "outra"
	if _, err := repo.ReservarTransmissao(a.Ctx, nota.ID, "ref2", &outra); err == nil {
		t.Fatal("reservou com referência anterior errada")
	}
	ref1 := "ref1"
	// QA-039: recém-reservada, a ref1 pode ainda não ter chegado à Focus — não troca.
	if _, err := repo.ReservarTransmissao(a.Ctx, nota.ID, "ref2", &ref1); err == nil {
		t.Fatal("trocou a referência recém-reservada (a Focus podia estar recebendo a ref1)")
	}
	if _, err := pool.Exec(context.Background(), `UPDATE nfse SET updated_at = NOW() - interval '3 minutes' WHERE id = $1`, nota.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.ReservarTransmissao(a.Ctx, nota.ID, "ref2", &ref1); err != nil || *n.FocusRef != "ref2" {
		t.Fatalf("a Focus não recebeu ref1: devia reservar ref2 (%v)", err)
	}
}
