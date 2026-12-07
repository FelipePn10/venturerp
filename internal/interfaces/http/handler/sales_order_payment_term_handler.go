package handler

import (
	"context"
	"net/http"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/sales_order_uc"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

type alterarCondicaoPedido interface {
	Execute(ctx context.Context, code, condicao int64) (*sales_order_uc.ResultadoCondicao, error)
}

// SalesOrderPaymentTerm atende PATCH /api/sales-order/{code}/payment-term
// {"payment_term_code": 3}.
func SalesOrderPaymentTerm(uc alterarCondicaoPedido) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code, ok := pathID(w, r, "code")
		var body struct {
			PaymentTermCode int64 `json:"payment_term_code"`
		}
		if !ok || !security.DecodeBody(w, r, &body) {
			return
		}
		res, err := uc.Execute(r.Context(), code, body.PaymentTermCode)
		if err != nil {
			security.RespondUseCaseError(w, err)
			return
		}
		security.RespondJSON(w, http.StatusOK, res)
	}
}
