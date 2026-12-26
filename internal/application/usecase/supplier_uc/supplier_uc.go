package supplier_uc

import (
	"context"
	"fmt"
	"strings"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/repository"
	"github.com/FelipePn10/panossoerp/internal/pkg/validation"
	"github.com/FelipePn10/panossoerp/internal/shared/ptrutil"

	cnpjservice "github.com/FelipePn10/panossoerp/internal/domain/cnpj/service"
)

// SupplierUseCase consolidates all supplier-related operations.
type SupplierUseCase struct {
	repo repository.SupplierRepository
	auth ports.AuthService
	// TransportadoraAtiva diz se o fornecedor tem perfil de transportadora
	// ativo (VSUP0140). Opcional: sem ele, a conferência não é feita.
	TransportadoraAtiva func(ctx context.Context, supplierCode int64) (bool, error)
	// PendenciasParaInativar diz o que impede inativar o fornecedor (contrato
	// ativo, pedido em aberto) e o que só vira aviso (título, reclamação).
	// Opcional: sem ele, a conferência não é feita.
	PendenciasParaInativar func(ctx context.Context, supplierCode int64) (bloqueios, avisos []string, err error)
	// TabelasDeCompra traduz o id da tabela de preço do vínculo no código.
	// Opcional: sem ele, as defaults não trazem tabela de preço.
	TabelasDeCompra ports.TabelaDeCompraPorID
	// ClasseIQF traz a classe do IQF e o efeito dela nas compras. Opcional:
	// sem ela, as defaults não trazem IQF.
	ClasseIQF ports.ClasseIQFProvider
	// receita consulta o CNPJ na Receita (situação, regime, endereço). Opcional.
	receita cnpjservice.Provider
	// Arquivos abre o anexo dos documentos. Opcional: sem ele, o download responde que o armazenamento não está configurado.
	Arquivos LeitorDeArquivos
}

func NewSupplierUseCase(repo repository.SupplierRepository, auth ...ports.AuthService) *SupplierUseCase {
	uc := &SupplierUseCase{repo: repo}
	if len(auth) > 0 {
		uc.auth = auth[0]
	}
	return uc
}

// ─── Supplier Types ─────────────────────────────────────────────────────────

func (uc *SupplierUseCase) CreateSupplierType(ctx context.Context, dto request.CreateSupplierTypeDTO) (*response.SupplierTypeResponse, error) {
	code, err := uc.repo.NextSupplierTypeCode(ctx)
	if err != nil {
		return nil, fmt.Errorf("generating supplier type code: %w", err)
	}
	t, err := entity.NewSupplierType(code, dto.Description, entity.SupplierKind(dto.Kind))
	if err != nil {
		return nil, err
	}
	created, err := uc.repo.CreateSupplierType(ctx, t)
	if err != nil {
		return nil, err
	}
	return toSupplierTypeResponse(created), nil
}

func (uc *SupplierUseCase) UpdateSupplierType(ctx context.Context, dto request.UpdateSupplierTypeDTO) (*response.SupplierTypeResponse, error) {
	t, err := uc.repo.GetSupplierTypeByCode(ctx, dto.Code)
	if err != nil {
		return nil, err
	}
	t.Description = dto.Description
	if dto.Kind != "" {
		t.Kind = entity.SupplierKind(dto.Kind)
	}
	if dto.IsActive != nil {
		t.IsActive = *dto.IsActive
	}
	updated, err := uc.repo.UpdateSupplierType(ctx, t)
	if err != nil {
		return nil, err
	}
	return toSupplierTypeResponse(updated), nil
}

func (uc *SupplierUseCase) GetSupplierType(ctx context.Context, code int64) (*response.SupplierTypeResponse, error) {
	t, err := uc.repo.GetSupplierTypeByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return toSupplierTypeResponse(t), nil
}

func (uc *SupplierUseCase) ListSupplierTypes(ctx context.Context, onlyActive bool) ([]*response.SupplierTypeResponse, error) {
	list, err := uc.repo.ListSupplierTypes(ctx, onlyActive)
	if err != nil {
		return nil, err
	}
	return toSupplierTypeResponses(list), nil
}

