package lote_uc

import (
	"context"
	"io"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
)

// ─── fila da inspeção (VINS0300) ──────────────────────────────────────────────

// Prioridade do lote na fila: a produção parada esperando o material vem
// primeiro, depois a que vai precisar dele, depois o resto (por espera).
const (
	PrioridadeParada   = "PRODUCAO_PARADA"
	PrioridadeProducao = "PRODUCAO_PRECISA"
	PrioridadeNormal   = "NORMAL"
)

// LoteNaFila: o lote com o que o inspetor precisa para escolher o próximo.
type LoteNaFila struct {
	ID             int64           `json:"id"`
	Numero         int64           `json:"numero"`
	Origem         string          `json:"origem"`
	Status         string          `json:"status"`
	ItemCode       int64           `json:"item_code"`
	ItemNome       string          `json:"item_nome"`
	Unidade        string          `json:"unidade"`
	Quantidade     decimal.Decimal `json:"quantidade"`
	Lote           *string         `json:"lote,omitempty"`
	SupplierCode   *int64          `json:"supplier_code,omitempty"`
	FornecedorNome string          `json:"fornecedor_nome,omitempty"`
	PedidoNumero   *int64          `json:"purchase_order_number,omitempty"`
	NotaFiscal     string          `json:"nota_fiscal,omitempty"`
	OFNumero       *int64          `json:"production_order_number,omitempty"`
	AbertoEm       time.Time       `json:"aberto_em"`
	HorasEsperando int64           `json:"horas_esperando"`
	Decisao        *string         `json:"decisao,omitempty"`
	Pulado         bool            `json:"pulado"`
	AmostraN       *int64          `json:"amostra_n,omitempty"`
	AmostraAc      *int            `json:"amostra_ac,omitempty"`
	Severidade     string          `json:"severidade,omitempty"`
	// Produção que espera o item: OFs abertas com necessidade pendente, quanto
	// falta além do estoque livre e o início mais cedo.
	OFsEsperando int             `json:"ofs_esperando"`
	Falta        decimal.Decimal `json:"falta"`
	PrimeiraOF   *time.Time      `json:"primeira_of,omitempty"`
	Prioridade   string          `json:"prioridade"`
}

// FiltroDaFila: os mesmos da lista, mais a busca por texto.
type FiltroDaFila struct {
	Status       string
	Origem       string
	ItemCode     int64
	SupplierCode int64
}

// PrioridadeDoLote: parada se falta material para OF que já devia ter começado.
func PrioridadeDoLote(falta decimal.Decimal, primeira *time.Time, hoje time.Time) string {
	if !falta.IsPositive() {
		return PrioridadeNormal
	}
	dia := time.Date(hoje.Year(), hoje.Month(), hoje.Day(), 0, 0, 0, 0, hoje.Location())
	if primeira != nil && !primeira.After(dia) {
		return PrioridadeParada
	}
	return PrioridadeProducao
}

var ordemDaPrioridade = map[string]int{PrioridadeParada: 0, PrioridadeProducao: 1, PrioridadeNormal: 2}

// OrdenarFila: aberto primeiro; entre os abertos, prioridade, a OF que começa
// antes e o que espera há mais tempo.
func OrdenarFila(ls []LoteNaFila) {
	sort.SliceStable(ls, func(i, j int) bool {
		a, b := ls[i], ls[j]
		if (a.Status == "ABERTO") != (b.Status == "ABERTO") {
			return a.Status == "ABERTO"
		}
		if a.Status != "ABERTO" {
			return a.AbertoEm.After(b.AbertoEm)
		}
		if pa, pb := ordemDaPrioridade[a.Prioridade], ordemDaPrioridade[b.Prioridade]; pa != pb {
			return pa < pb
		}
		if a.PrimeiraOF != nil && b.PrimeiraOF != nil && !a.PrimeiraOF.Equal(*b.PrimeiraOF) {
			return a.PrimeiraOF.Before(*b.PrimeiraOF)
		}
		if (a.PrimeiraOF == nil) != (b.PrimeiraOF == nil) {
			return a.PrimeiraOF != nil
		}
		return a.AbertoEm.Before(b.AbertoEm)
	})
}

// ─── contexto do lote ─────────────────────────────────────────────────────────

type ProcedimentoDoLote struct {
	Codigo          string `json:"codigo"`
	Descricao       string `json:"descricao"`
	Tipo            string `json:"tipo"`
	Nivel           string `json:"nivel"`
	NQA             string `json:"nqa"`
	PermiteAtenuada bool   `json:"permite_atenuada"`
	SkipApos        *int   `json:"skip_apos,omitempty"`
	SkipFrequencia  *int   `json:"skip_frequencia,omitempty"`
	AmostraFixa     *int64 `json:"amostra_fixa,omitempty"`
}

type EstadoDaAmostragem struct {
	Severidade         string `json:"severidade"`
	Pontuacao          int    `json:"pontuacao"`
	Suspensa           bool   `json:"suspensa"`
	AceitosSeguidos    int    `json:"aceitos_seguidos"`
	LotesDesdeInspecao int    `json:"lotes_desde_inspecao"`
}

