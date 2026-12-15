package production_order

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	employeeentity "github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	employeerepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"log/slog"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	stockentity "github.com/FelipePn10/panossoerp/internal/domain/stock/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	ofdocrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/ofdocumento"
	stockrepository "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

func (r *ProductionOrderRepositoryPGX) CreateScanToken(ctx context.Context, token *entity.ScanToken) error {
	command, err := r.pool.Exec(ctx, `INSERT INTO production_scan_tokens
 (enterprise_id,production_order_id,operation_id,token_hash,valid_until,created_by)
 SELECT $1,o.id,$3,$4,$5,$6 FROM production_orders o
 WHERE o.id=$2 AND o.enterprise_id=$1 AND ($3::bigint IS NULL OR EXISTS(
  SELECT 1 FROM production_order_operations op WHERE op.id=$3 AND op.production_order_id=o.id AND op.enterprise_id=$1))`,
		token.EnterpriseID, token.ProductionOrderID, token.OperationID, token.TokenHash, token.ValidUntil, token.CreatedBy)
	if err != nil {
		return fmt.Errorf("criar token de apontamento: %w", err)
	}
	if command.RowsAffected() != 1 {
		return errorsuc.NewNotFoundError("ordem ou operação não encontrada na empresa autenticada")
	}
	return nil
}

func (r *ProductionOrderRepositoryPGX) RevokeScanToken(ctx context.Context, enterpriseID int64, hash []byte, at time.Time) error {
	_, err := r.pool.Exec(ctx, `UPDATE production_scan_tokens SET active=FALSE,revoked_at=$3 WHERE enterprise_id=$1 AND token_hash=$2`, enterpriseID, hash, at)
	return err
}

func (r *ProductionOrderRepositoryPGX) ScanTarget(ctx context.Context, enterpriseID int64, tokenHash []byte) (int64, *int64, error) {
	var ordem int64
	var etapa *int64
	err := r.pool.QueryRow(ctx, `SELECT production_order_id, operation_id FROM production_scan_tokens
		WHERE enterprise_id = $1 AND token_hash = $2 AND active AND valid_from <= NOW() AND (valid_until IS NULL OR valid_until >= NOW())`,
		enterpriseID, tokenHash).Scan(&ordem, &etapa)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, errorsuc.NewValidationError("código de barras inválido, vencido ou revogado")
	}
	return ordem, etapa, err
}

