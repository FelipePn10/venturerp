//go:build integration

package procurement_uc_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	procurementRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O scorecard e a homologação calculados usam a avaliação de cada recebimento
// com os critérios da empresa; a correção do avaliador muda a nota e exige
// motivo; comercial/atendimento só entram quando informados.
func TestIQFScorecardEHomologacaoPeloRecebimento(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		pool.Exec(bg, `DELETE FROM supplier_scorecard_snapshots WHERE enterprise_code = ANY($1)`, []int64{a.Code, b.Code})
		pool.Exec(bg, `DELETE FROM supplier_homologations WHERE enterprise_code = ANY($1)`, []int64{a.Code, b.Code})
		pool.Exec(bg, `DELETE FROM fiscal_entries WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	fornecedor := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'Fornecedor IQF UC',$2,$3,$4)`,
		fornecedor, "IQFUC"+time.Now().Format("150405.000"), uid, a.ID)
	t.Cleanup(func() { pool.Exec(bg, `DELETE FROM suppliers WHERE code=$1`, fornecedor) })
	// NF-e aprovada sem XML e sem pedido: só a documentação é avaliada (50).
	var nota int64
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,modelo,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,
		status,created_by,enterprise_id,supplier_code) VALUES(901,'1','55','2026-10-04','2026-10-05','11222333000181','Fornecedor IQF UC','APPROVED',$1,$2,$3)
		RETURNING id`, uid, a.ID, fornecedor).Scan(&nota); err != nil {
		t.Fatal(err)
	}

	iqfUC := &procurement_uc.IQFUseCase{Repo: procurementRepo.NewIQF(pool), Auth: &auth.AuthService{},
		Agora: func() time.Time { return time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC) }}
	uc := &procurement_uc.UseCase{Repo: procurementRepo.New(pool), Auth: &auth.AuthService{}, IQF: iqfUC}

	ficha, err := iqfUC.Fornecedor(a.Ctx, fornecedor, "", "")
	if err != nil {
		t.Fatal(err)
	}
	// Mínimo padrão de 3 recebimentos: com 1, o fornecedor está em avaliação.
	if ficha.Resumo.Recebimentos != 1 || ficha.Resumo.IQF == nil || *ficha.Resumo.IQF != 50 || ficha.Resumo.Classe != "" ||
		!ficha.Resumo.EmAvaliacao || ficha.SupplierName != "Fornecedor IQF UC" {
		t.Fatalf("ficha em avaliação: %+v", ficha.Resumo)
	}
	if _, err := uc.CreateSupplierHomologation(a.Ctx, request.CreateSupplierHomologationDTO{SupplierCode: fornecedor, PeriodStart: "2026-10-01", PeriodEnd: "2026-10-31"}); err == nil ||
		!strings.Contains(err.Error(), "Em avaliação") {
		t.Fatalf("homologou fornecedor em avaliação: %v", err)
	}
	t.Cleanup(func() { pool.Exec(bg, `DELETE FROM supplier_evaluation_settings WHERE enterprise_id=$1`, a.ID) })
	padrao, _ := iqfUC.Criterios(a.Ctx)
	criterios := func(c func(*request.IQFCriteriosDTO)) request.IQFCriteriosDTO {
		d := request.IQFCriteriosDTO{PesoPrazo: padrao.PesoPrazo, PesoQuantidade: padrao.PesoQuantidade, PesoQualidade: padrao.PesoQualidade,
			PesoPreco: padrao.PesoPreco, PesoDocumentacao: padrao.PesoDocumentacao, PesoComercial: padrao.PesoComercial,
			PesoAtendimento: padrao.PesoAtendimento, ToleranciaDias: padrao.ToleranciaDias, PontosPorDia: padrao.PontosPorDia,
			PontosPorPctPreco: padrao.PontosPorPctPreco, PenalidadeRNC: padrao.PenalidadeRNC, FaixaA: padrao.FaixaA, FaixaB: padrao.FaixaB,
			FaixaC: padrao.FaixaC, JanelaMeses: padrao.JanelaMeses, MinimoRecebimentos: 0, PonderarPorValor: padrao.PonderarPorValor,
			DecaimentoMensal: padrao.DecaimentoMensal, EfeitoAvisoB: padrao.EfeitoAvisoB, EfeitoAutorizacaoC: padrao.EfeitoAutorizacaoC}
		if c != nil {
			c(&d)
		}
		return d
	}
	if _, err := iqfUC.SalvarCriterios(a.Ctx, criterios(nil)); err != nil {
		t.Fatal(err)
	}
	if ficha, err = iqfUC.Fornecedor(a.Ctx, fornecedor, "", ""); err != nil || ficha.Resumo.Classe != "C" || ficha.Resumo.Situacao != "Restrito" {
		t.Fatalf("sem mínimo, IQF 50 é classe C: %+v %v", ficha.Resumo, err)
	}
	if fb, _ := iqfUC.Fornecedor(b.Ctx, fornecedor, "", ""); fb == nil || fb.SupplierName != "" || fb.Resumo.Recebimentos != 0 {
		t.Fatalf("empresa B leu a ficha da A: %+v", fb)
	}
	if ficha.Recebimentos[0].Prazo.Valor != nil || ficha.Recebimentos[0].Documentacao.Motivo == "" {
		t.Fatalf("recebimento: %+v", ficha.Recebimentos[0])
	}
	if n := len(ficha.Meses); n != 12 || ficha.Meses[n-1].Mes != "2026-10" {
		t.Fatalf("série mensal: %+v", ficha.Meses)
	}

	// Correção: motivo obrigatório; critério tem de existir.
	if err := iqfUC.Corrigir(a.Ctx, request.IQFCorrecaoDTO{FiscalEntryID: nota, Criterio: "DOCUMENTACAO", Nota: 100}); err == nil || !strings.Contains(err.Error(), "motivo") {
		t.Fatalf("correção sem motivo: %v", err)
	}
	if err := iqfUC.Corrigir(a.Ctx, request.IQFCorrecaoDTO{FiscalEntryID: nota, Criterio: "ATENDIMENTO", Nota: 100, Motivo: "x"}); err == nil {
		t.Fatal("atendimento vem do checklist, não da correção")
	}
	if err := iqfUC.Corrigir(b.Ctx, request.IQFCorrecaoDTO{FiscalEntryID: nota, Criterio: "documentacao", Nota: 100, Motivo: "XML no portal"}); err == nil {
		t.Fatal("empresa B corrigiu o recebimento da A")
	}
	if err := iqfUC.Corrigir(a.Ctx, request.IQFCorrecaoDTO{FiscalEntryID: nota, Criterio: "documentacao", Nota: 100, Motivo: "XML no portal"}); err != nil {
		t.Fatal(err)
	}

	// Detalhe pelo número da nota: a mesma nota calculada da ficha, com a
	// correção marcada, e a trilha com quem corrigiu. A empresa B não abre.
	det, err := iqfUC.DetalheDoRecebimento(a.Ctx, fmt.Sprint(nota))
	if err != nil {
		t.Fatal(err)
	}
	if det.Avaliacao.Recebimento != fmt.Sprintf("NF:%d", nota) || det.Avaliacao.Documentacao.Valor == nil ||
		*det.Avaliacao.Documentacao.Valor != 100 || !det.Avaliacao.Documentacao.Corrigida || det.SupplierName != "Fornecedor IQF UC" ||
		len(det.Trilha) != 1 || det.Trilha[0].Motivo != "XML no portal" || det.Trilha[0].Usuario == "" {
		t.Fatalf("detalhe do recebimento: %+v", det)
	}
	if _, err := iqfUC.DetalheDoRecebimento(b.Ctx, fmt.Sprint(nota)); err == nil {
		t.Fatal("empresa B abriu o recebimento da A")
	}
	if _, err := iqfUC.DetalheDoRecebimento(a.Ctx, "PC:x"); err == nil {
		t.Fatal("chave inválida abriu um recebimento")
	}

	// Scorecard: documentação 100 (corrigida) e comercial 80 → (5×100 + 5×80)/10 = 90.
	comercial := 80.0
	sc, err := uc.ComputeSupplierScorecard(a.Ctx, request.ComputeSupplierScorecardDTO{SupplierCode: fornecedor,
		PeriodStart: "2026-10-01", PeriodEnd: "2026-10-31", CommercialScore: &comercial, Persist: true})
	if err != nil {
		t.Fatal(err)
	}
	if sc.OverallScore != 90 || sc.DocumentationScore == nil || *sc.DocumentationScore != 100 || sc.PriceScore != nil || sc.DeliveryScore != nil || sc.Classe == nil || *sc.Classe != "A" || sc.TotalReceipts != 1 || sc.Resumo == nil || sc.Resumo.Atendimento != nil {
		t.Fatalf("scorecard: %+v resumo %+v", sc, sc.Resumo)
	}
	hist, err := uc.ListSupplierScorecards(a.Ctx, fornecedor)
	if err != nil || len(hist) != 1 || hist[0].Classe == nil || *hist[0].Classe != "A" || hist[0].OverallScore != 90 || hist[0].Automatico {
		t.Fatalf("histórico: %+v %v", hist, err)
	}
	if hb, _ := uc.ListSupplierScorecards(b.Ctx, fornecedor); len(hb) != 0 {
		t.Fatalf("empresa B leu o histórico da A: %+v", hb)
	}
	// Critério sem avaliação no período fica vazio no histórico (sem inspeção
	// não há nota de qualidade; sem checklist, de atendimento) — não 100.
	if h := hist[0]; h.QualityScore != nil || h.ServiceScore != nil || h.CommercialScore == nil || *h.CommercialScore != 80 ||
		h.DocumentationScore == nil || *h.DocumentationScore != 100 {
		t.Fatalf("histórico com critério não avaliado preenchido: qualidade %v atendimento %v comercial %v doc %v",
			h.QualityScore, h.ServiceScore, h.CommercialScore, h.DocumentationScore)
	}

	// Homologação pelo IQF do período: 100 → homologado (faixas da empresa).
	h, err := uc.CreateSupplierHomologation(a.Ctx, request.CreateSupplierHomologationDTO{SupplierCode: fornecedor, PeriodStart: "2026-10-01", PeriodEnd: "2026-10-31"})
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != "HOMOLOGATED" || h.IQFScore == nil || *h.IQFScore != 100 {
		t.Fatalf("homologação: %+v", h)
	}
	// Período sem recebimento: não inventa IQF, pede a situação.
	if _, err := uc.CreateSupplierHomologation(a.Ctx, request.CreateSupplierHomologationDTO{SupplierCode: fornecedor, PeriodStart: "2026-01-01", PeriodEnd: "2026-01-31"}); err == nil {
		t.Fatal("homologou sem recebimento no período")
	}

	// Critérios: soma dos pesos tem de dar 100.
	if _, err := iqfUC.SalvarCriterios(a.Ctx, criterios(func(d *request.IQFCriteriosDTO) { d.PesoQualidade++ })); err == nil {
		t.Fatal("pesos somando 101 aceitos")
	}

	// Painel: o fornecedor da A, só na A.
	rk, err := iqfUC.Ranking(a.Ctx, "2026-10-01", "2026-10-31", "")
	if err != nil || len(rk.Linhas) != 1 || rk.Linhas[0].SupplierCode != fornecedor || rk.Linhas[0].Classe != "A" ||
		rk.Linhas[0].Posicao != 1 || rk.Linhas[0].SupplierName != "Fornecedor IQF UC" || rk.PorClasse["A"] != 1 {
		t.Fatalf("painel: %+v %v", rk, err)
	}
	if rk, _ := iqfUC.Ranking(a.Ctx, "2026-10-01", "2026-10-31", "D"); len(rk.Linhas) != 0 || rk.PorClasse["A"] != 1 {
		t.Fatalf("filtro da classe D: %+v", rk)
	}
	if rk, _ := iqfUC.Ranking(b.Ctx, "2026-10-01", "2026-10-31", ""); len(rk.Linhas) != 0 {
		t.Fatalf("empresa B viu o painel da A: %+v", rk.Linhas)
	}

	// Relatório (PDF): resumo no subtítulo, uma linha por recebimento.
	rel, err := iqfUC.Relatorio(a.Ctx, fornecedor, "2026-10-01", "2026-10-31")
	if err != nil || len(rel.Linhas) != 1 || !strings.Contains(rel.Titulo, "Fornecedor IQF UC") || !strings.Contains(rel.Subtitulo, "classe A") ||
		rel.Linhas[0][1] != ficha.Recebimentos[0].Documento || rel.Linhas[0][8] != "100" {
		t.Fatalf("relatório: %+v %v", rel, err)
	}
	if _, err := iqfUC.Relatorio(b.Ctx, fornecedor, "2026-10-01", "2026-10-31"); err == nil {
		t.Fatal("empresa B tirou o relatório do fornecedor da A")
	}

	// Checklist de atendimento: embalagem fora → 2 de 3 = 66,67.
	chave := fmt.Sprintf("NF:%d", nota)
	if err := iqfUC.ResponderChecklist(b.Ctx, request.IQFChecklistDTO{Recebimento: chave, Identificacao: true, Agendamento: true}); err == nil {
		t.Fatal("empresa B respondeu o checklist da A")
	}
	if err := iqfUC.ResponderChecklist(a.Ctx, request.IQFChecklistDTO{Recebimento: "DV:1"}); err == nil {
		t.Fatal("checklist em divergência da doca aceito")
	}
	if err := iqfUC.ResponderChecklist(a.Ctx, request.IQFChecklistDTO{Recebimento: chave, Identificacao: true, Agendamento: true, Observacao: "palete quebrado"}); err != nil {
		t.Fatal(err)
	}
	ficha, _ = iqfUC.Fornecedor(a.Ctx, fornecedor, "2026-10-01", "2026-10-31")
	rec := ficha.Recebimentos[0]
	if rec.Checklist == nil || rec.Checklist.Embalagem || rec.Atendimento.Valor == nil || *rec.Atendimento.Valor != 66.67 ||
		!strings.Contains(rec.Atendimento.Motivo, "embalagem") {
		t.Fatalf("checklist: %+v %+v", rec.Checklist, rec.Atendimento)
	}

	// Classe D: documentação corrigida para 10 → IQF 10.
	ruim := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'Fornecedor D',$2,$3,$4)`,
		ruim, "IQFD"+time.Now().Format("150405.000"), uid, a.ID)
	t.Cleanup(func() { pool.Exec(bg, `DELETE FROM suppliers WHERE code=$1`, ruim) })
	var notaRuim int64
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,modelo,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,
		status,created_by,enterprise_id,supplier_code) VALUES(902,'1','55','2026-10-05','2026-10-06','11222333000181','Fornecedor D','APPROVED',$1,$2,$3)
		RETURNING id`, uid, a.ID, ruim).Scan(&notaRuim); err != nil {
		t.Fatal(err)
	}
	if err := iqfUC.Corrigir(a.Ctx, request.IQFCorrecaoDTO{FiscalEntryID: notaRuim, Criterio: "DOCUMENTACAO", Nota: 10, Motivo: "certificado falso"}); err != nil {
		t.Fatal(err)
	}
	ef, err := iqfUC.EfeitoIQF(a.Ctx, ruim)
	if err != nil || ef.Classe != "D" || ef.BloqueiaPedido || !ef.ExigeAutorizacao {
		t.Fatalf("classe D com o bloqueio desligado pede autorização: %+v %v", ef, err)
	}
	if _, err := iqfUC.SalvarCriterios(a.Ctx, criterios(func(d *request.IQFCriteriosDTO) { d.EfeitoBloqueioD = true })); err != nil {
		t.Fatal(err)
	}
	if ef, _ = iqfUC.EfeitoIQF(a.Ctx, ruim); !ef.BloqueiaPedido {
		t.Fatalf("classe D com o bloqueio ligado: %+v", ef)
	}
	if ef, _ := iqfUC.EfeitoIQF(b.Ctx, ruim); ef.Classe != "" || ef.BloqueiaPedido {
		t.Fatalf("o IQF da A valeu na B: %+v", ef)
	}
	// Liberação: homologação à mão, com justificativa.
	if _, err := uc.CreateSupplierHomologation(a.Ctx, request.CreateSupplierHomologationDTO{SupplierCode: ruim, Status: "HOMOLOGATED"}); err == nil {
		t.Fatal("homologação à mão sem justificativa aceita")
	}
	just := "único fornecedor do aço especial; plano de ação 12/2026"
	if _, err := uc.CreateSupplierHomologation(b.Ctx, request.CreateSupplierHomologationDTO{SupplierCode: ruim, Status: "HOMOLOGATED", Notes: &just}); err == nil {
		if ef, _ = iqfUC.EfeitoIQF(a.Ctx, ruim); !ef.BloqueiaPedido {
			t.Fatal("a homologação da empresa B liberou a compra na A")
		}
	}
	if _, err := uc.CreateSupplierHomologation(a.Ctx, request.CreateSupplierHomologationDTO{SupplierCode: ruim, Status: "HOMOLOGATED", Notes: &just}); err != nil {
		t.Fatal(err)
	}
	if ef, _ = iqfUC.EfeitoIQF(a.Ctx, ruim); ef.BloqueiaPedido || !ef.ExigeAutorizacao {
		t.Fatalf("liberado pela homologação, ainda pede autorização: %+v", ef)
	}

	// Foto mensal automática: não troca a foto que já existe (a do fornecedor
	// A foi gravada à mão), grava a do D, e não repete.
	outubro := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if n, err := uc.FotoMensalAutomatica(a.Ctx, outubro); err != nil || n != 1 {
		t.Fatalf("foto mensal: %d %v", n, err)
	}
	if n, err := uc.FotoMensalAutomatica(a.Ctx, outubro); err != nil || n != 0 {
		t.Fatalf("foto mensal repetida: %d %v", n, err)
	}
	if n, err := uc.FotoMensalAutomatica(b.Ctx, outubro); err != nil || n != 0 {
		t.Fatalf("foto mensal da B: %d %v", n, err)
	}
	fotos, _ := uc.ListSupplierScorecards(a.Ctx, ruim)
	if len(fotos) != 1 || !fotos[0].Automatico || fotos[0].Classe == nil || *fotos[0].Classe != "D" || fotos[0].OverallScore != 10 {
		t.Fatalf("foto do fornecedor D: %+v", fotos)
	}
	if hist, _ := uc.ListSupplierScorecards(a.Ctx, fornecedor); len(hist) != 1 || hist[0].Automatico {
		t.Fatalf("a foto automática trocou a manual: %+v", hist)
	}
}
