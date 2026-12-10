package fiscal_uc

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
	"github.com/shopspring/decimal"
)

// AuthorizeCTeUseCase transmits a locally registered CT-e to SEFAZ via Focus.
// The CT-e must carry emission_data (the structured detail of parties, modal and
// municipalities); the emitente is filled from the fiscal config.
type AuthorizeCTeUseCase struct {
	Repo repository.FiscalRepository
	Auth ports.AuthService
	// Reforma: grupo IBS/CBS do CT-e. Sem ele vale a lei com tributação
	// integral (000001).
	Reforma repository.ReformaTributariaRepository
}

// gravadorIBSCBSDoCTe: o repositório que guarda o IBS/CBS do CT-e emitido.
type gravadorIBSCBSDoCTe interface {
	GravarIBSCBSDoCTe(ctx context.Context, id int64, ibs, cbs decimal.Decimal) error
}

func (uc *AuthorizeCTeUseCase) Execute(ctx context.Context, id int64) (*response.FiscalCTeResponse, error) {
	if !uc.Auth.CanAuthorizeFiscalExit(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}

	cte, err := uc.Repo.GetCTeByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if cte.Status == "AUTORIZADO" {
		return nil, errorsuc.NewConflictError(fmt.Sprintf("CT-e %d já está autorizado", id))
	}
	if cte.EmissionData == nil || *cte.EmissionData == "" {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("CT-e %d não possui emission_data — informe os dados de emissão (partes, modal, municípios) para autorizar", id))
	}

	var payload focusnfe.CTePayload
	if err := json.Unmarshal([]byte(*cte.EmissionData), &payload); err != nil {
		return nil, errorsuc.NewValidationError("os dados de emissão do CT-e estão em formato inválido: " + err.Error())
	}

	cfg, err := uc.Repo.GetFiscalConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.FocusNfeToken == nil || *cfg.FocusNfeToken == "" {
		return nil, errorsuc.NewValidationError("o token da Focus NF-e não está configurado — acesse Configurações Fiscais")
	}

	if err := uc.montarPayload(ctx, cte, cfg, &payload); err != nil {
		return nil, err
	}
	// O IBS/CBS fica gravado ANTES da transmissão, como o retrato da NF-e.
	if g, ok := uc.Repo.(gravadorIBSCBSDoCTe); ok {
		if err := g.GravarIBSCBSDoCTe(ctx, id, cte.ValorIBS, cte.ValorCBS); err != nil {
			return nil, err
		}
	}

	focusCli := focusnfe.NewClient(*cfg.FocusNfeToken, cfg.FocusNfeAmbiente)
	focusCli.WithLogger(func(endpoint, method, reqBody, respBody string, statusCode, durationMs int) {
		if errLog := uc.Repo.SaveFocusLog(ctx, id, endpoint, method, reqBody, respBody, statusCode, durationMs); errLog != nil {
			// A chamada à Focus já aconteceu: não dá para desfazê-la, mas a falha
			// de registrar a comunicação não pode sumir.
			slog.Error("falha ao gravar o registro da comunicação com a Focus", "documento", id, "endpoint", endpoint, "erro", errLog)
		}
	})

	ref := fmt.Sprintf("cte%d%d", id, time.Now().UnixNano()%1000000)
	if len(ref) > 50 {
		ref = ref[:50]
	}

	resp, err := focusCli.AutorizarCTe(ctx, ref, payload)
	if err != nil {
		if _, errSit := uc.Repo.UpdateCTeStatus(ctx, id, "REJEITADO"); errSit != nil {
			slog.Error("CT-e recusado não pôde ser marcado como rejeitado", "documento", id, "erro", errSit)
		}
		return nil, erroDaEmissora(ctx, "o CT-e", id, err)
	}

	authorized, err := uc.Repo.UpdateCTeAuthorization(ctx, id, resp.ChaveCTe, resp.Protocolo, ref)
	if err != nil {
		return nil, err
	}
	return toFiscalCTeResponse(authorized), nil
}

