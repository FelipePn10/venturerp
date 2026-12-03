package arquivo

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

// Situacao de um conteúdo no espaço da empresa. O mesmo conteúdo (sha256) pode
// estar em várias revisões; vale a situação mais forte, na ordem abaixo — é ela
// que diz se removê-lo libera espaço.
type Situacao string

const (
	Vigente           Situacao = "VIGENTE"            // revisão em uso
	Rascunho          Situacao = "RASCUNHO"           // revisão em elaboração
	ObsoletaEmOF      Situacao = "OBSOLETA_EM_OF"     // obsoleta, mas congelada em alguma OF
	ObsoletaRemovivel Situacao = "OBSOLETA_REMOVIVEL" // obsoleta e fora de qualquer OF
	SemVinculo        Situacao = "SEM_VINCULO"        // enviado e não vinculado (a varredura limpa em 24 h)
	EnvioEmAndamento  Situacao = "ENVIO_EM_ANDAMENTO" // reserva de upload em curso
)

var forcaDaSituacao = map[Situacao]int{Vigente: 0, Rascunho: 1, ObsoletaEmOF: 2, ObsoletaRemovivel: 3, SemVinculo: 4, EnvioEmAndamento: 5}

var rotuloDaSituacao = map[Situacao]string{
	Vigente:           "Revisões vigentes",
	Rascunho:          "Rascunhos",
	ObsoletaEmOF:      "Obsoletas em OF (protegidas)",
	ObsoletaRemovivel: "Obsoletas removíveis",
	SemVinculo:        "Enviados sem vínculo",
	EnvioEmAndamento:  "Envios em andamento",
}

// SituacaoDoVinculo: a situação de um arquivo dentro de uma revisão.
func SituacaoDoVinculo(statusRevisao string, emOF bool) Situacao {
	switch statusRevisao {
	case "VIGENTE":
		return Vigente
	case "RASCUNHO":
		return Rascunho
	}
	if emOF {
		return ObsoletaEmOF
	}
	return ObsoletaRemovivel
}

// VinculoNoEspaco é um arquivo dentro de uma revisão de documento, com o que a
// tela precisa para mostrar e decidir a remoção.
type VinculoNoEspaco struct {
	VinculoID       int64      `json:"vinculo_id"`
	ArquivoID       uuid.UUID  `json:"arquivo_id"`
	SHA256          string     `json:"-"`
	Nome            string     `json:"nome"`
	Formato         Formato    `json:"formato"`
	Tamanho         int64      `json:"tamanho"`
	DocumentoID     int64      `json:"documento_id"`
	DocumentoCodigo string     `json:"documento_codigo"`
	DocumentoTitulo string     `json:"documento_titulo"`
	DocumentoTipo   string     `json:"documento_tipo"`
	RevisaoID       int64      `json:"revisao_id"`
	Revisao         int        `json:"revisao"`
	StatusRevisao   string     `json:"status_revisao"`
	EmOF            bool       `json:"em_of"`
	ObsoletaEm      *time.Time `json:"obsoleta_em,omitempty"`
	Situacao        Situacao   `json:"situacao"`
}

// ConteudoSolto é o arquivo que nenhuma revisão usa (recém-enviado).
type ConteudoSolto struct {
	SHA256  string
	Tamanho int64
}

// Fatia de um gráfico de uso.
type Fatia struct {
	Chave    string `json:"chave"`
	Rotulo   string `json:"rotulo"`
	Bytes    int64  `json:"bytes"`
	Arquivos int64  `json:"arquivos"`
}

// MaiorConteudo: um dos conteúdos que mais ocupam, com onde ele é usado.
type MaiorConteudo struct {
	VinculoNoEspaco
	Usos int `json:"usos"` // em quantas revisões aparece
}

// Uso detalha o espaço da empresa.
type Uso struct {
	PorSituacao []Fatia           `json:"por_situacao"`
	PorTipo     []Fatia           `json:"por_tipo"`
	Maiores     []MaiorConteudo   `json:"maiores"`
	Removiveis  []VinculoNoEspaco `json:"removiveis"`
	// RemoviveisBytes: quanto volta se tudo o que é removível sair.
	RemoviveisBytes int64 `json:"removiveis_bytes"`
}

