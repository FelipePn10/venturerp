// Package recuperacao: a reclamação ao fornecedor (VATC0320). Nasce na
// garantia (o custo do componente que falhou no cliente), na doca (falta,
// avaria, item errado ou excesso na entrega) ou na inspeção de recebimento —
// sempre com o que a empresa exige, o prazo de resposta e as provas.
package recuperacao

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

const (
	Reclamada  = "RECLAMADA"
	Aceita     = "ACEITA"
	Recusada   = "RECUSADA"
	Recuperada = "RECUPERADA"
)

var Formas = []string{"NOTA_CREDITO", "DEBITO", "REPOSICAO", "DESCONTO"}

// Origem da reclamação.
const (
	OrigemGarantia = "GARANTIA"
	OrigemDoca     = "DOCA"
	OrigemInspecao = "INSPECAO"
)

// Exigências: o que a empresa pede ao fornecedor.
var Exigencias = []string{"TROCA", "DEVOLUCAO_CREDITO", "ABATIMENTO", "RESSARCIMENTO"}

func RotuloExigencia(e string) string {
	switch e {
	case "TROCA":
		return "troca do material (reposição sem custo)"
	case "DEVOLUCAO_CREDITO":
		return "devolução do material com crédito do valor"
	case "ABATIMENTO":
		return "abatimento no valor da nota"
	case "RESSARCIMENTO":
		return "ressarcimento do custo"
	}
	return strings.ToLower(e)
}

// DivergenciaReclamada: a divergência da doca (ou da inspeção) que a
// reclamação cobra, com a quantidade e o valor pelo preço do pedido.
type DivergenciaReclamada struct {
	ID            int64           `json:"id"`
	Linha         *int64          `json:"purchase_order_item_code,omitempty"`
	ItemCode      int64           `json:"item_code"`
	ItemNome      string          `json:"item_nome,omitempty"`
	Unidade       string          `json:"unidade,omitempty"`
	Tipo          string          `json:"tipo"`
	Esperado      decimal.Decimal `json:"esperado"`
	Encontrado    decimal.Decimal `json:"encontrado"`
	Quantidade    decimal.Decimal `json:"quantidade"`
	PrecoUnitario decimal.Decimal `json:"preco_unitario"`
	Valor         decimal.Decimal `json:"valor"`
	Observacao    string          `json:"observacao,omitempty"`
	ConferenciaID *int64          `json:"conferencia_id,omitempty"`
	Lote          string          `json:"lote,omitempty"`
	RegistradaEm  time.Time       `json:"registrada_em"`
	RegistradaPor string          `json:"registrada_por,omitempty"`
}

// QuantidadeReclamada: avaria cobra o avariado; reprovado na inspeção, o reprovado; falta, o que faltou; item
// errado, tudo o que chegou; excesso, o que passou (a retirar, sem valor).
func QuantidadeReclamada(tipo string, esperado, encontrado decimal.Decimal) decimal.Decimal {
	var q decimal.Decimal
	switch tipo {
	case "DAMAGE", "WRONG_ITEM", "QUALITY":
		q = encontrado
	case "SHORTAGE":
		q = esperado.Sub(encontrado)
	case "EXCESS":
		q = encontrado.Sub(esperado)
	}
	if q.IsNegative() {
		return decimal.Zero
	}
	return q
}

// ValorReclamado: quantidade × preço do pedido; o excesso não tem valor.
func ValorReclamado(tipo string, quantidade, preco decimal.Decimal) decimal.Decimal {
	if tipo == "EXCESS" {
		return decimal.Zero
	}
	return quantidade.Mul(preco).Round(2)
}

// Prova: foto, vídeo ou documento da reclamação — tirado na conferência da
// doca ou juntado depois.
type Prova struct {
	ID           *int64    `json:"id,omitempty"`
	ArquivoID    uuid.UUID `json:"arquivo_id"`
	Nome         string    `json:"nome"`
	TipoConteudo string    `json:"tipo_conteudo"`
	Tipo         string    `json:"tipo"`
	Legenda      string    `json:"legenda,omitempty"`
	Origem       string    `json:"origem"`
	Linha        *int64    `json:"purchase_order_item_code,omitempty"`
	CriadoEm     time.Time `json:"criado_em"`
	CriadoPor    string    `json:"criado_por,omitempty"`
}

