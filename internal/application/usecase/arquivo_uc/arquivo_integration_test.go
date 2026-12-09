//go:build integration

package arquivo_uc_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/arquivo_uc"
	dom "github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/armazenamento"
	arquivorepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/arquivo"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

type authDoContexto struct{}

func (authDoContexto) UserID(ctx context.Context) (uuid.UUID, error) {
	u, _ := ctx.Value(contextkey.UserKey).(*security.AuthUser)
	if u == nil {
		return uuid.Nil, nil
	}
	return uuid.Parse(u.ID)
}

func (authDoContexto) EnterpriseID(ctx context.Context) (int64, error) { return tenant.ID(ctx) }

type logMudo struct{}

func (logMudo) Info(string, ...any)  {}
func (logMudo) Error(string, ...any) {}

func comOutroUsuario(ctx context.Context) context.Context {
	u := *ctx.Value(contextkey.UserKey).(*security.AuthUser)
	u.ID = uuid.NewString()
	return context.WithValue(ctx, contextkey.UserKey, &u)
}

// enviar sobe o conteúdo em partes do tamanho pedido e conclui.
func enviar(t *testing.T, uc *arquivo_uc.UseCase, ctx context.Context, nome string, conteudo []byte, parte int, sha string) (*dom.Arquivo, error) {
	t.Helper()
	e, err := uc.IniciarEnvio(ctx, arquivo_uc.IniciarEnvioDTO{Nome: nome, Tamanho: int64(len(conteudo)), SHA256: sha})
	if err != nil {
		return nil, err
	}
	for ini := 0; ini < len(conteudo); ini += parte {
		fim := min(ini+parte, len(conteudo))
		if _, err := uc.EnviarParte(ctx, e.ID, int64(ini), int64(fim-ini), bytes.NewReader(conteudo[ini:fim])); err != nil {
			t.Fatalf("parte %d: %v", ini, err)
		}
	}
	return uc.Concluir(ctx, e.ID)
}

