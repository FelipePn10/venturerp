//go:build integration

package recuperacao_uc_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/impressao_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/recuperacao_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	recdom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/export/documentos"
	recpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

type timbreFixo struct{}

func (timbreFixo) Cabecalho(context.Context) (impressao_uc.Cabecalho, error) {
	return impressao_uc.Cabecalho{Gerado: time.Now()}, nil
}

// leitorVazio devolve um conteúdo que não é imagem: a foto vira anexo listado.
type leitorVazio struct{}

func (leitorVazio) Abrir(_ context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	return &arquivo.Arquivo{ID: id}, nopCloser{bytes.NewReader([]byte("x"))}, nil
}

type nopCloser struct{ *bytes.Reader }

func (nopCloser) Close() error { return nil }

// A reclamação que nasce na doca: junta as divergências da conferência (mesmo
// fornecedor e pedido), soma o valor pelo preço do pedido, conta o prazo em
// dias úteis, traz as fotos da conferência como prova, gera o PDF, registra o
// envio e resolve com a troca (sem dinheiro). A divergência não entra em duas
// reclamações; a empresa B não usa a divergência, a reclamação nem o arquivo da A.
func TestReclamacaoDaDocaAoFornecedor(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM recuperacoes_fornecedor WHERE enterprise_id=$1`,
				`DELETE FROM conferencia_arquivos WHERE enterprise_id=$1`,
				`DELETE FROM receiving_divergences WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM conferencias_da_doca WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1))`,
				`DELETE FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM arquivos WHERE enterprise_id=$1`,
				`DELETE FROM suppliers WHERE enterprise_id=$1`,
			} {
				pool.Exec(bg, q, e.ID)
			}
		}
	})
	forn, outro := testutil.UniqueCode()%1_000_000, testutil.UniqueCode()%1_000_000+1
	for s, doc := range map[int64]string{forn: "12345678000195", outro: "11222333000181"} {
		// Nome fantasia diferente da razão social: a reclamação é formal e usa a razão social.
		testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,trade_name,document_number,created_by,enterprise_id) VALUES($1,'F RECL','FANTASIA RECL',$2,$3,$4)`, s, doc, uid, a.ID)
	}
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	// Item cadastrado só com a descrição técnica (PDM): o nome vem dela.
	testutil.Exec(t, pool, `UPDATE items SET name = '', pdm_description_technique = 'CHAPA PDM TESTE' WHERE code = $1`, item)
	testutil.FonteDeSuprimento(t, pool, item, forn)
	testutil.FonteDeSuprimento(t, pool, item, outro)
	var pedido, linha, pedido2, conf int64
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
		forn, a.Code, forn, uid).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,received_qty,unit_price,total_price,status)
		VALUES($1,1,$2,100,0,5,500,'OPEN') RETURNING code`, pedido, item).Scan(&linha); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
		outro, a.Code, outro, uid).Scan(&pedido2); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO conferencias_da_doca(enterprise_code,chave,purchase_order_code,created_by) VALUES($1,$2,$3,$4) RETURNING id`,
		a.Code, uuid.New(), pedido, uid).Scan(&conf); err != nil {
		t.Fatal(err)
	}
	arquivoDe := func(e testutil.Empresa) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(bg, `INSERT INTO arquivos(enterprise_id,nome,tipo_conteudo,formato,tamanho,sha256,created_by)
			VALUES($1,'avaria.jpg','image/jpeg','IMAGEM',10,$2,$3) RETURNING id`, e.ID, strings.Repeat("ef", 32), uid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	foto, extra, fotoB := arquivoDe(a), arquivoDe(a), arquivoDe(b)
	testutil.Exec(t, pool, `INSERT INTO conferencia_arquivos(enterprise_id,conferencia_id,purchase_order_item_code,arquivo_id,tipo,legenda) VALUES($1,$2,$3,$4,'FOTO','chapa amassada')`,
		a.ID, conf, linha, foto)
	div := func(po, forn int64, tipo string, esp, enc int64) int64 {
		var id int64
		var l *int64
		if po == pedido {
			l = &linha
		}
		if err := pool.QueryRow(bg, `INSERT INTO receiving_divergences(enterprise_code,purchase_order_code,purchase_order_item_code,supplier_code,item_code,
			divergence_type,expected_qty,actual_qty,resolution,affects_supplier_score,created_by,conferencia_id)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,'PENDING',TRUE,$9,$10) RETURNING id`, a.Code, po, l, forn, item, tipo, esp, enc, uid, conf).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	avaria, falta, excesso := div(pedido, forn, "DAMAGE", 90, 5), div(pedido, forn, "SHORTAGE", 100, 90), div(pedido, forn, "EXCESS", 1, 3)
	deOutro := div(pedido2, outro, "SHORTAGE", 10, 0)

	rec := &recuperacao_uc.UseCase{Repo: recpg.New(pool), Auth: &auth.AuthService{}, Timbre: timbreFixo{},
		Desenho: documentos.ReclamacaoFornecedor{}, Arquivos: leitorVazio{}}

	// A divergência que o comprador aceitou ou dispensou na VAVR0200 não é mais
	// "a reclamar": ele decidiu não cobrar. "Debitar" é o contrário — fica com o
	// material e cobra pela reclamação —, e continua na lista.
	decidida := div(pedido, forn, "SHORTAGE", 4, 2)
	testutil.Exec(t, pool, `UPDATE receiving_divergences SET resolution='WAIVED', resolved_at=NOW() WHERE id=$1`, decidida)
	aceita := div(pedido, forn, "SHORTAGE", 6, 5)
	testutil.Exec(t, pool, `UPDATE receiving_divergences SET resolution='ACCEPTED', resolved_at=NOW() WHERE id=$1`, aceita)
	testutil.Exec(t, pool, `UPDATE receiving_divergences SET resolution='SUPPLIER_DEBIT', resolved_at=NOW() WHERE id=$1`, falta)
	livres, err := rec.DivergenciasLivres(a.Ctx, recuperacao_uc.FiltroDivergencias{Pedido: &pedido})
	if err != nil || len(livres) != 3 {
		t.Fatalf("divergências livres do pedido (aceita e dispensada ficam fora, a debitar fica): %d %v", len(livres), err)
	}
	if _, err := rec.AbrirDaDoca(a.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{decidida}, Exigencia: "TROCA"}); err == nil || !strings.Contains(err.Error(), "já foi decidida") {
		t.Fatalf("abriu reclamação de divergência já decidida: %v", err)
	}
	// Fornecedores ou pedidos diferentes não vão na mesma reclamação.
	if _, err := rec.AbrirDaDoca(a.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{avaria, deOutro}, Exigencia: "TROCA"}); err == nil {
		t.Fatal("juntou divergências de fornecedores diferentes")
	}
	// A empresa B não usa a divergência da A.
	if _, err := rec.AbrirDaDoca(b.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{avaria}, Exigencia: "TROCA"}); err == nil {
		t.Fatal("a empresa B reclamou a divergência da A")
	}
	if _, err := rec.AbrirDaDoca(a.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{avaria}, Exigencia: "QUALQUER"}); err == nil {
		t.Fatal("abriu com exigência inválida")
	}

	r, err := rec.AbrirDaDoca(a.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{avaria, falta}, Exigencia: "troca", PrazoDias: 5})
	if err != nil {
		t.Fatal(err)
	}
	if r.FornecedorNome != "F RECL" {
		t.Fatalf("a reclamação devia trazer a razão social do fornecedor: %q", r.FornecedorNome)
	}
	if l, err := rec.Listar(a.Ctx, recdom.Filtro{}); err != nil || len(l) == 0 || l[0].FornecedorNome != "F RECL" {
		t.Fatalf("a lista devia trazer a razão social: %v %v", l, err)
	}
	// avaria 5 + falta 10 = 15 × R$ 5 = R$ 75
	if r.Origem != recdom.OrigemDoca || !r.ValorReclamado.Equal(decimal.NewFromInt(75)) || r.PedidoCompra == nil || *r.PedidoCompra != pedido ||
		len(r.Divergencias) != 2 || r.PrazoResposta == nil || !r.PrazoResposta.After(time.Now()) || r.ItemCode == nil {
		t.Fatalf("reclamação da doca: %+v", r)
	}
	if len(r.Provas) != 1 || r.Provas[0].ArquivoID != foto || r.Provas[0].Origem != "CONFERENCIA" {
		t.Fatalf("a foto da conferência devia ser prova: %+v", r.Provas)
	}
	if !strings.Contains(r.Motivo, "(CHAPA PDM TESTE)") || strings.Contains(r.Motivo, "  ") || strings.Contains(r.Motivo, " .") {
		t.Fatalf("motivo sem o nome do item ou com espaço sobrando: %q", r.Motivo)
	}
	if len(r.Divergencias) == 0 || r.Divergencias[0].ItemNome != "CHAPA PDM TESTE" {
		t.Fatalf("divergência sem o nome do item: %+v", r.Divergencias)
	}
	if !strings.Contains(r.Motivo, "avaria de 5") || !strings.Contains(r.Motivo, "falta de 10") {
		t.Fatalf("motivo montado: %s", r.Motivo)
	}
	// A divergência não entra em duas reclamações.
	if _, err := rec.AbrirDaDoca(a.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{falta}, Exigencia: "ABATIMENTO"}); err == nil || !strings.Contains(err.Error(), "já está na reclamação") {
		t.Fatalf("a divergência entrou em duas reclamações: %v", err)
	}
	// O excesso sozinho abre reclamação sem valor (pede a retirada).
	rx, err := rec.AbrirDaDoca(a.Ctx, recuperacao_uc.AberturaDaDocaDTO{DivergenceIDs: []int64{excesso}, Exigencia: "DEVOLUCAO_CREDITO"})
	if err != nil || !rx.ValorReclamado.IsZero() {
		t.Fatalf("reclamação do excesso: %+v %v", rx, err)
	}

	// Provas: a empresa B não junta arquivo nem mexe na reclamação da A; o
	// arquivo de outra empresa não vira prova.
	if _, err := rec.JuntarProva(b.Ctx, r.ID, recuperacao_uc.ProvaDTO{ArquivoID: fotoB.String()}); err == nil {
		t.Fatal("a empresa B juntou prova na reclamação da A")
	}
	if _, err := rec.JuntarProva(a.Ctx, r.ID, recuperacao_uc.ProvaDTO{ArquivoID: fotoB.String()}); err == nil {
		t.Fatal("juntou o arquivo da empresa B")
	}
	leg := "embalagem rasgada"
	r, err = rec.JuntarProva(a.Ctx, r.ID, recuperacao_uc.ProvaDTO{ArquivoID: extra.String(), Legenda: &leg})
	if err != nil || len(r.Provas) != 2 {
		t.Fatalf("juntar prova: %d %v", len(r.Provas), err)
	}
	if _, _, err := rec.AbrirProva(a.Ctx, r.ID, fotoB); err == nil {
		t.Fatal("serviu um arquivo que não é prova da reclamação")
	}
	if _, err := rec.Obter(b.Ctx, r.ID); err == nil {
		t.Fatal("a empresa B leu a reclamação da A")
	}

	pdf, nome, err := rec.PDF(a.Ctx, r.ID)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || !strings.HasSuffix(nome, ".pdf") {
		t.Fatalf("PDF: %s %v", nome, err)
	}
	if _, _, err := rec.PDF(b.Ctx, r.ID); err == nil {
		t.Fatal("a empresa B gerou o PDF da reclamação da A")
	}
	if r, err = rec.MarcarEnviada(a.Ctx, r.ID); err != nil || r.EnviadaEm == nil {
		t.Fatalf("marcar enviada: %v", err)
	}
	if _, err := rec.MarcarEnviada(b.Ctx, r.ID); err == nil {
		t.Fatal("a empresa B marcou o envio da reclamação da A")
	}
	// A troca resolve sem dinheiro.
	r, err = rec.Mudar(a.Ctx, r.ID, recuperacao_uc.MudancaDTO{Situacao: "RECUPERADA", Forma: ptr("REPOSICAO"), RecuperadoEm: time.Now().Format("2006-01-02")})
	if err != nil || r.Situacao != recdom.Recuperada {
		t.Fatalf("troca: %v", err)
	}
	if _, err := rec.JuntarProva(a.Ctx, r.ID, recuperacao_uc.ProvaDTO{ArquivoID: extra.String()}); err == nil {
		t.Fatal("mexeu na reclamação encerrada")
	}
	lista, err := rec.Listar(a.Ctx, recdom.Filtro{Origem: "doca", Pedido: &pedido})
	if err != nil || len(lista) != 2 {
		t.Fatalf("lista por origem e pedido: %d %v", len(lista), err)
	}
	if lb, _ := rec.Listar(b.Ctx, recdom.Filtro{}); len(lb) != 0 {
		t.Fatalf("a empresa B listou %d reclamações da A", len(lb))
	}
}
