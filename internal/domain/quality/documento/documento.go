// Package documento é o documento controlado do ERP: desenho, modelo 3D,
// instrução de trabalho e de inspeção, procedimento, norma, FISPQ e
// certificado, com revisões RASCUNHO → VIGENTE → OBSOLETA e aprovação por quem
// não elaborou. Cada revisão tem texto e/ou arquivos; o documento vale onde está
// vinculado (item, etapa de roteiro, operação, plano de inspeção) e os
// parâmetros de distribuição dizem como ele chega à OF e ao posto.
package documento

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

var tipos = map[string]bool{
	"IT": true, "PROCEDIMENTO": true, "FORMULARIO": true, "PLANO_INSPECAO": true, "ESPECIFICACAO": true, "OUTRO": true,
	"DESENHO": true, "MODELO_3D": true, "NORMA": true, "FISPQ": true, "CERTIFICADO": true,
}

// Alvos de vínculo.
const (
	AlvoItem          = "ITEM"
	AlvoEtapa         = "ETAPA"
	AlvoOperacao      = "OPERACAO"
	AlvoPlanoInspecao = "PLANO_INSPECAO"
)

// Distribuicao: como o documento chega à fábrica.
type Distribuicao struct {
	MostrarNoPosto     bool `json:"mostrar_no_posto"`
	ImprimirComOF      bool `json:"imprimir_com_of"`
	ExigeCiencia       bool `json:"exige_ciencia"`
	ExigeVigenteParaOF bool `json:"exige_vigente_para_of"`
}

// DistribuicaoPadrao é a sugestão por tipo ao criar o documento (o usuário
// muda à vontade). Desenho e instrução vão ao posto e à OF; instrução de
// trabalho pede ciência; sem desenho vigente a OF não sai.
func DistribuicaoPadrao(tipo string) Distribuicao {
	switch strings.ToUpper(tipo) {
	case "DESENHO":
		return Distribuicao{MostrarNoPosto: true, ImprimirComOF: true, ExigeVigenteParaOF: true}
	case "MODELO_3D":
		return Distribuicao{MostrarNoPosto: true}
	case "IT":
		return Distribuicao{MostrarNoPosto: true, ImprimirComOF: true, ExigeCiencia: true}
	case "PLANO_INSPECAO", "FISPQ":
		return Distribuicao{MostrarNoPosto: true}
	}
	return Distribuicao{}
}

type Vinculo struct {
	ID               int64  `json:"id,omitempty"`
	Alvo             string `json:"alvo"`
	ItemCode         *int64 `json:"item_code,omitempty"`
	RouteOperationID *int64 `json:"route_operation_id,omitempty"`
	OperationID      *int64 `json:"operation_id,omitempty"`
	InspectionPlanID *int64 `json:"inspection_plan_id,omitempty"`
	// Descrição para a tela (item, etapa, operação); só leitura.
	Descricao string `json:"descricao,omitempty"`
}

// Chave identifica o alvo (para a deduplicação dos vínculos).
func (v Vinculo) Chave() (string, int64) {
	for _, p := range []*int64{v.ItemCode, v.RouteOperationID, v.OperationID, v.InspectionPlanID} {
		if p != nil {
			return v.Alvo, *p
		}
	}
	return v.Alvo, 0
}

// Validar confere que o alvo e exatamente o campo dele estão preenchidos.
func (v *Vinculo) Validar() error {
	v.Alvo = strings.ToUpper(strings.TrimSpace(v.Alvo))
	preenchidos := 0
	for _, p := range []*int64{v.ItemCode, v.RouteOperationID, v.OperationID, v.InspectionPlanID} {
		if p != nil {
			if *p <= 0 {
				return domainerr.NewValidation("vínculo com identificador inválido")
			}
			preenchidos++
		}
	}
	certo := map[string]*int64{AlvoItem: v.ItemCode, AlvoEtapa: v.RouteOperationID, AlvoOperacao: v.OperationID, AlvoPlanoInspecao: v.InspectionPlanID}
	campo, ok := certo[v.Alvo]
	switch {
	case !ok:
		return domainerr.NewValidation("vínculo deve ser com ITEM, ETAPA, OPERACAO ou PLANO_INSPECAO")
	case preenchidos != 1 || campo == nil:
		return domainerr.NewValidation("informe só o identificador do " + strings.ToLower(v.Alvo) + " no vínculo")
	}
	return nil
}

// ArquivoDaRevisao: o arquivo anexado e a ordem em que aparece.
type ArquivoDaRevisao struct {
	arquivo.Arquivo
	Ordem int `json:"ordem"`
	// Conteúdo removido para liberar espaço (só em revisão obsoleta fora de
	// OF): o registro fica, o arquivo não abre mais.
	RemovidoEm     *time.Time `json:"removido_em,omitempty"`
	RemovidoPor    *string    `json:"removido_por,omitempty"`
	RemovidoMotivo *string    `json:"removido_motivo,omitempty"`
}

type Documento struct {
	ID        int64     `json:"id"`
	Codigo    string    `json:"codigo"`
	Titulo    string    `json:"titulo"`
	Tipo      string    `json:"tipo"`
	Area      *string   `json:"area,omitempty"`
	Ativo     bool      `json:"ativo"`
	CreatedAt time.Time `json:"created_at"`
	Distribuicao
	Vinculos []Vinculo `json:"vinculos"`
	Vigente  *Revisao  `json:"vigente,omitempty"`
	Rascunho *Revisao  `json:"rascunho,omitempty"`
	Revisoes []Revisao `json:"revisoes,omitempty"`
}

