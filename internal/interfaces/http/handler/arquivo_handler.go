package handler

import (
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/arquivo_uc"
	dom "github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// ArquivoHandler: envio de arquivos em partes. O download é sempre do módulo
// dono (ServirArquivo), nunca por id solto.
type ArquivoHandler struct{ uc *arquivo_uc.UseCase }

func NewArquivoHandler(uc *arquivo_uc.UseCase) *ArquivoHandler { return &ArquivoHandler{uc: uc} }

func (h *ArquivoHandler) responder(w http.ResponseWriter, v any, err error, status int) {
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, status, v)
}

func idDoEnvio(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		security.RespondError(w, http.StatusBadRequest, "identificador do envio inválido")
		return uuid.Nil, false
	}
	return id, true
}

// Formatos lista as extensões aceitas (para o seletor de arquivo).
func (h *ArquivoHandler) Formatos(w http.ResponseWriter, _ *http.Request) {
	security.RespondJSON(w, http.StatusOK, map[string]any{
		"extensoes": dom.ExtensoesPermitidas(), "tamanho_da_parte": dom.TamanhoDaParte,
	})
}

func (h *ArquivoHandler) IniciarEnvio(w http.ResponseWriter, r *http.Request) {
	var dto arquivo_uc.IniciarEnvioDTO
	if !decodeJSON(w, r, &dto) {
		return
	}
	e, err := h.uc.IniciarEnvio(r.Context(), dto)
	h.responder(w, e, err, http.StatusCreated)
}

func (h *ArquivoHandler) Envio(w http.ResponseWriter, r *http.Request) {
	id, ok := idDoEnvio(w, r)
	if !ok {
		return
	}
	e, err := h.uc.Envio(r.Context(), id)
	h.responder(w, e, err, http.StatusOK)
}

// EnviarParte: PUT com o corpo bruto da parte, ?inicio=<byte inicial> e
// Content-Length obrigatório.
func (h *ArquivoHandler) EnviarParte(w http.ResponseWriter, r *http.Request) {
	id, ok := idDoEnvio(w, r)
	if !ok {
		return
	}
	inicio, err := strconv.ParseInt(r.URL.Query().Get("inicio"), 10, 64)
	if err != nil || inicio < 0 {
		security.RespondError(w, http.StatusBadRequest, "informe ?inicio= com o byte inicial da parte")
		return
	}
	if r.ContentLength <= 0 {
		security.RespondError(w, http.StatusLengthRequired, "a parte precisa de Content-Length")
		return
	}
	if r.ContentLength > dom.TamanhoDaParte {
		security.RespondError(w, http.StatusRequestEntityTooLarge, "a parte passa de 8 MB")
		return
	}
	corpo := http.MaxBytesReader(w, r.Body, dom.TamanhoDaParte)
	defer corpo.Close()
	e, err := h.uc.EnviarParte(r.Context(), id, inicio, r.ContentLength, corpo)
	h.responder(w, e, err, http.StatusOK)
}

func (h *ArquivoHandler) Concluir(w http.ResponseWriter, r *http.Request) {
	id, ok := idDoEnvio(w, r)
	if !ok {
		return
	}
	a, err := h.uc.Concluir(r.Context(), id)
	h.responder(w, a, err, http.StatusCreated)
}

func (h *ArquivoHandler) Cancelar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDoEnvio(w, r)
	if !ok {
		return
	}
	if err := h.uc.Cancelar(r.Context(), id); err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *ArquivoHandler) Parametros(w http.ResponseWriter, r *http.Request) {
	p, err := h.uc.Parametros(r.Context())
	h.responder(w, p, err, http.StatusOK)
}

func (h *ArquivoHandler) Espaco(w http.ResponseWriter, r *http.Request) {
	u, err := h.uc.Espaco(r.Context())
	h.responder(w, u, err, http.StatusOK)
}

func (h *ArquivoHandler) RemoverConteudo(w http.ResponseWriter, r *http.Request) {
	var dto arquivo_uc.RemoverConteudoDTO
	if !decodeJSON(w, r, &dto) {
		return
	}
	out, err := h.uc.RemoverConteudo(r.Context(), dto)
	h.responder(w, out, err, http.StatusOK)
}

// ServirArquivo entrega o conteúdo com suporte a Range (o visualizador de PDF
// e de 3D pede por partes). A rota que chama precisa terminar em /download: é
// o que dispensa a tradução de código de item, que guardaria a resposta inteira
// na memória. PDF, imagem e vídeo abrem no navegador; o resto sempre baixa.
func ServirArquivo(w http.ResponseWriter, r *http.Request, a *dom.Arquivo, conteudo io.ReadSeeker) {
	disposicao := "attachment"
	if a.Formato.AbreNoNavegador() && r.URL.Query().Get("baixar") == "" {
		disposicao = "inline"
	}
	w.Header().Set("Content-Type", a.MIME)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposicao, map[string]string{"filename": a.Nome}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Nada do arquivo executa no contexto do ERP, mesmo aberto direto.
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'")
	w.Header().Set("Cache-Control", "private, max-age=3600, immutable")
	w.Header().Set("ETag", `"`+a.SHA256+`"`)
	http.ServeContent(w, r, a.Nome, a.CriadoEm, conteudo)
}