func ler(t *testing.T, uc *arquivo_uc.UseCase, ctx context.Context, id uuid.UUID) []byte {
	t.Helper()
	_, r, err := uc.Abrir(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEnvioDeArquivoEmPartesComDuasEmpresas(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{`DELETE FROM arquivo_envios WHERE enterprise_id = ANY($1)`, `DELETE FROM arquivos WHERE enterprise_id = ANY($1)`,
			`DELETE FROM arquivo_parametros WHERE enterprise_id = ANY($1)`} {
			if _, err := pool.Exec(bg, q, []int64{a.ID, b.ID}); err != nil {
				t.Logf("limpeza: %v", err)
			}
		}
	})
	raiz := t.TempDir()
	disco, err := armazenamento.NovoDisco(raiz)
	if err != nil {
		t.Fatal(err)
	}
	repo := arquivorepo.New(pool)
	uc := &arquivo_uc.UseCase{Repo: repo, Disco: disco, Auth: authDoContexto{}}

	// 1. Modelo STEP de ~20 MB em três partes (8+8+4 MB): chega íntegro.
	step := append([]byte("ISO-10303-21;\nHEADER;\n"), bytes.Repeat([]byte("#1=CARTESIAN_POINT('',(0.,0.,0.));\n"), 600_000)...)
	soma := sha256.Sum256(step)
	shaStep := hex.EncodeToString(soma[:])
	arq, err := enviar(t, uc, a.Ctx, "suporte rev B.stp", step, dom.TamanhoDaParte, shaStep)
	if err != nil {
		t.Fatal(err)
	}
	if arq.Formato != dom.STEP || arq.SHA256 != shaStep || arq.Tamanho != int64(len(step)) || arq.MIME != "model/step" {
		t.Fatalf("arquivo: %+v", arq)
	}
	if !bytes.Equal(ler(t, uc, a.Ctx, arq.ID), step) {
		t.Fatal("conteúdo lido diverge do enviado")
	}

	// 2. Retomada: a parte 2 não chega; Envio diz onde parar e o cliente
	//    continua dali. Parte fora de ordem é recusada.
	pdf := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("instrução de trabalho "), 50_000)...)
	e, err := uc.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "IT-020 rebarbar.pdf", Tamanho: int64(len(pdf))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.EnviarParte(a.Ctx, e.ID, 0, 300_000, bytes.NewReader(pdf[:300_000])); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.EnviarParte(a.Ctx, e.ID, 600_000, 100, bytes.NewReader(pdf[600_000:600_100])); err == nil || !strings.Contains(err.Error(), "deveria começar em 300000") {
		t.Fatalf("parte fora de ordem passou: %v", err)
	}
	// Parte que chega curta (conexão caiu): não avança.
	if _, err := uc.EnviarParte(a.Ctx, e.ID, 300_000, 400_000, bytes.NewReader(pdf[300_000:400_000])); err == nil {
		t.Fatal("parte curta deveria falhar")
	}
	situacao, err := uc.Envio(a.Ctx, e.ID)
	if err != nil || situacao.Recebido != 300_000 {
		t.Fatalf("situação depois da queda: %+v %v", situacao, err)
	}
	if _, err := uc.Concluir(a.Ctx, e.ID); err == nil || !strings.Contains(err.Error(), "faltam") {
		t.Fatalf("concluir incompleto passou: %v", err)
	}
	if _, err := uc.EnviarParte(a.Ctx, e.ID, situacao.Recebido, int64(len(pdf))-situacao.Recebido, bytes.NewReader(pdf[situacao.Recebido:])); err != nil {
		t.Fatal(err)
	}
	arqPDF, err := uc.Concluir(a.Ctx, e.ID)
	if err != nil || arqPDF.Formato != dom.PDF {
		t.Fatalf("concluir retomado: %+v %v", arqPDF, err)
	}
	if !bytes.Equal(ler(t, uc, a.Ctx, arqPDF.ID), pdf) {
		t.Fatal("PDF retomado chegou diferente")
	}
	// Concluir de novo: o envio já não existe.
	if _, err := uc.Concluir(a.Ctx, e.ID); err == nil {
		t.Fatal("concluiu duas vezes")
	}

	// 3. Deduplicação: o mesmo STEP com outro nome vira outra linha, mesmo conteúdo no disco.
	dup, err := enviar(t, uc, a.Ctx, "copia.step", step, dom.TamanhoDaParte, "")
	if err != nil || dup.ID == arq.ID || dup.SHA256 != arq.SHA256 {
		t.Fatalf("duplicado: %+v %v", dup, err)
	}
	conteudos, _ := filepath.Glob(filepath.Join(raiz, "*", "*", "*", "*"))
	if len(conteudos) != 2 { // STEP (uma vez) + PDF
		t.Fatalf("esperava 2 conteúdos no disco, há %d: %v", len(conteudos), conteudos)
	}

	// 4. Conteúdo que não confere com a extensão e sha256 divergente: recusados
	//    e descartados (nada fica no disco nem no banco).
	if _, err := enviar(t, uc, a.Ctx, "desenho.pdf", []byte("MZ\x90\x00executável renomeado"), 1024, ""); err == nil || !strings.Contains(err.Error(), "não confere") {
		t.Fatalf("executável renomeado passou: %v", err)
	}
	if _, err := enviar(t, uc, a.Ctx, "desenho.pdf", pdf, dom.TamanhoDaParte, strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "corrompido") {
		t.Fatalf("sha256 divergente passou: %v", err)
	}
	if _, err := uc.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "macro.xlsm", Tamanho: 10}); err == nil {
		t.Fatal("extensão proibida passou")
	}
	var envios int
	_ = pool.QueryRow(bg, `SELECT count(*) FROM arquivo_envios WHERE enterprise_id=$1`, a.ID).Scan(&envios)
	if pendentes, _ := filepath.Glob(filepath.Join(raiz, ".envios", "*.part")); envios != 0 || len(pendentes) != 0 {
		t.Fatalf("recusados deixaram resto: %d envios, %v", envios, pendentes)
	}

	// 5. Cota: sem parâmetro próprio valem os padrões; com a cota da empresa no
	//    limite, o envio nem começa. O tamanho máximo é da empresa também.
	p0, err := uc.Parametros(a.Ctx)
	if err != nil || p0.Personalizado || p0.CotaBytes != dom.CotaPadrao || p0.TamanhoMaximo != dom.TamanhoMaximoPadrao ||
		!p0.ArmazenamentoAtivo || p0.DiscoTotal <= 0 || p0.Arquivos != 2 || p0.CotaMinima != dom.CotaMinima {
		t.Fatalf("parâmetros padrão: %+v %v", p0, err)
	}
	// O limite é da VentureERP: não há rota de alteração, o script grava direto
	// no banco (limite-arquivos.sh) e o próprio banco recusa o que sai da faixa.
	gravar := func(cota, maximo int64) error {
		_, err := pool.Exec(bg, `INSERT INTO arquivo_parametros(enterprise_id, cota_bytes, tamanho_maximo, alterado_por, observacao)
			VALUES ($1,$2,$3,'VentureERP — suporte','teste') ON CONFLICT (enterprise_id) DO UPDATE
			SET cota_bytes=EXCLUDED.cota_bytes, tamanho_maximo=EXCLUDED.tamanho_maximo, alterado_por=EXCLUDED.alterado_por,
			    observacao=EXCLUDED.observacao, updated_by=NULL, updated_at=now()`, a.ID, cota, maximo)
		return err
	}
	for _, ruim := range [][2]int64{
		{50 << 20, 10 << 20},  // cota abaixo do mínimo
		{1 << 30, 512 << 10},  // arquivo abaixo de 1 MB
		{1 << 30, 5 << 30},    // arquivo acima de 4 GB
		{11 << 40, 100 << 20}, // cota acima de 10 TB
	} {
		if err := gravar(ruim[0], ruim[1]); err == nil {
			t.Fatalf("parâmetro fora da faixa aceito pelo banco: %v", ruim)
		}
	}
	if _, err := pool.Exec(bg, `INSERT INTO arquivo_parametros(enterprise_id, cota_bytes, tamanho_maximo) VALUES ($1, 1073741824, 10485760)`, a.ID); err == nil {
		t.Fatal("limite sem autor aceito")
	}
	if err := gravar(100<<20, 60<<20); err != nil {
		t.Fatal(err)
	}
	p, _ := uc.Parametros(a.Ctx)
	if p.UsadoBytes != int64(len(step)+len(pdf)) {
		t.Fatalf("uso conta o conteúdo deduplicado uma vez só: %d, queria %d", p.UsadoBytes, len(step)+len(pdf))
	}
	if !p.Personalizado || p.AtualizadoEm == nil || p.AlteradoPor == nil || *p.AlteradoPor != "VentureERP — suporte" ||
		p.CotaBytes != 100<<20 || p.TamanhoMaximo != 60<<20 {
		t.Fatalf("parâmetros salvos: %+v", p)
	}
	// A empresa B continua nos padrões: o ajuste é por empresa.
	if pb, _ := uc.Parametros(b.Ctx); pb.Personalizado || pb.CotaBytes != dom.CotaPadrao || pb.UsadoBytes != 0 {
		t.Fatalf("parâmetro da A vazou para a B: %+v", pb)
	}
	if _, err := uc.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "enorme.pdf", Tamanho: 61 << 20}); err == nil || !strings.Contains(err.Error(), "máximo da empresa") {
		t.Fatalf("tamanho máximo da empresa não valeu: %v", err)
	}
	if pb, _ := uc.Parametros(b.Ctx); pb.TamanhoMaximo < 61<<20 {
		t.Fatal("teste inválido: o padrão da B deveria aceitar 61 MB")
	}
	if _, err := uc.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "grande.pdf", Tamanho: 50 << 20}); err != nil {
		t.Fatal(err) // reserva 50 MB
	}
	if _, err := uc.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "outro.pdf", Tamanho: 50 << 20}); err == nil || !strings.Contains(err.Error(), "não cabe") {
		t.Fatalf("cota estourada passou: %v", err)
	}
	p, _ = uc.Parametros(a.Ctx)
	// Envio em andamento reserva espaço: dois envios simultâneos não furam a cota.
	if _, err := uc.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "a.pdf", Tamanho: 2 << 20}); err != nil {
		t.Fatal(err)
	}
	p2, _ := uc.Parametros(a.Ctx)
	if p2.UsadoBytes != p.UsadoBytes+2<<20 {
		t.Fatalf("envio em andamento não reservou espaço: %d", p2.UsadoBytes)
	}

	// 6. Isolamento: a empresa B não vê o envio nem abre o arquivo da A, e o
	//    mesmo conteúdo enviado pela B fica na pasta da B.
	if _, err := uc.Envio(b.Ctx, e.ID); err == nil {
		t.Fatal("B viu o envio da A")
	}
	if _, _, err := uc.Abrir(b.Ctx, arq.ID); err == nil {
		t.Fatal("B abriu o arquivo da A")
	}
	if got, err := uc.Metadados(b.Ctx, []uuid.UUID{arq.ID}); err == nil {
		t.Fatalf("B obteve metadados do arquivo da A: %+v", got)
	}
	arqB, err := enviar(t, uc, b.Ctx, "suporte.stp", step, dom.TamanhoDaParte, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(raiz, itoa(b.ID), shaStep[:2], shaStep[2:4], shaStep)); err != nil {
		t.Fatalf("conteúdo da B não está na pasta da B: %v", err)
	}
	if !bytes.Equal(ler(t, uc, b.Ctx, arqB.ID), step) {
		t.Fatal("B leu conteúdo diferente")
	}
	// Outro usuário da mesma empresa não continua o envio de quem começou.
	e2, err := uc.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "b.pdf", Tamanho: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.EnviarParte(comOutroUsuario(a.Ctx), e2.ID, 0, 10, strings.NewReader("%PDF-1.4\n\n")); err == nil {
		t.Fatal("outro usuário gravou no envio alheio")
	}

	// 7. Reserva: com uma parte em gravação, a segunda requisição recebe conflito.
	if ok, err := repo.ReservarEnvio(a.Ctx, e2.ID, 0, time.Now().Add(time.Minute)); err != nil || !ok {
		t.Fatalf("reservar: %v %v", ok, err)
	}
	if _, err := uc.EnviarParte(a.Ctx, e2.ID, 0, 10, strings.NewReader("%PDF-1.4\n\n")); err == nil || !strings.Contains(err.Error(), "sendo gravada") {
		t.Fatalf("parte concorrente passou: %v", err)
	}

	// 8. Varredura: envio vencido sai do banco e do disco; arquivo sem vínculo
	//    há mais de 24 h sai, mas o conteúdo só deixa o disco quando nenhum
	//    outro arquivo da empresa o usa.
	velho := &arquivo_uc.UseCase{Repo: repo, Disco: disco, Auth: authDoContexto{}, Agora: func() time.Time { return time.Now().Add(-25 * time.Hour) }}
	vencido, err := velho.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "esquecido.pdf", Tamanho: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := disco.GravarParte(bg, vencido.ID, 0, strings.NewReader("%PDF-"), 5); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(bg, `UPDATE arquivos SET created_at = now() - interval '2 days' WHERE id = ANY($1)`, []uuid.UUID{dup.ID, arqPDF.ID}); err != nil {
		t.Fatal(err)
	}
	envios, conteudosApagados := armazenamento.NovaVarredura(repo, disco, logMudo{}).Ciclo(bg, time.Now())
	if envios < 1 || conteudosApagados < 1 {
		t.Fatalf("varredura: %d envios, %d conteúdos", envios, conteudosApagados)
	}
	if _, err := uc.Envio(a.Ctx, vencido.ID); err == nil {
		t.Fatal("envio vencido continua no banco")
	}
	if _, _, err := uc.Abrir(a.Ctx, arqPDF.ID); err == nil {
		t.Fatal("PDF órfão continua")
	}
	// O STEP "copia" era órfão, mas o original (recente) usa o mesmo conteúdo.
	if !bytes.Equal(ler(t, uc, a.Ctx, arq.ID), step) {
		t.Fatal("a varredura apagou conteúdo ainda usado")
	}
	if _, err := os.Stat(filepath.Join(raiz, itoa(a.ID), arqPDF.SHA256[:2], arqPDF.SHA256[2:4], arqPDF.SHA256)); !os.IsNotExist(err) {
		t.Fatalf("conteúdo do PDF órfão ficou no disco: %v", err)
	}
	// O arquivo da B (mesmo conteúdo da A) não foi tocado.
	if !bytes.Equal(ler(t, uc, b.Ctx, arqB.ID), step) {
		t.Fatal("a varredura tocou a empresa B")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// discoMedido é o disco de verdade com o espaço informado pelo teste (não dá
// para encher o disco da máquina de teste).
type discoMedido struct {
	ports.Armazenamento
	livre, total int64
}

func (d *discoMedido) Espaco(context.Context) (int64, int64, error) { return d.livre, d.total, nil }

// A cota é por empresa, mas o disco é de todas: com o disco no limite da
// reserva, nenhuma empresa envia — nem dentro da própria cota —, e o envio já
// aberto para na próxima parte. Liberado o disco, o mesmo envio continua.
func TestEnvioRespeitaAReservaDoDisco(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{`DELETE FROM arquivo_envios WHERE enterprise_id = ANY($1)`, `DELETE FROM arquivos WHERE enterprise_id = ANY($1)`} {
			if _, err := pool.Exec(bg, q, []int64{a.ID, b.ID}); err != nil {
				t.Logf("limpeza: %v", err)
			}
		}
	})
	real, err := armazenamento.NovoDisco(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const total = int64(100 << 30) // reserva = 10 GB
	disco := &discoMedido{Armazenamento: real, livre: 10<<30 + 30<<20, total: total}
	uc := &arquivo_uc.UseCase{Repo: arquivorepo.New(pool), Disco: disco, Auth: authDoContexto{}}

	// Cabe deixando a reserva: aceito. Passa da reserva: recusado nas duas empresas.
	pdf := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("x"), 1<<20)...)
	e, err := uc.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "it.pdf", Tamanho: int64(len(pdf))})
	if err != nil {
		t.Fatal(err)
	}
	for _, emp := range []testutil.Empresa{a, b} {
		if _, err := uc.IniciarEnvio(emp.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "grande.pdf", Tamanho: 40 << 20}); err == nil || !strings.Contains(err.Error(), "espaço para arquivos do servidor") {
			t.Fatalf("empresa %d passou da reserva do disco: %v", emp.ID, err)
		}
	}
	// O disco encheu depois da abertura (outra empresa enviou): a parte para.
	disco.livre = 10 << 30
	if _, err := uc.EnviarParte(a.Ctx, e.ID, 0, int64(len(pdf)), bytes.NewReader(pdf)); err == nil || !strings.Contains(err.Error(), "espaço para arquivos do servidor") {
		t.Fatalf("parte gravada além da reserva: %v", err)
	}
	// Liberado o disco, o mesmo envio continua do zero e conclui.
	disco.livre = 50 << 30
	if _, err := uc.EnviarParte(a.Ctx, e.ID, 0, int64(len(pdf)), bytes.NewReader(pdf)); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Concluir(a.Ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	// A tela mostra a reserva.
	p, err := uc.Parametros(a.Ctx)
	if err != nil || p.DiscoReserva != 10<<30 || p.DiscoTotal != total || p.CotaBytes != 2<<30 {
		t.Fatalf("parâmetros: reserva %d total %d cota %d %v", p.DiscoReserva, p.DiscoTotal, p.CotaBytes, err)
	}
}

