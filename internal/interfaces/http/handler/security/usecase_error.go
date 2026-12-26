package security

import (
	"errors"
	"log/slog"
	"net/http"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/planned_order_uc"
	enums "github.com/FelipePn10/panossoerp/internal/domain/enums/types"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// RespondUseCaseError maps an application/use-case error to the appropriate
// HTTP status code and writes a JSON error response. It recognises the typed
// errors from the errorsuc package as well as raw Postgres errors that leak
// through repository wrapping (unique violation -> 409, not-null/check/fk ->
// 422), so callers no longer collapse every failure to 500.
func RespondUseCaseError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errorsuc.ErrUnauthorized):
		msg := "usuário não autorizado para esta operação"
		var comMotivo interface{ MotivoDo403() string }
		if errors.As(err, &comMotivo) {
			msg = comMotivo.MotivoDo403()
		}
		RespondErrorCode(w, http.StatusForbidden, "ACESSO_NEGADO", msg)
		return
	}

	// Valor fora de uma lista fechada (operador, tipo, natureza…). Sem este
	// ramo o erro só era traduzido quando nascia na decodificação do corpo;
	// nascendo dentro do caso de uso, virava 500 genérico.
	var invalido *enums.InvalidValueError
	if errors.As(err, &invalido) {
		RespondErrorCode(w, http.StatusUnprocessableEntity, "VALOR_NAO_ACEITO", invalido.Error())
		return
	}

	// Regra de negócio que virou sentinela (`errors.New` no pacote do caso de
	// uso) continuava caindo em 500. Quem tentava liberar uma ordem já liberada
	// via "erro interno do servidor" no lugar do motivo. A lista é curta e
	// explícita de propósito: cada entrada é uma regra com mensagem pronta.
	for _, regra := range regrasDeNegocio {
		if errors.Is(err, regra) {
			RespondErrorCode(w, http.StatusUnprocessableEntity, "REGRA_DE_NEGOCIO", err.Error())
			return
		}
	}

	if v, ok := errorsuc.AsValidation(err); ok {
		RespondErrorCode(w, http.StatusUnprocessableEntity, "VALIDACAO_DE_DOMINIO", v.Error())
		return
	}
	if c, ok := errorsuc.AsConflict(err); ok {
		RespondErrorCode(w, http.StatusConflict, "CONFLITO_DE_DOMINIO", c.Error())
		return
	}
	if n, ok := errorsuc.AsNotFound(err); ok {
		RespondErrorCode(w, http.StatusNotFound, "REGISTRO_NAO_ENCONTRADO", n.Error())
		return
	}
	// Recusa de serviço de fora (Focus NF-e/SEFAZ, CNPJ, banco): 502 com o
	// MOTIVO do terceiro. Como 500 genérico, quem tentava faturar não tinha como
	// saber que o problema era "CNPJ do emitente não autorizado".
	if e, ok := errorsuc.AsExternalService(err); ok {
		RespondErrorCode(w, http.StatusBadGateway, "SERVICO_EXTERNO_RECUSOU", e.Error())
		return
	}

	// Consulta que não achou a linha é "registro não encontrado", não falha do
	// servidor. Sem isto, todo repositório que deixa o pgx.ErrNoRows subir sem
	// embrulhar devolve 500 com "erro interno do servidor" — que não diz nada
	// ao usuário e ainda esconde o motivo real.
	if errors.Is(err, pgx.ErrNoRows) {
		RespondErrorCode(w, http.StatusNotFound, "REGISTRO_NAO_ENCONTRADO",
			"registro não encontrado na empresa autenticada")
		return
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "40P01", "40001": // deadlock_detected, serialization_failure
			// Duas operações disputaram o mesmo registro e o banco desfez esta. Nada
			// foi gravado; repetir resolve.
			RespondErrorCode(w, http.StatusConflict, "CONFLITO_DE_DOMINIO", "outro lançamento estava alterando os mesmos dados agora: nada foi gravado, tente de novo")
			return
		case "23505": // unique_violation
			RespondError(w, http.StatusConflict, "já existe um registro com os dados informados")
			return
		case "23503": // foreign_key_violation
			RespondError(w, http.StatusUnprocessableEntity, "um dos vínculos informados não existe na empresa autenticada")
			return
		case "22P02": // invalid_text_representation (valor fora de um enum)
			RespondError(w, http.StatusUnprocessableEntity, "um dos campos de lista recebeu um valor que o sistema não reconhece")
			return
		case "22001": // string_data_right_truncation
			// Texto maior que a coluna. Virava 500 "erro interno do servidor"
			// quando o usuário digitava além do limite — um campo de 2
			// caracteres recebendo "TESTE", por exemplo.
			RespondError(w, http.StatusUnprocessableEntity, "um dos campos recebeu mais caracteres do que o cadastro permite")
			return
		case "22007", "22008": // invalid_datetime_format, datetime_field_overflow
			// Data ou hora digitada num formato que a coluna não entende. Era
			// erro do usuário respondido como falha do servidor.
			RespondError(w, http.StatusUnprocessableEntity, "uma das datas ou horas informadas está em formato inválido")
			return
		case "22003": // numeric_value_out_of_range
			RespondError(w, http.StatusUnprocessableEntity, "um dos valores numéricos está fora da faixa que o cadastro aceita")
			return
		case "P0001": // RAISE EXCEPTION de regra do banco: a mensagem é para o usuário
			RespondErrorCode(w, http.StatusUnprocessableEntity, "REGRA_DE_NEGOCIO", pgErr.Message)
			return
		case "23502", "23514": // not_null_violation, check_violation
			RespondError(w, http.StatusUnprocessableEntity, "há um campo obrigatório ausente ou inválido")
			return
		}
	}

	slog.Error("erro interno em caso de uso", "error", err)
	RespondError(w, http.StatusInternalServerError, err.Error())
}

// isClassified diz se RespondUseCaseError sabe traduzir este erro em algo que
// o usuário entenda, em vez de cair no 500 genérico.
func isClassified(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errorsuc.ErrUnauthorized) || errors.Is(err, pgx.ErrNoRows) {
		return true
	}
	if _, ok := errorsuc.AsValidation(err); ok {
		return true
	}
	if _, ok := errorsuc.AsConflict(err); ok {
		return true
	}
	if _, ok := errorsuc.AsNotFound(err); ok {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr)
}

// regrasDeNegocio são sentinelas de domínio que devem chegar ao usuário com o
// texto delas, não como falha do servidor.
var regrasDeNegocio = []error{
	planned_order_uc.ErrInvalidPlanningTransition,
	planned_order_uc.ErrFirmDateChange,
}