// ─── Supplier Contact Types ───────────────────────────────────────────────────

func (uc *SupplierUseCase) CreateContactType(ctx context.Context, dto request.CreateSupplierContactTypeDTO) (*response.SupplierContactTypeResponse, error) {
	code, err := uc.repo.NextContactTypeCode(ctx)
	if err != nil {
		return nil, fmt.Errorf("generating contact type code: %w", err)
	}
	ct, err := entity.NewSupplierContactType(code, dto.Description)
	if err != nil {
		return nil, err
	}
	created, err := uc.repo.CreateContactType(ctx, ct)
	if err != nil {
		return nil, err
	}
	return toContactTypeResponse(created), nil
}

func (uc *SupplierUseCase) ListContactTypes(ctx context.Context, onlyActive bool) ([]*response.SupplierContactTypeResponse, error) {
	list, err := uc.repo.ListContactTypes(ctx, onlyActive)
	if err != nil {
		return nil, err
	}
	return toContactTypeResponses(list), nil
}

// ─── Suppliers ────────────────────────────────────────────────────────────────

func (uc *SupplierUseCase) CreateSupplier(ctx context.Context, dto request.CreateSupplierDTO) (*response.SupplierResponse, error) {
	if uc.auth != nil {
		actor, err := uc.auth.UserID(ctx)
		if err != nil {
			return nil, err
		}
		dto.CreatedBy = actor
	}
	// Reject duplicate document (spec: existing register for the same CPF/CNPJ).
	existing, err := uc.repo.GetSupplierByDocument(ctx, dto.DocumentNumber)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("já existe um fornecedor (código %d) cadastrado para o documento %s", existing.Code, dto.DocumentNumber))
	}

	// Resolve the supplier type to obtain both its ID and kind (IE rule).
	var typeID *int64
	var typeKind entity.SupplierKind
	if dto.SupplierTypeCode != nil {
		st, err := uc.repo.GetSupplierTypeByCode(ctx, *dto.SupplierTypeCode)
		if err != nil {
			return nil, fmt.Errorf("tipo de fornecedor inválido: %w", err)
		}
		typeID = &st.ID
		typeKind = st.Kind
	}

	code, err := uc.repo.NextSupplierCode(ctx)
	if err != nil {
		return nil, fmt.Errorf("generating supplier code: %w", err)
	}

	s, err := entity.NewSupplier(code, entity.SupplierInput{
		Name:                            dto.Name,
		TradeName:                       dto.TradeName,
		PersonType:                      entity.PersonType(dto.PersonType),
		DocumentType:                    entity.DocumentType(dto.DocumentType),
		DocumentNumber:                  dto.DocumentNumber,
		TypeKind:                        typeKind,
		StateRegistration:               dto.StateRegistration,
		ICMSContributor:                 entity.ICMSContributor(dto.ICMSContributor),
		IsMEI:                           dto.IsMEI,
		AgricultureMinistryRegistration: dto.AgricultureMinistryRegistration,
	}, dto.CreatedBy)
	if err != nil {
		return nil, err
	}

	// Apply optional / classification fields.
	s.CorporateCode = dto.CorporateCode
	s.IsRepresentative = dto.IsRepresentative
	s.IsCustomer = dto.IsCustomer
	s.MunicipalRegistration = dto.MunicipalRegistration
	s.SupplierTypeID = typeID
	s.PaymentConditionID = dto.PaymentConditionID
	s.CarrierID = dto.CarrierID
	s.RegionID = dto.RegionID
	s.Homologated = dto.Homologated
	if err := aplicarRegimeEForma(s, dto.TaxRegime, dto.DefaultPaymentMethod); err != nil {
		return nil, err
	}
	if dto.FreightType != "" {
		s.FreightType = entity.FreightType(dto.FreightType)
	}
	if dto.ViticolaObligation != "" {
		s.ViticolaObligation = entity.ViticolaObligation(dto.ViticolaObligation)
	}
	// A condição de ICMS já foi resolvida e validada pelo construtor, do mesmo
	// campo — não repetir aqui, para as duas pontas não divergirem.
	if dto.TrackingPlatform != "" {
		s.TrackingPlatform = entity.TrackingPlatform(dto.TrackingPlatform)
	}
	s.GLNCode = dto.GLNCode

	created, err := uc.repo.CreateSupplier(ctx, s)
	if err != nil {
		return nil, err
	}
	return toSupplierResponse(created), nil
}

