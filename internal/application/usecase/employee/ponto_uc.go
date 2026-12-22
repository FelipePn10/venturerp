package employee

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/pkg/datetime"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/ponto"
)

// PontoStore: marcações, jornadas e fechamentos (migração 543).
type PontoStore interface {
	Configuracao(ctx context.Context) (*ponto.ConfiguracaoPonto, error)
	SalvarConfiguracao(ctx context.Context, c ponto.ConfiguracaoPonto, by uuid.UUID) error
	Jornadas(ctx context.Context) ([]ponto.JornadaCadastrada, error)
	SalvarJornada(ctx context.Context, id int64, j ponto.Jornada, by uuid.UUID) (int64, error)
	ExcluirJornada(ctx context.Context, id int64) error
	AtribuirJornada(ctx context.Context, codigo int64, jornada *int64) error
	Importar(ctx context.Context, nome, sha string, a *ponto.AFD, by uuid.UUID) (*ponto.Importacao, error)
	Importacoes(ctx context.Context) ([]ponto.Importacao, error)
	Periodo(ctx context.Context, mes time.Time, codigo int64) (*ponto.Periodo, error)
	IncluirBatida(ctx context.Context, codigo int64, em time.Time, motivo string, by uuid.UUID) (int64, error)
	DesconsiderarBatida(ctx context.Context, id int64, motivo string, by uuid.UUID) error
	Fechar(ctx context.Context, mes time.Time, linhas []ponto.LinhaFechamento, lido time.Time, by uuid.UUID) (int64, error)
	Reabrir(ctx context.Context, id int64, by uuid.UUID) error
	Fechamentos(ctx context.Context, ano int) ([]ponto.Fechamento, error)
	Fechamento(ctx context.Context, id int64) (*ponto.Fechamento, error)
	LayoutContador(ctx context.Context) (*ponto.LayoutContador, error)
	SalvarLayoutContador(ctx context.Context, l ponto.LayoutContador, by uuid.UUID) error
}

// PontoUseCase: só o módulo RH. A marcação do relógio nunca se apaga: tratar
// é desconsiderar ou incluir, sempre com motivo (Portaria 671, art. 74 ss.).
type PontoUseCase struct {
	Store   PontoStore
	Auth    ports.AuthService
	Acesso  PermissaoExplicita
	Now     func() time.Time
	Timbre  TimbreDaEmpresa
	Desenho DesenhoDoRH
}

func (uc *PontoUseCase) exige(ctx context.Context, a acesso.Acao) (uuid.UUID, error) {
	p := PayrollUseCase{Acesso: uc.Acesso}
	if err := p.exige(ctx, a); err != nil {
		return uuid.Nil, err
	}
	if a == acesso.Ler {
		return uuid.Nil, nil
	}
	return uc.Auth.UserID(ctx)
}

func (uc *PontoUseCase) Configuracao(ctx context.Context) (*ponto.ConfiguracaoPonto, error) {
	if _, err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	return uc.Store.Configuracao(ctx)
}

type ConfiguracaoPontoDTO struct {
	ValidadeMeses int    `json:"validity_months"`
	Tolerancia    int    `json:"tolerance_minutes"`
	Inicio        string `json:"start_date"`
}

func (uc *PontoUseCase) SalvarConfiguracao(ctx context.Context, dto ConfiguracaoPontoDTO) (*ponto.ConfiguracaoPonto, error) {
	by, err := uc.exige(ctx, acesso.IncluirAlterar)
	if err != nil {
		return nil, err
	}
	if dto.ValidadeMeses != 6 && dto.ValidadeMeses != 12 {
		return nil, errorsuc.NewValidationError("validade do banco: 6 meses (acordo individual) ou 12 meses (acordo/convenção coletiva) — CLT art. 59 §2º e §5º")
	}
	if dto.Tolerancia < 0 || dto.Tolerancia > 10 {
		return nil, errorsuc.NewValidationError("tolerância de 0 a 10 minutos por dia (CLT art. 58 §1º)")
	}
	// A leitura devolve a data em RFC 3339 (2026-09-01T00:00:00Z): vale o dia.
	inicio := strings.TrimSpace(dto.Inicio)
	if len(inicio) > 10 && inicio[10] == 'T' {
		inicio = inicio[:10]
	}
	ini, err := time.Parse("2006-01-02", inicio)
	if err != nil || ini.Day() != 1 {
		return nil, errorsuc.NewValidationError("o banco começa no 1º dia de um mês (AAAA-MM-01)")
	}
	c := ponto.ConfiguracaoPonto{ValidadeMeses: dto.ValidadeMeses, Tolerancia: dto.Tolerancia, Inicio: &ini}
	return &c, uc.Store.SalvarConfiguracao(ctx, c, by)
}