// Abatimento: para onde foi o ressarcimento em dinheiro — o título a pagar
// do pedido que ele abateu, ou o crédito a receber do fornecedor.
type Abatimento struct {
	Tipo         string          `json:"tipo"` // TITULO | CREDITO | DEVOLUCAO | DESCONTADO_NA_DEVOLUCAO
	Documento    string          `json:"documento"`
	Vencimento   *time.Time      `json:"vencimento,omitempty"`
	Valor        decimal.Decimal `json:"valor"`
	QuitouTitulo bool            `json:"quitou_titulo"`
	Em           time.Time       `json:"em"`
}

type Reclamacao struct {
	ID              int64                  `json:"id"`
	Numero          int64                  `json:"numero"`
	SupplierCode    int64                  `json:"supplier_code"`
	FornecedorNome  string                 `json:"fornecedor_nome,omitempty"`
	OSID            *int64                 `json:"os_id,omitempty"`
	OSNumero        *int64                 `json:"os_numero,omitempty"`
	CallCode        *int64                 `json:"call_code,omitempty"`
	CallNumero      *int64                 `json:"call_number,omitempty"`
	ItemCode        *int64                 `json:"item_code,omitempty"`
	ItemNome        string                 `json:"item_nome,omitempty"`
	CapaID          *int64                 `json:"capa_id,omitempty"`
	Origem          string                 `json:"origem"`
	PedidoCompra    *int64                 `json:"purchase_order_code,omitempty"`
	PedidoNumero    *int64                 `json:"purchase_order_number,omitempty"`
	Exigencia       *string                `json:"exigencia,omitempty"`
	PrazoResposta   *time.Time             `json:"prazo_resposta,omitempty"`
	EnviadaEm       *time.Time             `json:"enviada_em,omitempty"`
	Vencida         bool                   `json:"vencida"`
	Divergencias    []DivergenciaReclamada `json:"divergencias,omitempty"`
	Provas          []Prova                `json:"provas,omitempty"`
	Abatimentos     []Abatimento           `json:"abatimentos,omitempty"`
	Motivo          string                 `json:"motivo"`
	ValorReclamado  decimal.Decimal        `json:"valor_reclamado"`
	ValorRecuperado decimal.Decimal        `json:"valor_recuperado"`
	Situacao        string                 `json:"situacao"`
	Forma           *string                `json:"forma,omitempty"`
	Documento       *string                `json:"documento,omitempty"`
	Resposta        *string                `json:"resposta,omitempty"`
	RecuperadoEm    *time.Time             `json:"recuperado_em,omitempty"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`
	// Tratamento da recusa: desfecho, contestações, a reclamação de origem
	// (na da transportadora) e o histórico.
	Desfecho               *string     `json:"desfecho,omitempty"`
	Contestacoes           int         `json:"contestacoes"`
	OrigemRecuperacaoID    *int64      `json:"origem_recuperacao_id,omitempty"`
	OrigemNumero           *int64      `json:"origem_numero,omitempty"`
	TransportadoraID       *int64      `json:"shipping_carrier_id,omitempty"`
	TransportadoraSugerida *int64      `json:"transportadora_sugerida,omitempty"`
	Tratativas             []Tratativa `json:"tratativas,omitempty"`
}

func Rotulo(s string) string {
	switch s {
	case Reclamada:
		return "reclamada"
	case Aceita:
		return "aceita pelo fornecedor"
	case Recusada:
		return "recusada pelo fornecedor"
	case Recuperada:
		return "recuperada"
	}
	return strings.ToLower(s)
}

