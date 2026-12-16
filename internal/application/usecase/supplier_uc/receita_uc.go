package supplier_uc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	cnpjentity "github.com/FelipePn10/panossoerp/internal/domain/cnpj/entity"
	cnpjservice "github.com/FelipePn10/panossoerp/internal/domain/cnpj/service"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
)

// WithReceita liga a consulta de CNPJ na Receita (o mesmo provedor do cliente).
func (uc *SupplierUseCase) WithReceita(p cnpjservice.Provider) *SupplierUseCase {
	uc.receita = p
	return uc
}

// regimeDaReceita: MEI e Simples vêm da consulta; o resto é regime normal.
// Sem a situação no Simples na resposta, devolve vazio: o regime gravado fica
// (um SIMPLES digitado à mão não vira NORMAL por falta de informação).
func regimeDaReceita(c *cnpjentity.Company) entity.TaxRegime {
	switch {
	case c.MEI:
		return entity.RegimeMEI
	case !c.SimplesInformado:
		return ""
	case c.SimplesOptant:
		return entity.RegimeSimples
	default:
		return entity.RegimeNormal
	}
}

func textoOuNil(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// AtualizarDaReceita consulta o CNPJ do fornecedor e grava a situação
// cadastral, a data da consulta e o regime tributário. Cria o endereço
// comercial só quando o fornecedor não tem nenhum; nome e endereços já
// gravados não mudam. Situação diferente de ATIVA volta como aviso: a nota de
// empresa inapta é inidônea (Lei 9.430/1996, art. 82), mas quem decide
// bloquear é o usuário.
func (uc *SupplierUseCase) AtualizarDaReceita(ctx context.Context, code int64) (*response.SupplierResponse, error) {
	if uc.receita == nil {
		return nil, fmt.Errorf("consulta de CNPJ não configurada")
	}
	s, err := uc.repo.GetSupplierByCode(ctx, code)
	if err != nil || s == nil {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", code))
	}
	if s.DocumentType != entity.DocumentCNPJ {
		return nil, errorsuc.NewValidationError("a consulta da Receita é só para CNPJ")
	}
	lctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	c, err := uc.receita.Lookup(lctx, entity.NormalizarDocumento(entity.DocumentCNPJ, s.DocumentNumber))
	if err != nil {
		if errors.Is(err, cnpjservice.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) {
			return nil, errorsuc.NewConflictError("a consulta da Receita não respondeu agora; tente de novo em alguns minutos")
		}
		return nil, err
	}
	status := strings.ToUpper(strings.TrimSpace(c.RegistrationStatus))
	if err := uc.repo.GravarConsultaReceita(ctx, code, status, regimeDaReceita(c)); err != nil {
		return nil, err
	}
	enderecos, err := uc.repo.ListAddresses(ctx, s.ID)
	if err != nil {
		return nil, err
	}
	if len(enderecos) == 0 && (strings.TrimSpace(c.Address.Street) != "" || strings.TrimSpace(c.Address.City) != "") {
		if _, err := uc.repo.AddAddress(ctx, &entity.SupplierAddress{
			SupplierID: s.ID, AddressType: entity.AddressComercial, ZipCode: textoOuNil(c.Address.ZipCode),
			Street: textoOuNil(c.Address.Street), Number: textoOuNil(c.Address.Number), Complement: textoOuNil(c.Address.Complement),
			Neighborhood: textoOuNil(c.Address.Neighborhood), City: textoOuNil(c.Address.City), UF: textoOuNil(c.Address.UF),
			Country: "Brasil", IsDefault: true,
		}); err != nil {
			return nil, err
		}
	}
	atualizado, err := uc.repo.GetSupplierByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	res := toSupplierResponse(atualizado)
	if status != "" && status != "ATIVA" {
		res.Avisos = append(res.Avisos, fmt.Sprintf(
			"a Receita informa o CNPJ como %s: a nota fiscal de fornecedor nessa situação é inidônea e o crédito do imposto pode ser glosado. Avalie bloquear o fornecedor", status))
	}
	return res, nil
}