func (uc *SupplierUseCase) UpdateSupplier(ctx context.Context, dto request.UpdateSupplierDTO) (*response.SupplierResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, dto.Code)
	if err != nil {
		return nil, err
	}

	var typeKind entity.SupplierKind
	if dto.SupplierTypeCode != nil {
		st, err := uc.repo.GetSupplierTypeByCode(ctx, *dto.SupplierTypeCode)
		if err != nil {
			return nil, fmt.Errorf("tipo de fornecedor inválido: %w", err)
		}
		s.SupplierTypeID = &st.ID
		typeKind = st.Kind
	}

	// Re-validate the state registration / MEI rules on update.
	//
	// A condição de ICMS a valer é a do corpo quando ele a informa; omitida, vale a
	// que está gravada. Sem isso, alterar qualquer campo de um fornecedor não
	// contribuinte voltaria a exigir a inscrição que ele legitimamente não tem.
	condicaoICMS := s.ICMSContributor
	if dto.ICMSContributor != "" {
		condicaoICMS = entity.ICMSContributor(dto.ICMSContributor)
	}
	if !condicaoICMS.IsValid() {
		return nil, errorsuc.NewValidationError(fmt.Sprintf(
			"condição de ICMS %q não existe — use CONTRIBUINTE, NAO_CONTRIBUINTE ou ISENTO", dto.ICMSContributor))
	}
	if typeKind.RequiresStateRegistration() && condicaoICMS.RequiresStateRegistration() {
		if dto.StateRegistration == nil || strings.TrimSpace(*dto.StateRegistration) == "" {
			return nil, errorsuc.NewValidationError(
				"informe a inscrição estadual: fornecedor contribuinte de ICMS tem inscrição. " +
					"Se este não é contribuinte, marque a condição de ICMS como não contribuinte ou isento " +
					"e a inscrição deixa de ser exigida")
		}
	}
	if dto.IsMEI && entity.PersonType(dto.PersonType) == entity.PersonFisica {
		return nil, errorsuc.NewValidationError("microempreendedor individual não pode ser marcado para pessoa física")
	}
	switch entity.DocumentType(dto.DocumentType) {
	case entity.DocumentCNPJ:
		if !validation.ValidateCNPJ(dto.DocumentNumber) {
			return nil, errorsuc.NewValidationError("CNPJ inválido")
		}
	case entity.DocumentCPF:
		if !validation.ValidateCPF(dto.DocumentNumber) {
			return nil, errorsuc.NewValidationError("CPF inválido")
		}
	}

	s.CorporateCode = dto.CorporateCode
	var avisosInativar []string
	if dto.IsActive != nil {
		// Fornecedor inativo com transportadora ativa faria a NF-e e a carga
		// usarem um cadastro que ninguém mais mantém.
		if s.IsActive && !*dto.IsActive && uc.TransportadoraAtiva != nil {
			ativa, err := uc.TransportadoraAtiva(ctx, s.Code)
			if err != nil {
				return nil, err
			}
			if ativa {
				return nil, errorsuc.NewConflictError("este fornecedor é uma transportadora ativa: inative-a primeiro na VSUP0140 (Cadastro de Transportadora)")
			}
		}
		if s.IsActive && !*dto.IsActive && uc.PendenciasParaInativar != nil {
			bloqueios, av, err := uc.PendenciasParaInativar(ctx, s.Code)
			if err != nil {
				return nil, err
			}
			if len(bloqueios) > 0 {
				return nil, errorsuc.NewConflictError("o fornecedor ainda gera compra e não pode ser inativado: " + strings.Join(bloqueios, "; "))
			}
			avisosInativar = av
		}
		s.IsActive = *dto.IsActive
	}
	s.IsRepresentative = dto.IsRepresentative
	s.IsCustomer = dto.IsCustomer
	s.Name = dto.Name
	s.TradeName = dto.TradeName
	s.PersonType = entity.PersonType(dto.PersonType)
	s.DocumentType = entity.DocumentType(dto.DocumentType)
	s.DocumentNumber = entity.NormalizarDocumento(s.DocumentType, dto.DocumentNumber)
	// Outro cadastro ativo da empresa com o mesmo CNPJ/CPF: a mensagem diz qual,
	// em vez do erro cru do índice único.
	outro, err := uc.repo.GetSupplierByDocument(ctx, s.DocumentNumber)
	if err != nil {
		return nil, err
	}
	if outro != nil && outro.Code != s.Code && outro.IsActive {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("já existe um fornecedor (código %d) cadastrado para o documento %s", outro.Code, s.DocumentNumber))
	}
	s.StateRegistration = dto.StateRegistration
	s.MunicipalRegistration = dto.MunicipalRegistration
	s.PaymentConditionID = dto.PaymentConditionID
	s.CarrierID = dto.CarrierID
	s.RegionID = dto.RegionID
	s.GLNCode = dto.GLNCode
	s.AgricultureMinistryRegistration = dto.AgricultureMinistryRegistration
	s.IsMEI = dto.IsMEI
	s.Homologated = dto.Homologated
	if err := aplicarRegimeEForma(s, dto.TaxRegime, dto.DefaultPaymentMethod); err != nil {
		return nil, err
	}
	if dto.FreightType != "" {
		s.FreightType = entity.FreightType(dto.FreightType)
	}
	if dto.ViticolaObligation != "" {
		s.ViticolaObligation = entity.ViticolaObligation(dto.ViticolaObligation)
	}
	s.ICMSContributor = condicaoICMS.OuPadrao()
	if dto.TrackingPlatform != "" {
		s.TrackingPlatform = entity.TrackingPlatform(dto.TrackingPlatform)
	}

	updated, err := uc.repo.UpdateSupplier(ctx, s)
	if err != nil {
		return nil, err
	}
	// Spec: propagate the IE to other registrations sharing the same document.
	if updated.StateRegistration != nil && *updated.StateRegistration != "" {
		if perr := uc.repo.PropagateStateRegistration(ctx, updated.DocumentNumber, updated.StateRegistration, updated.Code); perr != nil {
			return nil, fmt.Errorf("propagating state registration: %w", perr)
		}
	}
	resp := toSupplierResponse(updated)
	resp.Avisos = append(resp.Avisos, avisosInativar...)
	return resp, nil
}

