package customer_material_uc

import (
	"context"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/fiscal_uc"
	"strings"
	"testing"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/customer_material/entity"
	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
)

// Nota de beneficiamento SEM serviço: só sobra e sucata (5903) voltando ao cliente,
// sem cobrança. Pedido da Usimac em 07/12/2026.

func sobra(item int64, qtd string) DevolucaoDeMaterial {
	return DevolucaoDeMaterial{RemittanceItemID: item, Quantidade: qtd, Tipo: entity.MovimentoSobra}
}

func ehValidacao(t *testing.T, err error, trecho string) {
	t.Helper()
	if err == nil {
		t.Fatalf("esperado erro de validação contendo %q, veio nil", trecho)
	}
	if _, ok := errorsuc.AsValidation(err); !ok {
		t.Fatalf("erro deveria ser de validação: %v", err)
	}
	if !strings.Contains(err.Error(), trecho) {
		t.Fatalf("mensagem %q não explica %q", err.Error(), trecho)
	}
}

func TestNotaSemServicoSoDevolveASobra(t *testing.T) {
	nota, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), emitenteSP, "SP",
		[]DevolucaoDeMaterial{sobra(10, "2")})
	if err != nil {
		t.Fatal(err)
	}
	if len(nota.Linhas) != 1 {
		t.Fatalf("%d linhas, esperado só a sobra", len(nota.Linhas))
	}
	l := nota.Linhas[0]
	if l.Sequencia != 1 || l.CFOP != "5903" || l.CSTICMS != "50" || l.Movimento != entity.MovimentoSobra {
		t.Fatalf("linha errada: seq %d CFOP %s CST %s mov %s", l.Sequencia, l.CFOP, l.CSTICMS, l.Movimento)
	}
	if l.CSTPIS != "49" || l.CSTCOFINS != "49" || !l.ValorPIS.IsZero() || !l.ValorCOFINS.IsZero() {
		t.Fatalf("material que volta não é tributado: PIS %s/%s COFINS %s/%s", l.CSTPIS, l.ValorPIS, l.CSTCOFINS, l.ValorCOFINS)
	}
	if l.CodigoProduto != "11000155" || l.NCM != "76081000" || !l.ValorUnit.Equal(dec("36.93")) {
		t.Fatalf("a sobra tem de sair como o cliente mandou: %+v", l)
	}
	if !nota.ValorServico.IsZero() || !nota.ValorPIS.IsZero() || !nota.ValorCOFINS.IsZero() {
		t.Fatalf("nota sem serviço cobrou algo: serviço %s PIS %s COFINS %s", nota.ValorServico, nota.ValorPIS, nota.ValorCOFINS)
	}
	if !nota.ValorMaterial.Equal(dec("73.86")) || !nota.ValorTotal.Equal(dec("73.86")) {
		t.Fatalf("total %s / material %s, esperado 73,86", nota.ValorTotal, nota.ValorMaterial)
	}
	if nota.NaturezaOperacao != NaturezaSemServico {
		t.Fatalf("natureza %q", nota.NaturezaOperacao)
	}
	if nota.Observacao != ObservacaoSuspensaoSP+" - RETORNO REF NF 16906" || strings.Contains(nota.Observacao, "DIFERIMENTO") {
		t.Fatalf("observação %q: sem serviço não há diferimento", nota.Observacao)
	}
}

func TestNotaSemServicoAceitaSobraESucataJuntas(t *testing.T) {
	nota, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), emitenteSP, "SP", []DevolucaoDeMaterial{
		sobra(10, "1"),
		{RemittanceItemID: 11, Quantidade: "5", Tipo: entity.MovimentoSucata},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(nota.Linhas) != 2 || nota.Linhas[1].Sequencia != 2 || nota.Linhas[1].Movimento != entity.MovimentoSucata || nota.Linhas[1].CFOP != "5903" {
		t.Fatalf("linhas erradas: %+v", nota.Linhas)
	}
}

func TestNotaSemServicoRecusaOProcessado(t *testing.T) {
	for _, tipo := range []entity.TipoMovimento{entity.MovimentoRetorno, ""} {
		_, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), emitenteSP, "SP", []DevolucaoDeMaterial{
			sobra(10, "1"),
			{RemittanceItemID: 11, Quantidade: "1", Tipo: tipo},
		})
		ehValidacao(t, err, "processado (5902)")
	}
}

