package fiscal_uc

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
)

type LinhaCreditoPresumidoResponse struct {
	Origem     string `json:"origem"`
	NotaID     int64  `json:"nota_id"`
	Numero     int64  `json:"numero"`
	Data       string `json:"data"`
	Fornecedor string `json:"fornecedor"`
	NCM        string `json:"ncm"`
	Descricao  string `json:"descricao"`
	Valor      string `json:"valor"`
	PercCBS    string `json:"perc_cbs"`
	PercIBS    string `json:"perc_ibs"`
	CreditoCBS string `json:"credito_cbs"`
	CreditoIBS string `json:"credito_ibs"`
	Excluida   string `json:"excluida,omitempty"`
}

type CreditoPresumidoResponse struct {
	Competencia string                          `json:"competencia"`
	Linhas      []LinhaCreditoPresumidoResponse `json:"linhas"`
	TotalCBS    string                          `json:"total_cbs"`
	TotalIBS    string                          `json:"total_ibs"`
}

// CreditoPresumidoResiduos: crédito presumido a apropriar na compra de
// resíduos sólidos da competência (MM/AAAA). Ele se apropria por evento no
// portal da RFB (cCredPres 03 não vai na NF-e) e não entra na apuração.
func (uc *ReformaTributariaUseCase) CreditoPresumidoResiduos(ctx context.Context, competencia string) (*CreditoPresumidoResponse, error) {
	if !uc.Auth.CanListFiscalExits(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	var mes, ano int
	if n, err := fmt.Sscanf(competencia, "%d/%d", &mes, &ano); err != nil || n != 2 || mes < 1 || mes > 12 || ano < 2000 {
		return nil, errorsuc.NewValidationError("competência no formato MM/AAAA")
	}
	linhas, err := uc.Repo.CreditoPresumidoResiduos(ctx, ano, mes)
	if err != nil {
		return nil, err
	}
	out := &CreditoPresumidoResponse{Competencia: fmt.Sprintf("%02d/%d", mes, ano), Linhas: []LinhaCreditoPresumidoResponse{}}
	var cbs, ibs decimal.Decimal
	for _, l := range linhas {
		cbs, ibs = cbs.Add(l.CreditoCBS), ibs.Add(l.CreditoIBS)
		out.Linhas = append(out.Linhas, LinhaCreditoPresumidoResponse{Origem: l.Origem, NotaID: l.NotaID, Numero: l.Numero, Data: l.Data.Format("2006-01-02"),
			Fornecedor: l.Fornecedor, NCM: l.NCM, Descricao: l.Descricao, Valor: l.Valor.StringFixed(2), PercCBS: l.PercCBS.String(), PercIBS: l.PercIBS.String(),
			CreditoCBS: l.CreditoCBS.StringFixed(2), CreditoIBS: l.CreditoIBS.StringFixed(2), Excluida: l.Excluida})
	}
	out.TotalCBS, out.TotalIBS = cbs.StringFixed(2), ibs.StringFixed(2)
	return out, nil
}