// DeleteSupplier hard-deletes a supplier. Blocked (friendly error) when purchase
// orders / import processes still reference it; inactivate instead.
func (uc *SupplierUseCase) DeleteSupplier(ctx context.Context, code int64) error {
	return uc.repo.DeleteSupplier(ctx, code)
}

func (uc *SupplierUseCase) GetSupplier(ctx context.Context, code int64) (*response.SupplierResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	// Hydrate folders.
	if s.Addresses, err = uc.repo.ListAddresses(ctx, s.ID); err != nil {
		return nil, err
	}
	if s.Phones, err = uc.repo.ListPhones(ctx, s.ID); err != nil {
		return nil, err
	}
	if s.Emails, err = uc.repo.ListEmails(ctx, s.ID); err != nil {
		return nil, err
	}
	if s.DueDates, err = uc.repo.ListDueDates(ctx, s.ID); err != nil {
		return nil, err
	}
	contacts, err := uc.repo.ListContacts(ctx, s.ID)
	if err != nil {
		return nil, err
	}
	for _, c := range contacts {
		if c.Phones, err = uc.repo.ListContactPhones(ctx, c.ID); err != nil {
			return nil, err
		}
		if c.Emails, err = uc.repo.ListContactEmails(ctx, c.ID); err != nil {
			return nil, err
		}
	}
	s.Contacts = contacts
	return toSupplierResponse(s), nil
}

