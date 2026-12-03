//go:build integration

package of_documento_uc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/arquivo_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/documento_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/of_documento_uc"
	arqdom "github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	dom "github.com/FelipePn10/panossoerp/internal/domain/quality/documento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/armazenamento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	arquivorepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/arquivo"
	docpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/documento"
	ofdocpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/ofdocumento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

// VADM0300 — liberar espaço: só sai o conteúdo de revisão OBSOLETA que nenhuma
// OF usa. Vigente, rascunho e revisão congelada em OF ficam; o registro da
// revisão continua; o disco só é apagado quando ninguém mais usa o conteúdo.
func TestRemocaoDeConteudoObsoletoRespeitaAsTravas(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	revisor := uuid.New()
	testutil.Exec(t, pool, `INSERT INTO users(id,name,email,password) VALUES($1,'Revisor',$2,'x')`, revisor, revisor.String()+"@example.test")
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{
			`DELETE FROM production_orders WHERE enterprise_id = ANY($1)`,
			`DELETE FROM quality_documents WHERE enterprise_id = ANY($1)`,
			`DELETE FROM manufacturing_routes WHERE enterprise_id = ANY($1)`, `DELETE FROM operations WHERE enterprise_id = ANY($1)`,
			`DELETE FROM arquivo_envios WHERE enterprise_id = ANY($1)`,
			`DELETE FROM arquivos WHERE enterprise_id = ANY($1)`, `DELETE FROM items WHERE enterprise_id = ANY($1)`,
		} {
			if _, err := pool.Exec(bg, q, []int64{a.ID, b.ID}); err != nil {
				t.Logf("limpeza %s: %v", q, err)
			}
		}
		_, _ = pool.Exec(bg, `UPDATE users SET is_active=FALSE WHERE id = $1`, revisor)
	})
	fa := montar(t, a, ator)
	disco, err := armazenamento.NovoDisco(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	arquivos := &arquivo_uc.UseCase{Repo: arquivorepo.New(pool), Disco: disco, Auth: &auth.AuthService{}}
	docs := &documento_uc.UseCase{Repo: docpg.New(pool), Auth: &auth.AuthService{}, Arquivos: arquivos}
	of := &of_documento_uc.UseCase{Repo: ofdocpg.New(pool), Auth: &auth.AuthService{}, Arquivos: arquivos}
	ctxRev := context.WithValue(bg, contextkey.UserKey, &security.AuthUser{ID: revisor.String(), Role: "ADMIN", EnterpriseID: a.ID, EnterpriseCode: a.Code})
	aprovar := func(id int64, mudanca string, ids ...uuid.UUID) {
		t.Helper()
		if _, err := docs.GravarRascunho(a.Ctx, id, documento_uc.RascunhoDTO{DescricaoMudanca: mudanca, ArquivoIDs: ids}); err != nil {
			t.Fatal(err)
		}
		if _, err := docs.Aprovar(ctxRev, id); err != nil {
			t.Fatal(err)
		}
	}
	revisao := func(doc int64, n int) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(bg, `SELECT id FROM quality_document_revisions WHERE document_id=$1 AND revisao=$2`, doc, n).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	vinculo := func(rev int64, arq uuid.UUID) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(bg, `SELECT id FROM quality_document_revision_files WHERE revision_id=$1 AND arquivo_id=$2`, rev, arq).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	noDisco := func(arq uuid.UUID) bool {
		t.Helper()
		var sha string
		if err := pool.QueryRow(bg, `SELECT sha256 FROM arquivos WHERE id=$1`, arq).Scan(&sha); err != nil {
			t.Fatal(err)
		}
		r, _, err := disco.Abrir(bg, a.ID, sha)
		if err == nil {
			_ = r.Close()
		}
		return err == nil
	}

	// Desenho do item: rev 0 congelada na OF, depois rev 1 vigente (o STL passa
	// para a rev 1). Norma: rev 0 obsoleta fora de OF, rev 1 vigente que mantém
	// a tabela da rev 0.
	des, err := docs.Salvar(a.Ctx, 0, documento_uc.DocumentoDTO{Codigo: "DES-ESP", Titulo: "Eixo", Tipo: "DESENHO",
		Vinculos: []dom.Vinculo{{Alvo: "ITEM", ItemCode: p64(fa.item)}}})
	if err != nil {
		t.Fatal(err)
	}
	pdf0 := subir(t, arquivos, a.Ctx, "DES rev0.pdf", []byte("%PDF-1.7 desenho rev 0"))
	stl := subir(t, arquivos, a.Ctx, "eixo.stl", []byte("solid eixo\nendsolid eixo\n"))
	aprovar(des.ID, "emissão", pdf0, stl)
	if err := of.Congelar(a.Ctx, fa.ordem); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `UPDATE production_orders SET status='IN_PROGRESS' WHERE id=$1`, fa.ordem)
	pdf1 := subir(t, arquivos, a.Ctx, "DES rev1.pdf", []byte("%PDF-1.7 desenho rev 1"))
	aprovar(des.ID, "ECO 12", pdf1, stl)

	norma, err := docs.Salvar(a.Ctx, 0, documento_uc.DocumentoDTO{Codigo: "NR-ESP", Titulo: "Norma de solda", Tipo: "NORMA",
		Vinculos: []dom.Vinculo{{Alvo: "OPERACAO", OperationID: p64(fa.operacao)}}})
	if err != nil {
		t.Fatal(err)
	}
	velho := []byte("%PDF-1.7 norma antiga — " + strings.Repeat("x", 4000))
	normaV0 := subir(t, arquivos, a.Ctx, "NR rev0.pdf", velho)
	tabela := subir(t, arquivos, a.Ctx, "tabela.pdf", []byte("%PDF-1.7 tabela"))
	aprovar(norma.ID, "emissão", normaV0, tabela)
	normaV1 := subir(t, arquivos, a.Ctx, "NR rev1.pdf", []byte("%PDF-1.7 norma nova"))
	aprovar(norma.ID, "revisão 2026", normaV1, tabela)

	desR0, desR1, nrR0, nrR1 := revisao(des.ID, 0), revisao(des.ID, 1), revisao(norma.ID, 0), revisao(norma.ID, 1)
	vOF := vinculo(desR0, pdf0)          // obsoleta, mas congelada na OF
	vVigente := vinculo(desR1, pdf1)     // vigente
	vRemovivel := vinculo(nrR0, normaV0) // obsoleta fora de OF, conteúdo só dela
	vTabela := vinculo(nrR0, tabela)     // obsoleta fora de OF, conteúdo também na vigente

	// 1. O detalhamento: situação mais forte por conteúdo; só a norma antiga
	//    é removível (a tabela segue na vigente; o PDF 0 do desenho está na OF).
	uso, err := arquivos.Espaco(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	sit := map[string]arqdom.Fatia{}
	for _, f := range uso.PorSituacao {
		sit[f.Chave] = f
	}
	if sit["VIGENTE"].Arquivos != 4 || sit["OBSOLETA_EM_OF"].Arquivos != 1 || sit["OBSOLETA_REMOVIVEL"].Bytes != int64(len(velho)) {
		t.Fatalf("por situação: %+v", uso.PorSituacao)
	}
	if len(uso.Removiveis) != 1 || uso.Removiveis[0].VinculoID != vRemovivel || uso.RemoviveisBytes != int64(len(velho)) {
		t.Fatalf("removíveis: %+v (%d bytes)", uso.Removiveis, uso.RemoviveisBytes)
	}
	tipos := map[string]int64{}
	for _, f := range uso.PorTipo {
		tipos[f.Chave] = f.Arquivos
	}
	if tipos["DESENHO"] != 3 || tipos["NORMA"] != 3 || len(uso.Maiores) == 0 || uso.Maiores[0].Nome != "NR rev0.pdf" {
		t.Fatalf("por tipo / maiores: %+v / %+v", uso.PorTipo, uso.Maiores)
	}
	if ub, _ := arquivos.Espaco(b.Ctx); len(ub.PorSituacao) != 0 || len(ub.Removiveis) != 0 {
		t.Fatalf("a empresa B enxerga o espaço da A: %+v", ub)
	}

	// 2. Travas: motivo, vigente, OF, outra empresa, pedido misto (tudo ou nada).
	remover := func(ctx context.Context, motivo string, ids ...int64) (arquivo_uc.RemocaoDeConteudo, error) {
		return arquivos.RemoverConteudo(ctx, arquivo_uc.RemoverConteudoDTO{Vinculos: ids, Motivo: motivo})
	}
	for _, c := range []struct {
		ctx    context.Context
		motivo string
		ids    []int64
		quer   string
	}{
		{a.Ctx, "ok", []int64{vRemovivel}, "motivo"},
		{a.Ctx, "liberar espaço", []int64{vVigente}, "vigente"},
		{a.Ctx, "liberar espaço", []int64{vOF}, "ordem de produção"},
		{b.Ctx, "liberar espaço", []int64{vRemovivel}, "não encontrado"},
		{a.Ctx, "liberar espaço", []int64{vRemovivel, vVigente}, "vigente"},
		{a.Ctx, "liberar espaço", nil, "escolha"},
	} {
		if _, err := remover(c.ctx, c.motivo, c.ids...); err == nil || !strings.Contains(err.Error(), c.quer) {
			t.Fatalf("remoção %v deveria falhar com %q: %v", c.ids, c.quer, err)
		}
	}
	if !noDisco(normaV0) {
		t.Fatal("pedido recusado apagou o arquivo do disco")
	}
	// O banco recusa por qualquer caminho, não só pela tela.
	for _, id := range []int64{vVigente, vOF} {
		if _, err := pool.Exec(bg, `UPDATE quality_document_revision_files SET conteudo_removido_em=now(), conteudo_removido_por=$2,
			conteudo_removido_motivo='direto no banco' WHERE id=$1`, id, ator); err == nil {
			t.Fatalf("o banco aceitou remover o vínculo %d", id)
		}
	}

	// 3. Remoção válida: o disco volta, a revisão fica no histórico e o
	//    arquivo não abre mais (com o motivo na mensagem).
	antes, _ := arquivos.Parametros(a.Ctx)
	r, err := remover(a.Ctx, "norma substituída pela rev. 1", vRemovivel, vRemovivel)
	if err != nil || r.Removidos != 1 || r.LiberadoBytes != int64(len(velho)) {
		t.Fatalf("remoção: %+v %v", r, err)
	}
	if noDisco(normaV0) {
		t.Fatal("o conteúdo continuou no disco")
	}
	depois, _ := arquivos.Parametros(a.Ctx)
	if antes.UsadoBytes-depois.UsadoBytes != int64(len(velho)) {
		t.Fatalf("uso: %d → %d", antes.UsadoBytes, depois.UsadoBytes)
	}
	if _, _, err := docs.AbrirArquivo(a.Ctx, nrR0, normaV0); err == nil || !strings.Contains(err.Error(), "norma substituída") {
		t.Fatalf("abriu conteúdo removido: %v", err)
	}
	doc, err := docs.Obter(a.Ctx, norma.ID)
	if err != nil {
		t.Fatal(err)
	}
	achou := false
	for _, rv := range doc.Revisoes {
		for _, f := range rv.Arquivos {
			if f.ID == normaV0 {
				achou = f.RemovidoEm != nil && f.RemovidoMotivo != nil && f.RemovidoPor != nil
			}
		}
	}
	if !achou {
		t.Fatal("a revisão perdeu o registro do arquivo removido")
	}
	if _, err := remover(a.Ctx, "de novo, por engano", vRemovivel); err == nil || !strings.Contains(err.Error(), "já foi removido") {
		t.Fatalf("removeu duas vezes: %v", err)
	}
	if u, _ := arquivos.Espaco(a.Ctx); len(u.Removiveis) != 0 {
		t.Fatalf("removido continua na lista: %+v", u.Removiveis)
	}

	// 4. Conteúdo compartilhado com a vigente: o vínculo antigo pode sair, mas
	//    o disco fica — a rev. 1 continua abrindo a tabela.
	r, err = remover(a.Ctx, "limpeza da rev. 0", vTabela)
	if err != nil || r.Removidos != 1 || r.LiberadoBytes != 0 || !noDisco(tabela) {
		t.Fatalf("compartilhado: %+v %v (no disco: %v)", r, err, noDisco(tabela))
	}
	if _, rd, err := docs.AbrirArquivo(a.Ctx, nrR1, tabela); err != nil {
		t.Fatalf("a vigente perdeu a tabela: %v", err)
	} else {
		_ = rd.Close()
	}

	// 5. Rascunho novo não reaproveita conteúdo removido; reenviar o mesmo
	//    arquivo cria um novo, que abre normalmente.
	if _, err := docs.GravarRascunho(a.Ctx, norma.ID, documento_uc.RascunhoDTO{DescricaoMudanca: "volta", ArquivoIDs: []uuid.UUID{normaV0}}); err == nil {
		t.Fatal("rascunho vinculou conteúdo removido")
	}
	deNovo := subir(t, arquivos, a.Ctx, "NR rev0.pdf", velho)
	if deNovo == normaV0 || !noDisco(deNovo) {
		t.Fatal("reenvio não recriou o conteúdo")
	}
	if _, rd, err := arquivos.Abrir(a.Ctx, deNovo); err != nil {
		t.Fatal(err)
	} else {
		_ = rd.Close()
	}
	// A linha removida continua (a varredura não a apaga: é histórico).
	var emUso bool
	if err := pool.QueryRow(bg, `SELECT arquivo_em_uso($1)`, normaV0).Scan(&emUso); err != nil || !emUso {
		t.Fatalf("arquivo removido ficaria exposto à varredura: %v %v", emUso, err)
	}
	// E o conteúdo removido não volta por UPDATE.
	if _, err := pool.Exec(bg, `UPDATE arquivos SET conteudo_removido_em=NULL WHERE id=$1`, normaV0); err == nil {
		t.Fatal("conteúdo removido voltou a constar como presente")
	}
	// A OF continua abrindo a revisão congelada.
	if _, rd, err := of.AbrirArquivo(a.Ctx, fa.ordem, des.ID, pdf0); err != nil {
		t.Fatalf("a OF perdeu o desenho congelado: %v", err)
	} else {
		_ = rd.Close()
	}

	// 6. Corrida: um rascunho vincula o arquivo enquanto a remoção dele está em
	//    andamento. O vínculo espera a remoção terminar e é recusado — não pode
	//    nascer apontando para um conteúdo que já saiu do disco.
	if _, err := docs.GravarRascunho(a.Ctx, norma.ID, documento_uc.RascunhoDTO{DescricaoMudanca: "rev. 2", ArquivoIDs: []uuid.UUID{normaV1}}); err != nil {
		t.Fatal(err)
	}
	rascunho := revisao(norma.ID, 2)
	tx, err := pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if _, err := tx.Exec(bg, `SELECT 1 FROM arquivos WHERE id=$1 FOR UPDATE`, deNovo); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(bg, `UPDATE arquivos SET conteudo_removido_em=now(), conteudo_removido_por=$2 WHERE id=$1`, deNovo, ator); err != nil {
		t.Fatal(err)
	}
	vinculou := make(chan error, 1)
	go func() {
		_, err := pool.Exec(bg, `INSERT INTO quality_document_revision_files(enterprise_id, revision_id, arquivo_id) VALUES($1,$2,$3)`, a.ID, rascunho, deNovo)
		vinculou <- err
	}()
	select {
	case err := <-vinculou:
		t.Fatalf("o vínculo não esperou a remoção em andamento: %v", err)
	case <-time.After(400 * time.Millisecond):
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-vinculou; err == nil || !strings.Contains(err.Error(), "foi removido") {
		t.Fatalf("rascunho vinculou conteúdo removido durante a remoção: %v", err)
	}
}
