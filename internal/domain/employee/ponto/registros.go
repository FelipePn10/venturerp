package ponto

import "time"

// Configuracao do banco de horas da empresa.
type ConfiguracaoPonto struct {
	ValidadeMeses int        `json:"validity_months"`
	Tolerancia    int        `json:"tolerance_minutes"`
	Inicio        *time.Time `json:"start_date"` // nil = não configurado
}

// JornadaCadastrada é a jornada com id e quantas pessoas usam.
type JornadaCadastrada struct {
	ID int64 `json:"id"`
	Jornada
	Pessoas int `json:"people"`
}

// Importacao é o resumo de um AFD importado.
type Importacao struct {
	ID          int64      `json:"id"`
	Arquivo     string     `json:"file_name"`
	Formato     string     `json:"format"`
	Marcacoes   int        `json:"punches"`
	Importadas  int        `json:"imported"`
	Repetidas   int        `json:"duplicated"`
	SemCadastro int        `json:"unmatched"`
	MesFechado  int        `json:"closed_period"`
	Primeira    *time.Time `json:"first_at"`
	Ultima      *time.Time `json:"last_at"`
	CriadoEm    time.Time  `json:"created_at"`
	// só na resposta da importação: quem o relógio conhece e o cadastro não
	Desconhecidos []string `json:"unknown,omitempty"`
}

// Pessoa no ponto: o que a apuração precisa.
type PessoaPonto struct {
	ID           int64             `json:"-"`
	Codigo       int64             `json:"code"`
	Nome         string            `json:"name"`
	CPF          string            `json:"-"`
	Admissao     *time.Time        `json:"-"`
	Desligamento *time.Time        `json:"-"`
	Jornada      *Jornada          `json:"-"`
	HorasSemana  int               `json:"-"`
	Batidas      []Batida          `json:"-"`
	Ignoradas    []Batida          `json:"-"` // desconsideradas, para o espelho
	Ausencias    map[string]string `json:"-"`
}

// Periodo é o material da apuração de [De, Ate].
type Periodo struct {
	Config   ConfiguracaoPonto
	Inicio   time.Time // início do banco (config ou mês da 1ª marcação)
	Feriados map[string]string
	Pessoas  []PessoaPonto
	Fechado  bool
	LidoEm   time.Time // relógio do banco antes da leitura: o fechamento confere se nada mudou depois
}

// LinhaFechamento é o banco de uma pessoa no mês fechado.
type LinhaFechamento struct {
	Codigo int64  `json:"code"`
	Nome   string `json:"name"`
	CPF    string `json:"cpf"`
	// Matricula no sistema de folha do contador (vazio = o código).
	Matricula string `json:"payroll_registration,omitempty"`
	ResumoMes
	PessoaID int64 `json:"-"`
}

// Fechamento do mês.
type Fechamento struct {
	ID         int64             `json:"id"`
	Mes        time.Time         `json:"month"`
	Status     string            `json:"status"`
	CriadoEm   time.Time         `json:"created_at"`
	ReabertoEm *time.Time        `json:"reopened_at,omitempty"`
	Linhas     []LinhaFechamento `json:"lines,omitempty"`
}
