// Package ofdocumento: os documentos controlados que valem para uma OF, a
// revisão congelada na liberação e a ciência do operador.
package ofdocumento

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/FelipePn10/panossoerp/internal/domain/quality/documento"
)

// Documento é um documento na OF: a revisão congelada (ou, antes da
// liberação, a vigente que será congelada) e onde ele vale.
type Documento struct {
	// ID da linha congelada; 0 enquanto a OF não foi liberada (prévia).
	ID          int64  `json:"id"`
	DocumentoID int64  `json:"documento_id"`
	Codigo      string `json:"codigo"`
	Titulo      string `json:"titulo"`
	Tipo        string `json:"tipo"`
	documento.Distribuicao
	Origem string `json:"origem"`
	// Etapa da OF; nil = vale para a OF toda.
	EtapaID   *int64 `json:"etapa_id,omitempty"`
	Sequencia *int16 `json:"sequencia,omitempty"`
	EtapaNome string `json:"etapa_nome,omitempty"`

	RevisaoID int64                        `json:"revisao_id"`
	Revisao   int                          `json:"revisao"`
	Conteudo  *string                      `json:"conteudo,omitempty"`
	Arquivos  []documento.ArquivoDaRevisao `json:"arquivos"`
	// RevisaoVigente agora (diferente de Revisao = saiu revisão nova).
	RevisaoVigente *int       `json:"revisao_vigente,omitempty"`
	CongeladoEm    *time.Time `json:"congelado_em,omitempty"`
	// CienciaEm do usuário que consulta, para a revisão congelada.
	CienciaEm *time.Time `json:"ciencia_em,omitempty"`
}

// RevisaoNova: a OF trabalha com uma revisão que já não é a vigente.
func (d Documento) RevisaoNova() bool {
	return d.RevisaoVigente != nil && *d.RevisaoVigente != d.Revisao
}

// CienciaPendente: o documento pede ciência e o usuário ainda não a deu para
// esta revisão.
func (d Documento) CienciaPendente() bool { return d.ExigeCiencia && d.CienciaEm == nil }

// ValeNaEtapa: documento da OF toda ou da própria etapa.
func (d Documento) ValeNaEtapa(etapa int64) bool { return d.EtapaID == nil || *d.EtapaID == etapa }

// Candidato é um documento vinculado ao item/etapas/planos da OF, antes de
// consolidar (o mesmo documento pode chegar por vários caminhos).
type Candidato struct {
	DocumentoID int64
	EtapaID     *int64
	Origem      string
	Codigo      string
	// TemVigente / ExigeVigente decidem se a OF pode ser liberada.
	TemVigente   bool
	ExigeVigente bool
}

var prioridadeOrigem = map[string]int{"ITEM": 0, "PLANO_INSPECAO": 1, "ETAPA": 2, "OPERACAO": 3}

// Consolidar deixa uma entrada por documento e etapa: documento que vale para
// a OF toda (vínculo no item) não se repete nas etapas; o mesmo documento por
// etapa e por operação na mesma etapa fica uma vez (a origem mais específica do
// cadastro vence na ordem ITEM, PLANO, ETAPA, OPERAÇÃO).
func Consolidar(cs []Candidato) []Candidato {
	todaOF := map[int64]bool{}
	for _, c := range cs {
		if c.EtapaID == nil {
			todaOF[c.DocumentoID] = true
		}
	}
	type chave struct{ doc, etapa int64 }
	melhor := map[chave]Candidato{}
	for _, c := range cs {
		if c.EtapaID != nil && todaOF[c.DocumentoID] {
			continue
		}
		k := chave{c.DocumentoID, 0}
		if c.EtapaID != nil {
			k.etapa = *c.EtapaID
		}
		if atual, ok := melhor[k]; !ok || prioridadeOrigem[c.Origem] < prioridadeOrigem[atual.Origem] {
			melhor[k] = c
		}
	}
	out := make([]Candidato, 0, len(melhor))
	for _, c := range melhor {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DocumentoID != out[j].DocumentoID {
			return out[i].DocumentoID < out[j].DocumentoID
		}
		return etapaOuZero(out[i].EtapaID) < etapaOuZero(out[j].EtapaID)
	})
	return out
}