func (uc *SupplierUseCase) ListSuppliers(ctx context.Context, onlyActive bool) ([]*response.SupplierResponse, error) {
	list, err := uc.repo.ListSuppliers(ctx, onlyActive)
	if err != nil {
		return nil, err
	}
	return toSupplierResponses(list), nil
}

func (uc *SupplierUseCase) ListEstablishments(ctx context.Context, corporateCode int64) ([]*response.SupplierResponse, error) {
	list, err := uc.repo.ListEstablishments(ctx, corporateCode)
	if err != nil {
		return nil, err
	}
	return toSupplierResponses(list), nil
}

// BlockSupplier bloqueia o fornecedor. A atualização em si não informa quantas
// linhas mudou, então conferimos a existência antes e o estado depois — sem
// isso, bloquear um código inexistente respondia "sucesso" sem efeito algum.
func (uc *SupplierUseCase) BlockSupplier(ctx context.Context, dto request.BlockSupplierDTO) error {
	reason := strings.TrimSpace(dto.Reason)
	if reason == "" {
		return errorsuc.NewValidationError("informe o motivo do bloqueio do fornecedor")
	}
	current, err := uc.repo.GetSupplierByCode(ctx, dto.Code)
	if err != nil || current == nil {
		return errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", dto.Code))
	}
	if current.Blocked {
		return errorsuc.NewConflictError(fmt.Sprintf("o fornecedor %d já está bloqueado", dto.Code))
	}
	escopo := entity.BlockScope(strings.ToUpper(strings.TrimSpace(dto.Scope)))
	if escopo == "" {
		escopo = entity.BloqueiaTudo
	}
	if !escopo.IsValid() {
		return errorsuc.NewValidationError(fmt.Sprintf(
			"abrangência do bloqueio %q não existe — use PEDIDO, RECEBIMENTO, PAGAMENTO ou TUDO", dto.Scope))
	}
	if err := uc.repo.BlockSupplier(ctx, dto.Code, reason, escopo); err != nil {
		return err
	}
	return uc.confirmBlockState(ctx, dto.Code, true)
}

// UnblockSupplier libera o fornecedor bloqueado.
func (uc *SupplierUseCase) UnblockSupplier(ctx context.Context, code int64) error {
	current, err := uc.repo.GetSupplierByCode(ctx, code)
	if err != nil || current == nil {
		return errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", code))
	}
	if !current.Blocked {
		return errorsuc.NewConflictError(fmt.Sprintf("o fornecedor %d não está bloqueado", code))
	}
	if err := uc.repo.UnblockSupplier(ctx, code); err != nil {
		return err
	}
	return uc.confirmBlockState(ctx, code, false)
}

// confirmBlockState relê o fornecedor para garantir que o bloqueio realmente
// mudou de estado antes de responder sucesso à tela.
func (uc *SupplierUseCase) confirmBlockState(ctx context.Context, code int64, blocked bool) error {
	updated, err := uc.repo.GetSupplierByCode(ctx, code)
	if err != nil || updated == nil {
		return errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado após a alteração", code))
	}
	if updated.Blocked != blocked {
		action := "bloquear"
		if !blocked {
			action = "desbloquear"
		}
		return errorsuc.NewValidationError(fmt.Sprintf("não foi possível %s o fornecedor %d", action, code))
	}
	return nil
}

// ─── Folders ──────────────────────────────────────────────────────────────────

