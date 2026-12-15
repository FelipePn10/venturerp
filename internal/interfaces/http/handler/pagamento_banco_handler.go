package handler

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/financial_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/pagamento"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// PagamentoBancoHandler: remessa e retorno CNAB 240 de pagamento.
type PagamentoBancoHandler struct {
	UC *financial_uc.PagamentoBancoUseCase
}

func (h *PagamentoBancoHandler) Titulos(w http.ResponseWriter, r *http.Request) {
	conta, _ := strconv.ParseInt(r.URL.Query().Get("conta_bancaria_id"), 10, 64)
	v, err := h.UC.Titulos(r.Context(), conta, r.URL.Query().Get("ate"))
	respond(w, http.StatusOK, v, err)
}

func (h *PagamentoBancoHandler) CodigoBarras(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Linha string `json:"linha_digitavel"`
	}
	if !security.DecodeBody(w, r, &req) {
		return
	}
	cb, err := h.UC.CodigoBarras(r.Context(), id, req.Linha)
	respond(w, http.StatusOK, map[string]string{"codigo_barras": cb}, err)
}

func (h *PagamentoBancoHandler) ConfigCNAB(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	v, err := h.UC.ConfigCNAB(r.Context(), id)
	respond(w, http.StatusOK, v, err)
}

func (h *PagamentoBancoHandler) SalvarConfigCNAB(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	var req pagamento.ConfigCNAB
	if !security.DecodeBody(w, r, &req) {
		return
	}
	v, err := h.UC.SalvarConfigCNAB(r.Context(), id, req)
	respond(w, http.StatusOK, v, err)
}

// ReservarNSA: {"minimo": n} → {"nsa": n} (número da remessa de cobrança reservado).
func (h *PagamentoBancoHandler) ReservarNSA(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Minimo int `json:"minimo"`
	}
	if !security.DecodeBody(w, r, &req) {
		return
	}
	nsa, err := h.UC.ReservarNSACobranca(r.Context(), id, req.Minimo)
	respond(w, http.StatusOK, map[string]int{"nsa": nsa}, err)
}

func (h *PagamentoBancoHandler) Gerar(w http.ResponseWriter, r *http.Request) {
	var req financial_uc.GerarRemessaDTO
	if !security.DecodeBody(w, r, &req) {
		return
	}
	v, err := h.UC.Gerar(r.Context(), req)
	respond(w, http.StatusCreated, v, err)
}

func (h *PagamentoBancoHandler) Remessas(w http.ResponseWriter, r *http.Request) {
	ano, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil {
		ano = time.Now().Year()
	}
	v, err := h.UC.Remessas(r.Context(), ano)
	respond(w, http.StatusOK, v, err)
}

func (h *PagamentoBancoHandler) Remessa(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	v, err := h.UC.Remessa(r.Context(), id, false)
	respond(w, http.StatusOK, v, err)
}

// Arquivo devolve o .rem para mandar ao banco (pode baixar de novo).
func (h *PagamentoBancoHandler) Arquivo(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	v, err := h.UC.Remessa(r.Context(), id, true)
	if err != nil {
		respondErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=us-ascii")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="pagamento-%06d.rem"`, v.NSA))
	_, _ = io.WriteString(w, v.Conteudo)
}

func (h *PagamentoBancoHandler) Cancelar(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	respond(w, http.StatusOK, map[string]bool{"ok": true}, h.UC.Cancelar(r.Context(), id))
}

func (h *PagamentoBancoHandler) Retorno(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Conteudo string `json:"content"`
	}
	if !security.DecodeBody(w, r, &req) {
		return
	}
	v, err := h.UC.Retorno(r.Context(), req.Conteudo)
	respond(w, http.StatusOK, v, err)
}