type Revisao struct {
	ID               int64      `json:"id"`
	DocumentoID      int64      `json:"document_id"`
	Revisao          int        `json:"revisao"`
	Status           string     `json:"status"`
	DescricaoMudanca string     `json:"descricao_mudanca"`
	Conteudo         *string    `json:"conteudo,omitempty"`
	ArquivoNome      *string    `json:"arquivo_nome,omitempty"`
	ArquivoTipo      *string    `json:"arquivo_tipo,omitempty"`
	TemArquivo       bool       `json:"tem_arquivo"`
	Arquivo          []byte     `json:"-"`
	ElaboradoPor     uuid.UUID  `json:"elaborado_por"`
	ElaboradoEm      time.Time  `json:"elaborado_em"`
	AprovadoPor      *uuid.UUID `json:"aprovado_por,omitempty"`
	VigenteDesde     *time.Time `json:"vigente_desde,omitempty"`
	ObsoletaEm       *time.Time `json:"obsoleta_em,omitempty"`
	// Arquivos guardados pelo serviço de arquivos (PDF, STEP, DXF…).
	Arquivos []ArquivoDaRevisao `json:"arquivos"`
	// ArquivoIDs: na gravação do rascunho, a lista completa de arquivos
	// (nil mantém os atuais; vazia retira todos).
	ArquivoIDs []uuid.UUID `json:"-"`
}

func (d *Documento) Validar() error {
	d.Codigo = strings.ToUpper(strings.TrimSpace(d.Codigo))
	d.Titulo = strings.TrimSpace(d.Titulo)
	d.Tipo = strings.ToUpper(strings.TrimSpace(d.Tipo))
	switch {
	case d.Codigo == "" || len(d.Codigo) > 30:
		return domainerr.NewValidation("informe o código do documento (até 30 caracteres)")
	case d.Titulo == "":
		return domainerr.NewValidation("informe o título do documento")
	case !tipos[d.Tipo]:
		return domainerr.NewValidation("tipo inválido (DESENHO, MODELO_3D, IT, PROCEDIMENTO, FORMULARIO, PLANO_INSPECAO, ESPECIFICACAO, NORMA, FISPQ, CERTIFICADO ou OUTRO)")
	}
	vistos := map[[2]any]bool{}
	for i := range d.Vinculos {
		if err := d.Vinculos[i].Validar(); err != nil {
			return err
		}
		alvo, id := d.Vinculos[i].Chave()
		k := [2]any{alvo, id}
		if vistos[k] {
			return domainerr.NewValidation("vínculo repetido no documento")
		}
		vistos[k] = true
	}
	return nil
}

// ArquivoMaximo do arquivo legado (bytea na própria revisão).
const ArquivoMaximo = 10 << 20

// MaximoDeArquivos por revisão.
const MaximoDeArquivos = 20

func (r *Revisao) ValidarRascunho() error {
	r.DescricaoMudanca = strings.TrimSpace(r.DescricaoMudanca)
	if r.DescricaoMudanca == "" {
		return domainerr.NewValidation("descreva o que muda nesta revisão")
	}
	// Com a lista de arquivos omitida (nil), os arquivos atuais do rascunho
	// ficam; quem confere se sobrou texto ou arquivo é a gravação.
	semTexto := r.Conteudo == nil || strings.TrimSpace(*r.Conteudo) == ""
	if semTexto && len(r.Arquivo) == 0 && r.ArquivoIDs != nil && len(r.ArquivoIDs) == 0 {
		return domainerr.NewValidation("a revisão precisa de texto ou de arquivo")
	}
	if len(r.Arquivo) > ArquivoMaximo {
		return domainerr.NewValidation("o arquivo passa de 10 MB")
	}
	if len(r.ArquivoIDs) > MaximoDeArquivos {
		return domainerr.NewValidation("a revisão aceita até 20 arquivos")
	}
	vistos := map[uuid.UUID]bool{}
	for _, id := range r.ArquivoIDs {
		if vistos[id] {
			return domainerr.NewValidation("arquivo repetido na revisão")
		}
		vistos[id] = true
	}
	return nil
}

func (r *Revisao) PodeAprovar(aprovador uuid.UUID) error {
	if r.Status != "RASCUNHO" {
		return domainerr.NewValidation("só a revisão em rascunho é aprovada")
	}
	if aprovador == r.ElaboradoPor {
		return domainerr.NewValidation("quem elaborou a revisão não pode aprová-la")
	}
	return nil
}

type Filtro struct {
	Tipo             string
	ItemCode         int64
	RouteOperationID int64
	OperationID      int64
	InspectionPlanID int64
	Busca            string
	Todos            bool // inclui inativos
}

type Repository interface {
	Salvar(ctx context.Context, d *Documento, ator uuid.UUID) error
	Obter(ctx context.Context, id int64) (*Documento, error)
	Listar(ctx context.Context, f Filtro) ([]Documento, error)
	GravarRascunho(ctx context.Context, documentoID int64, r *Revisao) error
	Aprovar(ctx context.Context, documentoID int64, aprovador uuid.UUID) (*Revisao, error)
	DescartarRascunho(ctx context.Context, documentoID int64) error
	Arquivo(ctx context.Context, revisaoID int64) (*Revisao, error)
	// ArquivoPertence: o arquivo é de uma revisão do documento (e da empresa).
	ArquivoPertence(ctx context.Context, revisaoID int64, arquivoID uuid.UUID) (bool, error)
}