func (uc *SupplierUseCase) AddAddress(ctx context.Context, dto request.AddSupplierAddressDTO) (*response.SupplierAddressResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, dto.SupplierCode)
	if err != nil {
		return nil, err
	}
	country := dto.Country
	if country == "" {
		country = "Brasil"
	}
	addrType := entity.AddressType(dto.AddressType)
	if addrType == "" {
		addrType = entity.AddressComercial
	}
	created, err := uc.repo.AddAddress(ctx, &entity.SupplierAddress{
		SupplierID:   s.ID,
		AddressType:  addrType,
		ZipCode:      dto.ZipCode,
		Street:       dto.Street,
		Number:       dto.Number,
		Complement:   dto.Complement,
		Neighborhood: dto.Neighborhood,
		City:         dto.City,
		UF:           dto.UF,
		Country:      country,
		IsDefault:    dto.IsDefault,
	})
	if err != nil {
		return nil, err
	}
	return toAddressResponse(created), nil
}

func (uc *SupplierUseCase) ListAddresses(ctx context.Context, supplierCode int64) ([]*response.SupplierAddressResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, supplierCode)
	if err != nil {
		return nil, err
	}
	list, err := uc.repo.ListAddresses(ctx, s.ID)
	if err != nil {
		return nil, err
	}
	return toAddressResponses(list), nil
}

func (uc *SupplierUseCase) AddPhone(ctx context.Context, dto request.AddSupplierPhoneDTO) (*response.SupplierPhoneResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, dto.SupplierCode)
	if err != nil {
		return nil, err
	}
	ranking := dto.Ranking
	if ranking == 0 {
		ranking = 1
	}
	created, err := uc.repo.AddPhone(ctx, &entity.SupplierPhone{SupplierID: s.ID, Number: dto.Number, Ranking: ranking})
	if err != nil {
		return nil, err
	}
	return toPhoneResponse(created), nil
}

func (uc *SupplierUseCase) AddEmail(ctx context.Context, dto request.AddSupplierEmailDTO) (*response.SupplierEmailResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, dto.SupplierCode)
	if err != nil {
		return nil, err
	}
	ranking := dto.Ranking
	if ranking == 0 {
		ranking = 1
	}
	created, err := uc.repo.AddEmail(ctx, &entity.SupplierEmail{SupplierID: s.ID, Email: dto.Email, Ranking: ranking})
	if err != nil {
		return nil, err
	}
	return toEmailResponse(created), nil
}

func (uc *SupplierUseCase) AddDueDate(ctx context.Context, dto request.AddSupplierDueDateDTO) (*response.SupplierDueDateResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, dto.SupplierCode)
	if err != nil {
		return nil, err
	}
	d := &entity.SupplierDueDate{
		SupplierID:         s.ID,
		Description:        dto.Description,
		Ranking:            dto.Ranking,
		BaseDate:           entity.BaseDate(orDefault(dto.BaseDate, string(entity.BaseDateEmissao))),
		PaymentConditionID: dto.PaymentConditionID,
		PaymentType:        entity.DuePaymentType(orDefault(dto.PaymentType, string(entity.DuePaymentNaoInformado))),
		SubsequentMonth:    dto.SubsequentMonth,
		Rounding:           entity.DueRounding(orDefault(dto.Rounding, string(entity.RoundingFixo))),
		ReceiptStartTime:   dto.ReceiptStartTime,
		ReceiptEndTime:     dto.ReceiptEndTime,
		AvgUnloadMinutes:   dto.AvgUnloadMinutes,
	}
	if d.Ranking == 0 {
		d.Ranking = 1
	}
	created, err := uc.repo.AddDueDate(ctx, d)
	if err != nil {
		return nil, err
	}
	return toDueDateResponse(created), nil
}

func (uc *SupplierUseCase) AddContact(ctx context.Context, dto request.AddSupplierContactDTO) (*response.SupplierContactResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, dto.SupplierCode)
	if err != nil {
		return nil, err
	}
	if dto.Name == "" {
		return nil, errorsuc.NewValidationError("informe o nome do contato")
	}
	ranking := dto.Ranking
	if ranking == 0 {
		ranking = 1
	}
	created, err := uc.repo.AddContact(ctx, &entity.SupplierContact{
		SupplierID:       s.ID,
		ContactTypeID:    dto.ContactTypeID,
		Name:             dto.Name,
		Position:         dto.Position,
		Department:       dto.Department,
		Ranking:          ranking,
		Observation:      dto.Observation,
		PurchaseOrderTag: dto.PurchaseOrderTag,
	})
	if err != nil {
		return nil, err
	}
	return toContactResponse(created), nil
}

