package recuperacao_uc

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/impressao_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	dom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/recuperacao"
)

// PrazoPadraoDias: dias úteis para o fornecedor responder, quando a tela não diz.
const PrazoPadraoDias = 5

// Fotos no PDF: as primeiras, até este limite (o resto vai listado).
const (
	maxFotosNoPDF  = 12
	maxBytesDaFoto = 8 << 20
)

// TimbreDaEmpresa: o cabeçalho com a identidade da empresa (impressao_uc).
type TimbreDaEmpresa interface {
	Cabecalho(ctx context.Context) (impressao_uc.Cabecalho, error)
}

// LeitorDeArquivos abre o conteúdo do arquivo guardado (módulo arquivos).
type LeitorDeArquivos interface {
	Abrir(ctx context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error)
}

// FotoImpressa: a foto com a legenda e quem/quando tirou.
type FotoImpressa struct {
	Imagem  []byte
	Nome    string
	Legenda string
	Por     string
	Quando  time.Time
	Origem  string
}

// ReclamacaoImpressa é o que o PDF enviado ao fornecedor mostra.
type ReclamacaoImpressa struct {
	Reclamacao dom.Reclamacao
	Dados      dom.DadosDaImpressao
	Fotos      []FotoImpressa
	// Anexos: provas que não cabem no PDF (vídeo, documento, fotos além do limite).
	Anexos []string
}

type DesenhoDaReclamacao interface {
	ReclamacaoAoFornecedor(cab impressao_uc.Cabecalho, r ReclamacaoImpressa) []byte
}

// ─── Abertura pela doca ─────────────────────────────────────────────────────

type AberturaDaDocaDTO struct {
	DivergenceIDs []int64 `json:"divergence_ids"`
	Exigencia     string  `json:"exigencia"`
	Motivo        string  `json:"motivo,omitempty"`
	PrazoDias     int     `json:"prazo_dias,omitempty"`
	// Origem: DOCA (padrão) ou INSPECAO.
	Origem string `json:"origem,omitempty"`
}

var rotuloTipo = map[string]string{"DAMAGE": "avaria", "SHORTAGE": "falta", "WRONG_ITEM": "item errado", "EXCESS": "excesso", "QUALITY": "reprovado na inspeção"}

// AbrirDaDoca abre a reclamação com as divergências da conferência: todas do
// mesmo fornecedor e do mesmo pedido, nenhuma já reclamada. O valor é a soma
// das divergências pelo preço do pedido; o prazo conta dias úteis da empresa.
func (uc *UseCase) AbrirDaDoca(ctx context.Context, dto AberturaDaDocaDTO) (*dom.Reclamacao, error) {
	if len(dto.DivergenceIDs) == 0 {
		return nil, errorsuc.NewValidationError("escolha as divergências que a reclamação cobra")
	}
	ls, err := uc.Repo.DivergenciasParaReclamar(ctx, dto.DivergenceIDs)
	if err != nil {
		return nil, err
	}
	forn, pedido := ls[0].SupplierCode, ls[0].PurchaseOrderCode
	if forn == 0 {
		return nil, errorsuc.NewValidationError("a divergência não tem fornecedor")
	}
	total := decimal.Zero
	inspecao := false
	itens := map[int64]bool{}
	var partes []string
	r := &dom.Reclamacao{SupplierCode: forn, Origem: dom.OrigemDoca}
	for _, d := range ls {
		if d.SupplierCode != forn || d.PurchaseOrderCode != pedido {
			return nil, errorsuc.NewValidationError("as divergências de uma reclamação são do mesmo fornecedor e do mesmo pedido")
		}
		total = total.Add(d.Valor)
		inspecao = inspecao || d.Tipo == "QUALITY"
		itens[d.ItemCode] = true
		// "avaria de 2 UN do item 10002 (Chassi Industrial)": sem espaço sobrando quando falta unidade ou nome.
		parte := strings.Join(strings.Fields(fmt.Sprintf("%s de %s %s do item %d", rotuloTipo[d.Tipo], d.Quantidade.Round(4).String(), d.Unidade, d.ItemCode)), " ")
		if nome := strings.TrimSpace(d.ItemNome); nome != "" {
			parte += " (" + nome + ")"
		}
		partes = append(partes, parte)
		r.Divergencias = append(r.Divergencias, d.DivergenciaReclamada)
	}
	// A divergência de qualidade nasce da inspeção de recebimento.
	if o := strings.ToUpper(strings.TrimSpace(dto.Origem)); o == dom.OrigemInspecao || inspecao {
		r.Origem = dom.OrigemInspecao
	}
	if pedido > 0 {
		r.PedidoCompra = &pedido
	}
	if len(itens) == 1 {
		item := ls[0].ItemCode
		r.ItemCode = &item
	}
	ex := strings.ToUpper(strings.TrimSpace(dto.Exigencia))
	r.Exigencia = &ex
	r.ValorReclamado = total
	r.Motivo = strings.TrimSpace(dto.Motivo)
	if r.Motivo == "" {
		r.Motivo = fmt.Sprintf("Divergências na entrega do pedido %d: %s.", ls[0].PedidoNumero, strings.Join(partes, "; "))
	}
	dias := dto.PrazoDias
	if dias <= 0 {
		dias = PrazoPadraoDias
	}
	if dias > 60 {
		return nil, errorsuc.NewValidationError("o prazo de resposta vai até 60 dias úteis")
	}
	prazo, err := uc.Repo.DiaUtil(ctx, uc.hoje(), dias)
	if err != nil {
		return nil, err
	}
	r.PrazoResposta = &prazo
	if err := r.ConferirAbertura(); err != nil {
		return nil, err
	}
	if err := uc.Repo.Abrir(ctx, r, uc.ator(ctx)); err != nil {
		return nil, err
	}
	return uc.Repo.Obter(ctx, r.ID)
}

