package accounting_uc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/accounting/entity"
	domainrepo "github.com/FelipePn10/panossoerp/internal/domain/accounting/repository"
)

type planoECD struct {
	domainrepo.AccountingRepository
	lancamentos []*entity.AccountingJournalEntry
}

func (planoECD) GetAccountingPlan(context.Context, int64) (*entity.AccountingPlan, error) {
	return &entity.AccountingPlan{ID: 1}, nil
}
func (planoECD) ListAccountingAccountsByPlan(context.Context, int64) ([]*entity.AccountingAccount, error) {
	return []*entity.AccountingAccount{{ID: 501, AccountNumber: "1.1.01", IsAnalytic: true}, {ID: 502, AccountNumber: "2.1.01", IsAnalytic: true}}, nil
}
func (p planoECD) ListJournalEntries(context.Context, int64, int, time.Time, time.Time) ([]*entity.AccountingJournalEntry, error) {
	return p.lancamentos, nil
}

// QA-049: o I250 citava o id interno da conta (501), que não existe no I050.
func TestECDCitaAContaPeloNumeroDoPlano(t *testing.T) {
	uc := &ECDUseCase{Repo: planoECD{lancamentos: []*entity.AccountingJournalEntry{{EntryNumber: "1", DebitAccountID: 501, CreditAccountID: 502, Value: decimal.NewFromInt(10)}}}}
	txt, err := uc.GenerateECD(context.Background(), ECDRequest{PlanID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(txt, "|I250|1.1.01|") || !strings.Contains(txt, "|I250|2.1.01|") || strings.Contains(txt, "|I250|501|") {
		t.Fatalf("I250 sem o número da conta:\n%s", txt)
	}
	uc.Repo = planoECD{lancamentos: []*entity.AccountingJournalEntry{{EntryNumber: "2", DebitAccountID: 999, CreditAccountID: 502}}}
	if _, err := uc.GenerateECD(context.Background(), ECDRequest{PlanID: 1}); err == nil {
		t.Fatal("aceitou lançamento com conta fora do plano")
	}
}
