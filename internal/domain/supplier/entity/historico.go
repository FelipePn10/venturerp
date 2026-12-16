package entity

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// SupplierHistoryEntry é uma linha do histórico do cadastro, gravada pelo
// banco: criação, alteração de um campo (ou de uma conta bancária, campo
// "conta_bancaria:<id>"), bloqueio ou desbloqueio.
type SupplierHistoryEntry struct {
	ID         int64
	Evento     string
	Campo      *string
	Antes      json.RawMessage
	Depois     json.RawMessage
	Motivo     *string
	Por        *uuid.UUID
	PorNome    *string
	OcorridoEm time.Time
}