func TestNotaSemServicoRecusaAjuste(t *testing.T) {
	_, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), emitenteSP, "SP",
		[]DevolucaoDeMaterial{{RemittanceItemID: 10, Quantidade: "1", Tipo: entity.MovimentoAjuste}})
	ehValidacao(t, err, "ajuste")
}

func TestNotaSemServicoSemMaterialEhRecusada(t *testing.T) {
	_, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), emitenteSP, "SP", nil)
	ehValidacao(t, err, "sobra ou a sucata")
}

func TestNotaSemServicoNaoPassaDoSaldo(t *testing.T) {
	_, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), emitenteSP, "SP",
		[]DevolucaoDeMaterial{sobra(10, "6"), {RemittanceItemID: 10, Quantidade: "4.0001", Tipo: entity.MovimentoSucata}})
	ehValidacao(t, err, "a devolução de 10,0001 do item 11000155 passa do saldo de 10")
}

func TestNotaSemServicoRespeitaBloqueioEncerramentoEUF(t *testing.T) {
	bloqueada := remessaDaNF5911()
	bloqueada.Blocked = true
	if _, err := MontarNotaDeRetornoSemServico(bloqueada, emitenteSP, "SP", []DevolucaoDeMaterial{sobra(10, "1")}); err == nil {
		t.Fatal("remessa bloqueada devolveu sobra")
	}
	encerrada := remessaDaNF5911()
	encerrada.Status = entity.StatusEncerrada
	if _, err := MontarNotaDeRetornoSemServico(encerrada, emitenteSP, "SP", []DevolucaoDeMaterial{sobra(10, "1")}); err == nil {
		t.Fatal("remessa encerrada devolveu sobra")
	}
	_, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), emitenteSP, "MG", []DevolucaoDeMaterial{sobra(10, "1")})
	ehValidacao(t, err, "6124/6902/6903")
}

func TestNotaSemServicoForaDeSPExigeOTextoProprio(t *testing.T) {
	// O texto da nota COM serviço não serve: ele fundamenta o diferimento.
	pr := EmitenteDaNota{UF: "PR", ObservacaoLegal: "Diferimento conforme RICMS/PR", CBenefSuspensao: "pr840007"}
	_, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), pr, "PR", []DevolucaoDeMaterial{sobra(10, "1")})
	ehValidacao(t, err, "sem serviço em PR")

	pr.ObservacaoSemServico = "  Suspensao - retorno nao aplicado RICMS/PR  "
	nota, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), pr, "PR", []DevolucaoDeMaterial{sobra(10, "1")})
	if err != nil {
		t.Fatal(err)
	}
	if nota.Observacao != "Suspensao - retorno nao aplicado RICMS/PR"+" - RETORNO REF NF 16906" {
		t.Fatalf("observação %q", nota.Observacao)
	}
	if nota.Linhas[0].CBenef != "PR840007" {
		t.Fatalf("cBenef da suspensão %q, esperado PR840007", nota.Linhas[0].CBenef)
	}
}

func TestNotaSemServicoEmSPUsaOTextoDaContadoraQuandoHouver(t *testing.T) {
	sp := EmitenteDaNota{UF: "SP", ObservacaoSemServico: "TEXTO DA CONTADORA"}
	nota, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), sp, "SP", []DevolucaoDeMaterial{sobra(10, "1")})
	if err != nil {
		t.Fatal(err)
	}
	if nota.Observacao != "TEXTO DA CONTADORA"+" - RETORNO REF NF 16906" {
		t.Fatalf("observação %q", nota.Observacao)
	}
}

// A nota com serviço não muda: o texto novo não vaza para ela.
func TestNotaComServicoIgnoraOTextoSemServico(t *testing.T) {
	sp := EmitenteDaNota{UF: "SP", ObservacaoSemServico: "TEXTO SEM SERVICO"}
	nota, err := MontarNotaDeRetorno(remessaDaNF5911(), sp, "SP", servicoDaNF5911(), []DevolucaoDeMaterial{sobra(10, "1")})
	if err != nil {
		t.Fatal(err)
	}
	if nota.Observacao != ObservacaoCAT22+" - RETORNO REF NF 16906" || nota.Linhas[0].CFOP != "5124" {
		t.Fatalf("nota com serviço mudou: obs %q CFOP %s", nota.Observacao, nota.Linhas[0].CFOP)
	}
}

