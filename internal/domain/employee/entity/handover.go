package entity

import (
	"time"

	"github.com/google/uuid"
)

// Desligamento assistido: o que está nas mãos do funcionário e pode passar para
// outro antes de ele sair. Histórico (apontamentos, horas, inspeções feitas)
// fica com quem fez — só o que está EM ABERTO muda de dono.

// HandoverKind é um tipo de pendência.
type HandoverKind string

const (
	HandoverSubordinates    HandoverKind = "SUBORDINADOS"
	HandoverItemBuyer       HandoverKind = "COMPRADOR_ITEM"
	HandoverPurchaseOrder   HandoverKind = "PEDIDO_COMPRA"
	HandoverPurchaseRequest HandoverKind = "SOLICITACAO_COMPRA"
	HandoverMaterialRequest HandoverKind = "REQUISICAO_MATERIAL"
	HandoverServiceOrder    HandoverKind = "ORDEM_SERVICO"
	HandoverServiceCall     HandoverKind = "CHAMADO"
	HandoverProductionOrder HandoverKind = "ORDEM_PRODUCAO"
	HandoverPlannedOrder    HandoverKind = "ORDEM_PLANEJADA"
	HandoverMachine         HandoverKind = "MANUTENCAO_MAQUINA"
	HandoverWarranty        HandoverKind = "GARANTIA"
	HandoverApprovalLevel   HandoverKind = "ALCADA"
	HandoverPendingApproval HandoverKind = "APROVACAO_PENDENTE"
	HandoverItemPlanner     HandoverKind = "PLANEJADOR_ITEM"
	HandoverInspectionLot   HandoverKind = "LOTE_INSPECAO"
	HandoverShipment        HandoverKind = "ROMANEIO"
	// Só devolução: EPI é pessoal e a ferramenta volta à ferramentaria.
	HandoverEPI  HandoverKind = "EPI"
	HandoverTool HandoverKind = "FERRAMENTA"
)

// HandoverKindInfo descreve o tipo para a tela e a regra de quem pode receber.
type HandoverKindInfo struct {
	Kind  HandoverKind
	Label string
	// Role: papel que quem recebe precisa ter valendo hoje ("" = qualquer um).
	Role string
	// NeedsLogin: o destino precisa de login (alçadas e aprovações são por usuário).
	NeedsLogin bool
	// ReturnOnly: não passa para outra pessoa; é devolvido na aba própria.
	ReturnOnly bool
}

// HandoverKinds, na ordem da tela.
var HandoverKinds = []HandoverKindInfo{
	{HandoverSubordinates, "Subordinados (passam a responder ao novo gestor)", "", false, false},
	{HandoverItemBuyer, "Itens em que é o comprador", RoleComprador, false, false},
	{HandoverItemPlanner, "Itens em que é o planejador (PCP)", RolePlanejador, false, false},
	{HandoverPurchaseOrder, "Pedidos de compra em aberto como comprador", RoleComprador, false, false},
	{HandoverPurchaseRequest, "Solicitações de compra em aberto", "", false, false},
	{HandoverMaterialRequest, "Requisições ao almoxarifado em aberto", "", false, false},
	{HandoverServiceOrder, "Ordens de serviço em aberto como técnico", RoleTecnico, false, false},
	{HandoverServiceCall, "Chamados de SAC em aberto", "", false, false},
	{HandoverProductionOrder, "Ordens de produção em aberto como responsável", "", false, false},
	{HandoverPlannedOrder, "Ordens planejadas como planejador", RolePlanejador, false, false},
	{HandoverMachine, "Máquinas e serviços de manutenção sob sua responsabilidade", RoleManutentor, false, false},
	{HandoverWarranty, "Responsável de garantia da assistência técnica", "", false, false},
	{HandoverInspectionLot, "Lotes de inspeção abertos como inspetor", RoleInspetor, false, false},
	{HandoverShipment, "Romaneios e cargas a sair como motorista", RoleMotorista, false, false},
	{HandoverApprovalLevel, "Níveis de alçada em que é o aprovador", "", true, false},
	{HandoverPendingApproval, "Aprovações por centro de custo esperando por ele", "", true, false},
	{HandoverEPI, "EPIs em uso (devolva na aba EPI)", "", false, true},
	{HandoverTool, "Ferramentas em posse (devolva na aba Ferramentas)", "", false, true},
}

// HandoverInfo devolve a descrição do tipo (ok=false se não existe).
func HandoverInfo(k HandoverKind) (HandoverKindInfo, bool) {
	for _, i := range HandoverKinds {
		if i.Kind == k {
			return i, true
		}
	}
	return HandoverKindInfo{}, false
}

// Pendency é um grupo de pendências do funcionário: quantas e algumas para
// conferir na tela.
type Pendency struct {
	Kind    HandoverKind
	Label   string
	Role    string
	Count   int64
	Samples []string
}

// HandoverPerson identifica o funcionário (de quem sai ou quem recebe).
// Leaver é quem saiu (ou tem saída marcada) há até um ano: o RH acompanha o
// que ficou com ele mesmo depois do desligamento.
type Leaver struct {
	HandoverPerson
	Name            string
	TerminationDate time.Time
	Scheduled       bool // a data ainda não chegou
}

type HandoverPerson struct {
	ID     int64
	Code   int64
	UserID *uuid.UUID
}