func (uc *PontoUseCase) Jornadas(ctx context.Context) ([]ponto.JornadaCadastrada, error) {
	if _, err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	return uc.Store.Jornadas(ctx)
}

type JornadaDTO struct {
	Nome   string `json:"name"`
	Ciclo  []int  `json:"cycle_minutes"`
	Ancora string `json:"anchor"`
}

func (uc *PontoUseCase) SalvarJornada(ctx context.Context, id int64, dto JornadaDTO) (int64, error) {
	by, err := uc.exige(ctx, acesso.IncluirAlterar)
	if err != nil {
		return 0, err
	}
	j := ponto.Jornada{Nome: strings.TrimSpace(dto.Nome), Ciclo: dto.Ciclo}
	if j.Nome == "" || len(j.Nome) > 60 {
		return 0, errorsuc.NewValidationError("informe o nome da jornada (até 60 caracteres)")
	}
	if j.Ancora, err = time.Parse("2006-01-02", dto.Ancora); err != nil {
		return 0, errorsuc.NewValidationError("informe o dia em que o ciclo começa (AAAA-MM-DD)")
	}
	if err := j.Validar(); err != nil {
		return 0, errorsuc.NewValidationError(err.Error())
	}
	return uc.Store.SalvarJornada(ctx, id, j, by)
}

func (uc *PontoUseCase) ExcluirJornada(ctx context.Context, id int64) error {
	if _, err := uc.exige(ctx, acesso.Excluir); err != nil {
		return err
	}
	return uc.Store.ExcluirJornada(ctx, id)
}

func (uc *PontoUseCase) AtribuirJornada(ctx context.Context, codigo int64, jornada *int64) error {
	if _, err := uc.exige(ctx, acesso.IncluirAlterar); err != nil {
		return err
	}
	return uc.Store.AtribuirJornada(ctx, codigo, jornada)
}

// Importar lê o AFD e grava as marcações.
func (uc *PontoUseCase) Importar(ctx context.Context, nome, conteudo string) (*ponto.Importacao, error) {
	by, err := uc.exige(ctx, acesso.IncluirAlterar)
	if err != nil {
		return nil, err
	}
	if len(conteudo) > 30<<20 {
		return nil, errorsuc.NewValidationError("arquivo grande demais (máx. 30 MB)")
	}
	a, err := ponto.LerAFD(conteudo)
	if err != nil {
		return nil, errorsuc.NewValidationError(err.Error())
	}
	nome = strings.TrimSpace(nome)
	if nome == "" {
		nome = "AFD"
	}
	if len(nome) > 200 {
		nome = nome[:200]
	}
	h := sha256.Sum256([]byte(conteudo))
	return uc.Store.Importar(ctx, nome, hex.EncodeToString(h[:]), a, by)
}

func (uc *PontoUseCase) Importacoes(ctx context.Context) ([]ponto.Importacao, error) {
	if _, err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	return uc.Store.Importacoes(ctx)
}

// Espelho de uma pessoa no mês.
type Espelho struct {
	Codigo     int64           `json:"code"`
	Nome       string          `json:"name"`
	Jornada    string          `json:"schedule"`
	SemJornada bool            `json:"default_schedule"`
	Dias       []ponto.Dia     `json:"days"`
	Ignoradas  []ponto.Batida  `json:"disregarded"`
	Banco      ponto.ResumoMes `json:"bank"`
	Fechado    bool            `json:"closed"`
}

