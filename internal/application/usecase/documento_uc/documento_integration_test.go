//go:build integration

package documento_uc_test

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/arquivo_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/documento_uc"
	dom "github.com/FelipePn10/panossoerp/internal/domain/quality/documento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/armazenamento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	arquivorepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/arquivo"
	docpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/documento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

type fixture struct {
	item, etapa, operacao, plano int64
}

// montar cria item, operação, roteiro com uma etapa e plano de inspeção na empresa.
func montar(t *testing.T, e testutil.Empresa, ator uuid.UUID) fixture {
	t.Helper()
	pool := testutil.Pool(t)
	bg := context.Background()
	var f fixture
	f.item = 93_000_000 + testutil.UniqueCode()%900_000
	almox := testutil.NovoAlmoxarifado(t, pool, e.ID)
	testutil.Exec(t, pool, `INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,name,engineering_type,engineering_weight)
		VALUES($1,$2,$3,$4,$5,'SUPORTE SOLDADO',1,'{"gross":1,"net":1,"unit":"KG"}'::jsonb)`, f.item, "DOC"+itoa(f.item), almox, ator, e.ID)
	if err := pool.QueryRow(bg, `INSERT INTO operations(code,name,created_by,enterprise_id) VALUES($1,'REBARBAR',$2,$3) RETURNING id`,
		testutil.UniqueCode(), ator, e.ID).Scan(&f.operacao); err != nil {
		t.Fatal(err)
	}
	var rota int64
	if err := pool.QueryRow(bg, `INSERT INTO manufacturing_routes(code,item_code,created_by,enterprise_id) VALUES($1,$2,$3,$4) RETURNING id`,
		testutil.UniqueCode(), f.item, ator, e.ID).Scan(&rota); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO route_operations(route_id,sequence,operation_id) VALUES($1,10,$2) RETURNING id`, rota, f.operacao).Scan(&f.etapa); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO inspection_plans(item_code,point_type,description,created_by) VALUES($1,'PROCESSO','Cotas do furo',$2) RETURNING id`,
		f.item, ator).Scan(&f.plano); err != nil {
		t.Fatal(err)
	}
	return f
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

type logMudo struct{}

func (logMudo) Info(string, ...any)  {}
func (logMudo) Error(string, ...any) {}

func p64(v int64) *int64  { return &v }
func sp(s string) *string { return &s }
func bp(b bool) *bool     { return &b }

