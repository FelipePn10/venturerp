package employee

import (
	"bytes"
	"context"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
)

// PhotoStore guarda a foto do funcionário.
type PhotoStore interface {
	Photo(ctx context.Context, employeeID int64) ([]byte, string, error)
	SavePhoto(ctx context.Context, employeeID int64, content []byte, contentType string, by uuid.UUID) error
	DeletePhoto(ctx context.Context, employeeID int64) error
}

// MaxPhotoBytes: a tela reduz a foto para 256 px; isto é a folga.
const MaxPhotoBytes = 256 << 10

// PhotoUseCase: qualquer perfil com acesso ao cadastro vê; quem edita
// funcionário troca ou apaga.
type PhotoUseCase struct {
	Store     PhotoStore
	Employees repository.EmployeeRepository
	Auth      ports.AuthService
}

// tipoDaImagem confere pelos bytes, não pelo que o cliente diz.
func tipoDaImagem(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return "image/png"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

func (uc *PhotoUseCase) Get(ctx context.Context, code int64) ([]byte, string, error) {
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, "", err
	}
	return uc.Store.Photo(ctx, e.ID)
}

// Save grava a foto (JPEG, PNG ou WebP até 256 KB).
func (uc *PhotoUseCase) Save(ctx context.Context, code int64, content []byte) error {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return errorsuc.ErrUnauthorized
	}
	if len(content) == 0 || len(content) > MaxPhotoBytes {
		return errorsuc.NewValidationError("a foto precisa ter até 256 KB")
	}
	tipo := tipoDaImagem(content)
	if tipo == "" {
		return errorsuc.NewValidationError("a foto precisa ser JPEG, PNG ou WebP")
	}
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return err
	}
	return uc.Store.SavePhoto(ctx, e.ID, content, tipo, actor)
}

func (uc *PhotoUseCase) Delete(ctx context.Context, code int64) error {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return errorsuc.ErrUnauthorized
	}
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return err
	}
	return uc.Store.DeletePhoto(ctx, e.ID)
}
