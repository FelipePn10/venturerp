package employee

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// Parâmetros das consultas de pendência: $1 empresa (id), $2 empresa (código),
// $3 funcionário (id), $4 funcionário (código), $5 login do funcionário. Na
// transferência, $6 destino (id), $7 destino (código), $8 login do destino.
//
// Cada tabela usa a convenção de empresa do PAI (enterprise_id ou
// enterprise_code): é por isso que os dois vão como parâmetro.
type pendencia struct {
	// lista: uma linha por pendência, com o texto da amostra.
	lista string
	// mover: os UPDATE/DELETE da transferência; o último devolve as linhas movidas.
	mover []string
	// somar: cada comando move um tipo de registro (romaneio e carga): soma todos.
	somar bool
}

// Cada consulta usa só parte dos parâmetros; o Postgres não deduz o tipo de
// parâmetro que não aparece, então o WITH fixa todos.
const (
	tiposDaLista         = `WITH _tipos AS (SELECT $1::bigint, $2::bigint, $3::bigint, $4::bigint, $5::uuid) `
	tiposDaTransferencia = `WITH _tipos AS (SELECT $1::bigint, $2::bigint, $3::bigint, $4::bigint, $5::uuid, $6::bigint, $7::bigint, $8::uuid) `
)

var pendencias = map[entity.HandoverKind]pendencia{
	entity.HandoverEPI: {
		lista: `SELECT 'CA ' || d.ca_number || ' · ' || COALESCE(NULLIF(i.name, ''), d.item_code::text) || ' (' || to_char(d.delivered_on, 'DD/MM/YYYY') || ')'
		          FROM epi_deliveries d JOIN items i ON i.code = d.item_code
		         WHERE d.enterprise_id = $1 AND d.employee_id = $3 AND d.returned_on IS NULL`,
	},
	entity.HandoverTool: {
		lista: `SELECT t.name || ' · série ' || ts.serial_number
		          FROM tool_custody c JOIN tool_serials ts ON ts.id = c.tool_serial_id JOIN tools t ON t.id = ts.tool_id
		         WHERE c.enterprise_id = $1 AND c.employee_id = $3 AND c.returned_at IS NULL`,
	},
	entity.HandoverSubordinates: {
		lista: `SELECT code::text || ' · ' || name FROM employees
		         WHERE enterprise_id = $1 AND manager_employee_id = $3 AND situation = 'ACTIVE'`,
		mover: []string{`UPDATE employees SET manager_employee_id = $6, updated_at = NOW()
		         WHERE enterprise_id = $1 AND manager_employee_id = $3 AND situation = 'ACTIVE' AND id <> $6`},
	},
	entity.HandoverItemBuyer: {
		lista: `SELECT code::text FROM items WHERE enterprise_id = $1 AND planning_buyer_employee_code = $4`,
		mover: []string{`UPDATE items SET planning_buyer_employee_code = $7
		         WHERE enterprise_id = $1 AND planning_buyer_employee_code = $4`},
	},
	entity.HandoverItemPlanner: {
		lista: `SELECT code::text FROM items WHERE enterprise_id = $1 AND planner_employee_code = $4`,
		mover: []string{`UPDATE items SET planner_employee_code = $7
		         WHERE enterprise_id = $1 AND planner_employee_code = $4`},
	},
	entity.HandoverInspectionLot: {
		lista: `SELECT 'Lote ' || numero::text FROM quality_inspection_lots
		         WHERE enterprise_id = $1 AND inspector_employee_id = $3 AND status = 'ABERTO'`,
		mover: []string{`UPDATE quality_inspection_lots SET inspector_employee_id = $6
		         WHERE enterprise_id = $1 AND inspector_employee_id = $3 AND status = 'ABERTO'`},
	},
	entity.HandoverShipment: {
		lista: `SELECT 'Romaneio ' || code::text FROM shipments
		         WHERE enterprise_id = $1 AND driver_employee_id = $3 AND status IN ('OPEN', 'SEPARATED', 'CONFERRED')
		        UNION ALL
		        SELECT 'Carga ' || code::text FROM shipment_loads
		         WHERE enterprise_id = $1 AND driver_employee_id = $3 AND status IN ('PLANNED', 'RELEASED', 'LOADING', 'LOADED')`,
		// O nome e o documento impressos acompanham o novo motorista.
		somar: true,
		mover: []string{
			`UPDATE shipments SET driver_employee_id = $6,
			        driver_name = (SELECT name FROM employees WHERE id = $6 AND enterprise_id = $1),
			        driver_document = (SELECT cpf FROM employee_personal_data WHERE employee_id = $6 AND enterprise_id = $1)
			  WHERE enterprise_id = $1 AND driver_employee_id = $3 AND status IN ('OPEN', 'SEPARATED', 'CONFERRED')`,
			`UPDATE shipment_loads SET driver_employee_id = $6,
			        driver_name = (SELECT name FROM employees WHERE id = $6 AND enterprise_id = $1),
			        driver_document = (SELECT cpf FROM employee_personal_data WHERE employee_id = $6 AND enterprise_id = $1)
			  WHERE enterprise_id = $1 AND driver_employee_id = $3 AND status IN ('PLANNED', 'RELEASED', 'LOADING', 'LOADED')`,
		},
	},
	entity.HandoverPurchaseOrder: {
		lista: `SELECT 'Pedido ' || COALESCE(order_number::text, code::text) FROM purchase_orders
		         WHERE enterprise_code = $2 AND buyer_employee_code = $4 AND status IN ('DRAFT', 'REQUESTED', 'APPROVED', 'PARTIAL')`,
		mover: []string{`UPDATE purchase_orders SET buyer_employee_code = $7
		         WHERE enterprise_code = $2 AND buyer_employee_code = $4 AND status IN ('DRAFT', 'REQUESTED', 'APPROVED', 'PARTIAL')`},
	},
	entity.HandoverPurchaseRequest: {
		lista: `SELECT 'Solicitação ' || code::text FROM purchase_requisitions
		         WHERE enterprise_code = $2 AND requester_employee_code = $4 AND status IN ('OPEN', 'PARTIAL') AND is_active`,
		mover: []string{`UPDATE purchase_requisitions SET requester_employee_code = $7
		         WHERE enterprise_code = $2 AND requester_employee_code = $4 AND status IN ('OPEN', 'PARTIAL') AND is_active`},
	},
	entity.HandoverMaterialRequest: {
		lista: `SELECT 'Requisição ' || code::text FROM material_requisitions
		         WHERE enterprise_id = $1 AND requester_employee_code = $4 AND status IN ('PENDENTE_APROVACAO', 'ABERTA', 'PARCIAL')`,
		mover: []string{`UPDATE material_requisitions
		            SET requester_employee_code = $7,
		                requester_name = (SELECT name FROM employees WHERE id = $6 AND enterprise_id = $1)
		          WHERE enterprise_id = $1 AND requester_employee_code = $4 AND status IN ('PENDENTE_APROVACAO', 'ABERTA', 'PARCIAL')`},
	},
	entity.HandoverServiceOrder: {
		lista: `SELECT 'OS ' || numero::text FROM ordens_servico
		         WHERE enterprise_id = $1 AND tecnico_code = $4 AND situacao IN ('ABERTA', 'AGENDADA', 'EM_EXECUCAO')`,
		mover: []string{`UPDATE ordens_servico SET tecnico_code = $7
		         WHERE enterprise_id = $1 AND tecnico_code = $4 AND situacao IN ('ABERTA', 'AGENDADA', 'EM_EXECUCAO')`},
	},
	entity.HandoverServiceCall: {
		lista: `SELECT 'Chamado ' || call_number::text FROM consumer_service_calls
		         WHERE enterprise_code = $2 AND is_active AND position <> 'RESOLVED' AND responsible_user_code = $4`,
		mover: []string{`UPDATE consumer_service_calls SET responsible_user_code = $7
		          WHERE enterprise_code = $2 AND is_active AND position <> 'RESOLVED' AND responsible_user_code = $4`},
	},
	entity.HandoverProductionOrder: {
		lista: `SELECT 'OF ' || order_number FROM production_orders
		         WHERE enterprise_id = $1 AND employee_id = $3 AND status NOT IN ('COMPLETED', 'CLOSED', 'CANCELLED')`,
		mover: []string{`UPDATE production_orders SET employee_id = $6
		         WHERE enterprise_id = $1 AND employee_id = $3 AND status NOT IN ('COMPLETED', 'CLOSED', 'CANCELLED')`},
	},
	entity.HandoverPlannedOrder: {
		lista: `SELECT 'Ordem planejada ' || order_number::text FROM planned_orders
		         WHERE enterprise_id = $1 AND employee_code = $4 AND status IN ('PLANNED', 'RELEASED')`,
		mover: []string{`UPDATE planned_orders SET employee_code = $7
		         WHERE enterprise_id = $1 AND employee_code = $4 AND status IN ('PLANNED', 'RELEASED')`},
	},
	entity.HandoverMachine: {
		lista: `SELECT 'Máquina ' || code::text || ' · ' || name FROM machines
		         WHERE enterprise_id = $1 AND maintenance_responsible_employee_id = $3
		        UNION ALL
		        SELECT 'Serviço de manutenção ' || machine_service_id::text FROM machine_service_responsibles
		         WHERE enterprise_id = $1 AND employee_id = $3`,
		mover: []string{
			`UPDATE machines SET maintenance_responsible_employee_id = $6
			  WHERE enterprise_id = $1 AND maintenance_responsible_employee_id = $3`,
			// Quem recebe já responde pelo serviço: a linha antiga só sai.
			`DELETE FROM machine_service_responsibles r
			  WHERE r.enterprise_id = $1 AND r.employee_id = $3
			    AND EXISTS (SELECT 1 FROM machine_service_responsibles x
			                 WHERE x.machine_service_id = r.machine_service_id AND x.employee_id = $6)`,
			`UPDATE machine_service_responsibles SET employee_id = $6 WHERE enterprise_id = $1 AND employee_id = $3`,
		},
		somar: true,
	},
	entity.HandoverWarranty: {
		lista: `SELECT 'Garantia ' || code::text || ' · ' || name FROM technical_assistance_warranty_responsibles
		         WHERE enterprise_code = $2 AND employee_code = $4 AND is_active`,
		mover: []string{`UPDATE technical_assistance_warranty_responsibles
		            SET employee_code = $7, name = (SELECT name FROM employees WHERE id = $6 AND enterprise_id = $1), updated_at = NOW()
		          WHERE enterprise_code = $2 AND employee_code = $4 AND is_active`},
	},
	entity.HandoverApprovalLevel: {
		lista: `SELECT p.tipo || ' · nível ' || n.ordem::text FROM aprovacao_niveis n
		          JOIN aprovacao_politicas p ON p.id = n.politica_id AND p.enterprise_id = n.enterprise_id
		         WHERE n.enterprise_id = $1 AND n.user_id = $5::uuid`,
		mover: []string{`UPDATE aprovacao_niveis SET user_id = $8::uuid WHERE enterprise_id = $1 AND user_id = $5::uuid`},
	},
	entity.HandoverPendingApproval: {
		lista: `SELECT 'Requisição ' || requisition_code::text FROM requisicao_aprovacoes_centro
		         WHERE enterprise_id = $1 AND aprovador_id = $5::uuid AND status = 'PENDENTE'`,
		mover: []string{`UPDATE requisicao_aprovacoes_centro SET aprovador_id = $8::uuid
		         WHERE enterprise_id = $1 AND aprovador_id = $5::uuid AND status = 'PENDENTE'`},
	},
}

