package entity

import (
	"strings"
	"time"
)

// Guarda é até quando o dado pessoal do ex-funcionário tem de ser mantido por
// obrigação legal (LGPD art. 16, I): depois disso pode ser anonimizado.
type Guarda struct {
	Desligado      bool       `json:"terminated"`
	Ate            *time.Time `json:"until,omitempty"`
	Motivo         string     `json:"reason"`
	PodeAnonimizar bool       `json:"can_anonymize"`
	AnonimizadoEm  *time.Time `json:"anonymized_at,omitempty"`
}

// CalcularGuarda: 5 anos após o desligamento (ações trabalhistas e documentos
// fiscais e previdenciários) ou 20 anos quando há exame ocupacional (NR-7: o
// prontuário clínico é guardado por 20 anos após o desligamento).
func CalcularGuarda(desligamento *time.Time, temExame bool, hoje time.Time, anonimizado *time.Time) Guarda {
	g := Guarda{AnonimizadoEm: anonimizado}
	switch {
	case anonimizado != nil:
		g.Motivo = "dados já anonimizados"
		return g
	case desligamento == nil:
		g.Motivo = "funcionário ativo: os dados são necessários ao contrato de trabalho"
		return g
	}
	g.Desligado = true
	anos, motivo := 5, "5 anos após o desligamento (prazo das ações trabalhistas e dos documentos fiscais e previdenciários)"
	if temExame {
		anos, motivo = 20, "20 anos após o desligamento: há exame ocupacional (NR-7, prontuário clínico)"
	}
	ate := desligamento.AddDate(anos, 0, 0)
	g.Ate, g.Motivo = &ate, motivo
	g.PodeAnonimizar = !hoje.Before(ate)
	return g
}

// RotuloDaLeitura traduz a rota lida/alterada para o relatório de acessos.
func RotuloDaLeitura(metodo, rota string) string {
	r := strings.TrimPrefix(rota, "/api/employee-rh")
	acao := map[string]string{"GET": "Consultou", "POST": "Incluiu", "PUT": "Alterou", "PATCH": "Alterou", "DELETE": "Excluiu"}[metodo]
	if acao == "" {
		acao = metodo
	}
	for _, c := range []struct{ trecho, nome string }{
		{"/lgpd/report", "o relatório do titular (todos os dados)"},
		{"/lgpd/accesses", "o relatório de acessos aos dados"},
		{"/lgpd/anonymize", "a anonimização"},
		{"/lgpd", "a guarda e os acessos aos dados (LGPD)"},
		{"/payslips/{run}", "o holerite (PDF)"},
		{"/payslips", "a lista de holerites"},
		{"/personal", "dados pessoais (documentos, endereço, salário, banco)"},
		{"/dependents", "dependentes"},
		{"/absences/{id}/file", "o arquivo de atestado"},
		{"/absences/impact", "o efeito de uma ausência na fábrica"},
		{"/exams/{id}/file", "o arquivo do ASO"},
		{"/health/absences", "as ausências de todos"},
		{"/absences", "ausências e atestados"},
		{"/exams-due", "os exames a vencer de todos"},
		{"/exams", "exames ocupacionais (ASO)"},
		{"/payroll/{id}/files", "um arquivo da folha"},
		{"/payroll/suggestion", "a folha (sugestão com todos)"},
		{"/payroll", "a folha do mês (todos)"},
		{"/provisions", "a provisão de férias e 13º (todos)"},
		{"/ponto/month/{code}", "o espelho de ponto"},
		{"/ponto/month", "o banco de horas de todos"},
		{"/ponto/closings", "o fechamento do banco de horas (todos)"},
		{"/ponto/punches", "marcações de ponto"},
		{"/ponto/employees/{code}/schedule", "a jornada"},
		{"/ponto", "o ponto"},
		{"/health/labor-charges", "os encargos da folha"},
	} {
		if strings.Contains(r, c.trecho) {
			return acao + " " + c.nome
		}
	}
	return acao + " " + rota
}

// Acesso é uma linha do relatório de acessos.
type Acesso struct {
	Em       time.Time `json:"at"`
	Usuario  string    `json:"user"`
	Email    string    `json:"email"`
	Metodo   string    `json:"-"`
	Rota     string    `json:"-"`
	OQue     string    `json:"what"`
	Status   int       `json:"status"`
	IP       string    `json:"ip"`
	Coletivo bool      `json:"collective"` // listagem com os dados de todos (folha, banco de horas)
}

// Titular é o funcionário pelo código, na empresa.
type Titular struct {
	ID           int64
	Codigo       int64
	Nome         string
	Admissao     *time.Time
	Desligamento *time.Time
	TemExame     bool
	Anonimizado  *time.Time
}

// Secao é uma tabela do relatório do titular.
type Secao struct {
	Tabela  string           `json:"table"`
	Coluna  string           `json:"column"`
	Linhas  []map[string]any `json:"rows,omitempty"`
	Total   int              `json:"count"`
	Cortado bool             `json:"truncated,omitempty"`
}
