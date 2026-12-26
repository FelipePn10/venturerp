package middleware

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
)

// Catálogo rota → módulo de permissão. Vale o prefixo mais longo. Toda rota
// autenticada precisa cair em um módulo (ou ser livre): o teste
// TestToRotaTemModuloDePermissao percorre o roteador e falha na rota nova que
// ninguém classificou — assim nenhum endpoint nasce fora do controle de acesso.
var rotasPorModulo = []struct {
	prefixo string
	modulo  acesso.Modulo
}{
	// Comercial
	// Impressões: cada uma no módulo da rotina que ela imprime (sem isto o perfil
	// restrito recebia 403 em toda impressão).
	{"/api/impressao/pedido-venda", acesso.Comercial},
	{"/api/impressao/proposta", acesso.Comercial},
	{"/api/impressao/cliente", acesso.Comercial},
	{"/api/impressao/cotacao", acesso.Suprimentos},
	{"/api/impressao/nota-entrada", acesso.Fiscal},
	{"/api/impressao/contas-receber", acesso.Financeiro},
	{"/api/impressao/contas-pagar", acesso.Financeiro},
	{"/api/impressao/plano-materiais", acesso.Planejamento},
	{"/api/impressao/capacidade", acesso.Planejamento},
	{"/api/impressao/programacao", acesso.Planejamento},
	{"/api/impressao/kardex", acesso.Estoque},
	{"/api/impressao/romaneio", acesso.Estoque},
	{"/api/impressao/custo-producao", acesso.Custos},
	{"/api/sales-order", acesso.Comercial},
	{"/api/sales-quotation", acesso.Comercial},
	{"/api/sales-division", acesso.Comercial},
	{"/api/sales-goals", acesso.Comercial},
	{"/api/representatives", acesso.Comercial},
	{"/api/commercial-commissions", acesso.Comercial},
	{"/api/recurring-sales", acesso.Comercial},
	{"/api/delivery-promise", acesso.Comercial},
	{"/api/delivery-promise-params", acesso.Comercial},
	{"/api/delivery-reschedule", acesso.Comercial},
	{"/api/customers", acesso.Comercial},
	{"/api/restriction", acesso.Comercial},
	{"/api/restriction-reason", acesso.Comercial},
	// Espaço para arquivos (VADM0300): uso, limites (só leitura) e remoção.
	{"/api/arquivos/parametros", acesso.Administracao},
	{"/api/arquivos/espaco", acesso.Administracao},
	// Suprimentos
	{"/api/purchase-order", acesso.Suprimentos},
	{"/api/purchase-order-tolerances", acesso.Suprimentos},
	{"/api/purchase-price-tables", acesso.Suprimentos},
	{"/api/purchase-quotations", acesso.Suprimentos},
	{"/api/purchase-requisitions", acesso.Suprimentos},
	{"/api/suppliers", acesso.Suprimentos},
	{"/api/item-suppliers", acesso.Suprimentos},
	{"/api/item-conversions", acesso.Suprimentos},
	// Catálogo de unidades (VSUP0110, v1.14): nasceu fora do catálogo de rotas,
	// e o perfil de acesso restrito recebia 403 no seletor de unidade de
	// qualquer tela. A gravação é de Suprimentos; a leitura é referência.
	{"/api/units-of-measure", acesso.Suprimentos},
	{"/api/third-party-services", acesso.Suprimentos},
	{"/api/shipping-carriers", acesso.Suprimentos},
	{"/api/procurement", acesso.Suprimentos},
	// Qualidade (inspeção de recebimento, homologação e IQF de fornecedor)
	{"/api/quality", acesso.Qualidade},
	{"/api/procurement/receiving-inspection-orders", acesso.Qualidade},
	{"/api/procurement/receiving-inspection-routes", acesso.Qualidade},
	{"/api/procurement/receiving-inspections", acesso.Qualidade},
	// Divergência do recebimento: o recebimento registra e o comprador decide
	// (VAVR0200) — Suprimentos. A leitura é de referência (qualidade, PCP).
	{"/api/procurement/receiving-divergences", acesso.Suprimentos},
	{"/api/procurement/supplier-homologations", acesso.Qualidade},
	{"/api/procurement/supplier-scorecards", acesso.Qualidade},
	{"/api/procurement/supplier-evaluation", acesso.Qualidade},
	// Estoque, almoxarifado e expedição
	{"/api/stock", acesso.Estoque},
	{"/api/stock-remnants", acesso.Estoque},
	{"/api/inventory", acesso.Estoque},
	{"/api/warehouse", acesso.Estoque},
	{"/api/warehouse-addresses", acesso.Estoque},
	{"/api/estoque", acesso.Estoque},
	{"/api/lot-masks", acesso.Estoque},
	{"/api/shipments", acesso.Estoque},
	{"/api/customer-material", acesso.Estoque},
	// Engenharia
	{"/api/items", acesso.Engenharia},
	{"/api/pdm", acesso.Engenharia},
	{"/api/configurator", acesso.Engenharia},
	{"/api/drawings", acesso.Engenharia},
	{"/api/routing", acesso.Engenharia},
	{"/api/bom-headers", acesso.Engenharia},
	{"/api/machine", acesso.Engenharia},
	// Planejamento
	{"/api/mrp-calculation", acesso.Planejamento},
	{"/api/mrp-reports", acesso.Planejamento},
	{"/api/planning", acesso.Planejamento},
	{"/api/planning-params", acesso.Planejamento},
	{"/api/planning-policy", acesso.Planejamento},
	{"/api/planned-order", acesso.Planejamento},
	{"/api/independent-demand", acesso.Planejamento},
	// Projetos: o pedido de venda, a demanda e a OF apontam para eles; a
	// gravação é do PCP, a leitura é referência (leituraDeReferencia).
	{"/api/projects", acesso.Planejamento},
	{"/api/forecast", acesso.Planejamento},
	{"/api/sales-forecast", acesso.Planejamento},
	{"/api/production-plan", acesso.Planejamento},
	{"/api/crp", acesso.Planejamento},
	{"/api/order-priority", acesso.Planejamento},
	{"/api/item-calendar-promise", acesso.Planejamento},
	{"/api/industrial-calendar", acesso.Planejamento},
	// Produção
	{"/api/production-order", acesso.Producao},
	{"/api/cutting-plans", acesso.Producao},
	{"/api/cutting-settings", acesso.Producao},
	{"/api/aps", acesso.Producao},
	{"/api/tool-production-sheet", acesso.Producao},
	// Manutenção
	{"/api/maintenance", acesso.Manutencao},
	// Assistência
	{"/api/technical-assistance", acesso.Assistencia},
	{"/api/pos-venda", acesso.Assistencia},
	{"/api/devolucoes-venda", acesso.Comercial},
	{"/api/contratos-venda", acesso.Comercial},
	{"/api/parametros-comerciais", acesso.Comercial},
	{"/api/consumer-service", acesso.Assistencia},
	// Fiscal
	{"/api/fiscal", acesso.Fiscal},
	{"/api/fiscal-classifications", acesso.Fiscal},
	{"/api/entry-operations", acesso.Fiscal},
	// A apuração de impostos é rotina fiscal: a tela (VFIN0400) fica na pasta
	// Fiscal, junto do resumo do ICMS, embora a rota more em /api/financial.
	{"/api/financial/apuracao-impostos", acesso.Fiscal},
	// Financeiro
	{"/api/financial", acesso.Financeiro},
	{"/api/integracoes/inter/webhook-registrar", acesso.Financeiro},
	// A condição de pagamento é cadastrada na VFIN0110 (Financeiro); a rota mora no
	// apoio do cliente. A leitura segue livre como referência (pedido, cliente…).
	{"/api/customers/support/payment-conditions", acesso.Financeiro},
	// O tipo de nota fiscal é cadastrado na VFIS0305 (Fiscal); a rota mora no
	// apoio do cliente por compatibilidade. Leitura livre como referência.
	{"/api/customers/support/invoice-types", acesso.Fiscal},
	// Contabilidade
	{"/api/accounting", acesso.Contabilidade},
	{"/api/cost-center", acesso.Contabilidade},
	// Custos
	{"/api/standard-cost", acesso.Custos},
	{"/api/margin", acesso.Custos},
	{"/api/allocations", acesso.Custos},
	{"/api/overhead-allocation", acesso.Custos},
	// Cadastros gerais
	{"/api/enterprise", acesso.Cadastros},
	{"/api/employee", acesso.Cadastros},
	{"/api/employee-rh", acesso.RH},
	{"/api/location", acesso.Cadastros},
	{"/api/notifications", acesso.Cadastros},
	{"/api/setores", acesso.Cadastros},
	{"/api/setores/grupos", acesso.Engenharia},
	{"/api/cnpj", acesso.Cadastros},
	{"/api/reports", acesso.Cadastros},
	// Administração
	{"/api/audit-log", acesso.Administracao},
	{"/api/implantacao", acesso.Administracao},
	{"/api/system", acesso.Administracao},
	{"/api/password-change-requests", acesso.Administracao},
	{"/api/acesso", acesso.Administracao},
	{"/api/aprovacoes", acesso.Administracao},
}