func (r *ProductionOrderRepositoryPGX) ExecuteScan(ctx context.Context, command entity.ScanCommand) (result *entity.ScanResult, retErr error) {
	defer func() {
		if retErr == nil {
			return
		}
		// A rejeição já volta para o coletor; a falha em registrá-la só some do
		// histórico — vai para o log, sem trocar o erro que o operador precisa ver.
		if _, err := r.pool.Exec(ctx, `INSERT INTO production_scan_events(enterprise_id,user_id,device_id,action,result,idempotency_key,request_fingerprint,message)
		 VALUES($1,$2,$3,$4,'REJEITADO',$5,$6,$7) ON CONFLICT(enterprise_id,user_id,action,idempotency_key) DO NOTHING`,
			command.EnterpriseID, command.UserID, command.DeviceID, string(command.Action), command.IdempotencyKey, command.Fingerprint, retErr.Error()); err != nil {
			slog.Error("falha ao registrar a leitura rejeitada do coletor", "enterprise_id", command.EnterpriseID, "acao", command.Action, "erro", err)
		}
	}()
	var priorFingerprint, priorResponse []byte
	var priorMessage *string
	var priorResult string
	err := r.pool.QueryRow(ctx, `SELECT request_fingerprint,response,message,result FROM production_scan_events WHERE enterprise_id=$1 AND user_id=$2 AND action=$3 AND idempotency_key=$4`, command.EnterpriseID, command.UserID, string(command.Action), command.IdempotencyKey).Scan(&priorFingerprint, &priorResponse, &priorMessage, &priorResult)
	if err == nil {
		if !bytes.Equal(priorFingerprint, command.Fingerprint) {
			return nil, errorsuc.NewValidationError("esta leitura já foi usada com outro conteúdo: leia o código de novo")
		}
		if priorResult != "SUCESSO" {
			if priorMessage != nil {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("%s", *priorMessage))
			}
			return nil, errorsuc.NewValidationError("leitura rejeitada anteriormente")
		}
		var replay entity.ScanResult
		if e := json.Unmarshal(priorResponse, &replay); e != nil {
			return nil, e
		}
		replay.Replayed = true
		return &replay, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := sqlc.New(tx).SetProductionExecutionActor(ctx, sqlc.SetProductionExecutionActorParams{Actor: command.UserID.String(), Source: "SCANNER"}); err != nil {
		return nil, err
	}

	var tokenID, orderID, orderNumber int64
	var operationID *int64
	var status string
	err = tx.QueryRow(ctx, `SELECT t.id,t.production_order_id,t.operation_id,o.order_number,o.status FROM production_scan_tokens t JOIN production_orders o ON o.id=t.production_order_id AND o.enterprise_id=t.enterprise_id WHERE t.enterprise_id=$1 AND t.token_hash=$2 AND t.active AND t.valid_from<=NOW() AND (t.valid_until IS NULL OR t.valid_until>=NOW()) FOR UPDATE OF t,o`, command.EnterpriseID, command.TokenHash).Scan(&tokenID, &orderID, &operationID, &orderNumber, &status)
	if err != nil {
		return nil, errorsuc.NewValidationError("código de apontamento inválido ou expirado")
	}
	operationStatus := (*string)(nil)
	var baixas []entity.BaixaDaLeitura
	nextAction, message := "", ""
	switch command.Action {
	case entity.ScanResolve:
	case entity.ScanStart:
		if status != "OPEN" {
			return nil, errorsuc.NewValidationError("a ordem de produção precisa estar aberta para iniciar")
		}
		// A mesma conferência do início pela tela (parâmetro 52): componente
		// sem saldo ou OF filha aberta recusa (BLOQUEAR) ou vira aviso.
		if modo, errModo := r.ModoConferenciaInicio(ctx); errModo != nil {
			return nil, errModo
		} else if modo != entity.ConferenciaInicioNao {
			pendencias, errPend := r.PendenciasDoInicio(ctx, orderID)
			if errPend != nil {
				return nil, errPend
			}
			recusa, avisos := entity.AvaliarInicio(modo, pendencias)
			if recusa != "" {
				return nil, errorsuc.NewValidationError(recusa)
			}
			message = strings.Join(avisos, "; ")
		}
		// Documentos controlados: a mesma conferência e o mesmo congelamento da
		// liberação pela tela.
		if err := ofdocrepo.LiberarNaTx(ctx, tx, command.EnterpriseID, orderID, command.UserID); err != nil {
			return nil, err
		}
		if _, err = tx.Exec(ctx, `UPDATE production_orders SET status='IN_PROGRESS',start_date=COALESCE(start_date,CURRENT_DATE),updated_at=NOW() WHERE id=$1 AND enterprise_id=$2`, orderID, command.EnterpriseID); err != nil {
			return nil, err
		}
		status = "EM_ANDAMENTO"
	case entity.ScanAppoint:
		if status != "IN_PROGRESS" {
			return nil, errorsuc.NewValidationError("a ordem de produção precisa estar em andamento para apontar")
		}
		q := sqlc.New(tx)
		if operationID != nil {
			current, err := q.LockOperationExecution(ctx, sqlc.LockOperationExecutionParams{ID: *operationID, EnterpriseID: &command.EnterpriseID})
			if err != nil {
				return nil, err
			}
			if current.Status != "PENDING" && current.Status != "IN_PROGRESS" {
				return nil, errorsuc.NewValidationError("retome a etapa pausada ou interrompida antes de apontar; etapas concluídas não aceitam novos apontamentos")
			}
			// A leitura põe a etapa pendente em andamento: a ciência dos
			// documentos vale aqui como no início pela tela.
			if current.Status == "PENDING" {
				if err := ofdocrepo.ConferirCienciaNaTx(ctx, tx, command.EnterpriseID, *operationID, command.UserID); err != nil {
					return nil, err
				}
			}
			// A etapa em terceiro anda pela OS, também pelo leitor do posto.
			os, err := q.OpenServiceOrderOfOperation(ctx, sqlc.OpenServiceOrderOfOperationParams{OperationID: *operationID, EnterpriseID: command.EnterpriseID})
			if err != nil {
				return nil, err
			}
			if os != 0 {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("esta etapa é feita pelo terceiro: ela anda pela OS %d (VTPS0100), não pelo apontamento", os))
			}
			blocked, err := q.OperationPredecessorsPending(ctx, *operationID)
			if err != nil {
				return nil, err
			}
			if blocked {
				return nil, errorsuc.NewValidationError("conclua as etapas predecessoras antes de apontar")
			}
		}

		var apontamento int64
		var horasAntes, horasDepois decimal.Decimal
		err = tx.QueryRow(ctx, `INSERT INTO production_appointments(production_order_id,operation_id,employee_id,machine_id,appointment_date,produced_qty,scrapped_qty,scrap_reason,created_by) VALUES($1,$2,$3,$8,CURRENT_DATE,$4::numeric,$5::numeric,$6,$7) RETURNING id`, orderID, operationID, command.EmployeeID, command.GoodQuantity.String(), command.ScrapQuantity.String(), command.ScrapReason, command.UserID, command.MachineID).Scan(&apontamento)
		if err != nil {
			return nil, err
		}
		// A leitura que aponta peças boas baixa o material automático, como o
		// apontamento da tela. Antes ela só gravava o apontamento: o material
		// ficava no estoque e a OF sem consumo.
		if command.GoodQuantity.IsPositive() {
			if baixas, err = baixarNaLeituraTx(ctx, tx, command.EnterpriseID, orderID, apontamento, command.UserID); err != nil {
				return nil, err
			}
		}
		finalOperation := true
		if operationID != nil {
			successors, err := q.OperationHasSuccessors(ctx, *operationID)
			if err != nil {
				return nil, err
			}
			finalOperation = !successors
		}
		if finalOperation {
			// "Produzido" da OF é o que ENTROU no estoque (a entrega soma). Somar
			// aqui o apontamento da última etapa fazia a OF parecer entregue — na
			// lista, no MRP (falta chegar) e no custo — sem nada no estoque. O
			// refugo, sim, é do apontamento.
			_, err = tx.Exec(ctx, `UPDATE production_orders SET scrapped_qty=scrapped_qty+$2::numeric,updated_at=NOW() WHERE id=$1 AND enterprise_id=$3`, orderID, command.ScrapQuantity.String(), command.EnterpriseID)
			if err != nil {
				return nil, err
			}
		}
		if operationID != nil {
			dbStatus := "IN_PROGRESS"
			publicStatus := "EM_ANDAMENTO"
			if command.CompleteOperation {
				pendente, err := q.OperationPredecessorsUnfinished(ctx, *operationID)
				if err != nil {
					return nil, err
				}
				if pendente {
					return nil, errorsuc.NewValidationError("a etapa anterior ainda não terminou (o terceiro não devolveu todas as peças): conclua esta etapa depois")
				}
				dbStatus = "DONE"
				publicStatus = "CONCLUIDA"
			}
			// Etapa esquecida em andamento (virou a noite): a leitura não grava o
			// tempo parado como trabalhado; pede as horas.
			if command.CompleteOperation && command.Hours.IsZero() {
				var corridas float64
				if err := tx.QueryRow(ctx, `SELECT COALESCE(CASE WHEN o.status = 'IN_PROGRESS' THEN EXTRACT(EPOCH FROM (clock_timestamp() - COALESCE(
						(SELECT max(e.occurred_at) FROM production_operation_execution_events e WHERE e.operation_id = o.id AND e.enterprise_id = o.enterprise_id AND e.new_status = 'IN_PROGRESS'),
						o.started_at, clock_timestamp()))) / 3600 END, 0)::float8
					FROM production_order_operations o WHERE o.id = $1 AND o.enterprise_id = $2`, *operationID, command.EnterpriseID).Scan(&corridas); err != nil {
					return nil, err
				}
				if entity.TrechoEsquecido(corridas) {
					return nil, errorsuc.NewValidationError("a etapa está em andamento há " + entity.HorasPorExtenso(corridas) + " — parece que ficou aberta: informe as horas trabalhadas na leitura ou conclua pela tela")
				}
			}
			if err := tx.QueryRow(ctx, `SELECT actual_hours FROM production_order_operations WHERE id = $1 AND enterprise_id = $2`, *operationID, command.EnterpriseID).Scan(&horasAntes); err != nil {
				return nil, err
			}
			// Concluir pela leitura sem informar horas grava o tempo corrido desde
			// a última entrada em andamento (o cronômetro da etapa, como na tela).
			// No SET, "status" ainda é o valor de antes da leitura.
			err = tx.QueryRow(ctx, `UPDATE production_order_operations SET status=$3::text,started_at=COALESCE(started_at,NOW()),completed_at=CASE WHEN $3::text='DONE' THEN NOW() ELSE completed_at END,
				actual_hours=COALESCE(actual_hours,0)+CASE WHEN $4::numeric = 0 AND $3::text = 'DONE' AND status = 'IN_PROGRESS'
					THEN GREATEST(0, round((EXTRACT(EPOCH FROM (clock_timestamp() - COALESCE(
						(SELECT max(e.occurred_at) FROM production_operation_execution_events e WHERE e.operation_id = production_order_operations.id AND e.enterprise_id = production_order_operations.enterprise_id AND e.new_status = 'IN_PROGRESS'),
						started_at, clock_timestamp()))) / 3600)::numeric, 4))
					ELSE $4::numeric END,
				updated_at=NOW() WHERE id=$1 AND enterprise_id=$2 RETURNING actual_hours`, *operationID, command.EnterpriseID, dbStatus, command.Hours.String()).Scan(&horasDepois)
			if err != nil {
				return nil, err
			}
			operationStatus = &publicStatus
		}
		// Horas por pessoa: quem não informou horas recebe as que a leitura
		// gravou na etapa (informadas ou do cronômetro).
		if len(command.Labor) > 0 {
			gravadas := command.Hours
			if gravadas.IsZero() {
				gravadas = horasDepois.Sub(horasAntes)
			}
			entradas := make([]employeeentity.LaborEntry, 0, len(command.Labor))
			for _, l := range command.Labor {
				l.ProductionOrderID, l.OrderOperationID, l.AppointmentID = orderID, operationID, &apontamento
				if l.Hours.IsZero() {
					l.Hours = gravadas
				}
				entradas = append(entradas, l)
			}
			if err := employeerepo.NewShopFloor(tx).RecordLabor(ctx, entradas); err != nil {
				return nil, err
			}
		}
		status = "EM_ANDAMENTO"
	case entity.ScanComplete:
		if status != "IN_PROGRESS" {
			return nil, errorsuc.NewValidationError("a ordem de produção precisa estar em andamento para concluir")
		}
		var pending bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM production_order_operations WHERE production_order_id=$1 AND enterprise_id=$2 AND status NOT IN ('DONE','SKIPPED'))`, orderID, command.EnterpriseID).Scan(&pending)
		if err != nil {
			return nil, err
		}
		if pending {
			return nil, errorsuc.NewValidationError("ainda há operações pendentes nesta ordem")
		}
		operations, err := sqlc.New(tx).ListProductionOrderOperations(ctx, orderID)
		if err != nil {
			return nil, err
		}
		if len(operations) > 0 {
			nextAction = "DELIVER_PRODUCTION"
			message = "Etapas concluídas. Registre a entrega de produção com quantidade, almoxarifado e lote para concluir a ordem e atualizar o estoque."
			break
		}
		_, err = tx.Exec(ctx, `UPDATE production_orders SET status='COMPLETED',end_date=CURRENT_DATE,updated_at=NOW() WHERE id=$1 AND enterprise_id=$2`, orderID, command.EnterpriseID)
		if err != nil {
			return nil, err
		}
		status = "CONCLUIDA"
	}
	if status == "OPEN" {
		status = "ABERTA"
	}
	if status == "IN_PROGRESS" {
		status = "EM_ANDAMENTO"
	}
	if status == "COMPLETED" {
		status = "CONCLUIDA"
	}
	result = &entity.ScanResult{ProductionOrderID: orderID, OperationID: operationID, OrderNumber: orderNumber, Status: status, OperationStatus: operationStatus, NextAction: nextAction, Message: message, Baixas: baixas}
	responseJSON, _ := json.Marshal(result)
	_, err = tx.Exec(ctx, `INSERT INTO production_scan_events(enterprise_id,token_id,production_order_id,operation_id,user_id,device_id,action,result,idempotency_key,request_fingerprint,response) VALUES($1,$2,$3,$4,$5,$6,$7,'SUCESSO',$8,$9,$10)`, command.EnterpriseID, tokenID, orderID, operationID, command.UserID, command.DeviceID, string(command.Action), command.IdempotencyKey, command.Fingerprint, responseJSON)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

// baixarNaLeituraTx: a baixa automática do apontamento pela leitura, na
// transação dela — a mesma regra do apontamento da tela (entity.BaixasAutomaticas),
// com o consumo gravado na OF (lista de consumos e atendido do material).
func baixarNaLeituraTx(ctx context.Context, tx pgx.Tx, empresa, ordem, apontamento int64, ator uuid.UUID) ([]entity.BaixaDaLeitura, error) {
	repo := NewProductionOrderRepositoryPGX(tx)
	lista, err := repo.ListMaterials(ctx, ordem, entity.MaterialDemand)
	if err != nil {
		return nil, fmt.Errorf("lendo os materiais da OF para a baixa automática: %w", err)
	}
	var materiais []*entity.ProductionOrderMaterial
	for _, m := range lista {
		if m.AutomaticIssue && m.Quantity.IsPositive() {
			materiais = append(materiais, m)
		}
	}
	if len(materiais) == 0 {
		return nil, nil
	}
	baixado, _, apontado, err := repo.BaixasDaOrdem(ctx, ordem)
	if err != nil {
		return nil, err
	}
	var planejado decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT planned_qty FROM production_orders WHERE id=$1 AND enterprise_id=$2`, ordem, empresa).Scan(&planejado); err != nil {
		return nil, fmt.Errorf("lendo a quantidade da OF: %w", err)
	}
	// O apontado já inclui esta leitura (mesma transação).
	movs := entity.BaixasAutomaticas(materiais, baixado, entity.FracaoProduzida(apontado, planejado), nil, stockentity.MovementTypeOut, nil, ordem, ator)
	out := make([]entity.BaixaDaLeitura, 0, len(movs))
	for _, m := range movs {
		if err := stockrepository.CreateMovementTx(ctx, tx, empresa, m); err != nil {
			return nil, fmt.Errorf("baixando o material %d da OF: %w", m.ItemCode, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO production_consumptions
			(production_order_id, appointment_id, item_code, consumed_qty, warehouse_id, lot, consumption_date, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,CURRENT_DATE,'Baixa automática da leitura do coletor',$7)`,
			ordem, apontamento, m.ItemCode, m.Quantity, m.WarehouseID, m.Lot, ator); err != nil {
			return nil, fmt.Errorf("registrando o consumo automático do material %d: %w", m.ItemCode, err)
		}
		out = append(out, entity.BaixaDaLeitura{ItemCode: m.ItemCode, Quantidade: m.Quantity, WarehouseID: m.WarehouseID})
	}
	return out, nil
}
