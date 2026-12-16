//go:build integration

package supplier_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	"github.com/google/uuid"
)

func arquivoDe(t *testing.T, ctx context.Context, empresa int64) uuid.UUID {
	t.Helper()
	pool := testutil.Pool(t)
	var id uuid.UUID
	sha := strings.Repeat(fmt.Sprintf("%x", empresa%16), 64)
	err := pool.QueryRow(ctx, `INSERT INTO arquivos (enterprise_id, nome, tipo_conteudo, formato, tamanho, sha256, created_by)
		SELECT $1, 'cnd.pdf', 'application/pdf', 'PDF', 10, $2, id FROM users LIMIT 1 RETURNING id`, empresa, sha).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// A empresa B não vê, não altera nem inativa o documento do fornecedor da A
// pelo id; e o documento da A não aceita anexo da B.
func TestIntegration_SupplierDocs_TwoEnterprises(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM supplier_documents WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		_, _ = pool.Exec(bg, `DELETE FROM arquivos WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	uc := supplier_uc.NewSupplierUseCase(supplierrepo.New(sqlc.New(pool), pool))
	f, err := uc.CreateSupplier(a.Ctx, novoFornecedorDTO(cnpjTeste))
	if err != nil {
		t.Fatal(err)
	}
	anexoA, anexoB := arquivoDe(t, bg, a.ID), arquivoDe(t, bg, b.ID)
	vence := time.Now().AddDate(0, 0, 10).Format("2006-01-02")
	doc, err := uc.AddDocument(a.Ctx, request.SupplierDocumentDTO{SupplierCode: f.Code, DocType: "CND_FEDERAL",
		ValidUntil: &vence, ArquivoID: &anexoA})
	if err != nil {
		t.Fatalf("documento da A: %v", err)
	}
	if doc.Situacao != "A_VENCER" {
		t.Fatalf("situação %q, quer A_VENCER (vence em 10 dias, aviso padrão 30)", doc.Situacao)
	}
	if _, err := uc.AddDocument(a.Ctx, request.SupplierDocumentDTO{SupplierCode: f.Code, DocType: "CNDT", ArquivoID: &anexoB}); err == nil || !strings.Contains(err.Error(), "arquivo anexado") {
		t.Fatalf("documento da A com anexo da empresa B: %v", err)
	}
	if l, err := uc.ListDocuments(b.Ctx, f.Code); err == nil && len(l) > 0 {
		t.Fatalf("B listou %d documentos do fornecedor da A", len(l))
	}
	if _, err := uc.UpdateDocument(b.Ctx, request.SupplierDocumentDTO{ID: doc.ID, SupplierCode: f.Code, DocType: "ISO9001"}); err == nil {
		t.Fatal("B alterou o documento da A pelo id")
	}
	if err := uc.DeactivateDocument(b.Ctx, doc.ID); err == nil {
		t.Fatal("B inativou o documento da A pelo id")
	}
	l, err := uc.ListDocuments(a.Ctx, f.Code)
	if err != nil || len(l) != 1 || l[0].DocType != "CND_FEDERAL" {
		t.Fatalf("A lista %+v (%v)", l, err)
	}
	if l[0].ArquivoNome == nil || *l[0].ArquivoNome != "cnd.pdf" {
		t.Fatalf("o documento não traz o nome do anexo: %v", l[0].ArquivoNome)
	}
	// Antecedência do aviso da empresa A em 5 dias: vencendo em 10, fica vigente.
	repo := supplierrepo.New(sqlc.New(pool), pool)
	params, err := repo.GetParameters(a.Ctx, a.Code)
	if err != nil || params.DocumentAlertDays != 30 {
		t.Fatalf("padrão do aviso = %d (%v), quer 30", params.DocumentAlertDays, err)
	}
	params.DocumentAlertDays = 5
	if _, err := repo.UpsertParameters(a.Ctx, params); err != nil {
		t.Fatal(err)
	}
	params.DocumentAlertDays = -1 // mantém
	if salvo, err := repo.UpsertParameters(a.Ctx, params); err != nil || salvo.DocumentAlertDays != 5 {
		t.Fatalf("aviso depois de manter = %d (%v)", salvo.DocumentAlertDays, err)
	}
	_, _ = pool.Exec(bg, `DELETE FROM supplier_parameters WHERE enterprise_code = $1`, a.Code)
	t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM supplier_parameters WHERE enterprise_code = $1`, a.Code) })
	if l, _ := uc.ListDocuments(a.Ctx, f.Code); len(l) != 1 || l[0].Situacao != "A_VENCER" {
		t.Fatalf("sem parâmetro volta ao padrão 30: %+v", l)
	}
	_, _ = repo.UpsertParameters(a.Ctx, params)
	_, _ = pool.Exec(bg, `UPDATE supplier_parameters SET document_alert_days = 5 WHERE enterprise_code = $1`, a.Code)
	if l, _ := uc.ListDocuments(a.Ctx, f.Code); len(l) != 1 || l[0].Situacao != "VIGENTE" {
		t.Fatalf("com aviso de 5 dias, vencendo em 10 é vigente: %+v", l)
	}

	// O anexo do documento está em uso: a varredura não o apaga.
	var emUso bool
	if err := pool.QueryRow(bg, `SELECT arquivo_em_uso($1)`, anexoA).Scan(&emUso); err != nil || !emUso {
		t.Fatalf("anexo do documento não conta como em uso (%v)", err)
	}
	// O anexo só se abre pela empresa dona do documento.
	if f, err := repo.DocumentFile(a.Ctx, doc.ID); err != nil || f == nil || *f != anexoA {
		t.Fatalf("A abre o anexo do próprio documento: %v (%v)", f, err)
	}
	if f, err := repo.DocumentFile(b.Ctx, doc.ID); err == nil {
		t.Fatalf("B chegou ao anexo do documento da A: %v", f)
	}
	if err := uc.DeactivateDocument(a.Ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := uc.ListDocuments(a.Ctx, f.Code); len(l) != 0 {
		t.Fatalf("documento inativado continua na lista: %d", len(l))
	}
}