// leituraDeReferencia: consultas (GET) de cadastros que as outras áreas usam
// como pesquisa. Quem tem perfil comercial precisa achar o item no pedido sem
// ganhar acesso à engenharia — ler o cadastro não é poder alterá-lo.
var leituraDeReferencia = []string{
	"/api/items", "/api/pdm", "/api/customers", "/api/projects", "/api/suppliers", "/api/item-suppliers", "/api/item-conversions",
	"/api/warehouse", "/api/warehouse-addresses", "/api/location", "/api/employee", "/api/enterprise",
	"/api/fiscal-classifications", "/api/fiscal/support", "/api/fiscal/reforma/classificacoes", "/api/shipping-carriers",
	"/api/industrial-calendar", "/api/order-priority", "/api/estoque/tipos-movimento", "/api/lot-masks",
	"/api/cost-center", "/api/financial/condicoes-pagamento", "/api/financial/centros-custo", "/api/financial/plano-contas",
	"/api/notifications/alerts", "/api/cnpj", "/api/stock/balances", "/api/routing", "/api/machine",
	"/api/setores", "/api/delivery-promise/lines", "/api/units-of-measure",
	// Documento controlado (desenho, instrução): todo perfil lê — o operador no
	// posto, a engenharia no item, o PCP na OF. Gravar e aprovar é da Qualidade.
	"/api/quality/documentos",
	// Divergências do recebimento: a qualidade, o PCP e o financeiro consultam.
	"/api/procurement/receiving-divergences",
	// Listas dos campos de origem do pedido de compra (VPDC0200). Só a lista;
	// o detalhe fica no módulo do documento. O pedido de venda NÃO entra: traz
	// preço e cliente (informação comercial); a nota de entrada também não
	// (CNPJ, impostos, parcelas) — a VFIN0200 usa a busca enxuta do Financeiro.
	"/api/planned-order/list", "/api/production-order/list",
}