// ConferirAbertura: fornecedor e motivo sempre; na garantia, o valor
// reclamado positivo; na doca e na inspeção, a exigência e ao menos uma
// divergência (o valor sai delas e pode ser zero, como no excesso).
func (r Reclamacao) ConferirAbertura() error {
	if r.SupplierCode <= 0 {
		return domainerr.NewValidation("informe o fornecedor")
	}
	if strings.TrimSpace(r.Motivo) == "" {
		return domainerr.NewValidation("descreva a falha que o fornecedor deve ressarcir")
	}
	switch r.Origem {
	case "", OrigemGarantia:
		// A garantia cobra a falha registrada numa ordem de serviço.
		if r.OSID == nil {
			return domainerr.NewValidation("a reclamação de garantia nasce da ordem de serviço concluída (VATC0300): informe a OS")
		}
		if !r.ValorReclamado.IsPositive() {
			return domainerr.NewValidation("informe o valor reclamado")
		}
	case OrigemDoca, OrigemInspecao:
		if r.Exigencia == nil || !exigenciaValida(*r.Exigencia) {
			return domainerr.NewValidation("informe o que a empresa exige do fornecedor (troca, devolução com crédito, abatimento ou ressarcimento)")
		}
		if len(r.Divergencias) == 0 {
			return domainerr.NewValidation("escolha as divergências que a reclamação cobra")
		}
		if r.ValorReclamado.IsNegative() {
			return domainerr.NewValidation("o valor reclamado não pode ser negativo")
		}
	default:
		return domainerr.NewValidation("origem da reclamação inválida")
	}
	if r.Exigencia != nil && !exigenciaValida(*r.Exigencia) {
		return domainerr.NewValidation("exigência inválida")
	}
	return nil
}

func exigenciaValida(e string) bool {
	for _, x := range Exigencias {
		if x == e {
			return true
		}
	}
	return false
}

// Resposta do fornecedor ou registro do ressarcimento.
type Mudanca struct {
	Para            string
	Resposta        *string
	ValorRecuperado decimal.Decimal
	Forma           *string
	Documento       *string
	RecuperadoEm    *time.Time
	Por             *uuid.UUID
}

func formaValida(f string) bool {
	for _, x := range Formas {
		if x == f {
			return true
		}
	}
	return false
}

// Conferir a mudança a partir da situação atual e do valor reclamado.
// AbateNoFinanceiro: o ressarcimento em dinheiro sobre o que já se deve ao
// fornecedor (nota de crédito, débito em título) abate o título do pedido.
// Reposição resolve sem dinheiro; desconto em compra vale na próxima compra.
func (m Mudanca) AbateNoFinanceiro() bool {
	return m.Para == Recuperada && m.Forma != nil && (*m.Forma == "NOTA_CREDITO" || *m.Forma == "DEBITO") && m.ValorRecuperado.IsPositive()
}

// RECLAMADA → ACEITA | RECUSADA | RECUPERADA; ACEITA → RECUPERADA | RECUSADA.
// Recusada e recuperada são finais.
func (m Mudanca) Conferir(atual string, reclamado decimal.Decimal) error {
	permitido := map[string][]string{Reclamada: {Aceita, Recusada, Recuperada}, Aceita: {Recuperada, Recusada}}
	ok := false
	for _, p := range permitido[atual] {
		if p == m.Para {
			ok = true
		}
	}
	if !ok {
		return domainerr.NewValidation(fmt.Sprintf("a reclamação está %s e não pode ficar %s", Rotulo(atual), Rotulo(m.Para)))
	}
	switch m.Para {
	case Recusada:
		if m.Resposta == nil || strings.TrimSpace(*m.Resposta) == "" {
			return domainerr.NewValidation("registre a resposta do fornecedor para a recusa")
		}
	case Recuperada:
		if m.ValorRecuperado.IsNegative() {
			return domainerr.NewValidation("o valor recuperado não pode ser negativo")
		}
		// A troca (reposição do material) resolve sem dinheiro.
		reposicao := m.Forma != nil && *m.Forma == "REPOSICAO"
		if !m.ValorRecuperado.IsPositive() && !reposicao {
			return domainerr.NewValidation("informe o valor recuperado")
		}
		if m.ValorRecuperado.GreaterThan(reclamado) {
			return domainerr.NewValidation("o valor recuperado não pode passar do reclamado")
		}
		if m.Forma == nil || !formaValida(*m.Forma) {
			return domainerr.NewValidation("informe como o fornecedor ressarciu (nota de crédito, débito, reposição ou desconto)")
		}
		if m.RecuperadoEm == nil {
			return domainerr.NewValidation("informe a data do ressarcimento")
		}
	}
	return nil
}

