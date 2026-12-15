package employee

import (
	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
)

func fromPersonalDTO(d request.EmployeePersonalDataDTO) (*entity.PersonalData, error) {
	rgIssue, err := optDate("data de emissão do RG", d.RGIssueDate)
	if err != nil {
		return nil, err
	}
	birth, err := optDate("data de nascimento", d.BirthDate)
	if err != nil {
		return nil, err
	}
	cnh, err := optDate("validade da CNH", d.CNHExpiry)
	if err != nil {
		return nil, err
	}
	chegada, err := optDate("data de chegada ao Brasil", d.ArrivalDate)
	if err != nil {
		return nil, err
	}
	return &entity.PersonalData{
		CPF: d.CPF, RG: d.RG, RGIssuer: d.RGIssuer, RGUF: d.RGUF, RGIssueDate: rgIssue, BirthDate: birth,
		Gender: d.Gender, MaritalStatus: d.MaritalStatus, Nationality: d.Nationality, BirthCity: d.BirthCity,
		BirthUF: d.BirthUF, MotherName: d.MotherName, FatherName: d.FatherName, PIS: d.PIS, CTPSNumber: d.CTPSNumber,
		CTPSSeries: d.CTPSSeries, CTPSUF: d.CTPSUF, VoterTitle: d.VoterTitle, MilitaryCert: d.MilitaryCertificate,
		CNHNumber: d.CNHNumber, CNHCategory: d.CNHCategory, CNHExpiry: cnh, EducationLevel: d.EducationLevel,
		Race: d.Race, HasDisability: d.HasDisability, DisabilityNotes: d.DisabilityNotes, ZipCode: d.ZipCode,
		Street: d.Street, StreetNumber: d.StreetNumber, Complement: d.Complement, District: d.District, City: d.City,
		UF: d.UF, PersonalEmail: d.PersonalEmail, PersonalPhone: d.PersonalPhone, EmergencyName: d.EmergencyName,
		EmergencyPhone: d.EmergencyPhone, Salary: d.Salary, SalaryType: d.SalaryType, BankCode: d.BankCode,
		BankAgency: d.BankAgency, BankAccount: d.BankAccount, BankAccountType: d.BankAccountType, PixKey: d.PixKey,
		NationalityCountry: d.NationalityCountry, BirthCountry: d.BirthCountry, Passport: d.Passport, RNM: d.RNM, PayrollRegistration: d.PayrollRegistration,
		ArrivalDate: chegada,
	}, nil
}

func toPersonalResponse(p *entity.PersonalData) *response.EmployeePersonalDataResponse {
	r := &response.EmployeePersonalDataResponse{EmployeePersonalDataDTO: request.EmployeePersonalDataDTO{
		CPF: p.CPF, RG: p.RG, RGIssuer: p.RGIssuer, RGUF: p.RGUF, RGIssueDate: deref(fmtDate(p.RGIssueDate)),
		BirthDate: deref(fmtDate(p.BirthDate)), Gender: p.Gender, MaritalStatus: p.MaritalStatus,
		Nationality: p.Nationality, BirthCity: p.BirthCity, BirthUF: p.BirthUF, MotherName: p.MotherName,
		FatherName: p.FatherName, PIS: p.PIS, CTPSNumber: p.CTPSNumber, CTPSSeries: p.CTPSSeries, CTPSUF: p.CTPSUF,
		VoterTitle: p.VoterTitle, MilitaryCertificate: p.MilitaryCert, CNHNumber: p.CNHNumber,
		CNHCategory: p.CNHCategory, CNHExpiry: deref(fmtDate(p.CNHExpiry)), EducationLevel: p.EducationLevel,
		Race: p.Race, HasDisability: p.HasDisability, DisabilityNotes: p.DisabilityNotes, ZipCode: p.ZipCode,
		Street: p.Street, StreetNumber: p.StreetNumber, Complement: p.Complement, District: p.District,
		City: p.City, UF: p.UF, PersonalEmail: p.PersonalEmail, PersonalPhone: p.PersonalPhone,
		EmergencyName: p.EmergencyName, EmergencyPhone: p.EmergencyPhone, Salary: p.Salary,
		SalaryType: p.SalaryType, BankCode: p.BankCode, BankAgency: p.BankAgency, BankAccount: p.BankAccount,
		BankAccountType: p.BankAccountType, PixKey: p.PixKey,
		NationalityCountry: p.NationalityCountry, BirthCountry: p.BirthCountry, Passport: p.Passport, RNM: p.RNM, PayrollRegistration: p.PayrollRegistration,
		ArrivalDate: deref(fmtDate(p.ArrivalDate)),
	}}
	if !p.UpdatedAt.IsZero() {
		t := p.UpdatedAt
		r.UpdatedAt = &t
	}
	return r
}