// rotasLivres valem para qualquer usuário autenticado, com ou sem perfil: o
// próprio pedido de troca de senha e a consulta das próprias permissões.
var rotasLivres = []struct {
	metodo string
	padrao *regexp.Regexp
}{
	{http.MethodPost, regexp.MustCompile(`^/api/password-change-requests/?$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/password-change-requests/[^/]+/complete$`)},
	{http.MethodGet, regexp.MustCompile(`^/api/acesso/minhas-permissoes$`)},
	// Preferências de exibição: cada um grava as suas, com qualquer perfil.
	{http.MethodGet, regexp.MustCompile(`^/api/acesso/minhas-preferencias$`)},
	{http.MethodPut, regexp.MustCompile(`^/api/acesso/minhas-preferencias$`)},
	{http.MethodGet, regexp.MustCompile(`^/api/version$`)},
	// Envio de arquivo: quem grava o documento/anexo é que precisa do módulo;
	// subir o conteúdo é livre (limitado pela cota). O download é sempre do
	// módulo dono — não existe rota genérica de leitura de arquivo.
	{http.MethodGet, regexp.MustCompile(`^/api/arquivos/formatos$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/arquivos/envios$`)},
	{http.MethodGet, regexp.MustCompile(`^/api/arquivos/envios/[^/]+$`)},
	{http.MethodPut, regexp.MustCompile(`^/api/arquivos/envios/[^/]+/partes$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/arquivos/envios/[^/]+/concluir$`)},
	{http.MethodDelete, regexp.MustCompile(`^/api/arquivos/envios/[^/]+$`)},
	// Aprovações: quem pode aprovar é decidido pela alçada da política, não
	// pelo módulo — o aprovador de crédito pode ter perfil só financeiro.
	{http.MethodGet, regexp.MustCompile(`^/api/aprovacoes/solicitacoes(/[^/]+)?$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/aprovacoes/solicitacoes/[^/]+/(aprovar|reprovar)$`)},
	// Delegação: o próprio aprovador passa as aprovações nas férias; o caso de
	// uso só deixa o titular (ou o administrador) criar e cancelar.
	{http.MethodGet, regexp.MustCompile(`^/api/aprovacoes/(delegacoes|usuarios)$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/aprovacoes/delegacoes$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/aprovacoes/delegacoes/[^/]+/cancelar$`)},
	// Governança do item: cada área libera a sua visão — a permissão é a do
	// módulo da área, conferida no caso de uso, não a da engenharia.
	{http.MethodGet, regexp.MustCompile(`^/api/items/governanca/(pendentes|itens/[^/]+)$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/items/governanca/itens/[^/]+/(liberacoes|estorno)$`)},
	// Central de pendências do dia: cada cartão é filtrado pelo módulo do perfil
	// no caso de uso (pendencias_uc).
	{http.MethodGet, regexp.MustCompile(`^/api/pendencias/dia$`)},
	// Indicadores: cada bloco aparece para o perfil que lê o módulo dele (indicadores_uc).
	{http.MethodGet, regexp.MustCompile(`^/api/indicadores$`)},
	// O que está ligado: só booleanos, qualquer perfil (as telas escondem o resto).
	{http.MethodGet, regexp.MustCompile(`^/api/integracoes/status$`)},
	// Aviso de pagamento do Banco Inter: servidor a servidor, sem sessão; o
	// segredo vai no caminho e a baixa depende da consulta ao banco.
	{http.MethodPost, regexp.MustCompile(`^/api/integracoes/inter/webhook/[^/]+$`)},
	// Portal do cliente: sem sessão de usuário; o token do link é a credencial.
	{http.MethodGet, regexp.MustCompile(`^/api/portal/[^/]+$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/portal/[^/]+/pedidos/[0-9]+/repetir$`)},
	{http.MethodGet, regexp.MustCompile(`^/api/portal/[^/]+/notas/[^/]+/[^/]+$`)},
}