type Filtro struct {
	Situacao   string
	Fornecedor *int64
	OSID       *int64
	Origem     string
	Pedido     *int64
	// Vencidas: reclamadas, sem resposta, com o prazo passado.
	Vencidas bool
}

// DadosDaImpressao: o que o PDF da reclamação mostra além da reclamação.
type DadosDaImpressao struct {
	FornecedorNome, FornecedorFantasia, FornecedorDocumento string
	FornecedorCidade, FornecedorUF, FornecedorEmail         string
	// Notas: notas de entrada (número/série) do pedido da reclamação.
	Notas []string
}

// DivergenciaLivre: divergência da doca ainda não cobrada em reclamação.
type DivergenciaLivre struct {
	DivergenciaReclamada
	PurchaseOrderCode int64  `json:"purchase_order_code"`
	PedidoNumero      int64  `json:"purchase_order_number"`
	SupplierCode      int64  `json:"supplier_code"`
	FornecedorNome    string `json:"fornecedor_nome,omitempty"`
}

// ChamadoCAPA: o que a CAPA da reclamação do cliente herda do chamado.
type ChamadoCAPA struct {
	CallCode     int64
	CallNumber   int64
	CustomerCode int64
	Assunto      string
	CapaID       *int64
	// Itens do chamado (código do item do chamado → item).
	Itens map[int64]int64
}

type Repository interface {
	Abrir(ctx context.Context, r *Reclamacao, por *uuid.UUID) error
	Obter(ctx context.Context, id int64) (*Reclamacao, error)
	Listar(ctx context.Context, f Filtro) ([]Reclamacao, error)
	// Mudar trava a reclamação, confere a mudança pelo domínio e grava.
	Mudar(ctx context.Context, id int64, m Mudanca) error
	ChamadoParaCAPA(ctx context.Context, callCode int64) (*ChamadoCAPA, error)
	// VincularCAPA liga a CAPA ao chamado que ainda não tem CAPA.
	VincularCAPA(ctx context.Context, callCode, capaID int64) error

	// DivergenciasParaReclamar: as divergências escolhidas, desta empresa,
	// com quantidade e preço do pedido (ou erro se alguma já está reclamada).
	DivergenciasParaReclamar(ctx context.Context, ids []int64) ([]DivergenciaLivre, error)
	DivergenciasLivres(ctx context.Context, pedido, fornecedor *int64) ([]DivergenciaLivre, error)
	// DiaUtil: o n-ésimo dia útil depois de "de" pelo calendário da empresa
	// (sem calendário, segunda a sexta).
	DiaUtil(ctx context.Context, de time.Time, n int) (time.Time, error)
	DadosParaImpressao(ctx context.Context, r *Reclamacao) (*DadosDaImpressao, error)
	JuntarProva(ctx context.Context, id int64, arquivo uuid.UUID, legenda *string, por *uuid.UUID) error
	TirarProva(ctx context.Context, id, provaID int64) error
	MarcarEnviada(ctx context.Context, id int64, por *uuid.UUID) error
	// TratarRecusa trava a reclamação, confere o tratamento pelo domínio e
	// grava o desfecho e o que ele faz nas divergências (e a reclamação da
	// transportadora), numa transação.
	TratarRecusa(ctx context.Context, id int64, t Tratamento, hoje time.Time) error
}
