package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/indicadores_pv_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/recuperacao_uc"
	dom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// PosVendaQualidadeHandler expõe os indicadores do pós-venda, a CAPA aberta
// pelo chamado e a recuperação do custo junto ao fornecedor.
type PosVendaQualidadeHandler struct {
	indicadores *indicadores_pv_uc.UseCase
	rec         *recuperacao_uc.UseCase
}

func NewPosVendaQualidadeHandler(i *indicadores_pv_uc.UseCase, r *recuperacao_uc.UseCase) *PosVendaQualidadeHandler {
	return &PosVendaQualidadeHandler{indicadores: i, rec: r}
}

func (h *PosVendaQualidadeHandler) Indicadores(w http.ResponseWriter, r *http.Request) {
	out, err := h.indicadores.Painel(r.Context(), r.URL.Query().Get("de"), r.URL.Query().Get("ate"))
	responder(w, http.StatusOK, out, err)
}

func (h *PosVendaQualidadeHandler) AbrirCAPA(w http.ResponseWriter, r *http.Request) {
	code, ok := idDaRota(r, "code")
	if !ok {
		security.RespondError(w, http.StatusBadRequest, "chamado inválido")
		return
	}
	var dto recuperacao_uc.CAPADTO
	if !decodificar(w, r, &dto) {
		return
	}
	out, err := h.rec.AbrirCAPA(r.Context(), code, dto)
	responder(w, http.StatusCreated, out, err)
}

func (h *PosVendaQualidadeHandler) Listar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := h.rec.Listar(r.Context(), dom.Filtro{Situacao: q.Get("situacao"), Fornecedor: int64DaQuery(r, "fornecedor"), OSID: int64DaQuery(r, "os"),
		Origem: q.Get("origem"), Pedido: int64DaQuery(r, "pedido"), Vencidas: q.Get("vencidas") == "true"})
	responder(w, http.StatusOK, out, err)
}

func (h *PosVendaQualidadeHandler) Abrir(w http.ResponseWriter, r *http.Request) {
	var dto recuperacao_uc.AberturaDTO
	if !decodificar(w, r, &dto) {
		return
	}
	out, err := h.rec.Abrir(r.Context(), dto)
	responder(w, http.StatusCreated, out, err)
}

func (h *PosVendaQualidadeHandler) Obter(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		security.RespondError(w, http.StatusBadRequest, "reclamação inválida")
		return
	}
	out, err := h.rec.Obter(r.Context(), id)
	responder(w, http.StatusOK, out, err)
}

func (h *PosVendaQualidadeHandler) Mudar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		security.RespondError(w, http.StatusBadRequest, "reclamação inválida")
		return
	}
	var dto recuperacao_uc.MudancaDTO
	if !decodificar(w, r, &dto) {
		return
	}
	out, err := h.rec.Mudar(r.Context(), id, dto)
	responder(w, http.StatusOK, out, err)
}

// AbrirDaDoca abre a reclamação com as divergências da conferência da doca.
func (h *PosVendaQualidadeHandler) AbrirDaDoca(w http.ResponseWriter, r *http.Request) {
	var dto recuperacao_uc.AberturaDaDocaDTO
	if !decodificar(w, r, &dto) {
		return
	}
	out, err := h.rec.AbrirDaDoca(r.Context(), dto)
	responder(w, http.StatusCreated, out, err)
}

// DivergenciasLivres: as divergências da doca ainda não reclamadas.
func (h *PosVendaQualidadeHandler) DivergenciasLivres(w http.ResponseWriter, r *http.Request) {
	out, err := h.rec.DivergenciasLivres(r.Context(), recuperacao_uc.FiltroDivergencias{Pedido: int64DaQuery(r, "pedido"), Fornecedor: int64DaQuery(r, "fornecedor")})
	responder(w, http.StatusOK, out, err)
}

func (h *PosVendaQualidadeHandler) JuntarProva(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		security.RespondError(w, http.StatusBadRequest, "reclamação inválida")
		return
	}
	var dto recuperacao_uc.ProvaDTO
	if !decodificar(w, r, &dto) {
		return
	}
	out, err := h.rec.JuntarProva(r.Context(), id, dto)
	responder(w, http.StatusOK, out, err)
}

func (h *PosVendaQualidadeHandler) TirarProva(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	prova, ok2 := idDaRota(r, "prova")
	if !ok || !ok2 {
		security.RespondError(w, http.StatusBadRequest, "prova inválida")
		return
	}
	out, err := h.rec.TirarProva(r.Context(), id, prova)
	responder(w, http.StatusOK, out, err)
}

func (h *PosVendaQualidadeHandler) BaixarProva(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	arq, err := uuid.Parse(chi.URLParam(r, "arquivo"))
	if !ok || err != nil {
		security.RespondError(w, http.StatusBadRequest, "arquivo inválido")
		return
	}
	a, c, err := h.rec.AbrirProva(r.Context(), id, arq)
	servir(w, r, a, c, err)
}

func (h *PosVendaQualidadeHandler) MarcarEnviada(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		security.RespondError(w, http.StatusBadRequest, "reclamação inválida")
		return
	}
	out, err := h.rec.MarcarEnviada(r.Context(), id)
	responder(w, http.StatusOK, out, err)
}

// PDF: a reclamação para enviar ao fornecedor.
func (h *PosVendaQualidadeHandler) PDF(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		security.RespondError(w, http.StatusBadRequest, "reclamação inválida")
		return
	}
	pdf, nome, err := h.rec.PDF(r.Context(), id)
	pdfRH(w, nome, pdf, err)
}

// TratarRecusa: o desfecho (ou a contestação) da reclamação recusada.
func (h *PosVendaQualidadeHandler) TratarRecusa(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRota(r, "id")
	if !ok {
		security.RespondError(w, http.StatusBadRequest, "reclamação inválida")
		return
	}
	var dto recuperacao_uc.TratamentoDTO
	if !decodificar(w, r, &dto) {
		return
	}
	out, err := h.rec.TratarRecusa(r.Context(), id, dto)
	responder(w, http.StatusOK, out, err)
}