// QA-051 (09/12/2026): envios simultâneos liam o mesmo uso e, juntos,
// passavam da cota da empresa.
func TestEnviosSimultaneosNaoFuramACota(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{`DELETE FROM arquivo_envios WHERE enterprise_id = ANY($1)`, `DELETE FROM arquivo_parametros WHERE enterprise_id = ANY($1)`} {
			if _, err := pool.Exec(bg, q, []int64{a.ID, b.ID}); err != nil {
				t.Logf("limpeza: %v", err)
			}
		}
	})
	testutil.Exec(t, pool, `INSERT INTO arquivo_parametros(enterprise_id, cota_bytes, tamanho_maximo, alterado_por, observacao)
		VALUES ($1, 104857600, 104857600, 'teste', 'cota de 100 MB')`, a.ID)
	real, err := armazenamento.NovoDisco(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	uc := &arquivo_uc.UseCase{Repo: arquivorepo.New(pool), Disco: &discoMedido{Armazenamento: real, livre: 500 << 30, total: 1000 << 30}, Auth: authDoContexto{}}
	const n = 8
	// Conexões abertas antes e largada única, senão a corrida não acontece.
	var conns []interface{ Release() }
	// Até o limite do pool: pedir mais trava (no CI o limite é 4).
	for i := 0; i < min(n, int(pool.Config().MaxConns)); i++ {
		c, err := pool.Acquire(bg)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Release()
	}
	largada := make(chan struct{})
	erros := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			<-largada
			_, err := uc.IniciarEnvio(a.Ctx, arquivo_uc.IniciarEnvioDTO{Nome: "sessenta.pdf", Tamanho: 60 << 20})
			erros <- err
		}()
	}
	close(largada)
	aceitos := 0
	for i := 0; i < n; i++ {
		if <-erros == nil {
			aceitos++
		}
	}
	if aceitos != 1 {
		t.Fatalf("%d envios de 60 MB abertos numa cota de 100 MB", aceitos)
	}
}
