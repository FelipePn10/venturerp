//go:build integration

package database_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A 000561 inativa a duplicata de CNPJ sem movimento. O cadastro que fica é o
// que tem movimento — não o de menor código —, e movimento é qualquer tabela
// que aponte o fornecedor pelo código, não só as cinco principais.
func TestMigracao552DeduplicaMantendoOCadastroComMovimento(t *testing.T) {
	sqlArq, err := os.ReadFile("../../../migrations/000561_fornecedor_cadastro_enterprise.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	ini, fim := strings.Index(string(sqlArq), "-- dedup:inicio"), strings.Index(string(sqlArq), "-- dedup:fim")
	if ini < 0 || fim < ini {
		t.Fatal("marcadores dedup:inicio/dedup:fim não encontrados na 000561")
	}
	bloco := string(sqlArq)[ini:fim]

	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(testutil.Empresa, testutil.Empresa) {})
	tx, err := pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if _, err := tx.Exec(bg, `SET LOCAL lock_timeout = '5s'; DROP INDEX ux_suppliers_documento_ativo`); err != nil {
		t.Fatal(err)
	}
	// Só esta empresa entra: as duplicatas de outros testes não contam.
	if _, err := tx.Exec(bg, `UPDATE suppliers SET is_active = FALSE WHERE enterprise_id <> $1 AND is_active`, a.ID); err != nil {
		t.Fatal(err)
	}
	semUso, comUso := testutil.UniqueCode(), testutil.UniqueCode()
	if semUso > comUso {
		semUso, comUso = comUso, semUso
	}
	for _, c := range []int64{semUso, comUso} {
		if _, err := tx.Exec(bg, `INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id)
			VALUES($1,'Duplicado','CNPJ',$2,$3,$4)`, c, map[bool]string{true: "52.454.668/0001-02", false: "52454668000102"}[c == semUso], ator, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(bg, `INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,status,criado_por,enterprise_id,is_active,fornecedor_id)
		VALUES('NF',$1::date,$1::date,10,'PENDENTE',$2,$3,TRUE,$4)`, time.Now(), ator, a.ID, comUso); err != nil {
		t.Fatal(err)
	}
	// Terceiro de operação externa do roteiro: operations.supplier_id guarda o
	// CÓDIGO, e a coluna não se chama supplier_code — a varredura não a vê sozinha.
	semUso2, comUso2 := testutil.UniqueCode(), testutil.UniqueCode()
	if semUso2 > comUso2 {
		semUso2, comUso2 = comUso2, semUso2
	}
	for _, c := range []int64{semUso2, comUso2} {
		if _, err := tx.Exec(bg, `INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id)
			VALUES($1,'Terceiro','CNPJ','60746948000112',$2,$3)`, c, ator, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(bg, `INSERT INTO operations(code,name,created_by,enterprise_id,supplier_id) VALUES($1,'Galvanizar',$2,$3,$4)`,
		testutil.UniqueCode(), ator, a.ID, comUso2); err != nil {
		t.Fatal(err)
	}
	// Uso numa tabela que a lista antiga não tinha (tabela de preço de compra):
	// só a varredura do catálogo o encontra.
	semUso3, comUso3 := testutil.UniqueCode(), testutil.UniqueCode()
	if semUso3 > comUso3 {
		semUso3, comUso3 = comUso3, semUso3
	}
	for _, c := range []int64{semUso3, comUso3} {
		if _, err := tx.Exec(bg, `INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id)
			VALUES($1,'Com tabela de preço','CNPJ','11444777000161',$2,$3)`, c, ator, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(bg, `INSERT INTO purchase_price_tables(code,description,created_by,enterprise_id,supplier_code) VALUES($1,'Tabela',$2,$3,$4)`,
		testutil.UniqueCode(), ator, a.ID, comUso3); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(bg, bloco); err != nil {
		t.Fatalf("a deduplicação parou num caso que ela resolve: %v", err)
	}
	var ativo bool
	for c, quer := range map[int64]bool{semUso: false, comUso: true, semUso2: false, comUso2: true, semUso3: false, comUso3: true} {
		if err := tx.QueryRow(bg, `SELECT is_active FROM suppliers WHERE code=$1 AND enterprise_id=$2`, c, a.ID).Scan(&ativo); err != nil {
			t.Fatal(err)
		}
		if ativo != quer {
			t.Errorf("fornecedor %d ativo=%v, quer %v", c, ativo, quer)
		}
	}
}
