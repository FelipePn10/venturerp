package employee

import (
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
)

// QA-096: "todos" com EPI ou ferramenta em posse não pode abortar a passagem.
func TestTransferiveisDeixaEPIEFerramenta(t *testing.T) {
	got := transferiveis([]entity.Pendency{{Kind: entity.HandoverEPI}, {Kind: entity.HandoverItemBuyer}, {Kind: entity.HandoverTool}})
	if len(got) != 1 || got[0] != entity.HandoverItemBuyer {
		t.Fatalf("transferíveis = %v", got)
	}
}