// acoesEspeciais: rotas que não são inclusão comum — aprovar, autorizar na
// SEFAZ ou executar cálculo. Valem antes da regra pelo método HTTP.
var acoesEspeciais = []struct {
	metodo string
	padrao *regexp.Regexp
	acao   acesso.Acao
}{
	// Aprovação e liberação
	{http.MethodPost, regexp.MustCompile(`^/api/purchase-order/[^/]+/approve$`), acesso.Aprovar},
	// Autorizar a alçada (valor acima do limite ou fornecedor de IQF restrito)
	// é permissão própria — antes só o papel ADMIN autorizava.
	{http.MethodPost, regexp.MustCompile(`^/api/purchase-order/[^/]+/authorize$`), acesso.Autorizar},
	{http.MethodPost, regexp.MustCompile(`^/api/purchase-order/suggestions/[^/]+/approve$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/financial/contas-pagar/[^/]+/(approve|reject)$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/fiscal/entries/[^/]+/approve$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/sales-order/[^/]+/release$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/sales-quotation/[^/]+/release$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/quality/amostragem/estados/liberar$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/quality/lotes/[^/]+/decisao$`), acesso.Aprovar},
	// Rotas antigas que chamam a mesma decisão de uso do lote: sem isto o
	// inspetor decidia o próprio lote pelo caminho de compatibilidade.
	{http.MethodPost, regexp.MustCompile(`^/api/procurement/receiving-inspection-orders/[^/]+/analysis$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/procurement/receiving-inspections/[^/]+/disposition$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/quality/lotes/[^/]+/cancelar$`), acesso.Excluir},
	{http.MethodPost, regexp.MustCompile(`^/api/quality/capas/[^/]+/encerrar$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/quality/capas/[^/]+/cancelar$`), acesso.Excluir},
	{http.MethodPost, regexp.MustCompile(`^/api/quality/instrumentos/[^/]+/baixar$`), acesso.Excluir},
	{http.MethodPost, regexp.MustCompile(`^/api/pos-venda/series/[^/]+/baixa$`), acesso.Excluir},
	{http.MethodPost, regexp.MustCompile(`^/api/pos-venda/os/[^/]+/cancelamento$`), acesso.Excluir},
	{http.MethodPost, regexp.MustCompile(`^/api/items/governanca/itens/[^/]+/status$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/devolucoes-venda/[^/]+/efetivar$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/contratos-venda/[^/]+/situacao$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/devolucoes-venda/[^/]+/cancelamento$`), acesso.Excluir},
	{http.MethodPost, regexp.MustCompile(`^/api/pos-venda/os/[^/]+/faturamento$`), acesso.Aprovar},
	// Tratar a recusa do fornecedor decide o IQF, assume perda ou abre cobrança nova.
	{http.MethodPost, regexp.MustCompile(`^/api/pos-venda/recuperacoes/[^/]+/tratamento$`), acesso.Aprovar},
	// Decidir a divergência do recebimento (VAVR0200) é do comprador; quem
	// recebe só registra.
	{http.MethodPatch, regexp.MustCompile(`^/api/procurement/receiving-divergences/[^/]+/resolution$`), acesso.Aprovar},
	// Ativar, suspender, encerrar ou cancelar o contrato de fornecedor é
	// liberação: o contrato ativo gera pedido aprovado sozinho na alçada.
	{http.MethodPatch, regexp.MustCompile(`^/api/procurement/supplier-contracts/[^/]+/status$`), acesso.Aprovar},
	// O valor do índice econômico entra no reajuste de todo contrato que o usa:
	// lançar ou apagar à mão é de quem aprova (buscar o oficial segue IA).
	{http.MethodPut, regexp.MustCompile(`^/api/procurement/economic-indices/[^/]+/values$`), acesso.Aprovar},
	{http.MethodDelete, regexp.MustCompile(`^/api/procurement/economic-indices/[^/]+/values/[^/]+$`), acesso.Aprovar},
	// A tolerância de compra (VPCT0100) é o controle que bloqueia a nota acima
	// do pedido: configurá-la ou apagá-la é de quem aprova. Simular é livre.
	{http.MethodPost, regexp.MustCompile(`^/api/purchase-order-tolerances(/|)$`), acesso.Aprovar},
	{http.MethodPut, regexp.MustCompile(`^/api/purchase-order-tolerances(/|)$`), acesso.Aprovar},
	{http.MethodDelete, regexp.MustCompile(`^/api/purchase-order-tolerances/[^/]+$`), acesso.Aprovar},
	// Levantar o bloqueio do fornecedor (pedido, recebimento, pagamento) ou do
	// item×fornecedor destrava compra ou pagamento: é de quem aprova. Bloquear
	// segue incluir/alterar.
	{http.MethodPatch, regexp.MustCompile(`^/api/suppliers/[^/]+/unblock$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/item-suppliers/[^/]+/unblock$`), acesso.Aprovar},
	// Homologar o fornecedor e corrigir à mão a nota do IQF (que decide o
	// bloqueio por classe) são decisões da Qualidade; remover a correção volta
	// à nota calculada (excluir).
	{http.MethodPost, regexp.MustCompile(`^/api/procurement/supplier-homologations$`), acesso.Aprovar},
	{http.MethodPut, regexp.MustCompile(`^/api/procurement/supplier-evaluation/corrections$`), acesso.Aprovar},
	// Confirmar a conta bancária do fornecedor libera o pagamento nela.
	{http.MethodPost, regexp.MustCompile(`^/api/suppliers/bank-accounts/[^/]+/confirm$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/quality/certificados/[^/]+/cancelar$`), acesso.Excluir},
	{http.MethodPost, regexp.MustCompile(`^/api/quality/documentos/[^/]+/aprovar$`), acesso.Aprovar},
	{http.MethodPost, regexp.MustCompile(`^/api/password-change-requests/[^/]+/(approve|reject)$`), acesso.Aprovar},
	// Documentos fiscais na SEFAZ / prefeitura
	{http.MethodPost, regexp.MustCompile(`^/api/fiscal/(exits|cte|nfse)/[^/]+/(authorize|cancel)$`), acesso.Autorizar},
	{http.MethodPost, regexp.MustCompile(`^/api/fiscal/exits/[^/]+/carta-correcao$`), acesso.Autorizar},
	{http.MethodPost, regexp.MustCompile(`^/api/fiscal/(inutilizacao|manifestacao)$`), acesso.Autorizar},
	{http.MethodPost, regexp.MustCompile(`^/api/fiscal/recebidas/[^/]+/manifestar$`), acesso.Autorizar},
	{http.MethodPost, regexp.MustCompile(`^/api/fiscal/devolucoes/[^/]+/efetivar$`), acesso.Autorizar},
	// Cálculos do planejamento
	{http.MethodPost, regexp.MustCompile(`^/api/mrp-calculation/run$`), acesso.Executar},
	{http.MethodPost, regexp.MustCompile(`^/api/mrp-calculation/suggestions/[^/]+/firm$`), acesso.Executar},
	{http.MethodPost, regexp.MustCompile(`^/api/planning/run-pipeline$`), acesso.Executar},
	{"", regexp.MustCompile(`^/api/planning/auto-run(/run-now)?$`), acesso.Executar},
	{http.MethodPost, regexp.MustCompile(`^/api/planning/scenarios/[^/]+/(calculate|promote)$`), acesso.Executar},
	{http.MethodPost, regexp.MustCompile(`^/api/crp/calculate$`), acesso.Executar},
}