func empresa(ctx context.Context) (int64, int64, error) {
	id, err := tenant.ID(ctx)
	if err != nil {
		return 0, 0, err
	}
	code, err := tenant.Code(ctx)
	return id, code, err
}

// Handover lista e transfere as pendências de um funcionário.
type Handover struct{ pool *pgxpool.Pool }

func NewHandover(pool *pgxpool.Pool) *Handover { return &Handover{pool: pool} }

// Pendencies devolve só os tipos com alguma pendência, com até 8 exemplos.
func (h *Handover) Pendencies(ctx context.Context, p entity.HandoverPerson) ([]entity.Pendency, error) {
	empresaID, empresaCode, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	out := []entity.Pendency{}
	for _, info := range entity.HandoverKinds {
		q := pendencias[info.Kind]
		if info.NeedsLogin && p.UserID == nil {
			continue
		}
		var n int64
		var amostra []string
		if err := h.pool.QueryRow(ctx, tiposDaLista+`SELECT count(*), COALESCE((array_agg(t ORDER BY t))[1:8], '{}') FROM (`+q.lista+`) x(t)`,
			empresaID, empresaCode, p.ID, p.Code, p.UserID).Scan(&n, &amostra); err != nil {
			return nil, fmt.Errorf("pendências (%s): %w", info.Kind, err)
		}
		if n > 0 {
			out = append(out, entity.Pendency{Kind: info.Kind, Label: info.Label, Role: info.Role, Count: n, Samples: amostra})
		}
	}
	return out, nil
}