// Em SP a SEFAZ rejeita (930) o CST 50 e o 51 sem cBenef: sem código na
// configuração, vale o da industrialização por encomenda (SP054020).
func TestNotaEmSPUsaOCBenefDaIndustrializacao(t *testing.T) {
	sem, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), EmitenteDaNota{UF: "SP"}, "SP", []DevolucaoDeMaterial{sobra(10, "1")})
	if err != nil {
		t.Fatal(err)
	}
	if sem.Linhas[0].CBenef != fiscal_uc.CBenefIndustrializacaoSP {
		t.Fatalf("5903 em SP sem cBenef: %q", sem.Linhas[0].CBenef)
	}
	com, err := MontarNotaDeRetorno(remessaDaNF5911(), EmitenteDaNota{UF: "SP"}, "SP", servicoDaNF5911(), []DevolucaoDeMaterial{sobra(10, "1")})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range com.Linhas {
		if l.CBenef != fiscal_uc.CBenefIndustrializacaoSP {
			t.Fatalf("linha %d (CFOP %s, CST %s) em SP sem cBenef: %q", l.Sequencia, l.CFOP, l.CSTICMS, l.CBenef)
		}
	}
	// O código da configuração vale sobre o padrão.
	cfg, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), EmitenteDaNota{UF: "SP", CBenefSuspensao: " sp999999 "}, "SP", []DevolucaoDeMaterial{sobra(10, "1")})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Linhas[0].CBenef != "SP999999" {
		t.Fatalf("cBenef da configuração ignorado: %q", cfg.Linhas[0].CBenef)
	}
	// Fora de SP nenhum código é presumido.
	pr, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), EmitenteDaNota{UF: "PR", ObservacaoSemServico: "TEXTO"}, "PR", []DevolucaoDeMaterial{sobra(10, "1")})
	if err != nil {
		t.Fatal(err)
	}
	if pr.Linhas[0].CBenef != "" {
		t.Fatalf("fora de SP não se presume cBenef: %q", pr.Linhas[0].CBenef)
	}
}

// A Usimac cita a NF de entrada do cliente pelo número nos dados adicionais,
// com série e data; a chave fica só no grupo de nota referenciada.
func TestObservacaoCitaANFDeEntrada(t *testing.T) {
	r := remessaDaNF5911()
	r.NFeNumber, r.NFeSeries, r.IssueDate = 17242, "002", time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	chave := "35261143488105000578550020000172421155574310"
	r.NFeKey = &chave
	for nome, montar := range map[string]func() (*NotaDeRetorno, error){
		"sem serviço": func() (*NotaDeRetorno, error) {
			return MontarNotaDeRetornoSemServico(r, emitenteSP, "SP", []DevolucaoDeMaterial{sobra(10, "1")})
		},
		"com serviço": func() (*NotaDeRetorno, error) {
			return MontarNotaDeRetorno(r, emitenteSP, "SP", servicoDaNF5911(), []DevolucaoDeMaterial{sobra(10, "1")})
		},
	} {
		nota, err := montar()
		if err != nil {
			t.Fatal(nome, err)
		}
		if !strings.HasSuffix(nota.Observacao, " - RETORNO REF NF 17242") {
			t.Errorf("%s: observação não cita a NF de entrada: %q", nome, nota.Observacao)
		}
		if strings.Contains(nota.Observacao, chave) {
			t.Errorf("%s: a chave não vai nos dados adicionais: %q", nome, nota.Observacao)
		}
	}
	if got := citacaoDaNFDeEntrada([]*entity.Remessa{{NFeNumber: 5}}); got != "RETORNO REF NF 5" {
		t.Errorf("citação: %q", got)
	}
	if got := citacaoDaNFDeEntrada([]*entity.Remessa{{NFeNumber: 17242}, {NFeNumber: 17250}}); got != "RETORNO REF NF 17242, 17250" {
		t.Errorf("citação de duas NFs: %q", got)
	}
}

// ── Faturamento ──────────────────────────────────────────────────────────────