func (uc *SupplierUseCase) ListContacts(ctx context.Context, supplierCode int64) ([]*response.SupplierContactResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, supplierCode)
	if err != nil {
		return nil, err
	}
	list, err := uc.repo.ListContacts(ctx, s.ID)
	if err != nil {
		return nil, err
	}
	return toContactResponses(list), nil
}

func (uc *SupplierUseCase) AddContactPhone(ctx context.Context, dto request.AddSupplierContactPhoneDTO) (*response.SupplierContactPhoneResponse, error) {
	ranking := dto.Ranking
	if ranking == 0 {
		ranking = 1
	}
	created, err := uc.repo.AddContactPhone(ctx, &entity.SupplierContactPhone{ContactID: dto.ContactID, Value: dto.Value, Ranking: ranking})
	if err != nil {
		return nil, err
	}
	return toContactPhoneResponse(created), nil
}

func (uc *SupplierUseCase) AddContactEmail(ctx context.Context, dto request.AddSupplierContactEmailDTO) (*response.SupplierContactEmailResponse, error) {
	ranking := dto.Ranking
	if ranking == 0 {
		ranking = 1
	}
	created, err := uc.repo.AddContactEmail(ctx, &entity.SupplierContactEmail{ContactID: dto.ContactID, Value: dto.Value, Ranking: ranking})
	if err != nil {
		return nil, err
	}
	return toContactEmailResponse(created), nil
}

// ─── Enterprise links ──────────────────────────────────────────────────────

func (uc *SupplierUseCase) AddEnterprise(ctx context.Context, dto request.AddSupplierEnterpriseDTO) (*response.SupplierEnterpriseResponse, error) {
	if uc.auth != nil {
		enterpriseCode, err := uc.auth.EnterpriseCode(ctx)
		if err != nil {
			return nil, err
		}
		dto.EnterpriseCode = enterpriseCode
	}
	s, err := uc.repo.GetSupplierByCode(ctx, dto.SupplierCode)
	if err != nil {
		return nil, err
	}
	created, err := uc.repo.AddEnterprise(ctx, &entity.SupplierEnterprise{
		SupplierID:           s.ID,
		EnterpriseCode:       dto.EnterpriseCode,
		FinancialAccount:     dto.FinancialAccount,
		AppliesIPI:           dto.AppliesIPI,
		DefaultInvoiceTypeID: dto.DefaultInvoiceTypeID,
		PurchasePriceTableID: dto.PurchasePriceTableID,
		IsActive:             true,
	})
	if err != nil {
		return nil, err
	}
	return toEnterpriseResponse(created), nil
}

func (uc *SupplierUseCase) UpdateEnterprise(ctx context.Context, dto request.UpdateSupplierEnterpriseDTO) (*response.SupplierEnterpriseResponse, error) {
	updated, err := uc.repo.UpdateEnterprise(ctx, &entity.SupplierEnterprise{
		ID:                   dto.ID,
		FinancialAccount:     dto.FinancialAccount,
		AppliesIPI:           dto.AppliesIPI,
		DefaultInvoiceTypeID: dto.DefaultInvoiceTypeID,
		PurchasePriceTableID: dto.PurchasePriceTableID,
		IsActive:             ptrutil.BoolOrTrue(dto.IsActive),
	})
	if err != nil {
		return nil, err
	}
	return toEnterpriseResponse(updated), nil
}

func (uc *SupplierUseCase) ListEnterprises(ctx context.Context, supplierCode int64) ([]*response.SupplierEnterpriseResponse, error) {
	s, err := uc.repo.GetSupplierByCode(ctx, supplierCode)
	if err != nil {
		return nil, err
	}
	list, err := uc.repo.ListEnterprises(ctx, s.ID)
	if err != nil {
		return nil, err
	}
	return toEnterpriseResponses(list), nil
}