// LinhaMes é uma pessoa no resumo do mês.
type LinhaMes struct {
	Codigo     int64  `json:"code"`
	Nome       string `json:"name"`
	Jornada    string `json:"schedule"`
	SemJornada bool   `json:"default_schedule"`
	ponto.ResumoMes
}

// ResumoDoMes: o banco de todos no mês.
type ResumoDoMes struct {
	Mes      string     `json:"month"`
	Fechado  bool       `json:"closed"`
	Validade int        `json:"validity_months"`
	Linhas   []LinhaMes `json:"lines"`
}

func (uc *PontoUseCase) mes(s string) (time.Time, error) {
	c, err := competencia(s)
	if err != nil {
		return c, errorsuc.NewValidationError("mês inválido: use AAAA-MM")
	}
	return c, nil
}

// apurar devolve os dias desde o início do banco até o fim do mês e o resumo do mês.
func apurar(per *ponto.Periodo, x ponto.PessoaPonto, mes time.Time) ([]ponto.Dia, ponto.ResumoMes, ponto.Jornada, bool) {
	fim := mes.AddDate(0, 1, -1)
	j, padrao := ponto.JornadaPadrao(x.HorasSemana), true
	if x.Jornada != nil {
		j, padrao = *x.Jornada, false
	}
	r := ponto.Regras{Jornada: j, Tolerancia: per.Config.Tolerancia,
		Feriado:  func(d time.Time) string { return per.Feriados[d.Format("2006-01-02")] },
		Ausencia: func(d time.Time) string { return x.Ausencias[d.Format("2006-01-02")] }}
	if x.Admissao != nil {
		r.Admissao = *x.Admissao
	}
	if x.Desligamento != nil {
		r.Desligamento = *x.Desligamento
	}
	dias := ponto.Apurar(x.Batidas, per.Inicio, fim, r)
	return dias, ponto.Banco(dias, per.Config.ValidadeMeses, mes, fim), j, padrao
}

func (uc *PontoUseCase) Mes(ctx context.Context, m string) (*ResumoDoMes, error) {
	if _, err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	mes, err := uc.mes(m)
	if err != nil {
		return nil, err
	}
	per, err := uc.Store.Periodo(ctx, mes, 0)
	if err != nil {
		return nil, err
	}
	out := &ResumoDoMes{Mes: m, Fechado: per.Fechado, Validade: per.Config.ValidadeMeses, Linhas: []LinhaMes{}}
	for _, x := range per.Pessoas {
		_, b, j, padrao := apurar(per, x, mes)
		out.Linhas = append(out.Linhas, LinhaMes{Codigo: x.Codigo, Nome: x.Nome, Jornada: j.Nome, SemJornada: padrao, ResumoMes: b})
	}
	return out, nil
}

func (uc *PontoUseCase) Espelho(ctx context.Context, codigo int64, m string) (*Espelho, error) {
	if _, err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	mes, err := uc.mes(m)
	if err != nil {
		return nil, err
	}
	out, _, _, err := uc.espelho(ctx, codigo, mes)
	return out, err
}

// espelho apura o mês da pessoa; devolve também o cadastro e a jornada usada
// (o espelho impresso mostra CPF, admissão e o horário contratual).
func (uc *PontoUseCase) espelho(ctx context.Context, codigo int64, mes time.Time) (*Espelho, ponto.PessoaPonto, ponto.Jornada, error) {
	per, err := uc.Store.Periodo(ctx, mes, codigo)
	if err != nil {
		return nil, ponto.PessoaPonto{}, ponto.Jornada{}, err
	}
	x := per.Pessoas[0]
	dias, b, j, padrao := apurar(per, x, mes)
	out := &Espelho{Codigo: x.Codigo, Nome: x.Nome, Jornada: j.Nome, SemJornada: padrao, Banco: b, Fechado: per.Fechado, Dias: []ponto.Dia{}, Ignoradas: []ponto.Batida{}}
	for _, d := range dias {
		if !d.Data.Before(mes) {
			out.Dias = append(out.Dias, d)
		}
	}
	for _, i := range x.Ignoradas {
		if !i.Momento.Before(mes) && i.Momento.Before(mes.AddDate(0, 1, 0)) {
			out.Ignoradas = append(out.Ignoradas, i)
		}
	}
	return out, x, j, nil
}