func pedidoSemServico() PedidoDeFaturamento {
	p := pedidoPadrao()
	p.Servico = ServicoFaturado{}
	p.SemServico = true
	p.Devolucoes = []DevolucaoDeMaterial{
		sobra(10, "2"),
		{RemittanceItemID: 11, Quantidade: "1", Tipo: entity.MovimentoSucata},
	}
	return p
}

func TestFaturarSemServicoGravaSoODevolvido(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	pedidoDaRemessa := int64(4321)
	repo.remessa.SalesOrderCode = &pedidoDaRemessa

	res, err := uc.Faturar(context.Background(), pedidoSemServico(), autorValido)
	if err != nil {
		t.Fatal(err)
	}
	s := notas.saida
	if s.Cfop != "5903" || s.NaturezaOperacao != NaturezaSemServico {
		t.Fatalf("capa: CFOP %s natureza %q", s.Cfop, s.NaturezaOperacao)
	}
	// Ligada ao pedido, a autorização daria o pedido de beneficiamento por faturado.
	if s.SalesOrderCode != nil {
		t.Fatalf("nota sem serviço ligada ao pedido %d", *s.SalesOrderCode)
	}
	if s.CustomerMaterialRemittanceID == nil || *s.CustomerMaterialRemittanceID != 1 || s.SourceType == nil || *s.SourceType != "BENEFICIAMENTO" {
		t.Fatal("a nota perdeu o vínculo com a remessa")
	}
	if !s.ValorPIS.IsZero() || !s.ValorCOFINS.IsZero() || !s.ValorTotal.Equal(dec("104.91")) {
		t.Fatalf("totais: PIS %s COFINS %s total %s", s.ValorPIS, s.ValorCOFINS, s.ValorTotal)
	}
	// O que o cliente paga é zero: a autorização declara "sem pagamento".
	if cobrado := fiscalentity.ValorCobrado(s, notas.itens); !cobrado.IsZero() {
		t.Fatalf("valor cobrado %s, esperado zero", cobrado)
	}
	if s.InformacoesComplementares == nil || !strings.HasPrefix(*s.InformacoesComplementares, ObservacaoSuspensaoSP+" - RETORNO REF NF ") {
		t.Fatalf("dados adicionais: %v", s.InformacoesComplementares)
	}
	if len(notas.itens) != 2 {
		t.Fatalf("%d linhas gravadas", len(notas.itens))
	}
	for _, it := range notas.itens {
		if it.Cfop != "5903" || it.SalesOrderItemCode != nil || !it.ICMSDiferimentoPct.IsZero() {
			t.Fatalf("linha errada: CFOP %s pedido %v pDif %s", it.Cfop, it.SalesOrderItemCode, it.ICMSDiferimentoPct)
		}
	}
	if len(repo.baixas) != 2 || repo.baixas[0].MovementType != entity.MovimentoSobra || repo.baixas[1].MovementType != entity.MovimentoSucata {
		t.Fatalf("baixas: %+v", repo.baixas)
	}
	// A sucata volta ao cliente pela nota: sem o destino o banco recusa a baixa.
	if repo.baixas[0].ScrapDestination != nil || repo.baixas[1].ScrapDestination == nil || *repo.baixas[1].ScrapDestination != entity.DestinoCliente {
		t.Fatalf("destinação da sucata: sobra %v, sucata %v", repo.baixas[0].ScrapDestination, repo.baixas[1].ScrapDestination)
	}
	if res.NumeroNF != 5912 || res.Nota.ValorServico.Sign() != 0 {
		t.Fatalf("resultado: %+v", res)
	}
}

func TestFaturarComServicoContinuaLigadoAoPedido(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	pedidoDaRemessa := int64(4321)
	repo.remessa.SalesOrderCode = &pedidoDaRemessa
	if _, err := uc.Faturar(context.Background(), pedidoPadrao(), autorValido); err != nil {
		t.Fatal(err)
	}
	if notas.saida.SalesOrderCode == nil || *notas.saida.SalesOrderCode != 4321 || notas.saida.Cfop != "5124" {
		t.Fatalf("nota com serviço: pedido %v CFOP %s", notas.saida.SalesOrderCode, notas.saida.Cfop)
	}
}

