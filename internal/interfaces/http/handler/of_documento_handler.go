package handler

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/of_documento_uc"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// OFDocumentoHandler: documentos controlados da OF (congelados na liberação),
// ciência do operador e atualização de revisão pelo PCP.
type OFDocumentoHandler struct{ uc *of_documento_uc.UseCase }

func NewOFDocumentoHandler(uc *of_documento_uc.UseCase) *OFDocumentoHandler {
	return &OFDocumentoHandler{uc: uc}
}

func idDaRotaOF(w http.ResponseWriter, r *http.Request, param, nome string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, param), 10, 64)
	if err != nil || id <= 0 {
		security.RespondError(w, http.StatusBadRequest, nome+" inválido")
		return 0, false
	}
	return id, true
}

// Listar: GET /api/production-order/{id}/documents
func (h *OFDocumentoHandler) Listar(w http.ResponseWriter, r *http.Request) {
	ordem, ok := idDaRotaOF(w, r, "id", "código da OF")
	if !ok {
		return
	}
	docs, err := h.uc.Listar(r.Context(), ordem)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, docs)
}

// Eventos: GET /api/production-order/{id}/documents/events
func (h *OFDocumentoHandler) Eventos(w http.ResponseWriter, r *http.Request) {
	ordem, ok := idDaRotaOF(w, r, "id", "código da OF")
	if !ok {
		return
	}
	ev, err := h.uc.Eventos(r.Context(), ordem)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, ev)
}

// Ciencia: POST /api/production-order/{id}/documents/{linha}/ack
func (h *OFDocumentoHandler) Ciencia(w http.ResponseWriter, r *http.Request) {
	ordem, ok := idDaRotaOF(w, r, "id", "código da OF")
	if !ok {
		return
	}
	linha, ok := idDaRotaOF(w, r, "linha", "documento da OF")
	if !ok {
		return
	}
	docs, err := h.uc.Ciencia(r.Context(), ordem, linha)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, docs)
}

// Atualizar: POST /api/production-order/{id}/documents/refresh {motivo}
func (h *OFDocumentoHandler) Atualizar(w http.ResponseWriter, r *http.Request) {
	ordem, ok := idDaRotaOF(w, r, "id", "código da OF")
	if !ok {
		return
	}
	var dto of_documento_uc.AtualizacaoDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	res, err := h.uc.Atualizar(r.Context(), ordem, dto)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, res)
}

// Download: GET /api/production-order/{id}/documents/{doc}/files/{arquivo}/download
func (h *OFDocumentoHandler) Download(w http.ResponseWriter, r *http.Request) {
	ordem, ok := idDaRotaOF(w, r, "id", "código da OF")
	if !ok {
		return
	}
	doc, ok := idDaRotaOF(w, r, "doc", "documento")
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "arquivo"))
	if err != nil {
		security.RespondError(w, http.StatusBadRequest, "arquivo inválido")
		return
	}
	a, conteudo, err := h.uc.AbrirArquivo(r.Context(), ordem, doc, id)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	defer conteudo.Close()
	ServirArquivo(w, r, a, conteudo)
}