type IncluirBatidaDTO struct {
	Codigo int64  `json:"employee_code"`
	Em     string `json:"at"` // AAAA-MM-DDTHH:MM, hora local da empresa
	Motivo string `json:"reason"`
}

func motivo(s string) (string, error) {
	s = strings.TrimSpace(s)
	if len(s) < 5 || len(s) > 200 {
		return "", errorsuc.NewValidationError("informe o motivo do tratamento (5 a 200 caracteres): ele aparece no espelho de ponto")
	}
	return s, nil
}

func (uc *PontoUseCase) IncluirBatida(ctx context.Context, dto IncluirBatidaDTO) (int64, error) {
	by, err := uc.exige(ctx, acesso.IncluirAlterar)
	if err != nil {
		return 0, err
	}
	em, err := time.Parse("2006-01-02T15:04", dto.Em)
	if err != nil {
		return 0, errorsuc.NewValidationError("informe dia e hora da marcação (AAAA-MM-DDTHH:MM)")
	}
	agora := time.Now()
	if uc.Now != nil {
		agora = uc.Now()
	}
	if em.After(agora.Add(24 * time.Hour)) {
		return 0, errorsuc.NewValidationError("não dá para incluir marcação no futuro")
	}
	m, err := motivo(dto.Motivo)
	if err != nil {
		return 0, err
	}
	return uc.Store.IncluirBatida(ctx, dto.Codigo, em, m, by)
}

func (uc *PontoUseCase) DesconsiderarBatida(ctx context.Context, id int64, mot string) error {
	by, err := uc.exige(ctx, acesso.IncluirAlterar)
	if err != nil {
		return err
	}
	m, err := motivo(mot)
	if err != nil {
		return err
	}
	return uc.Store.DesconsiderarBatida(ctx, id, m, by)
}

// Fechar fecha o mês: todos os dias tratados; o mês tem de ter terminado.
func (uc *PontoUseCase) Fechar(ctx context.Context, m string) (*ponto.Fechamento, error) {
	by, err := uc.exige(ctx, acesso.IncluirAlterar)
	if err != nil {
		return nil, err
	}
	mes, err := uc.mes(m)
	if err != nil {
		return nil, err
	}
	agora := time.Now()
	if uc.Now != nil {
		agora = uc.Now()
	}
	if !datetime.HojeNaEmpresa(ctx, uc.Store, agora).After(mes.AddDate(0, 1, -1)) {
		return nil, errorsuc.NewValidationError("o mês ainda não terminou")
	}
	per, err := uc.Store.Periodo(ctx, mes, 0)
	if err != nil {
		return nil, err
	}
	if len(per.Pessoas) == 0 {
		return nil, errorsuc.NewValidationError("ninguém com ponto no mês: importe o AFD do relógio ou atribua as jornadas")
	}
	var pend []string
	linhas := make([]ponto.LinhaFechamento, 0, len(per.Pessoas))
	for _, x := range per.Pessoas {
		_, b, _, _ := apurar(per, x, mes)
		if b.Pendentes > 0 {
			pend = append(pend, fmt.Sprintf("%s (%d dia(s))", x.Nome, b.Pendentes))
		}
		linhas = append(linhas, ponto.LinhaFechamento{PessoaID: x.ID, ResumoMes: b})
	}
	if len(pend) > 0 {
		return nil, errorsuc.NewValidationError("trate os dias pendentes antes de fechar: " + strings.Join(pend, ", "))
	}
	id, err := uc.Store.Fechar(ctx, mes, linhas, per.LidoEm, by)
	if err != nil {
		return nil, err
	}
	return uc.Store.Fechamento(ctx, id)
}