func TestFaturarSemServicoRecusaServicoInformado(t *testing.T) {
	linha := int64(9)
	for nome, servico := range map[string]ServicoFaturado{
		"valor":   {ValorUnit: "10"},
		"linha":   {SalesOrderItemCode: &linha},
		"inteiro": servicoDaNF5911(),
	} {
		uc, _, notas := montarFaturamento()
		p := pedidoSemServico()
		p.Servico = servico
		_, err := uc.Faturar(context.Background(), p, autorValido)
		if err == nil || notas.saida != nil {
			t.Fatalf("%s: serviço informado numa nota sem serviço foi aceito", nome)
		}
		ehValidacao(t, err, "não cobra serviço")
	}
}

func TestFaturarSemServicoRecusaOProcessadoSemGravar(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	p := pedidoSemServico()
	p.Devolucoes = append(p.Devolucoes, DevolucaoDeMaterial{RemittanceItemID: 10, Quantidade: "1", Tipo: entity.MovimentoRetorno})
	_, err := uc.Faturar(context.Background(), p, autorValido)
	ehValidacao(t, err, "processado (5902)")
	if notas.saida != nil || len(repo.baixas) != 0 {
		t.Fatal("a recusa veio depois de gravar")
	}
}

// Sem CST 51 não há a rejeição 508; o cliente sem IE recebe a sobra.
func TestFaturarSemServicoNaoExigeIE(t *testing.T) {
	uc, _, notas := montarFaturamento()
	p := pedidoSemServico()
	p.Destinatario.IE = ""
	if _, err := uc.Faturar(context.Background(), p, autorValido); err != nil {
		t.Fatal(err)
	}
	if notas.saida == nil {
		t.Fatal("nota não criada")
	}
}

func TestFaturarSemServicoUsaOTextoDaConfiguracao(t *testing.T) {
	uc, _, notas := montarFaturamento()
	texto, comServico := "TEXTO SEM SERVICO DA CONTADORA", "TEXTO COM SERVICO"
	notas.config = &fiscalentity.FiscalConfig{UFEmpresa: "SP", ObsRetornoSemServico: &texto, ObsRetornoIndustrializacao: &comServico}
	if _, err := uc.Faturar(context.Background(), pedidoSemServico(), autorValido); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(*notas.saida.InformacoesComplementares, texto+" - RETORNO REF NF ") {
		t.Fatalf("dados adicionais %q", *notas.saida.InformacoesComplementares)
	}
}

func TestFaturarSemServicoForaDeSPSemTextoNaoGravaNada(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	comServico := "Diferimento RICMS/PR"
	notas.config = &fiscalentity.FiscalConfig{UFEmpresa: "PR", ObsRetornoIndustrializacao: &comServico}
	p := pedidoSemServico()
	p.Destinatario.UF = "PR"
	_, err := uc.Faturar(context.Background(), p, autorValido)
	ehValidacao(t, err, "sem serviço em PR")
	if notas.saida != nil || len(repo.baixas) != 0 {
		t.Fatal("gravou nota sem o texto legal")
	}
}

// Um rascunho de um tipo não é retomado como o outro: as linhas casariam pela
// sequência e a baixa não bateria com a nota.
func TestRascunhoDeOutroTipoNaoEhRetomado(t *testing.T) {
	casos := map[string]struct {
		cfopDoRascunho string
		pedido         PedidoDeFaturamento
		trecho         string
	}{
		"com serviço pendente, pede sem": {CFOPServico, pedidoSemServico(), "rascunho com serviço"},
		"sem serviço pendente, pede com": {CFOPSobra, pedidoPadrao(), "rascunho sem serviço"},
	}
	for nome, c := range casos {
		uc, repo, notas := montarFaturamento()
		notas.rascunhoPendente = &fiscalentity.FiscalExit{ID: 555, NumeroNF: 6000, Cfop: c.cfopDoRascunho}
		_, err := uc.Faturar(context.Background(), c.pedido, autorValido)
		if err == nil {
			t.Fatalf("%s: retomou rascunho de outro tipo", nome)
		}
		if _, ok := errorsuc.AsConflict(err); !ok || !strings.Contains(err.Error(), c.trecho) || !strings.Contains(err.Error(), "6000") {
			t.Fatalf("%s: erro %v", nome, err)
		}
		if len(notas.itens) != 0 || len(repo.baixas) != 0 || notas.numerosPedidos != 0 {
			t.Fatalf("%s: gravou algo antes de recusar", nome)
		}
	}
}

