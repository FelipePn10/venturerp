package handler

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/export"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// IQFHandler: avaliação de recebimentos e IQF do fornecedor.
type IQFHandler struct {
	uc *procurement_uc.IQFUseCase
	// fiscal: os dados da empresa para o papel timbrado do relatório em PDF.
	fiscal fiscalConfigReader
}

func NewIQFHandler(uc *procurement_uc.IQFUseCase, fiscal fiscalConfigReader) *IQFHandler {
	return &IQFHandler{uc: uc, fiscal: fiscal}
}

func (h *IQFHandler) Criterios(w http.ResponseWriter, r *http.Request) {
	out, err := h.uc.Criterios(r.Context())
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func (h *IQFHandler) SalvarCriterios(w http.ResponseWriter, r *http.Request) {
	var dto request.IQFCriteriosDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	out, err := h.uc.SalvarCriterios(r.Context(), dto)
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func (h *IQFHandler) Fornecedor(w http.ResponseWriter, r *http.Request) {
	code, err := strconv.ParseInt(chi.URLParam(r, "supplierCode"), 10, 64)
	if err != nil {
		security.RespondError(w, http.StatusBadRequest, "código de fornecedor inválido")
		return
	}
	q := r.URL.Query()
	out, err := h.uc.Fornecedor(r.Context(), code, q.Get("de"), q.Get("ate"))
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

// Resumos: ?codes=1,2,3
func (h *IQFHandler) Resumos(w http.ResponseWriter, r *http.Request) {
	var codes []int64
	for _, p := range strings.Split(r.URL.Query().Get("codes"), ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		c, err := strconv.ParseInt(p, 10, 64)
		if err != nil || c <= 0 {
			security.RespondError(w, http.StatusBadRequest, "código de fornecedor inválido: "+p)
			return
		}
		codes = append(codes, c)
	}
	out, err := h.uc.Resumos(r.Context(), codes)
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func (h *IQFHandler) Corrigir(w http.ResponseWriter, r *http.Request) {
	var dto request.IQFCorrecaoDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	if err := h.uc.Corrigir(r.Context(), dto); err != nil {
		respondErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *IQFHandler) RemoverCorrecao(w http.ResponseWriter, r *http.Request) {
	// {recebimento}: a chave do evento avaliado (NF:<id>, PC:<pedido>:<µs>,
	// DV:<id>); só o número vale como nota de entrada.
	if err := h.uc.RemoverCorrecao(r.Context(), chi.URLParam(r, "recebimento"), chi.URLParam(r, "criterio")); err != nil {
		respondErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ResponderChecklist: PUT /supplier-evaluation/checklists.
func (h *IQFHandler) ResponderChecklist(w http.ResponseWriter, r *http.Request) {
	var dto request.IQFChecklistDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	if err := h.uc.ResponderChecklist(r.Context(), dto); err != nil {
		respondErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Ranking: GET /supplier-evaluation/ranking?de=&ate=&classe=A|B|C|D|EM_AVALIACAO.
func (h *IQFHandler) Ranking(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := h.uc.Ranking(r.Context(), q.Get("de"), q.Get("ate"), q.Get("classe"))
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

// Relatorio: GET /supplier-evaluation/suppliers/{supplierCode}/pdf?de=&ate= —
// o relatório de desempenho em PDF, no papel timbrado da empresa.
func (h *IQFHandler) Relatorio(w http.ResponseWriter, r *http.Request) {
	code, err := strconv.ParseInt(chi.URLParam(r, "supplierCode"), 10, 64)
	if err != nil {
		security.RespondError(w, http.StatusBadRequest, "código de fornecedor inválido")
		return
	}
	q := r.URL.Query()
	rel, err := h.uc.Relatorio(r.Context(), code, q.Get("de"), q.Get("ate"))
	if err != nil {
		respondErr(w, err)
		return
	}
	marca, err := (&ReportExportHandler{fiscal: h.fiscal}).branding(r.Context())
	if err != nil {
		security.RespondError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	tabela := &export.Table{Orientation: "paisagem", Title: rel.Titulo, Subtitle: rel.Subtitulo,
		Columns: rel.Colunas, Rows: rel.Linhas, Branding: marca}
	var buf bytes.Buffer
	if err := export.EncodePDF(&buf, tabela); err != nil {
		security.RespondError(w, http.StatusInternalServerError, "não foi possível gerar o PDF")
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+rel.Arquivo+`.pdf"`)
	_, _ = w.Write(buf.Bytes())
}

// DetalheDoRecebimento: GET /supplier-evaluation/receipts?chave=NF:12 (a chave
// tem ":" e vai na query).
func (h *IQFHandler) DetalheDoRecebimento(w http.ResponseWriter, r *http.Request) {
	out, err := h.uc.DetalheDoRecebimento(r.Context(), r.URL.Query().Get("chave"))
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}