func (uc *PontoUseCase) Reabrir(ctx context.Context, id int64) error {
	by, err := uc.exige(ctx, acesso.Excluir)
	if err != nil {
		return err
	}
	return uc.Store.Reabrir(ctx, id, by)
}

func (uc *PontoUseCase) Fechamentos(ctx context.Context, ano int) ([]ponto.Fechamento, error) {
	if _, err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	return uc.Store.Fechamentos(ctx, ano)
}

func (uc *PontoUseCase) Fechamento(ctx context.Context, id int64) (*ponto.Fechamento, error) {
	if _, err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	return uc.Store.Fechamento(ctx, id)
}

// CSVParaContador: uma linha por pessoa, horas em decimal (1,50 = 1h30) e em h:mm.
func (uc *PontoUseCase) CSVParaContador(ctx context.Context, id int64) (string, []byte, error) {
	f, err := uc.Fechamento(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if f.Status != "FECHADO" {
		return "", nil, errorsuc.NewValidationError("o fechamento foi reaberto: feche o mês de novo para gerar o arquivo")
	}
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	dec := func(m int) string { return strings.Replace(fmt.Sprintf("%.2f", float64(m)/60), ".", ",", 1) } // só exibição
	hm := func(m int) string { return strings.TrimPrefix(ponto.Horas(m), "+") }
	_ = w.Write([]string{"Código", "Nome", "CPF", "Horas extras a pagar (vencidas)", "h:mm", "Horas a descontar (vencidas)", "h:mm", "Faltas (dias)", "Saldo anterior", "Créditos no mês", "Débitos no mês", "Saldo do banco"})
	for _, l := range f.Linhas {
		_ = w.Write([]string{fmt.Sprint(l.Codigo), l.Nome, l.CPF, dec(l.VencidoPagar), hm(l.VencidoPagar), dec(l.VencidoDesc), hm(l.VencidoDesc),
			fmt.Sprint(l.Faltas), ponto.Horas(l.SaldoAnterior), ponto.Horas(l.Creditos), ponto.Horas(-l.Debitos), ponto.Horas(l.SaldoFinal)})
	}
	w.Flush()
	return fmt.Sprintf("banco-de-horas-%s.csv", f.Mes.Format("2006-01")), buf.Bytes(), w.Error()
}

func (uc *PontoUseCase) LayoutContador(ctx context.Context) (*ponto.LayoutContador, error) {
	if _, err := uc.exige(ctx, acesso.Ler); err != nil {
		return nil, err
	}
	return uc.Store.LayoutContador(ctx)
}

func (uc *PontoUseCase) SalvarLayoutContador(ctx context.Context, l ponto.LayoutContador) (*ponto.LayoutContador, error) {
	by, err := uc.exige(ctx, acesso.IncluirAlterar)
	if err != nil {
		return nil, err
	}
	if err := l.Validar(); err != nil {
		return nil, errorsuc.NewValidationError(err.Error())
	}
	if err := uc.Store.SalvarLayoutContador(ctx, l, by); err != nil {
		return nil, err
	}
	return uc.Store.LayoutContador(ctx)
}

// VariaveisParaContador: o arquivo que o sistema de folha do contador importa
// (horas extras e descontos vencidos do banco, faltas), no layout da empresa.
func (uc *PontoUseCase) VariaveisParaContador(ctx context.Context, id int64) (string, []byte, error) {
	l, err := uc.LayoutContador(ctx)
	if err != nil {
		return "", nil, err
	}
	if !l.Configurado {
		return "", nil, errorsuc.NewValidationError("configure o layout do contador (códigos das verbas) em Jornadas e regras antes de gerar o arquivo")
	}
	f, err := uc.Fechamento(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if f.Status != "FECHADO" {
		return "", nil, errorsuc.NewValidationError("o fechamento foi reaberto: feche o mês de novo para gerar o arquivo")
	}
	b, _ := ponto.ArquivoDeVariaveis(*l, *f)
	return fmt.Sprintf("variaveis-folha-%s.txt", f.Mes.Format("2006-01")), b, nil
}