func subir(t *testing.T, uc *arquivo_uc.UseCase, ctx context.Context, nome string, conteudo []byte) uuid.UUID {
	t.Helper()
	e, err := uc.IniciarEnvio(ctx, arquivo_uc.IniciarEnvioDTO{Nome: nome, Tamanho: int64(len(conteudo))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.EnviarParte(ctx, e.ID, 0, int64(len(conteudo)), bytes.NewReader(conteudo)); err != nil {
		t.Fatal(err)
	}
	a, err := uc.Concluir(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	return a.ID
}

func TestDocumentoControladoComArquivosVinculosEDuasEmpresas(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	revisor := uuid.New()
	testutil.Exec(t, pool, `INSERT INTO users(id,name,email,password) VALUES($1,'Revisor',$2,'x')`, revisor, revisor.String()+"@example.test")
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{
			`DELETE FROM quality_documents WHERE enterprise_id = ANY($1)`,
			`DELETE FROM inspection_plans p USING items i WHERE i.code = p.item_code AND i.enterprise_id = ANY($1)`,
			`DELETE FROM manufacturing_routes WHERE enterprise_id = ANY($1)`, `DELETE FROM operations WHERE enterprise_id = ANY($1)`,
			`DELETE FROM arquivos WHERE enterprise_id = ANY($1)`, `DELETE FROM items WHERE enterprise_id = ANY($1)`,
		} {
			if _, err := pool.Exec(bg, q, []int64{a.ID, b.ID}); err != nil {
				t.Logf("limpeza %s: %v", q, err)
			}
		}
		_, _ = pool.Exec(bg, `UPDATE users SET is_active=FALSE WHERE id=$1`, revisor)
	})
	fa, fb := montar(t, a, ator), montar(t, b, ator)
	disco, err := armazenamento.NovoDisco(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	arqRepo := arquivorepo.New(pool)
	arquivos := &arquivo_uc.UseCase{Repo: arqRepo, Disco: disco, Auth: &auth.AuthService{}}
	docs := &documento_uc.UseCase{Repo: docpg.New(pool), Auth: &auth.AuthService{}, Arquivos: arquivos}
	ctxRev := context.WithValue(bg, contextkey.UserKey, &security.AuthUser{ID: revisor.String(), Role: "ADMIN", EnterpriseID: a.ID, EnterpriseCode: a.Code})

	// 1. Desenho com vínculo ao item, à etapa, à operação e ao plano; a
	//    distribuição vem do padrão do tipo.
	d, err := docs.Salvar(a.Ctx, 0, documento_uc.DocumentoDTO{Codigo: "des-1001", Titulo: "Suporte soldado", Tipo: "desenho", Vinculos: []dom.Vinculo{
		{Alvo: "item", ItemCode: p64(fa.item)}, {Alvo: "ETAPA", RouteOperationID: p64(fa.etapa)},
		{Alvo: "OPERACAO", OperationID: p64(fa.operacao)}, {Alvo: "PLANO_INSPECAO", InspectionPlanID: p64(fa.plano)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !d.MostrarNoPosto || !d.ImprimirComOF || !d.ExigeVigenteParaOF || d.ExigeCiencia || len(d.Vinculos) != 4 {
		t.Fatalf("documento: %+v", d)
	}
	for _, v := range d.Vinculos {
		if v.Descricao == "" {
			t.Fatalf("vínculo sem descrição: %+v", v)
		}
	}
	// O vínculo ao item mostra o que a estrutura e a busca mostram: a
	// descrição técnica quando existe, senão o nome — e acompanha a troca.
	rotuloDoItem := func() string {
		t.Helper()
		got, err := docs.Obter(a.Ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range got.Vinculos {
			if v.Alvo == "ITEM" {
				return v.Descricao
			}
		}
		t.Fatal("sem vínculo ao item")
		return ""
	}
	testutil.Exec(t, pool, `UPDATE items SET name='NOME NOVO DO ITEM', pdm_description_technique='' WHERE code=$1`, fa.item)
	if r := rotuloDoItem(); !strings.HasSuffix(r, " — NOME NOVO DO ITEM") {
		t.Fatalf("vínculo não acompanhou o nome: %q", r)
	}
	testutil.Exec(t, pool, `UPDATE items SET pdm_description_technique='Suporte soldado Ø50' WHERE code=$1`, fa.item)
	if r := rotuloDoItem(); !strings.HasSuffix(r, " — Suporte soldado Ø50") {
		t.Fatalf("vínculo deveria mostrar a descrição técnica: %q", r)
	}
	// Gravar sem "vinculos" (cliente antigo) mantém os vínculos; a
	// distribuição omitida também fica.
	d, err = docs.Salvar(a.Ctx, d.ID, documento_uc.DocumentoDTO{Codigo: "DES-1001", Titulo: "Suporte soldado rev", Tipo: "DESENHO", ExigeCiencia: bp(true)})
	if err != nil || len(d.Vinculos) != 4 || !d.ImprimirComOF || !d.ExigeCiencia {
		t.Fatalf("regravação sem vínculos: %+v %v", d, err)
	}

	// 2. Revisão com PDF + STEP; a revisão vazia (lista vazia, sem texto) é recusada.
	pdf := subir(t, arquivos, a.Ctx, "DES-1001 rev 0.pdf", []byte("%PDF-1.7\ndesenho"))
	step := subir(t, arquivos, a.Ctx, "DES-1001.stp", []byte("ISO-10303-21;\nHEADER;"))
	if _, err := docs.GravarRascunho(a.Ctx, d.ID, documento_uc.RascunhoDTO{DescricaoMudanca: "emissão", ArquivoIDs: []uuid.UUID{}}); err == nil {
		t.Fatal("revisão sem texto nem arquivo passou")
	}
	d, err = docs.GravarRascunho(a.Ctx, d.ID, documento_uc.RascunhoDTO{DescricaoMudanca: "emissão", ArquivoIDs: []uuid.UUID{pdf, step}})
	if err != nil || d.Rascunho == nil || len(d.Rascunho.Arquivos) != 2 || d.Rascunho.Arquivos[0].ID != pdf || d.Rascunho.Arquivos[1].Formato != "STEP" {
		t.Fatalf("rascunho: %+v %v", d.Rascunho, err)
	}
	// Trocar só a descrição (arquivos omitidos) mantém os arquivos.
	d, err = docs.GravarRascunho(a.Ctx, d.ID, documento_uc.RascunhoDTO{DescricaoMudanca: "emissão inicial"})
	if err != nil || len(d.Rascunho.Arquivos) != 2 {
		t.Fatalf("rascunho sem lista de arquivos: %+v %v", d.Rascunho, err)
	}
	d, err = docs.Aprovar(ctxRev, d.ID)
	if err != nil || d.Vigente == nil || len(d.Vigente.Arquivos) != 2 {
		t.Fatalf("aprovação: %+v %v", d, err)
	}
	// Arquivo da revisão aprovada não muda (nem por fora do sistema).
	if _, err := pool.Exec(bg, `DELETE FROM quality_document_revision_files WHERE revision_id=$1`, d.Vigente.ID); err == nil ||
		!strings.Contains(err.Error(), "aprovada") {
		t.Fatalf("arquivo de revisão aprovada foi removido: %v", err)
	}
	// O arquivo baixa pela revisão; arquivo de outra revisão não.
	meta, r, err := docs.AbrirArquivo(a.Ctx, d.Vigente.ID, pdf)
	if err != nil {
		t.Fatal(err)
	}
	conteudo, _ := io.ReadAll(r)
	_ = r.Close()
	if string(conteudo) != "%PDF-1.7\ndesenho" || meta.Nome != "DES-1001 rev 0.pdf" {
		t.Fatalf("download: %q %+v", conteudo, meta)
	}
	solto := subir(t, arquivos, a.Ctx, "solto.pdf", []byte("%PDF-1.4 solto"))
	if _, _, err := docs.AbrirArquivo(a.Ctx, d.Vigente.ID, solto); err == nil {
		t.Fatal("arquivo que não é da revisão foi entregue")
	}

	// 3. Filtros pelos vínculos (o que a tela do item, da etapa e do plano usa).
	for nome, f := range map[string]dom.Filtro{"item": {ItemCode: fa.item}, "etapa": {RouteOperationID: fa.etapa},
		"operacao": {OperationID: fa.operacao}, "plano": {InspectionPlanID: fa.plano}} {
		lista, err := docs.Listar(a.Ctx, f)
		if err != nil || len(lista) != 1 || lista[0].ID != d.ID || lista[0].Vigente == nil || len(lista[0].Vinculos) != 4 {
			t.Fatalf("filtro %s: %+v %v", nome, lista, err)
		}
		// A lista traz a revisão vigente inteira: é dela que a tela abre o
		// arquivo (pelo id da revisão) e parte para a revisão nova.
		if v := lista[0].Vigente; v.ID != d.Vigente.ID || len(v.Arquivos) != 2 || v.Arquivos[0].ID != pdf || lista[0].Rascunho != nil {
			t.Fatalf("filtro %s: revisão vigente incompleta na lista: %+v", nome, v)
		}
	}
	// Rascunho aberto aparece com número e arquivos (herdados da vigente).
	if _, err := docs.GravarRascunho(a.Ctx, d.ID, documento_uc.RascunhoDTO{DescricaoMudanca: "furo novo", ArquivoIDs: []uuid.UUID{pdf}}); err != nil {
		t.Fatal(err)
	}
	lista, err := docs.Listar(a.Ctx, dom.Filtro{ItemCode: fa.item})
	if err != nil || len(lista) != 1 || lista[0].Rascunho == nil || lista[0].Rascunho.Revisao != 1 || len(lista[0].Rascunho.Arquivos) != 1 ||
		lista[0].Vigente == nil || lista[0].Vigente.Revisao != 0 {
		t.Fatalf("rascunho na lista: %+v %v", lista, err)
	}
	if _, err := docs.DescartarRascunho(a.Ctx, d.ID); err != nil {
		t.Fatal(err)
	}

	// 4. Isolamento: a B não lê nem vincula; o vínculo ao item/etapa/operação/
	//    plano da B é recusado no documento da A (e vice-versa).
	if _, err := docs.Obter(b.Ctx, d.ID); err == nil {
		t.Fatal("B leu o documento da A")
	}
	if lista, _ := docs.Listar(b.Ctx, dom.Filtro{ItemCode: fa.item}); len(lista) != 0 {
		t.Fatal("B listou o documento da A pelo item")
	}
	if _, _, err := docs.AbrirArquivo(b.Ctx, d.Vigente.ID, pdf); err == nil {
		t.Fatal("B baixou o arquivo da A")
	}
	for _, v := range []dom.Vinculo{{Alvo: "ITEM", ItemCode: p64(fb.item)}, {Alvo: "ETAPA", RouteOperationID: p64(fb.etapa)},
		{Alvo: "OPERACAO", OperationID: p64(fb.operacao)}, {Alvo: "PLANO_INSPECAO", InspectionPlanID: p64(fb.plano)}} {
		if _, err := docs.Salvar(a.Ctx, d.ID, documento_uc.DocumentoDTO{Codigo: "DES-1001", Titulo: "x", Tipo: "DESENHO", Vinculos: []dom.Vinculo{v}}); err == nil ||
			!strings.Contains(err.Error(), "não existe nesta empresa") {
			t.Fatalf("vínculo com %s da B passou: %v", v.Alvo, err)
		}
	}
	// A B não anexa arquivo da A no rascunho dela.
	db, err := docs.Salvar(b.Ctx, 0, documento_uc.DocumentoDTO{Codigo: "DES-1001", Titulo: "Da B", Tipo: "DESENHO"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docs.GravarRascunho(b.Ctx, db.ID, documento_uc.RascunhoDTO{DescricaoMudanca: "x", ArquivoIDs: []uuid.UUID{pdf}}); err == nil {
		t.Fatal("B anexou arquivo da A")
	}
	// A recusa do vínculo não estragou o documento da A.
	if d, err = docs.Obter(a.Ctx, d.ID); err != nil || len(d.Vinculos) != 4 {
		t.Fatalf("documento da A depois das recusas: %+v %v", d, err)
	}

	// 5. Validação dos vínculos no domínio.
	for _, v := range [][]dom.Vinculo{{{Alvo: "ITEM"}}, {{Alvo: "ITEM", ItemCode: p64(fa.item), OperationID: p64(fa.operacao)}},
		{{Alvo: "MAQUINA", ItemCode: p64(1)}}, {{Alvo: "ITEM", ItemCode: p64(fa.item)}, {Alvo: "ITEM", ItemCode: p64(fa.item)}}} {
		if _, err := docs.Salvar(a.Ctx, d.ID, documento_uc.DocumentoDTO{Codigo: "DES-1001", Titulo: "x", Tipo: "DESENHO", Vinculos: v}); err == nil {
			t.Fatalf("vínculo inválido passou: %+v", v)
		}
	}

	// 6. Varredura: o arquivo da revisão está em uso e não é apagado; o solto é.
	if _, err := pool.Exec(bg, `UPDATE arquivos SET created_at = now() - interval '2 days' WHERE enterprise_id=$1`, a.ID); err != nil {
		t.Fatal(err)
	}
	armazenamento.NovaVarredura(arqRepo, disco, logMudo{}).Ciclo(bg, time.Now())
	if _, r, err := docs.AbrirArquivo(a.Ctx, d.Vigente.ID, step); err != nil {
		t.Fatalf("a varredura apagou arquivo de revisão: %v", err)
	} else {
		_ = r.Close()
	}
	if _, _, err := arquivos.Abrir(a.Ctx, solto); err == nil {
		t.Fatal("arquivo solto sobreviveu à varredura")
	}
}