// ClassificacaoDeRota é o que a rota exige.
type ClassificacaoDeRota struct {
	Livre             bool
	LeituraReferencia bool
	Modulo            acesso.Modulo
	Acao              acesso.Acao
	Conhecida         bool
}

// rotasDeOutroModulo: a rota que, dentro do prefixo de um módulo, é decisão
// de outra área — o prefixo não separa porque o id vem no meio do caminho.
var rotasDeOutroModulo = []struct {
	metodo string
	padrao *regexp.Regexp
	modulo acesso.Modulo
}{
	// Confirmar a conta bancária/PIX do fornecedor (dupla confirmação): o
	// cadastro inclui e altera; quem libera o pagamento nela é o Financeiro.
	{http.MethodPost, regexp.MustCompile(`^/api/suppliers/bank-accounts/[^/]+/confirm$`), acesso.Financeiro},
	// Busca das notas de entrada para o título a pagar (VFIN0200): número,
	// emitente, data e valor — o que o financeiro já vê no título.
	{http.MethodGet, regexp.MustCompile(`^/api/fiscal/entries/lookup$`), acesso.Financeiro},
}

// ClassificarRota decide módulo e ação de uma requisição.
func ClassificarRota(metodo, caminho string) ClassificacaoDeRota {
	caminho = strings.TrimRight(caminho, "/")
	if caminho == "" {
		caminho = "/"
	}
	for _, l := range rotasLivres {
		if l.metodo == metodo && l.padrao.MatchString(caminho) {
			return ClassificacaoDeRota{Livre: true, Conhecida: true}
		}
	}
	var c ClassificacaoDeRota
	melhor := -1
	for _, r := range rotasPorModulo {
		if temPrefixo(caminho, r.prefixo) && len(r.prefixo) > melhor {
			melhor, c.Modulo, c.Conhecida = len(r.prefixo), r.modulo, true
		}
	}
	if !c.Conhecida {
		return c
	}
	for _, o := range rotasDeOutroModulo {
		if o.metodo == metodo && o.padrao.MatchString(caminho) {
			c.Modulo = o.modulo
			break
		}
	}
	for _, e := range acoesEspeciais {
		if (e.metodo == "" || e.metodo == metodo) && e.padrao.MatchString(caminho) {
			c.Acao = e.acao
			return c
		}
	}
	switch metodo {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		c.Acao = acesso.Ler
		for _, p := range leituraDeReferencia {
			if temPrefixo(caminho, p) {
				c.LeituraReferencia = true
				break
			}
		}
	case http.MethodDelete:
		c.Acao = acesso.Excluir
	default:
		c.Acao = acesso.IncluirAlterar
	}
	return c
}