// montarPayload completa o detalhe digitado com o que é do cadastro: emitente
// (a empresa), CFOP, valores, ICMS e o grupo IBS/CBS da data de emissão.
func (uc *AuthorizeCTeUseCase) montarPayload(ctx context.Context, cte *entity.FiscalCTe, cfg *entity.FiscalConfig, payload *focusnfe.CTePayload) error {
	if payload.Modal == "" {
		payload.Modal = "01" // rodoviário
	}
	if payload.DataEmissao == "" {
		payload.DataEmissao = dataHoraEmissao(cte.DataEmissao, time.Now())
	}
	if payload.NaturezaOperacao == "" {
		payload.NaturezaOperacao = "Prestação de serviço de transporte"
	}
	if payload.CFOP == "" {
		payload.CFOP = cte.Cfop
	}
	var faltando []string
	if len(payload.CFOP) != 4 {
		faltando = append(faltando, "CFOP")
	}
	if payload.MunicipioInicio == "" || payload.MunicipioInicioUF == "" {
		faltando = append(faltando, "município de início da prestação")
	}
	if payload.MunicipioFim == "" || payload.MunicipioFimUF == "" {
		faltando = append(faltando, "município de fim da prestação")
	}
	if payload.Remetente.Nome == "" {
		faltando = append(faltando, "remetente")
	}
	if payload.Destinatario.Nome == "" {
		faltando = append(faltando, "destinatário")
	}
	if payload.TomadorServico != nil && *payload.TomadorServico == 4 && (payload.Tomador == nil || payload.Tomador.Nome == "") {
		faltando = append(faltando, "tomador (tomador do serviço = outros)")
	}
	if len(faltando) > 0 {
		return errorsuc.NewValidationError(fmt.Sprintf("CT-e %d: informe %s nos dados de emissão", cte.ID, strings.Join(faltando, ", ")))
	}
	// O payload da Focus é numérico: a conversão fica aqui, na borda.
	if payload.ValorTotalPrestacao == 0 {
		payload.ValorTotalPrestacao = cte.ValorTotal.InexactFloat64()
	}
	if payload.ICMS.SituacaoTributaria == "" {
		st := "90"
		if cte.CstICMS != nil && *cte.CstICMS != "" {
			st = *cte.CstICMS
		}
		payload.ICMS = focusnfe.CTeICMS{
			SituacaoTributaria: st,
			BaseCalculo:        cte.BaseICMS.InexactFloat64(),
			Aliquota:           cte.AliqICMS.Mul(decimal.NewFromInt(100)).InexactFloat64(),
			Valor:              cte.ValorICMS.InexactFloat64(),
		}
	}
	payload.Emitente = focusnfe.CTeParte{
		CNPJ:            cfg.CnpjEmpresa,
		IE:              derefStr(cfg.IEEmpresa),
		Nome:            cfg.RazaoSocial,
		Logradouro:      cfg.Logradouro,
		Numero:          cfg.Numero,
		Bairro:          cfg.Bairro,
		Municipio:       cfg.Municipio,
		CodigoMunicipio: cfg.CodigoMunicipio,
		UF:              cfg.UFEmpresa,
		CEP:             cfg.CEP,
		Telefone:        derefStr(cfg.Telefone),
	}

	// IBS/CBS (LC 214/2025): a prestação de transporte é tributada como
	// qualquer serviço; base = valor da prestação menos o ICMS (art. 12, § 2º).
	// cClassTrib pelo CFOP do cadastro da empresa, senão tributação integral.
	prestacao := decimal.NewFromFloat(payload.ValorTotalPrestacao).Round(2)
	icms := decimal.NewFromFloat(payload.ICMS.Valor).Round(2)
	est, err := estimarReforma(ctx, uc.Reforma, regimeSimples(cfg), cte.DataEmissao, []linhaEstimativa{{
		CFOP: payload.CFOP, Base: reforma.ComposicaoBase{Produto: prestacao, ICMS: icms}}})
	if err != nil {
		return err
	}
	receber := prestacao
	cte.ValorIBS, cte.ValorCBS = est.IBS, est.CBS
	if est.Aplica {
		g := est.Grupos[0]
		payload.IBSCBS = &focusnfe.CTeIBSCBS{NFEItemIBSCBS: *grupoFocus(g)}
		if est.SomaNoTotal {
			// 2027: vTotDFe = vTPrest + IBS + CBS, como o vNFTot da NF-e.
			total := prestacao.Add(est.Cobrado()).InexactFloat64()
			payload.IBSCBS.TotalDFe = &total
			if est.Cobranca != reforma.CobrancaEmbutida {
				receber = prestacao.Add(est.Cobrado())
			}
		}
	}
	if payload.ValorReceber == 0 {
		payload.ValorReceber = receber.InexactFloat64()
	}
	return nil
}