type LoteAnterior struct {
	ID         int64           `json:"id"`
	Numero     int64           `json:"numero"`
	Em         time.Time       `json:"em"`
	Quantidade decimal.Decimal `json:"quantidade"`
	Decisao    string          `json:"decisao"`
	Rejeitada  decimal.Decimal `json:"rejeitada"`
	Pulado     bool            `json:"pulado"`
}

type ResumoDoHistorico struct {
	Lotes      int `json:"lotes"`
	Aceitos    int `json:"aceitos"`
	Rejeitados int `json:"rejeitados"`
}

type OFQueEspera struct {
	ID       int64           `json:"id"`
	Numero   int64           `json:"numero"`
	Inicio   *time.Time      `json:"inicio,omitempty"`
	Pendente decimal.Decimal `json:"pendente"`
}

type FotoDaChegada struct {
	ArquivoID    uuid.UUID `json:"arquivo_id"`
	Nome         string    `json:"nome"`
	TipoConteudo string    `json:"tipo_conteudo"`
	Legenda      string    `json:"legenda,omitempty"`
	Em           time.Time `json:"em"`
}

type DivergenciaDoLote struct {
	ID                 int64  `json:"id"`
	Situacao           string `json:"situacao"`
	ReclamacaoID       *int64 `json:"reclamacao_id,omitempty"`
	ReclamacaoNumero   *int64 `json:"reclamacao_numero,omitempty"`
	ReclamacaoSituacao string `json:"reclamacao_situacao,omitempty"`
}

type CapaDoLote struct {
	ID     int64  `json:"id"`
	Numero int64  `json:"numero"`
	Titulo string `json:"titulo"`
	Status string `json:"status"`
}

// ContextoDoLote: o que o inspetor consulta para decidir — o plano de
// amostragem, o histórico do item com o fornecedor, quem espera o material, as
// fotos da chegada, e o que já nasceu da rejeição (reclamação, NC, CAPA).
type ContextoDoLote struct {
	Procedimento *ProcedimentoDoLote `json:"procedimento,omitempty"`
	Estado       *EstadoDaAmostragem `json:"estado,omitempty"`
	Historico    []LoteAnterior      `json:"historico"`
	Resumo       ResumoDoHistorico   `json:"resumo"`
	OFs          []OFQueEspera       `json:"ofs"`
	Fotos        []FotoDaChegada     `json:"fotos"`
	Divergencia  *DivergenciaDoLote  `json:"divergencia,omitempty"`
	NCs          []int64             `json:"ncs"`
	CAPAs        []CapaDoLote        `json:"capas"`
}

// FonteDaFila: as consultas da fila e do contexto, na empresa da sessão.
type FonteDaFila interface {
	Fila(ctx context.Context, f FiltroDaFila) ([]LoteNaFila, error)
	Contexto(ctx context.Context, loteID int64) (*ContextoDoLote, error)
	// FotoDoLote: a foto é da conferência da chegada deste lote.
	FotoDoLote(ctx context.Context, loteID int64, arquivo uuid.UUID) (bool, error)
}

// LeitorDeArquivos abre o conteúdo guardado.
type LeitorDeArquivos interface {
	Abrir(ctx context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error)
}

func (uc *UseCase) agora() time.Time {
	if uc.Agora != nil {
		return uc.Agora()
	}
	return time.Now()
}

// Fila: os lotes com a prioridade calculada, na ordem de trabalho.
func (uc *UseCase) Fila(ctx context.Context, f FiltroDaFila) ([]LoteNaFila, error) {
	if uc.Fonte == nil {
		return nil, errorsuc.NewValidationError("a fila da inspeção não está disponível")
	}
	ls, err := uc.Fonte.Fila(ctx, f)
	if err != nil {
		return nil, err
	}
	hoje := uc.agora()
	for i := range ls {
		if ls[i].Status == "ABERTO" {
			ls[i].Prioridade = PrioridadeDoLote(ls[i].Falta, ls[i].PrimeiraOF, hoje)
		} else {
			ls[i].Prioridade = PrioridadeNormal
		}
	}
	OrdenarFila(ls)
	return ls, nil
}

func (uc *UseCase) Contexto(ctx context.Context, id int64) (*ContextoDoLote, error) {
	if uc.Fonte == nil {
		return nil, errorsuc.NewValidationError("o contexto do lote não está disponível")
	}
	return uc.Fonte.Contexto(ctx, id)
}

// AbrirFoto: só a foto da chegada deste lote.
func (uc *UseCase) AbrirFoto(ctx context.Context, id int64, arq uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if uc.Fonte == nil || uc.Arquivos == nil {
		return nil, nil, errorsuc.NewValidationError("arquivos indisponíveis")
	}
	ok, err := uc.Fonte.FotoDoLote(ctx, id, arq)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, errorsuc.NewNotFoundError("a foto não é da chegada deste lote")
	}
	return uc.Arquivos.Abrir(ctx, arq)
}