// ─── Parameters ─────────────────────────────────────────────────────────────

func (uc *SupplierUseCase) GetParameters(ctx context.Context, enterpriseCode int64) (*response.SupplierParametersResponse, error) {
	if uc.auth == nil {
		return nil, fmt.Errorf("serviço de autenticação não configurado")
	}
	authEnterprise, err := uc.auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	enterpriseCode = authEnterprise
	p, err := uc.repo.GetParameters(ctx, enterpriseCode)
	if err != nil {
		return nil, err
	}
	return toParametersResponse(p), nil
}

func (uc *SupplierUseCase) UpsertParameters(ctx context.Context, dto request.UpsertSupplierParametersDTO) (*response.SupplierParametersResponse, error) {
	if uc.auth == nil {
		return nil, fmt.Errorf("serviço de autenticação não configurado")
	}
	enterpriseCode, err := uc.auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	dto.EnterpriseCode = enterpriseCode
	if dto.DocumentAlertDays != nil && (*dto.DocumentAlertDays < 0 || *dto.DocumentAlertDays > 365) {
		return nil, errorsuc.NewValidationError("a antecedência do aviso de documento vai de 0 a 365 dias")
	}
	saved, err := uc.repo.UpsertParameters(ctx, &entity.SupplierParameters{
		EnterpriseCode:            dto.EnterpriseCode,
		DefaultFinancialAccount:   dto.DefaultFinancialAccount,
		UniqueItemCodePerSupplier: dto.UniqueItemCodePerSupplier,
		RequiresFinancialAccount:  dto.RequiresFinancialAccount,
		PurchaseSupplierTypeID:    dto.PurchaseSupplierTypeID,
		CopyObsToPurchaseOrder:    dto.CopyObsToPurchaseOrder,
		CopyObsToEntryInvoice:     dto.CopyObsToEntryInvoice,
		HomologationDefault:       dto.HomologationDefault,
		UseStockUOM:               dto.UseStockUOM,
		GenericSupplierCode:       dto.GenericSupplierCode,
		DefaultDueBaseDate:        entity.BaseDate(orDefault(dto.DefaultDueBaseDate, string(entity.BaseDateEmissao))),
		DocumentAlertDays:         diasDeAviso(dto.DocumentAlertDays),
	})
	if err != nil {
		return nil, err
	}
	return toParametersResponse(saved), nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// aplicarRegimeEForma confere e aplica o regime tributário e a forma de
// pagamento padrão. Vazio mantém o que está gravado (como a condição de ICMS).
// O MEI marcado e o regime MEI andam juntos.
func aplicarRegimeEForma(s *entity.Supplier, regime, forma string) error {
	r := entity.TaxRegime(strings.ToUpper(strings.TrimSpace(regime)))
	if !r.IsValid() {
		return errorsuc.NewValidationError(fmt.Sprintf(
			"regime tributário %q não existe — use SIMPLES, MEI ou NORMAL", regime))
	}
	if r != "" {
		s.TaxRegime = r
	}
	switch {
	case s.TaxRegime == entity.RegimeMEI:
		s.IsMEI = true
	case s.IsMEI && s.TaxRegime == "":
		s.TaxRegime = entity.RegimeMEI
	case s.IsMEI:
		return errorsuc.NewValidationError("fornecedor marcado como MEI tem regime MEI")
	}
	f := entity.PaymentMethod(strings.ToUpper(strings.TrimSpace(forma)))
	if !f.IsValid() {
		return errorsuc.NewValidationError(fmt.Sprintf(
			"forma de pagamento %q não existe — use boleto, PIX, transferência, dinheiro, cartão ou débito automático", forma))
	}
	if f != "" {
		s.DefaultPaymentMethod = f
	}
	return nil
}

// diasDeAviso: -1 diz ao repositório que mantenha o valor gravado.
func diasDeAviso(d *int) int {
	if d == nil {
		return -1
	}
	return *d
}
