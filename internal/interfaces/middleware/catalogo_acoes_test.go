package middleware

import (
	"regexp"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
)

// caminhoDeExemplo monta um caminho que casa com o padrão da ação especial:
// cada `[^/]+` vira "1", cada alternativa fica com a primeira opção e o trecho
// opcional some.
func caminhoDeExemplo(padrao string) string {
	p := strings.TrimSuffix(strings.TrimPrefix(padrao, "^"), "$")
	p = regexp.MustCompile(`\([^()]*\)\?`).ReplaceAllString(p, "")
	p = regexp.MustCompile(`\(([^()|]*)(\|[^()]*)?\)`).ReplaceAllString(p, "$1")
	return strings.ReplaceAll(p, "[^/]+", "1")
}

// Toda ação especial (aprovar, autorizar, executar) precisa existir no módulo da
// rota: senão nenhum perfil consegue recebê-la e só o administrador faz a
// operação — foi assim que o inspetor com perfil não decidia o lote (VINS0300).
func TestToAcaoEspecialExisteNoModuloDaRota(t *testing.T) {
	for _, e := range acoesEspeciais {
		caminho := caminhoDeExemplo(e.padrao.String())
		if !e.padrao.MatchString(caminho) {
			t.Fatalf("exemplo %q não casa com %s", caminho, e.padrao)
		}
		metodo := e.metodo
		if metodo == "" {
			metodo = "POST"
		}
		c := ClassificarRota(metodo, caminho)
		if !c.Conhecida {
			t.Errorf("%s: rota sem módulo", caminho)
			continue
		}
		info, ok := acesso.InfoDo(c.Modulo)
		if !ok {
			t.Errorf("%s: módulo %s fora do catálogo", caminho, c.Modulo)
			continue
		}
		achou := false
		for _, a := range info.Acoes {
			achou = achou || a == c.Acao
		}
		if !achou {
			t.Errorf("%s exige %s, mas o módulo %s não oferece essa ação: nenhum perfil consegue fazer", caminho, c.Acao, info.Nome)
		}
	}
}

// Tratar a recusa do fornecedor é alçada (APROVAR); registrar a resposta dele,
// juntar prova e gerar o PDF continuam inclusão comum.
func TestTratarARecusaExigeAprovar(t *testing.T) {
	casos := map[string]acesso.Acao{
		"/api/pos-venda/recuperacoes/7/tratamento": acesso.Aprovar,
		"/api/pos-venda/recuperacoes/7/situacao":   acesso.IncluirAlterar,
		"/api/pos-venda/recuperacoes/7/provas":     acesso.IncluirAlterar,
		"/api/pos-venda/recuperacoes/doca":         acesso.IncluirAlterar,
	}
	for caminho, quer := range casos {
		if c := ClassificarRota("POST", caminho); c.Modulo != acesso.Assistencia || c.Acao != quer {
			t.Errorf("%s: veio %s/%s, queria assistencia/%s", caminho, c.Modulo, c.Acao, quer)
		}
	}
}

// A divergência do recebimento é de Suprimentos (VAVR0200): quem recebe
// registra (incluir/alterar); decidir — aceitar, dispensar, debitar o
// fornecedor, devolver — é do comprador (aprovar). Qualidade e PCP só leem.
func TestDivergenciaDoRecebimentoESuprimentos(t *testing.T) {
	for _, caso := range []struct {
		metodo, caminho string
		acao            acesso.Acao
	}{
		{"POST", "/api/procurement/receiving-divergences", acesso.IncluirAlterar},
		{"PATCH", "/api/procurement/receiving-divergences/9/resolution", acesso.Aprovar},
	} {
		if c := ClassificarRota(caso.metodo, caso.caminho); c.Modulo != acesso.Suprimentos || c.Acao != caso.acao {
			t.Errorf("%s %s: veio %s/%s, queria suprimentos/%s", caso.metodo, caso.caminho, c.Modulo, c.Acao, caso.acao)
		}
	}
	if c := ClassificarRota("GET", "/api/procurement/receiving-divergences"); !c.LeituraReferencia {
		t.Errorf("a lista de divergências deveria ser leitura de referência: %+v", c)
	}
}

// Conta bancária do fornecedor: o cadastro (Suprimentos) inclui e altera; a
// confirmação, sem a qual a remessa não paga na conta, é do Financeiro com
// aprovar — duas pessoas e duas áreas antes de o dinheiro sair.
func TestConfirmarContaDoFornecedorEDoFinanceiro(t *testing.T) {
	if c := ClassificarRota("POST", "/api/suppliers/bank-accounts/7/confirm"); c.Modulo != acesso.Financeiro || c.Acao != acesso.Aprovar {
		t.Errorf("confirmar a conta: veio %s/%s, queria financeiro/APROVAR", c.Modulo, c.Acao)
	}
	for _, m := range []string{"POST", "PUT"} {
		if c := ClassificarRota(m, "/api/suppliers/bank-accounts"); c.Modulo != acesso.Suprimentos || c.Acao != acesso.IncluirAlterar {
			t.Errorf("%s conta: veio %s/%s, queria suprimentos/INCLUIR_ALTERAR", m, c.Modulo, c.Acao)
		}
	}
}