func (uc *UseCase) hoje() time.Time {
	n := time.Now()
	if uc.Agora != nil {
		n = uc.Agora()
	}
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

type FiltroDivergencias struct {
	Pedido     *int64
	Fornecedor *int64
}

func (uc *UseCase) DivergenciasLivres(ctx context.Context, f FiltroDivergencias) ([]dom.DivergenciaLivre, error) {
	return uc.Repo.DivergenciasLivres(ctx, f.Pedido, f.Fornecedor)
}

// ─── Provas, envio e PDF ────────────────────────────────────────────────────

type ProvaDTO struct {
	ArquivoID string  `json:"arquivo_id"`
	Legenda   *string `json:"legenda,omitempty"`
}

func (uc *UseCase) JuntarProva(ctx context.Context, id int64, dto ProvaDTO) (*dom.Reclamacao, error) {
	arq, err := uuid.Parse(strings.TrimSpace(dto.ArquivoID))
	if err != nil {
		return nil, errorsuc.NewValidationError("arquivo inválido")
	}
	if l := limpo(dto.Legenda); l != nil && len([]rune(*l)) > 200 {
		return nil, errorsuc.NewValidationError("a legenda vai até 200 caracteres")
	}
	if err := uc.Repo.JuntarProva(ctx, id, arq, limpo(dto.Legenda), uc.ator(ctx)); err != nil {
		return nil, err
	}
	return uc.Repo.Obter(ctx, id)
}

func (uc *UseCase) TirarProva(ctx context.Context, id, provaID int64) (*dom.Reclamacao, error) {
	if err := uc.Repo.TirarProva(ctx, id, provaID); err != nil {
		return nil, err
	}
	return uc.Repo.Obter(ctx, id)
}

// MarcarEnviada registra que o PDF foi mandado ao fornecedor (o prazo conta).
func (uc *UseCase) MarcarEnviada(ctx context.Context, id int64) (*dom.Reclamacao, error) {
	if err := uc.Repo.MarcarEnviada(ctx, id, uc.ator(ctx)); err != nil {
		return nil, err
	}
	return uc.Repo.Obter(ctx, id)
}

// AbrirProva abre o arquivo que é prova desta reclamação (da conferência ou
// juntado): um arquivo de fora dela não é servido por aqui.
func (uc *UseCase) AbrirProva(ctx context.Context, id int64, arq uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if uc.Arquivos == nil {
		return nil, nil, errorsuc.NewValidationError("arquivos indisponíveis")
	}
	r, err := uc.Repo.Obter(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range r.Provas {
		if p.ArquivoID == arq {
			return uc.Arquivos.Abrir(ctx, arq)
		}
	}
	return nil, nil, errorsuc.NewNotFoundError("o arquivo não é prova desta reclamação")
}

// PDF monta o documento que vai ao fornecedor: a reclamação, o que chegou ×
// o que devia chegar, as fotos com legenda, a exigência e o prazo.
func (uc *UseCase) PDF(ctx context.Context, id int64) ([]byte, string, error) {
	if uc.Timbre == nil || uc.Desenho == nil {
		return nil, "", errorsuc.NewValidationError("a impressão da reclamação não está disponível")
	}
	r, err := uc.Repo.Obter(ctx, id)
	if err != nil {
		return nil, "", err
	}
	dados, err := uc.Repo.DadosParaImpressao(ctx, r)
	if err != nil {
		return nil, "", err
	}
	cab, err := uc.Timbre.Cabecalho(ctx)
	if err != nil {
		return nil, "", err
	}
	imp := ReclamacaoImpressa{Reclamacao: *r, Dados: *dados}
	provas := append([]dom.Prova(nil), r.Provas...)
	sort.SliceStable(provas, func(i, j int) bool { return provas[i].CriadoEm.Before(provas[j].CriadoEm) })
	for _, p := range provas {
		foto := p.Tipo == "FOTO" && (p.TipoConteudo == "image/jpeg" || p.TipoConteudo == "image/png")
		if !foto || uc.Arquivos == nil || len(imp.Fotos) >= maxFotosNoPDF {
			imp.Anexos = append(imp.Anexos, p.Nome)
			continue
		}
		b, err := uc.lerFoto(ctx, p.ArquivoID)
		if err != nil || b == nil {
			imp.Anexos = append(imp.Anexos, p.Nome)
			continue
		}
		imp.Fotos = append(imp.Fotos, FotoImpressa{Imagem: b, Nome: p.Nome, Legenda: p.Legenda, Por: p.CriadoPor, Quando: p.CriadoEm, Origem: p.Origem})
	}
	return uc.Desenho.ReclamacaoAoFornecedor(cab, imp), fmt.Sprintf("reclamacao-fornecedor-%d.pdf", r.Numero), nil
}

func (uc *UseCase) lerFoto(ctx context.Context, id uuid.UUID) ([]byte, error) {
	_, rc, err := uc.Arquivos.Abrir(ctx, id)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxBytesDaFoto+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxBytesDaFoto {
		return nil, nil
	}
	return b, nil
}
