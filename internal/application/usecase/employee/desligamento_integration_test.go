//go:build integration

// Fase C do cadastro de funcionário: desligamento assistido (pendências,
// passagem em lote com papel/login conferidos, registro), login bloqueado só
// na empresa do desligamento e a alçada pelo gestor (subindo a hierarquia).
package employee_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/domain/aprovacao"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	aprovacaopg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/aprovacao"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	userrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/user"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestDesligamentoAssistidoEAlcadaDoGestor(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	uAna, uBeto, uDir := uuid.New(), uuid.New(), uuid.New()
	// Registrada antes das empresas: roda depois da limpeza delas (os
	// funcionários apontam para os usuários).
	t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1)`, []uuid.UUID{uAna, uBeto, uDir}) })
	a, b := testutil.DuasEmpresas(t, pool, nil)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(bg, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	for _, u := range []uuid.UUID{uAna, uBeto, uDir} {
		exec(`INSERT INTO users(id,name,email,password,role,auth_version,is_active) VALUES($1,$2,$3,'x','USER',1,true)`, u, "u"+u.String()[:6], u.String()+"@teste.local")
		exec(`INSERT INTO user_enterprises(user_id,enterprise_id,role) VALUES($1,$2,'USER')`, u, a.ID)
	}
	exec(`INSERT INTO user_enterprises(user_id,enterprise_id,role) VALUES($1,$2,'USER')`, uAna, b.ID)

	type pessoa struct{ id, code int64 }
	nova := func(nome string, user *uuid.UUID, gestor int64, situacao string) pessoa {
		code := testutil.UniqueCode()
		var g *int64
		if gestor > 0 {
			g = &gestor
		}
		return pessoa{id(`INSERT INTO employees(code,name,created_by,enterprise_id,user_id,manager_employee_id,situation) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			code, nome, actor, a.ID, user, g, situacao), code}
	}
	dir := nova("DIRETOR", &uDir, 0, "ACTIVE")
	gerente := nova("GERENTE", nil, dir.id, "INACTIVE")
	ana := nova("ANA", &uAna, gerente.id, "ACTIVE")
	beto := nova("BETO", &uBeto, dir.id, "ACTIVE")
	caio := nova("CAIO", nil, dir.id, "ACTIVE")
	dani := nova("DANI", nil, ana.id, "ACTIVE")
	for _, r := range []string{"COMPRADOR", "MANUTENTOR"} {
		exec(`INSERT INTO employee_roles(enterprise_id,employee_id,role) VALUES($1,$2,$3)`, a.ID, beto.id, r)
	}

	// Pendências da ANA: subordinada, item como compradora, máquina, nível de
	// alçada e OF em andamento.
	item := testutil.UniqueCode()
	exec(`INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,planning_buyer_employee_code) VALUES($1,$2,$1,$3,$4,$5)`,
		item, strings.ToUpper(uuid.NewString()), actor, a.ID, ana.code)
	tipo := testutil.UniqueCode()
	exec(`INSERT INTO machine_types(code,name,type,created_by,enterprise_id) VALUES($1,'Corte','CUT',$2,$3)`, tipo, actor, a.ID)
	maquina := id(`INSERT INTO machines(code,name,created_by,machine_type_code,enterprise_id,maintenance_responsible_employee_id,efficiency_rate) VALUES($1,'Serra',$2,$3,$4,$5,1) RETURNING id`,
		testutil.UniqueCode(), actor, tipo, a.ID, ana.id)
	politica := id(`INSERT INTO aprovacao_politicas(enterprise_id,tipo,updated_by) VALUES($1,'REQUISICAO_MATERIAL',$2) RETURNING id`, a.ID, actor)
	exec(`INSERT INTO aprovacao_niveis(politica_id,enterprise_id,ordem,user_id) VALUES($1,$2,1,$3)`, politica, a.ID, uAna)
	of := id(`INSERT INTO production_orders(order_number,item_code,planned_qty,status,created_by,enterprise_id,employee_id) VALUES($1,$2,1,'IN_PROGRESS',$3,$4,$5) RETURNING id`,
		testutil.UniqueCode(), item, actor, a.ID, ana.id)

	store := repo.NewHandover(pool)
	uc := &employee.HandoverUseCase{Store: store, Employees: repo.NewRepository(pool), Auth: fakeAuth{user: actor, admin: true}}
	lista, err := uc.Pendencies(a.Ctx, ana.code)
	if err != nil {
		t.Fatal(err)
	}
	tipos := map[string]int64{}
	for _, p := range lista {
		tipos[p.Kind] = p.Count
	}
	for _, k := range []entity.HandoverKind{entity.HandoverSubordinates, entity.HandoverItemBuyer, entity.HandoverMachine, entity.HandoverApprovalLevel, entity.HandoverProductionOrder} {
		if tipos[string(k)] != 1 {
			t.Fatalf("pendência %s = %d, esperado 1 (todas: %v)", k, tipos[string(k)], tipos)
		}
	}
	if _, err := uc.Pendencies(b.Ctx, ana.code); err == nil {
		t.Fatal("empresa B viu as pendências de funcionário da A")
	}

	// Quem recebe precisa do papel e, para alçada, de login.
	if _, err := uc.Transfer(a.Ctx, ana.code, employee.HandoverDTO{ToCode: caio.code, Kinds: []string{"COMPRADOR_ITEM"}}); err == nil || !strings.Contains(err.Error(), "COMPRADOR") {
		t.Fatalf("passou item de compra para quem não é comprador: %v", err)
	}
	if _, err := uc.Transfer(a.Ctx, ana.code, employee.HandoverDTO{ToCode: caio.code, Kinds: []string{"ALCADA"}}); err == nil || !strings.Contains(err.Error(), "login") {
		t.Fatalf("passou alçada para quem não tem login: %v", err)
	}
	if _, err := uc.Transfer(b.Ctx, ana.code, employee.HandoverDTO{ToCode: beto.code}); err == nil {
		t.Fatal("empresa B transferiu pendências da A")
	}
	feito, err := uc.Transfer(a.Ctx, ana.code, employee.HandoverDTO{ToCode: beto.code})
	if err != nil {
		t.Fatal(err)
	}
	if len(feito.Moved) != 5 {
		t.Fatalf("transferência: %v", feito.Moved)
	}
	var gestorDani, maqResp, ofResp, comprador int64
	var aprovador uuid.UUID
	if err := pool.QueryRow(bg, `SELECT (SELECT manager_employee_id FROM employees WHERE id=$1), (SELECT maintenance_responsible_employee_id FROM machines WHERE id=$2),
		(SELECT employee_id FROM production_orders WHERE id=$3), (SELECT planning_buyer_employee_code FROM items WHERE code=$4),
		(SELECT user_id FROM aprovacao_niveis WHERE politica_id=$5)`, dani.id, maquina, of, item, politica).
		Scan(&gestorDani, &maqResp, &ofResp, &comprador, &aprovador); err != nil {
		t.Fatal(err)
	}
	if gestorDani != beto.id || maqResp != beto.id || ofResp != beto.id || comprador != beto.code || aprovador != uBeto {
		t.Fatalf("não passou tudo para o BETO: gestor %d máquina %d OF %d comprador %d aprovador %s", gestorDani, maqResp, ofResp, comprador, aprovador)
	}
	var registros int
	if err := pool.QueryRow(bg, `SELECT count(*) FROM employee_handovers WHERE from_employee_id=$1 AND to_employee_id=$2 AND created_by=$3`, ana.id, beto.id, actor).Scan(&registros); err != nil || registros != 5 {
		t.Fatalf("registro da passagem: %d %v", registros, err)
	}
	if lista, err = uc.Pendencies(a.Ctx, ana.code); err != nil || len(lista) != 0 {
		t.Fatalf("sobrou pendência: %+v %v", lista, err)
	}
	// Todas as consultas de transferência rodam (mesmo sem nada a mover).
	todos := []entity.HandoverKind{}
	for _, k := range entity.HandoverKinds {
		if !k.ReturnOnly {
			todos = append(todos, k.Kind)
		}
	}
	if _, err := store.Transfer(a.Ctx, entity.HandoverPerson{ID: caio.id, Code: caio.code, UserID: &uDir}, entity.HandoverPerson{ID: beto.id, Code: beto.code, UserID: &uBeto}, todos, actor); err != nil {
		t.Fatalf("alguma transferência não roda: %v", err)
	}

	// Alçada do gestor: o GERENTE da ANA está inativo e sem login: sobe para o DIRETOR.
	g, err := aprovacaopg.New(pool).GestorDoUsuario(a.Ctx, uAna)
	if err != nil || g == nil || *g != uDir {
		t.Fatalf("gestor da ANA = %v (%v), esperado o DIRETOR", g, err)
	}
	alcadas := aprovacaopg.New(pool)
	if err := alcadas.SalvarPolitica(a.Ctx, &aprovacao.Politica{Tipo: aprovacao.AjusteInventario, Ativa: true, Segregacao: true,
		Niveis: []aprovacao.Nivel{{Ordem: 1, Gestor: true}}}, actor); err != nil {
		t.Fatalf("política com nível do gestor: %v", err)
	}
	if p, err := alcadas.PoliticaAtiva(a.Ctx, aprovacao.AjusteInventario); err != nil || p == nil || len(p.Niveis) != 1 || !p.Niveis[0].Gestor {
		t.Fatalf("nível do gestor não voltou: %+v %v", p, err)
	}
	if g, err := aprovacaopg.New(pool).GestorDoUsuario(b.Ctx, uAna); err != nil || g != nil {
		t.Fatalf("na empresa B a ANA não tem gestor: %v %v", g, err)
	}

	// Desligar bloqueia o login SÓ nesta empresa; ninguém desliga a si mesmo.
	usuarios := userrepo.NewRepositoryUserSQLC(sqlc.New(pool), pool)
	if _, err := usuarios.CurrentAuthorization(bg, uAna.String(), a.ID); err != nil {
		t.Fatalf("ANA ativa deveria entrar: %v", err)
	}
	update := &employee.UpdateEmployeeUseCase{Repo: repo.NewRepository(pool), Auth: fakeAuth{user: actor}}
	data, motivo := "2026-01-10", "PEDIDO_DEMISSAO"
	if _, err := update.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: ana.code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{TerminationDate: &data, TerminationReason: &motivo}}); err != nil {
		t.Fatal(err)
	}
	if _, err := usuarios.CurrentAuthorization(bg, uAna.String(), a.ID); err == nil {
		t.Fatal("login da ANA desligada ainda entra na empresa A")
	}
	if _, err := usuarios.CurrentAuthorization(bg, uAna.String(), b.ID); err != nil {
		t.Fatalf("o desligamento na A bloqueou a ANA na B: %v", err)
	}
	if empresas, err := usuarios.EmpresasDoUsuario(bg, uAna.String()); err != nil || len(empresas) != 1 || empresas[0].Code != b.Code {
		t.Fatalf("empresas da ANA depois do desligamento: %+v %v", empresas, err)
	}
	proprio := &employee.UpdateEmployeeUseCase{Repo: repo.NewRepository(pool), Auth: fakeAuth{user: uBeto}}
	if _, err := proprio.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: beto.code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{TerminationDate: &data, TerminationReason: &motivo}}); err == nil || !strings.Contains(err.Error(), "próprio cadastro") {
		t.Fatalf("BETO desligou a si mesmo: %v", err)
	}
	desativar := &employee.DeactivateEmployeeUseCase{Repo: repo.NewRepository(pool), Auth: fakeAuth{user: uBeto}}
	if err := desativar.Execute(a.Ctx, beto.code); err == nil {
		t.Fatal("BETO inativou a si mesmo")
	}
}