func etapaOuZero(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// ConferirLiberacao recusa a liberação quando um documento marcado "exigir
// vigente para a OF" não tem revisão vigente.
func ConferirLiberacao(cs []Candidato) error {
	var faltam []string
	vistos := map[int64]bool{}
	for _, c := range cs {
		if c.ExigeVigente && !c.TemVigente && !vistos[c.DocumentoID] {
			vistos[c.DocumentoID] = true
			faltam = append(faltam, c.Codigo)
		}
	}
	if len(faltam) == 0 {
		return nil
	}
	sort.Strings(faltam)
	return domainerr.NewValidation(fmt.Sprintf("a OF não pode ser liberada: sem revisão vigente em %s (aprove a revisão do documento antes)",
		strings.Join(faltam, ", ")))
}

// ConferirInicioDaEtapa recusa o início da etapa enquanto houver documento
// com ciência pendente para quem vai executá-la.
func ConferirInicioDaEtapa(docs []Documento, etapa int64) error {
	var faltam []string
	for _, d := range docs {
		if d.ValeNaEtapa(etapa) && d.CienciaPendente() {
			faltam = append(faltam, fmt.Sprintf("%s rev. %d", d.Codigo, d.Revisao))
		}
	}
	if len(faltam) == 0 {
		return nil
	}
	return domainerr.NewValidation("antes de iniciar a etapa, confirme a leitura de: " + strings.Join(faltam, ", "))
}

// MotivoDaAtualizacao confere o motivo da troca de revisão numa OF liberada.
func MotivoDaAtualizacao(m string) (string, error) {
	m = strings.TrimSpace(m)
	if len([]rune(m)) < 5 {
		return "", domainerr.NewValidation("informe o motivo da atualização dos documentos da OF (pelo menos 5 caracteres)")
	}
	return m, nil
}

// Evento: troca de revisão numa OF liberada (trilha).
type Evento struct {
	Codigo      string    `json:"codigo"`
	RevisaoDe   *int      `json:"revisao_de,omitempty"`
	RevisaoPara int       `json:"revisao_para"`
	Motivo      string    `json:"motivo"`
	Usuario     string    `json:"usuario"`
	Em          time.Time `json:"em"`
}

type Repository interface {
	Eventos(ctx context.Context, ordem int64) ([]Evento, error)
	// Candidatos lê os documentos ativos vinculados ao item, às etapas, às
	// operações e aos planos de inspeção da OF.
	Candidatos(ctx context.Context, ordem int64) ([]Candidato, error)
	// Congelar grava a revisão vigente dos candidatos (substitui o congelado
	// anterior enquanto a OF não estiver em andamento).
	Congelar(ctx context.Context, ordem int64, cs []Candidato, ator uuid.UUID) error
	// Listar devolve os documentos da OF: congelados (OF liberada) ou a prévia.
	Listar(ctx context.Context, ordem int64, usuario uuid.UUID) ([]Documento, error)
	// DaEtapa devolve os documentos congelados que valem na etapa da OF.
	DaEtapa(ctx context.Context, etapa int64, usuario uuid.UUID) ([]Documento, error)
	Ciencia(ctx context.Context, ordem, linha int64, usuario uuid.UUID) error
	// Atualizar troca para a revisão vigente as linhas congeladas com revisão
	// antiga (e congela documentos novos); apaga a ciência das trocadas e
	// registra a trilha. Devolve quantos documentos mudaram.
	Atualizar(ctx context.Context, ordem int64, cs []Candidato, motivo string, ator uuid.UUID) (int, error)
}