// MontarUso agrupa por conteúdo (cada sha256 conta uma vez, na situação mais
// forte e no tipo do documento dessa situação). Só entra em Removiveis o
// vínculo cuja remoção libera espaço: o conteúdo não pode estar também numa
// vigente, num rascunho ou numa OF — nesse caso ele fica no disco de qualquer jeito.
func MontarUso(vinculos []VinculoNoEspaco, soltos []ConteudoSolto, enviosBytes, enviosQtd int64, maiores int) Uso {
	melhor := map[string]VinculoNoEspaco{}
	usos := map[string]int{}
	for i := range vinculos {
		v := vinculos[i]
		v.Situacao = SituacaoDoVinculo(v.StatusRevisao, v.EmOF)
		vinculos[i] = v
		usos[v.SHA256]++
		atual, ok := melhor[v.SHA256]
		if !ok || forcaDaSituacao[v.Situacao] < forcaDaSituacao[atual.Situacao] ||
			(v.Situacao == atual.Situacao && v.Tamanho > atual.Tamanho) {
			melhor[v.SHA256] = v
		}
	}

	porTipo := map[string]*Fatia{}
	somar := func(m map[string]*Fatia, chave, rotulo string, bytes, qtd int64) {
		f, ok := m[chave]
		if !ok {
			f = &Fatia{Chave: chave, Rotulo: rotulo}
			m[chave] = f
		}
		f.Bytes += bytes
		f.Arquivos += qtd
	}
	sit := map[string]*Fatia{}
	for _, v := range melhor {
		somar(sit, string(v.Situacao), rotuloDaSituacao[v.Situacao], v.Tamanho, 1)
		somar(porTipo, v.DocumentoTipo, RotuloDoTipo(v.DocumentoTipo), v.Tamanho, 1)
	}
	vistos := map[string]bool{}
	for _, s := range soltos {
		if _, usado := melhor[s.SHA256]; usado || vistos[s.SHA256] {
			continue
		}
		vistos[s.SHA256] = true
		somar(sit, string(SemVinculo), rotuloDaSituacao[SemVinculo], s.Tamanho, 1)
		somar(porTipo, "SEM_DOCUMENTO", "Sem documento", s.Tamanho, 1)
	}
	if enviosBytes > 0 {
		somar(sit, string(EnvioEmAndamento), rotuloDaSituacao[EnvioEmAndamento], enviosBytes, enviosQtd)
		somar(porTipo, "SEM_DOCUMENTO", "Sem documento", enviosBytes, enviosQtd)
	}

	u := Uso{}
	for _, s := range []Situacao{Vigente, Rascunho, ObsoletaEmOF, ObsoletaRemovivel, SemVinculo, EnvioEmAndamento} {
		if f, ok := sit[string(s)]; ok {
			u.PorSituacao = append(u.PorSituacao, *f)
		}
	}
	for _, f := range porTipo {
		u.PorTipo = append(u.PorTipo, *f)
	}
	sort.Slice(u.PorTipo, func(i, j int) bool {
		if u.PorTipo[i].Bytes != u.PorTipo[j].Bytes {
			return u.PorTipo[i].Bytes > u.PorTipo[j].Bytes
		}
		return u.PorTipo[i].Chave < u.PorTipo[j].Chave
	})

	for _, v := range vinculos {
		if v.Situacao == ObsoletaRemovivel && melhor[v.SHA256].Situacao == ObsoletaRemovivel {
			u.Removiveis = append(u.Removiveis, v)
		}
	}
	sort.Slice(u.Removiveis, func(i, j int) bool {
		if u.Removiveis[i].Tamanho != u.Removiveis[j].Tamanho {
			return u.Removiveis[i].Tamanho > u.Removiveis[j].Tamanho
		}
		return u.Removiveis[i].VinculoID < u.Removiveis[j].VinculoID
	})
	contados := map[string]bool{}
	for _, v := range u.Removiveis {
		if !contados[v.SHA256] {
			contados[v.SHA256] = true
			u.RemoviveisBytes += v.Tamanho
		}
	}

	for sha, v := range melhor {
		u.Maiores = append(u.Maiores, MaiorConteudo{VinculoNoEspaco: v, Usos: usos[sha]})
	}
	sort.Slice(u.Maiores, func(i, j int) bool {
		if u.Maiores[i].Tamanho != u.Maiores[j].Tamanho {
			return u.Maiores[i].Tamanho > u.Maiores[j].Tamanho
		}
		return u.Maiores[i].VinculoID < u.Maiores[j].VinculoID
	})
	if len(u.Maiores) > maiores {
		u.Maiores = u.Maiores[:maiores]
	}
	if u.PorSituacao == nil {
		u.PorSituacao = []Fatia{}
	}
	if u.PorTipo == nil {
		u.PorTipo = []Fatia{}
	}
	if u.Maiores == nil {
		u.Maiores = []MaiorConteudo{}
	}
	if u.Removiveis == nil {
		u.Removiveis = []VinculoNoEspaco{}
	}
	return u
}

// RotuloDoTipo: nome do tipo de documento para o gráfico.
func RotuloDoTipo(tipo string) string {
	if r, ok := map[string]string{
		"IT": "Instruções de trabalho", "PROCEDIMENTO": "Procedimentos", "FORMULARIO": "Formulários",
		"PLANO_INSPECAO": "Planos de inspeção", "ESPECIFICACAO": "Especificações", "DESENHO": "Desenhos",
		"MODELO_3D": "Modelos 3D", "NORMA": "Normas", "FISPQ": "FISPQ", "CERTIFICADO": "Certificados",
		"OUTRO": "Outros", "SEM_DOCUMENTO": "Sem documento",
	}[tipo]; ok {
		return r
	}
	return tipo
}

// MotivoDaRemocao limpa e confere o motivo (vai para o histórico da revisão).
func MotivoDaRemocao(motivo string) (string, error) {
	m := strings.TrimSpace(motivo)
	switch n := utf8.RuneCountInString(m); {
	case n < 5:
		return "", domainerr.NewValidation("informe o motivo da remoção (pelo menos 5 caracteres)")
	case n > 500:
		return "", domainerr.NewValidation("o motivo da remoção passa de 500 caracteres")
	}
	return m, nil
}

// ConferirRemocao: só o conteúdo de revisão OBSOLETA que nenhuma OF usa sai.
// A vigente e o rascunho estão em uso; a OF mostra no posto a revisão que
// congelou na liberação.
func ConferirRemocao(v VinculoNoEspaco, jaRemovido bool) error {
	rot := v.DocumentoCodigo + " rev. " + strconv.Itoa(v.Revisao) + " (" + v.Nome + ")"
	switch {
	case jaRemovido:
		return domainerr.NewValidation("o conteúdo de " + rot + " já foi removido")
	case v.StatusRevisao == "VIGENTE":
		return domainerr.NewValidation(rot + " é a revisão vigente: o arquivo está em uso e não pode ser removido")
	case v.StatusRevisao == "RASCUNHO":
		return domainerr.NewValidation(rot + " é um rascunho: descarte o arquivo no próprio documento")
	case v.EmOF:
		return domainerr.NewValidation(rot + " está em uma ordem de produção e não pode ser removido")
	}
	return nil
}