// temPrefixo casa o prefixo por segmento: /api/stock não pega /api/stock-remnants.
func temPrefixo(caminho, prefixo string) bool {
	return caminho == prefixo || strings.HasPrefix(caminho, prefixo+"/")
}

// Catálogo rota → tela, para o módulo em que a tela também é trava do servidor
// (dado pessoal: RH). Vale o prefixo mais longo. Quem tem alguma tela do mesmo
// módulo escolhida no acesso só usa as rotas dessas telas (LGPD: quem lança o
// ponto não lê salário).
var telasPorRota = []struct{ prefixo, tela string }{
	{"/api/employee-rh", "VFUN0100"},
	{"/api/employee-rh/payroll", "VFUN0200"},
	{"/api/employee-rh/provisions", "VFUN0200"},
	{"/api/employee-rh/health/labor-charges", "VFUN0200"},
	{"/api/employee-rh/ponto", "VFUN0300"},
}

func telaDaRota(caminho string) (string, bool) {
	tela, melhor := "", -1
	for _, t := range telasPorRota {
		if temPrefixo(caminho, t.prefixo) && len(t.prefixo) > melhor {
			tela, melhor = t.tela, len(t.prefixo)
		}
	}
	return tela, melhor >= 0
}

// TelaExigida devolve a tela que falta para usar a rota: só quando o acesso
// escolheu alguma tela do módulo da rota e não escolheu a dela.
func TelaExigida(caminho string, telas []string) (string, bool) {
	tela, ok := telaDaRota(strings.TrimRight(caminho, "/"))
	if !ok || len(telas) == 0 {
		return "", false
	}
	modulo := ClassificarRota(http.MethodGet, caminho).Modulo
	escolhidas := map[string]bool{}
	for _, t := range telas {
		escolhidas[t] = true
	}
	limitado := false
	for _, t := range telasPorRota {
		if escolhidas[t.tela] && ClassificarRota(http.MethodGet, t.prefixo).Modulo == modulo {
			limitado = true
			break
		}
	}
	return tela, limitado && !escolhidas[tela]
}