// Contrato de fornecedor: ativar, suspender, encerrar e cancelar é liberação
// (aprovar em Suprimentos) — o contrato ativo gera pedido aprovado sozinho.
// Gravar o rascunho e a programação segue incluir/alterar.
func TestSituacaoDoContratoExigeAprovar(t *testing.T) {
	if c := ClassificarRota("PATCH", "/api/procurement/supplier-contracts/4/status"); c.Modulo != acesso.Suprimentos || c.Acao != acesso.Aprovar {
		t.Errorf("situação do contrato: veio %s/%s, queria suprimentos/APROVAR", c.Modulo, c.Acao)
	}
	if c := ClassificarRota("POST", "/api/procurement/supplier-contracts"); c.Acao != acesso.IncluirAlterar {
		t.Errorf("criar o contrato: veio %s, queria INCLUIR_ALTERAR (o já ativo é conferido no caso de uso)", c.Acao)
	}
}

// Decisões sobre o fornecedor que destravam compra ou pagamento são de quem
// aprova: levantar bloqueio (do fornecedor ou do item×fornecedor), homologar e
// corrigir à mão a nota do IQF (que decide o bloqueio por classe). Bloquear
// segue incluir/alterar — é a ação que protege.
func TestDecisoesSobreOFornecedorExigemAprovar(t *testing.T) {
	for _, caso := range []struct {
		metodo, caminho string
		modulo          acesso.Modulo
		acao            acesso.Acao
	}{
		{"PATCH", "/api/suppliers/5/unblock", acesso.Suprimentos, acesso.Aprovar},
		{"POST", "/api/item-suppliers/5/unblock", acesso.Suprimentos, acesso.Aprovar},
		{"PATCH", "/api/suppliers/5/block", acesso.Suprimentos, acesso.IncluirAlterar},
		{"POST", "/api/item-suppliers/5/block", acesso.Suprimentos, acesso.IncluirAlterar},
		{"POST", "/api/procurement/supplier-homologations", acesso.Qualidade, acesso.Aprovar},
		{"PUT", "/api/procurement/supplier-evaluation/corrections", acesso.Qualidade, acesso.Aprovar},
		{"DELETE", "/api/procurement/supplier-evaluation/corrections/R1/PRAZO", acesso.Qualidade, acesso.Excluir},
	} {
		if c := ClassificarRota(caso.metodo, caso.caminho); c.Modulo != caso.modulo || c.Acao != caso.acao {
			t.Errorf("%s %s: veio %s/%s, queria %s/%s", caso.metodo, caso.caminho, c.Modulo, c.Acao, caso.modulo, caso.acao)
		}
	}
}

// Pedido de compra: aprovar (dentro da alçada) e autorizar (acima dela ou
// fornecedor de IQF restrito) são duas permissões de Suprimentos. Autorizar
// era do papel ADMIN: o gerente de compras precisava ser administrador do
// sistema inteiro para liberar um pedido.
func TestAutorizarPedidoEAcaoPropriaDeSuprimentos(t *testing.T) {
	info, _ := acesso.InfoDo(acesso.Suprimentos)
	oferece := false
	for _, a := range info.Acoes {
		oferece = oferece || a == acesso.Autorizar
	}
	if !oferece {
		t.Fatal("Suprimentos não oferece a ação autorizar")
	}
	if c := ClassificarRota("POST", "/api/purchase-order/9/authorize"); c.Modulo != acesso.Suprimentos || c.Acao != acesso.Autorizar {
		t.Errorf("autorizar o pedido: veio %s/%s, queria suprimentos/AUTORIZAR", c.Modulo, c.Acao)
	}
	if c := ClassificarRota("POST", "/api/purchase-order/9/approve"); c.Acao != acesso.Aprovar {
		t.Errorf("aprovar o pedido: veio %s, queria APROVAR", c.Acao)
	}
}

