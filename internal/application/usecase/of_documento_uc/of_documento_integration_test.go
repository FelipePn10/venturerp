//go:build integration

package of_documento_uc_test

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/arquivo_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/documento_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/of_documento_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/production_order_uc"
	dom "github.com/FelipePn10/panossoerp/internal/domain/quality/documento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/armazenamento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	arquivorepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/arquivo"
	docpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/documento"
	ofdocpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/ofdocumento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

type fixture struct {
	item, etapaRoteiro, operacao, ordem, etapa1, etapa2 int64
}

// montar: item com roteiro de duas etapas (a 10 com a operação vinculável) e
// uma OF aberta com as duas etapas.
func montar(t *testing.T, e testutil.Empresa, ator uuid.UUID) fixture {
	t.Helper()
	pool := testutil.Pool(t)
	bg := context.Background()
	var f fixture
	f.item = 94_000_000 + testutil.UniqueCode()%900_000
	almox := testutil.NovoAlmoxarifado(t, pool, e.ID)
	testutil.Exec(t, pool, `INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,name,engineering_type,engineering_weight)
		VALUES($1,$2,$3,$4,$5,'EIXO',1,'{"gross":1,"net":1,"unit":"KG"}'::jsonb)`, f.item, "OFD"+strconv.FormatInt(f.item, 10), almox, ator, e.ID)
	if err := pool.QueryRow(bg, `INSERT INTO operations(code,name,created_by,enterprise_id) VALUES($1,'TORNEAR',$2,$3) RETURNING id`,
		testutil.UniqueCode(), ator, e.ID).Scan(&f.operacao); err != nil {
		t.Fatal(err)
	}
	var rota, etapaRoteiro2, operacao2 int64
	if err := pool.QueryRow(bg, `INSERT INTO operations(code,name,created_by,enterprise_id) VALUES($1,'INSPECIONAR',$2,$3) RETURNING id`,
		testutil.UniqueCode(), ator, e.ID).Scan(&operacao2); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO manufacturing_routes(code,item_code,created_by,enterprise_id) VALUES($1,$2,$3,$4) RETURNING id`,
		testutil.UniqueCode(), f.item, ator, e.ID).Scan(&rota); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO route_operations(route_id,sequence,operation_id) VALUES($1,10,$2) RETURNING id`, rota, f.operacao).Scan(&f.etapaRoteiro); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO route_operations(route_id,sequence,operation_id) VALUES($1,20,$2) RETURNING id`, rota, operacao2).Scan(&etapaRoteiro2); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO production_orders(order_number,item_code,planned_qty,created_by,enterprise_id,route_id) VALUES($1,$2,10,$3,$4,$5) RETURNING id`,
		testutil.UniqueCode(), f.item, ator, e.ID, rota).Scan(&f.ordem); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		seq   int
		etapa int64
		dest  *int64
	}{{10, f.etapaRoteiro, &f.etapa1}, {20, etapaRoteiro2, &f.etapa2}} {
		if err := pool.QueryRow(bg, `INSERT INTO production_order_operations(production_order_id,route_operation_id,sequence,operation_name,enterprise_id)
			VALUES($1,$2,$3,'ETAPA',$4) RETURNING id`, f.ordem, x.etapa, x.seq, e.ID).Scan(x.dest); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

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

func p64(v int64) *int64 { return &v }

func TestDocumentosDaOFCongeladosCienciaEAtualizacao(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	revisor, operador := uuid.New(), uuid.New()
	for _, u := range []uuid.UUID{revisor, operador} {
		testutil.Exec(t, pool, `INSERT INTO users(id,name,email,password) VALUES($1,'Usuário teste',$2,'x')`, u, u.String()+"@example.test")
	}
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{
			`DELETE FROM production_orders WHERE enterprise_id = ANY($1)`,
			`DELETE FROM quality_documents WHERE enterprise_id = ANY($1)`,
			`DELETE FROM manufacturing_routes WHERE enterprise_id = ANY($1)`, `DELETE FROM operations WHERE enterprise_id = ANY($1)`,
			`DELETE FROM arquivos WHERE enterprise_id = ANY($1)`, `DELETE FROM items WHERE enterprise_id = ANY($1)`,
		} {
			if _, err := pool.Exec(bg, q, []int64{a.ID, b.ID}); err != nil {
				t.Logf("limpeza %s: %v", q, err)
			}
		}
		_, _ = pool.Exec(bg, `UPDATE users SET is_active=FALSE WHERE id = ANY($1)`, []uuid.UUID{revisor, operador})
	})
	fa, fb := montar(t, a, ator), montar(t, b, ator)
	disco, err := armazenamento.NovoDisco(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	arquivos := &arquivo_uc.UseCase{Repo: arquivorepo.New(pool), Disco: disco, Auth: &auth.AuthService{}}
	docs := &documento_uc.UseCase{Repo: docpg.New(pool), Auth: &auth.AuthService{}, Arquivos: arquivos}
	uc := &of_documento_uc.UseCase{Repo: ofdocpg.New(pool), Auth: &auth.AuthService{}, Arquivos: arquivos}
	ctxDe := func(u uuid.UUID, e testutil.Empresa) context.Context {
		return context.WithValue(bg, contextkey.UserKey, &security.AuthUser{ID: u.String(), Role: "ADMIN", EnterpriseID: e.ID, EnterpriseCode: e.Code})
	}
	ctxRev, ctxOp := ctxDe(revisor, a), ctxDe(operador, a)
	aprovar := func(id int64, mudanca string, arquivo uuid.UUID) {
		t.Helper()
		if _, err := docs.GravarRascunho(a.Ctx, id, documento_uc.RascunhoDTO{DescricaoMudanca: mudanca, ArquivoIDs: []uuid.UUID{arquivo}}); err != nil {
			t.Fatal(err)
		}
		if _, err := docs.Aprovar(ctxRev, id); err != nil {
			t.Fatal(err)
		}
	}

	// Desenho do item (vale para a OF toda, exige vigente) e IT da etapa 10
	// pela operação de biblioteca (pede ciência) — também vinculada à etapa do
	// roteiro: tem de aparecer uma vez só.
	des, err := docs.Salvar(a.Ctx, 0, documento_uc.DocumentoDTO{Codigo: "DES-OF", Titulo: "Eixo", Tipo: "DESENHO",
		Vinculos: []dom.Vinculo{{Alvo: "ITEM", ItemCode: p64(fa.item)}, {Alvo: "ETAPA", RouteOperationID: p64(fa.etapaRoteiro)}}})
	if err != nil {
		t.Fatal(err)
	}
	it, err := docs.Salvar(a.Ctx, 0, documento_uc.DocumentoDTO{Codigo: "IT-TORNO", Titulo: "Torneamento", Tipo: "IT",
		Vinculos: []dom.Vinculo{{Alvo: "OPERACAO", OperationID: p64(fa.operacao)}, {Alvo: "ETAPA", RouteOperationID: p64(fa.etapaRoteiro)}}})
	if err != nil || !it.ExigeCiencia {
		t.Fatalf("IT: %+v %v", it, err)
	}

	// 1. Sem revisão vigente no desenho, a OF não libera.
	if err := uc.ConferirLiberacao(a.Ctx, fa.ordem); err == nil || !strings.Contains(err.Error(), "DES-OF") {
		t.Fatalf("liberou sem desenho vigente: %v", err)
	}
	pdf0 := subir(t, arquivos, a.Ctx, "DES-OF rev0.pdf", []byte("%PDF-1.7 rev0"))
	aprovar(des.ID, "emissão", pdf0)
	itPdf := subir(t, arquivos, a.Ctx, "IT-TORNO.pdf", []byte("%PDF-1.7 it"))
	aprovar(it.ID, "emissão", itPdf)
	if err := uc.ConferirLiberacao(a.Ctx, fa.ordem); err != nil {
		t.Fatal(err)
	}

	// 2. Prévia (OF aberta): uma linha por documento — o desenho da OF toda e
	//    a IT só na etapa 10, mesmo chegando por dois vínculos.
	previa, err := uc.Listar(a.Ctx, fa.ordem)
	if err != nil || len(previa) != 2 {
		t.Fatalf("prévia: %+v %v", previa, err)
	}
	for _, d := range previa {
		switch d.Codigo {
		case "DES-OF":
			if d.EtapaID != nil || d.Origem != "ITEM" || d.Revisao != 0 || len(d.Arquivos) != 1 || d.ID != 0 {
				t.Fatalf("desenho na prévia: %+v", d)
			}
		case "IT-TORNO":
			if d.EtapaID == nil || *d.EtapaID != fa.etapa1 || d.Origem != "ETAPA" {
				t.Fatalf("IT na prévia: %+v", d)
			}
		}
	}

	// 3. Liberação congela; a OF entra em andamento.
	if err := uc.Congelar(a.Ctx, fa.ordem); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `UPDATE production_orders SET status='IN_PROGRESS' WHERE id=$1`, fa.ordem)
	congelados, err := uc.Listar(ctxOp, fa.ordem)
	if err != nil || len(congelados) != 2 {
		t.Fatalf("congelados: %+v %v", congelados, err)
	}
	var linhaIT, linhaDes int64
	for _, d := range congelados {
		if d.ID == 0 || d.CongeladoEm == nil {
			t.Fatalf("linha não congelada: %+v", d)
		}
		if d.Codigo == "IT-TORNO" {
			linhaIT = d.ID
		} else {
			linhaDes = d.ID
		}
	}

	// 4. A etapa 10 não começa sem a ciência da IT; a 20 não pede nada.
	if err := uc.ConferirInicioDaEtapa(ctxOp, fa.etapa1); err == nil || !strings.Contains(err.Error(), "IT-TORNO rev. 0") {
		t.Fatalf("etapa começou sem ciência: %v", err)
	}
	if err := uc.ConferirInicioDaEtapa(ctxOp, fa.etapa2); err != nil {
		t.Fatalf("etapa 20: %v", err)
	}
	// O leitor do posto aplica a mesma trava (na transação dele).
	tx, err := pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	errTx := ofdocpg.ConferirCienciaNaTx(bg, tx, a.ID, fa.etapa1, operador)
	_ = tx.Rollback(bg)
	if errTx == nil {
		t.Fatal("leitor do posto iniciou a etapa sem ciência")
	}
	// E a tela do posto (avanço de etapa real) também.
	etapas := &production_order_uc.OrderOperationsUseCase{Q: sqlc.New(pool), Auth: &auth.AuthService{}, Documentos: uc,
		WithinTransaction: func(ctx context.Context, fn func(*sqlc.Queries) error) error {
			tx, err := pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if err := fn(sqlc.New(tx)); err != nil {
				return err
			}
			return tx.Commit(ctx)
		}}
	iniciar := request.AdvanceOperationDTO{OperationID: fa.etapa1, Status: "IN_PROGRESS"}
	if _, err := etapas.AdvanceOperation(ctxOp, iniciar); err == nil || !strings.Contains(err.Error(), "confirme a leitura") {
		t.Fatalf("tela iniciou a etapa sem ciência: %v", err)
	}
	if _, err := uc.Ciencia(ctxOp, fa.ordem, linhaIT); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Ciencia(ctxOp, fa.ordem, linhaIT); err != nil { // repetida: idempotente
		t.Fatalf("ciência repetida: %v", err)
	}
	if err := uc.ConferirInicioDaEtapa(ctxOp, fa.etapa1); err != nil {
		t.Fatalf("depois da ciência: %v", err)
	}
	if r, err := etapas.AdvanceOperation(ctxOp, iniciar); err != nil || r.Status != "IN_PROGRESS" {
		t.Fatalf("etapa depois da ciência: %+v %v", r, err)
	}
	// A ciência é de quem leu: outro usuário ainda precisa ler.
	if err := uc.ConferirInicioDaEtapa(ctxRev, fa.etapa1); err == nil {
		t.Fatal("a ciência de um operador valeu para outro")
	}

	// 5. Revisão nova do desenho depois da liberação: a OF fica com a rev 0 e
	//    avisa; o PCP atualiza com motivo e a trilha registra.
	pdf1 := subir(t, arquivos, a.Ctx, "DES-OF rev1.pdf", []byte("%PDF-1.7 rev1"))
	aprovar(des.ID, "furo passou para 12 mm", pdf1)
	lista, _ := uc.Listar(ctxOp, fa.ordem)
	for _, d := range lista {
		if d.Codigo == "DES-OF" && (d.Revisao != 0 || !d.RevisaoNova() || d.Arquivos[0].ID != pdf0) {
			t.Fatalf("OF trocou de revisão sozinha ou não avisou: %+v", d)
		}
	}
	// Congelar de novo (outra liberação, repetida) não mexe na OF em andamento.
	if err := uc.Congelar(a.Ctx, fa.ordem); err != nil {
		t.Fatal(err)
	}
	if l, _ := uc.Listar(ctxOp, fa.ordem); len(l) != 2 || l[0].Codigo != "DES-OF" || l[0].Revisao != 0 || l[0].ID != linhaDes {
		t.Fatalf("congelar de novo trocou a OF em andamento: %+v", l)
	}
	// O posto baixa a revisão congelada, não a nova.
	if _, r, err := uc.AbrirArquivo(ctxOp, fa.ordem, des.ID, pdf0); err != nil {
		t.Fatal(err)
	} else {
		c, _ := io.ReadAll(r)
		_ = r.Close()
		if string(c) != "%PDF-1.7 rev0" {
			t.Fatalf("download: %q", c)
		}
	}
	if _, _, err := uc.AbrirArquivo(ctxOp, fa.ordem, des.ID, pdf1); err == nil {
		t.Fatal("OF entregou arquivo da revisão que não está congelada")
	}
	if _, err := uc.Atualizar(a.Ctx, fa.ordem, of_documento_uc.AtualizacaoDTO{Motivo: "x"}); err == nil {
		t.Fatal("atualizou sem motivo")
	}
	res, err := uc.Atualizar(a.Ctx, fa.ordem, of_documento_uc.AtualizacaoDTO{Motivo: "ECO 55: furo de 12 mm"})
	if err != nil || res.Atualizados != 1 {
		t.Fatalf("atualização: %+v %v", res, err)
	}
	for _, d := range res.Documentos {
		if d.Codigo == "DES-OF" && (d.Revisao != 1 || d.RevisaoNova() || d.ID != linhaDes) {
			t.Fatalf("depois da atualização: %+v", d)
		}
	}
	if again, _ := uc.Atualizar(a.Ctx, fa.ordem, of_documento_uc.AtualizacaoDTO{Motivo: "de novo sem mudança"}); again.Atualizados != 0 {
		t.Fatalf("atualização sem revisão nova mudou %d", again.Atualizados)
	}
	ev, err := uc.Eventos(a.Ctx, fa.ordem)
	if err != nil || len(ev) != 1 || ev[0].RevisaoDe == nil || *ev[0].RevisaoDe != 0 || ev[0].RevisaoPara != 1 || ev[0].Motivo != "ECO 55: furo de 12 mm" {
		t.Fatalf("trilha: %+v %v", ev, err)
	}
	// IT com revisão nova e atualizada: a ciência antiga não vale para a nova.
	it2 := subir(t, arquivos, a.Ctx, "IT-TORNO rev1.pdf", []byte("%PDF-1.7 it rev1"))
	aprovar(it.ID, "nova fixação", it2)
	if _, err := uc.Atualizar(a.Ctx, fa.ordem, of_documento_uc.AtualizacaoDTO{Motivo: "IT revisada"}); err != nil {
		t.Fatal(err)
	}
	if err := uc.ConferirInicioDaEtapa(ctxOp, fa.etapa1); err == nil || !strings.Contains(err.Error(), "IT-TORNO rev. 1") {
		t.Fatalf("ciência da revisão antiga valeu para a nova: %v", err)
	}

	// 6. Isolamento: a B não lista, não dá ciência, não atualiza nem baixa da A;
	//    a OF da B não vê os documentos da A (são de outro item).
	if _, err := uc.Listar(b.Ctx, fa.ordem); err == nil {
		t.Fatal("B listou os documentos da OF da A")
	}
	intruso := uuid.New()
	testutil.Exec(t, pool, `INSERT INTO users(id,name,email,password,is_active) VALUES($1,'Intruso',$2,'x',FALSE)`, intruso, intruso.String()+"@example.test")
	if _, err := uc.Ciencia(ctxDe(intruso, b), fa.ordem, linhaIT); err == nil {
		t.Fatal("B deu ciência na OF da A")
	}
	var gravadas int
	if err := pool.QueryRow(bg, `SELECT count(*) FROM production_order_document_acks WHERE user_id=$1`, intruso).Scan(&gravadas); err != nil || gravadas != 0 {
		t.Fatalf("a ciência da B ficou gravada na OF da A: %d %v", gravadas, err)
	}
	if _, err := uc.Atualizar(b.Ctx, fa.ordem, of_documento_uc.AtualizacaoDTO{Motivo: "invasão da B"}); err == nil {
		t.Fatal("B atualizou a OF da A")
	}
	if _, _, err := uc.AbrirArquivo(b.Ctx, fa.ordem, des.ID, pdf1); err == nil {
		t.Fatal("B baixou arquivo da OF da A")
	}
	if l, err := uc.Listar(b.Ctx, fb.ordem); err != nil || len(l) != 0 {
		t.Fatalf("OF da B: %+v %v", l, err)
	}
	// A B não consegue gravar linha congelada apontando para documento da A.
	if _, err := pool.Exec(bg, `INSERT INTO production_order_documents(enterprise_id,production_order_id,document_id,revision_id,origem,congelado_por)
		SELECT $1, $2, d.id, v.id, 'ITEM', $3 FROM quality_documents d JOIN quality_document_revisions v ON v.document_id=d.id WHERE d.id=$4 LIMIT 1`,
		b.ID, fb.ordem, ator, des.ID); err == nil {
		t.Fatal("linha da B apontou para documento da A")
	}

	// 7. Liberação pelo leitor do posto (na transação dele): desenho novo sem
	//    revisão vigente recusa; inativo, libera e congela o resto.
	var ordem2 int64
	if err := pool.QueryRow(bg, `INSERT INTO production_orders(order_number,item_code,planned_qty,created_by,enterprise_id) VALUES($1,$2,5,$3,$4) RETURNING id`,
		testutil.UniqueCode(), fa.item, ator, a.ID).Scan(&ordem2); err != nil {
		t.Fatal(err)
	}
	novo, err := docs.Salvar(a.Ctx, 0, documento_uc.DocumentoDTO{Codigo: "DES-NOVO", Titulo: "Detalhe", Tipo: "DESENHO",
		Vinculos: []dom.Vinculo{{Alvo: "ITEM", ItemCode: p64(fa.item)}}})
	if err != nil {
		t.Fatal(err)
	}
	liberar := func() error {
		tx, err := pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(bg) }()
		if err := ofdocpg.LiberarNaTx(bg, tx, a.ID, ordem2, operador); err != nil {
			return err
		}
		return tx.Commit(bg)
	}
	if err := liberar(); err == nil || !strings.Contains(err.Error(), "DES-NOVO") {
		t.Fatalf("leitor liberou sem revisão vigente: %v", err)
	}
	inativo := false
	if _, err := docs.Salvar(a.Ctx, novo.ID, documento_uc.DocumentoDTO{Codigo: "DES-NOVO", Titulo: "Detalhe", Tipo: "DESENHO", Ativo: &inativo}); err != nil {
		t.Fatal(err)
	}
	if err := liberar(); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(bg, `SELECT count(*) FROM production_order_documents WHERE production_order_id=$1`, ordem2).Scan(&n); err != nil || n != 1 {
		t.Fatalf("congelado pelo leitor: %d %v (esperado só o desenho do item; a OF não tem etapas)", n, err)
	}
}
