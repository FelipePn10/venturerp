package entity

import (
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/google/uuid"
)

// Tipos de documento do fornecedor. As certidões (CND federal, CNDT, CRF do
// FGTS) são as que a empresa contratante confere para não responder
// solidariamente; as certificações e licenças entram na homologação.
var tiposDocumento = map[string]bool{
	"CND_FEDERAL": true, "CNDT": true, "CRF_FGTS": true, "ISO9001": true, "IATF16949": true,
	"ISO14001": true, "LICENCA_AMBIENTAL": true, "ALVARA": true, "OUTRO": true,
}

// SupplierDocument é uma certidão, certificação ou licença do fornecedor, com
// validade e o arquivo anexado.
type SupplierDocument struct {
	ID          int64
	SupplierID  int64
	DocType     string
	Description *string
	Number      *string
	IssuedAt    *time.Time
	ValidUntil  *time.Time
	ArquivoID   *uuid.UUID
	// ArquivoNome: nome do anexo, só leitura (vem de arquivos).
	ArquivoNome *string
	IsActive    bool
	CreatedAt   time.Time
	CreatedBy   *uuid.UUID
}

type SupplierDocumentInput struct {
	DocType              string
	Description, Number  *string
	IssuedAt, ValidUntil *time.Time
	ArquivoID            *uuid.UUID
}

func NewSupplierDocument(in SupplierDocumentInput) (*SupplierDocument, error) {
	tipo := strings.ToUpper(strings.TrimSpace(in.DocType))
	if !tiposDocumento[tipo] {
		return nil, domainerr.NewValidation("tipo de documento inválido: use CND federal, CNDT, CRF do FGTS, ISO 9001, IATF 16949, ISO 14001, licença ambiental, alvará ou outro")
	}
	desc := limpo(in.Description)
	if tipo == "OUTRO" && desc == nil {
		return nil, domainerr.NewValidation("descreva o documento do tipo outro")
	}
	if in.IssuedAt != nil && in.ValidUntil != nil && in.ValidUntil.Before(*in.IssuedAt) {
		return nil, domainerr.NewValidation("a validade do documento é anterior à emissão")
	}
	return &SupplierDocument{DocType: tipo, Description: desc, Number: limpo(in.Number),
		IssuedAt: in.IssuedAt, ValidUntil: in.ValidUntil, ArquivoID: in.ArquivoID, IsActive: true}, nil
}

// SituacaoDocumento compara a validade com o dia de hoje (só a data conta):
// vencido antes de hoje; a vencer de hoje até hoje + diasAviso; vigente depois.
func SituacaoDocumento(validUntil *time.Time, hoje time.Time, diasAviso int) string {
	if validUntil == nil {
		return "SEM_VALIDADE"
	}
	h := time.Date(hoje.Year(), hoje.Month(), hoje.Day(), 0, 0, 0, 0, time.UTC)
	v := time.Date(validUntil.Year(), validUntil.Month(), validUntil.Day(), 0, 0, 0, 0, time.UTC)
	switch {
	case v.Before(h):
		return "VENCIDO"
	case !v.After(h.AddDate(0, 0, diasAviso)):
		return "A_VENCER"
	default:
		return "VIGENTE"
	}
}