// As rotas antigas da inspeção de recebimento chamam a MESMA decisão de uso do
// lote que a VINS0300 (POST /quality/lotes/{id}/decisao, APROVAR). Com
// incluir/alterar, o inspetor decidia o próprio lote pelo caminho antigo.
func TestRotasAntigasDaDecisaoDoLoteExigemAprovar(t *testing.T) {
	for _, caminho := range []string{
		"/api/procurement/receiving-inspection-orders/7/analysis",
		"/api/procurement/receiving-inspections/7/disposition",
	} {
		if c := ClassificarRota("POST", caminho); c.Modulo != acesso.Qualidade || c.Acao != acesso.Aprovar {
			t.Errorf("POST %s: veio %s/%s, queria qualidade/APROVAR", caminho, c.Modulo, c.Acao)
		}
	}
	if c := ClassificarRota("POST", "/api/procurement/receiving-inspection-orders/7/results"); c.Acao != acesso.IncluirAlterar {
		t.Errorf("registrar resultado é do inspetor: veio %s", c.Acao)
	}
}

// A tolerância da VPCT0100 é o controle que bloqueia a nota acima do pedido:
// quem só cadastra trocava "Bloquear" por "Avisar" e aprovava a própria nota.
// Configurar (e apagar) é de quem aprova; simular continua livre.
func TestToleranciaDeCompraEConfiguradaPorQuemAprova(t *testing.T) {
	for _, caso := range []struct{ metodo, caminho string }{
		{"POST", "/api/purchase-order-tolerances/"},
		{"PUT", "/api/purchase-order-tolerances/"},
		{"DELETE", "/api/purchase-order-tolerances/4"},
	} {
		if c := ClassificarRota(caso.metodo, caso.caminho); c.Modulo != acesso.Suprimentos || c.Acao != acesso.Aprovar {
			t.Errorf("%s %s: veio %s/%s, queria suprimentos/APROVAR", caso.metodo, caso.caminho, c.Modulo, c.Acao)
		}
	}
	if c := ClassificarRota("POST", "/api/purchase-order-tolerances/evaluate"); c.Acao == acesso.Aprovar {
		t.Error("simular a tolerância não pode exigir aprovar")
	}
}

// O valor do índice econômico (IPCA, IGP-M…) entra no reajuste de todo
// contrato que o usa. Lançar ou apagar à mão é de quem aprova; buscar o valor
// oficial (refresh) segue incluir/alterar.
func TestValorDoIndiceEconomicoAMaoExigeAprovar(t *testing.T) {
	for _, caso := range []struct{ metodo, caminho string }{
		{"PUT", "/api/procurement/economic-indices/IPCA/values"},
		{"DELETE", "/api/procurement/economic-indices/IPCA/values/2026-11"},
	} {
		if c := ClassificarRota(caso.metodo, caso.caminho); c.Modulo != acesso.Suprimentos || c.Acao != acesso.Aprovar {
			t.Errorf("%s %s: veio %s/%s, queria suprimentos/APROVAR", caso.metodo, caso.caminho, c.Modulo, c.Acao)
		}
	}
	if c := ClassificarRota("POST", "/api/procurement/economic-indices/refresh"); c.Acao != acesso.IncluirAlterar {
		t.Errorf("buscar o índice oficial: veio %s", c.Acao)
	}
}

// Os campos de origem da linha do pedido de compra (VPDC0200: ordem planejada,
// pedido de venda, OP) e a nota da VFIN0200 buscam nas listas de outros
// módulos: o comprador, o recebimento e o financeiro recebiam 403 e não
// conseguiam vincular a compra à necessidade. A LISTA é de referência; o
// detalhe de cada documento continua no módulo dele.
func TestListasDosCamposDeOrigemSaoDeReferencia(t *testing.T) {
	for _, caminho := range []string{
		"/api/planned-order/list", "/api/production-order/list",
	} {
		if c := ClassificarRota("GET", caminho); !c.LeituraReferencia {
			t.Errorf("GET %s devia ser leitura de referência", caminho)
		}
	}
	// A lista completa das notas de entrada traz CNPJ, impostos e parcelas: não
	// é referência. O campo da VFIN0200 usa a busca enxuta, que é do Financeiro.
	if c := ClassificarRota("GET", "/api/fiscal/entries/list"); c.LeituraReferencia {
		t.Error("a lista completa das notas de entrada ficou aberta a qualquer perfil")
	}
	if c := ClassificarRota("GET", "/api/fiscal/entries/lookup"); c.LeituraReferencia || c.Modulo != acesso.Financeiro || c.Acao != acesso.Ler {
		t.Errorf("busca de notas da VFIN0200: %+v; queria Financeiro, Ler, sem referência", c)
	}
	// O pedido de venda (lista e detalhe) traz preço e cliente: segue do Comercial.
	for _, caminho := range []string{"/api/sales-order/list", "/api/sales-order/55", "/api/production-order/55", "/api/fiscal/entries/55"} {
		if c := ClassificarRota("GET", caminho); c.LeituraReferencia {
			t.Errorf("GET %s abriu o detalhe do documento como referência", caminho)
		}
	}
}