func TestRepetirNotaSemServicoRetomaOMesmoRascunho(t *testing.T) {
	notas := &notasFalsas{falharLinha: 2}
	uc := &UseCase{Repo: &repoFalso{remessa: remessaDaNF5911()}, Notas: notas}
	if _, err := uc.Faturar(context.Background(), pedidoSemServico(), autorValido); err == nil {
		t.Fatal("a falha na linha 2 deveria interromper")
	}
	notas.falharLinha = 0
	notas.rascunhoPendente = notas.saida
	res, err := uc.Faturar(context.Background(), pedidoSemServico(), autorValido)
	if err != nil {
		t.Fatal(err)
	}
	if res.FiscalExitID != 777 || notas.numerosPedidos != 1 || len(notas.itens) != 2 {
		t.Fatalf("retomada: nota %d, números pedidos %d, linhas %d", res.FiscalExitID, notas.numerosPedidos, len(notas.itens))
	}
}

// Repetir com OUTRO conteúdo (outra quantidade, outro tipo) não retoma o rascunho:
// a nota ficaria com as linhas antigas e a baixa com as novas.
func TestRascunhoComOutroConteudoNaoEhRetomado(t *testing.T) {
	notas := &notasFalsas{falharLinha: 2}
	repo := &repoFalso{remessa: remessaDaNF5911()}
	uc := &UseCase{Repo: repo, Notas: notas}
	if _, err := uc.Faturar(context.Background(), pedidoSemServico(), autorValido); err == nil {
		t.Fatal("a falha na linha 2 deveria interromper")
	}
	notas.falharLinha = 0
	notas.rascunhoPendente = notas.saida
	outro := pedidoSemServico()
	outro.Devolucoes[0].Quantidade = "3" // era 2
	_, err := uc.Faturar(context.Background(), outro, autorValido)
	if _, ok := errorsuc.AsConflict(err); !ok || !strings.Contains(err.Error(), "outro conteúdo") {
		t.Fatalf("erro = %v, quer conflito pedindo para transmitir ou descartar", err)
	}
	if len(notas.itens) != 1 || len(repo.baixas) != 0 {
		t.Fatalf("gravou algo: %d linhas, %d baixas", len(notas.itens), len(repo.baixas))
	}
	outro = pedidoSemServico()
	outro.Devolucoes[0].Tipo = entity.MovimentoSucata // mesmo CFOP, outro movimento: a nota é igual
	if _, err := uc.Faturar(context.Background(), outro, autorValido); err != nil {
		t.Fatalf("mesma linha fiscal deveria retomar: %v", err)
	}
}

// Rascunho sem nenhuma linha gravada: o conteúdo novo era aceito e a capa ficava
// com o total antigo (auditoria QA 07/12). Agora o total da capa também confere.
func TestRascunhoSemLinhasComOutroTotalNaoEhRetomado(t *testing.T) {
	notas := &notasFalsas{falharLinha: 1}
	repo := &repoFalso{remessa: remessaDaNF5911()}
	uc := &UseCase{Repo: repo, Notas: notas}
	if _, err := uc.Faturar(context.Background(), pedidoSemServico(), autorValido); err == nil {
		t.Fatal("a falha na linha 1 deveria interromper")
	}
	if len(notas.itens) != 0 {
		t.Fatalf("o cenário precisa de rascunho sem linhas, tem %d", len(notas.itens))
	}
	notas.falharLinha = 0
	notas.rascunhoPendente = notas.saida
	outro := pedidoSemServico()
	outro.Devolucoes[0].Quantidade = "3" // era 2
	_, err := uc.Faturar(context.Background(), outro, autorValido)
	if _, ok := errorsuc.AsConflict(err); !ok || !strings.Contains(err.Error(), "outro conteúdo") {
		t.Fatalf("erro = %v, quer conflito pedindo para transmitir ou descartar", err)
	}
	if len(notas.itens) != 0 || len(repo.baixas) != 0 {
		t.Fatalf("gravou algo: %d linhas, %d baixas", len(notas.itens), len(repo.baixas))
	}
	if _, err := uc.Faturar(context.Background(), pedidoSemServico(), autorValido); err != nil {
		t.Fatalf("o mesmo conteúdo deveria retomar: %v", err)
	}
}