// Transfer move os tipos pedidos numa transação e registra cada um.
func (h *Handover) Transfer(ctx context.Context, de, para entity.HandoverPerson, kinds []entity.HandoverKind, by uuid.UUID) (map[entity.HandoverKind]int64, error) {
	empresaID, empresaCode, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	out := map[entity.HandoverKind]int64{}
	for _, k := range kinds {
		q, ok := pendencias[k]
		if !ok || len(q.mover) == 0 {
			return nil, fmt.Errorf("tipo de pendência %q sem transferência", k)
		}
		var movidas int64
		for _, sql := range q.mover {
			tag, err := tx.Exec(ctx, tiposDaTransferencia+sql, empresaID, empresaCode, de.ID, de.Code, de.UserID, para.ID, para.Code, para.UserID)
			if err != nil {
				return nil, fmt.Errorf("transferindo %s: %w", k, err)
			}
			if q.somar {
				movidas += tag.RowsAffected()
			} else {
				movidas = tag.RowsAffected()
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO employee_handovers (enterprise_id, from_employee_id, to_employee_id, kind, rows_moved, created_by)
			VALUES ($1, $2, $3, $4, $5, $6)`, empresaID, de.ID, para.ID, string(k), movidas, by); err != nil {
			return nil, fmt.Errorf("registrando a transferência: %w", err)
		}
		out[k] = movidas
	}
	return out, tx.Commit(ctx)
}

// ManagesIndirectly sobe a chefia do funcionário procurando managerID acima do
// gestor direto.
func (h *Handover) ManagesIndirectly(ctx context.Context, managerID, employeeID int64) (bool, error) {
	empresaID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var abaixo bool
	err = h.pool.QueryRow(ctx, `WITH RECURSIVE acima(id, nivel) AS (
		    SELECT manager_employee_id, 1 FROM employees WHERE enterprise_id = $1 AND id = $3
		    UNION ALL
		    SELECT e.manager_employee_id, a.nivel + 1 FROM employees e JOIN acima a ON e.id = a.id
		     WHERE e.enterprise_id = $1 AND a.nivel < 50)
		SELECT EXISTS (SELECT 1 FROM acima WHERE id = $2 AND nivel >= 2)`, empresaID, managerID, employeeID).Scan(&abaixo)
	return abaixo, err
}

// HasRoleToday diz se o funcionário tem o papel valendo hoje.
func (h *Handover) HasRoleToday(ctx context.Context, employeeID int64, role string) (bool, error) {
	empresaID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var tem bool
	err = h.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM employee_roles
		 WHERE enterprise_id = $1 AND employee_id = $2 AND role = $3
		   AND (valid_from IS NULL OR valid_from <= CURRENT_DATE) AND (valid_until IS NULL OR valid_until >= CURRENT_DATE))`,
		empresaID, employeeID, role).Scan(&tem)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return tem, err
}

// Leavers: desligamento de até um ano atrás ou ainda por vir, mais recente primeiro.
// shortcut: as pendências são lidas pessoa a pessoa (16 contagens cada); com
// centenas de desligados no ano, trocar por uma consulta única por tipo.
func (h *Handover) Leavers(ctx context.Context) ([]entity.Leaver, error) {
	empresaID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.pool.Query(ctx, `SELECT id, code, user_id, name, termination_date, termination_date > CURRENT_DATE
		  FROM employees WHERE enterprise_id = $1 AND termination_date >= CURRENT_DATE - 365
		 ORDER BY termination_date DESC, code`, empresaID)
	if err != nil {
		return nil, fmt.Errorf("desligados: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (entity.Leaver, error) {
		var l entity.Leaver
		return l, r.Scan(&l.ID, &l.Code, &l.UserID, &l.Name, &l.TerminationDate, &l.Scheduled)
	})
}