// Codex #319: a retomada confere a capa inteira — também o pedido vinculado e os
// dados adicionais (texto legal, NF de entrada), não só totais e linhas.
func TestRetomadaConfereOPedidoEOsDadosAdicionais(t *testing.T) {
	nota, err := MontarNotaDeRetornoSemServico(remessaDaNF5911(), EmitenteDaNota{UF: "SP"}, "SP", pedidoSemServico().Devolucoes)
	if err != nil {
		t.Fatal(err)
	}
	capa := func() *fiscalentity.FiscalExit {
		return &fiscalentity.FiscalExit{Cfop: nota.Linhas[0].CFOP, NaturezaOperacao: nota.NaturezaOperacao,
			ValorProdutos: nota.ValorTotal, ValorTotal: nota.ValorTotal, ValorPIS: nota.ValorPIS, ValorCOFINS: nota.ValorCOFINS,
			InformacoesComplementares: textoOuNil(nota.Observacao)}
	}
	if err := conferirRetomada(capa(), nil, nota, nil); err != nil {
		t.Fatalf("mesma capa deveria retomar: %v", err)
	}
	comPedido := capa()
	pedido := int64(7)
	comPedido.SalesOrderCode = &pedido
	if err := conferirRetomada(comPedido, nil, nota, nil); err == nil {
		t.Fatal("rascunho com pedido retomado como nota sem pedido")
	}
	outroTexto := capa()
	outroTexto.InformacoesComplementares = textoOuNil("TEXTO ANTIGO")
	if err := conferirRetomada(outroTexto, nil, nota, nil); err == nil {
		t.Fatal("rascunho com outros dados adicionais foi retomado")
	}
}

// O mesmo item com o mesmo tipo duas vezes colidia na chave da baixa depois de
// criar o rascunho; agora é recusado antes de gravar qualquer coisa.
func TestDevolucaoRepetidaDoMesmoItemETipoEhRecusada(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	p := pedidoSemServico()
	p.Devolucoes = []DevolucaoDeMaterial{sobra(10, "1"), sobra(10, "1")}
	_, err := uc.Faturar(context.Background(), p, autorValido)
	ehValidacao(t, err, "aparece duas vezes")
	if notas.saida != nil || len(repo.baixas) != 0 {
		t.Fatal("gravou antes de recusar")
	}
}

// Toda nota cita o pedido de compra do cliente (ajuste da Usimac) — inclusive a
// sem serviço, que não leva o pedido de venda e por isso a NF-e não o acharia.
func TestFaturarCitaOPedidoDeCompraDoCliente(t *testing.T) {
	uc, repo, notas := montarFaturamento()
	pedidoDaRemessa := int64(4321)
	repo.remessa.SalesOrderCode = &pedidoDaRemessa
	uc.Pedidos = pedidosFalsos{4321: {Code: 4321, PedidoCompra: "PC-77"}}
	if _, err := uc.Faturar(context.Background(), pedidoSemServico(), autorValido); err != nil {
		t.Fatal(err)
	}
	obs := notas.saida.InformacoesComplementares
	if obs == nil || !strings.HasSuffix(*obs, " - PEDIDO DE COMPRA: PC-77") {
		t.Fatalf("observação sem o pedido de compra: %v", obs)
	}
	// Pedido sem PC do cliente, ou remessa sem pedido: o texto fica como era.
	for nome, pedidos := range map[string]pedidosFalsos{"sem PC": {4321: {Code: 4321}}, "sem pedido": {}} {
		uc, repo, notas := montarFaturamento()
		repo.remessa.SalesOrderCode = &pedidoDaRemessa
		uc.Pedidos = pedidos
		if _, err := uc.Faturar(context.Background(), pedidoSemServico(), autorValido); err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		if o := notas.saida.InformacoesComplementares; o != nil && strings.Contains(*o, "PEDIDO DE COMPRA") {
			t.Fatalf("%s: citou pedido de compra inexistente: %s", nome, *o)
		}
	}
}
