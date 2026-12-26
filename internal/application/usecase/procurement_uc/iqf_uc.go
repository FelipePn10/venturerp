package procurement_uc

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/iqf"
)

// IQFUseCase: a avaliação de cada recebimento e o IQF do fornecedor
// (VAVF0300, VSUP0130, VSUP0500).
type IQFUseCase struct {
	Repo iqf.Repositorio
	Auth ports.AuthService
	// Agora: relógio (testes). Nil = time.Now.
	Agora func() time.Time
}

var fusoBR = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*60*60)
}()

// hoje: a data de hoje no fuso de Brasília (a data de entrada da nota é de parede).
func (uc *IQFUseCase) hoje() time.Time {
	agora := time.Now()
	if uc.Agora != nil {
		agora = uc.Agora()
	}
	y, m, d := agora.In(fusoBR).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// periodo: as datas informadas, ou a janela da empresa (últimos N meses,
// do primeiro dia do mês até hoje).
func (uc *IQFUseCase) periodo(de, ate string, c iqf.Criterios) (time.Time, time.Time, error) {
	fim := uc.hoje()
	if strings.TrimSpace(ate) != "" {
		t, err := time.Parse("2006-01-02", ate)
		if err != nil {
			return time.Time{}, time.Time{}, errorsuc.NewValidationError("data final inválida")
		}
		fim = t
	}
	inicio := time.Date(fim.Year(), fim.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -(c.JanelaMeses - 1), 0)
	if strings.TrimSpace(de) != "" {
		t, err := time.Parse("2006-01-02", de)
		if err != nil {
			return time.Time{}, time.Time{}, errorsuc.NewValidationError("data inicial inválida")
		}
		inicio = t
	}
	if fim.Before(inicio) {
		return time.Time{}, time.Time{}, errorsuc.NewValidationError("o fim do período deve ser igual ou posterior ao início")
	}
	return inicio, fim, nil
}

func (uc *IQFUseCase) Criterios(ctx context.Context) (*response.IQFCriterios, error) {
	if !uc.Auth.CanGetPurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	c, err := uc.Repo.Criterios(ctx)
	if err != nil {
		return nil, err
	}
	out := criteriosResponse(c)
	return &out, nil
}

func (uc *IQFUseCase) SalvarCriterios(ctx context.Context, dto request.IQFCriteriosDTO) (*response.IQFCriterios, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	d := func(v float64) decimal.Decimal { return decimal.NewFromFloat(v).Round(2) }
	c := iqf.Criterios{
		PesoPrazo: d(dto.PesoPrazo), PesoQuantidade: d(dto.PesoQuantidade), PesoQualidade: d(dto.PesoQualidade),
		PesoPreco: d(dto.PesoPreco), PesoDocumentacao: d(dto.PesoDocumentacao),
		PesoComercial: d(dto.PesoComercial), PesoAtendimento: d(dto.PesoAtendimento),
		ToleranciaDias: dto.ToleranciaDias, PontosPorDia: d(dto.PontosPorDia), PontosPorPctPreco: d(dto.PontosPorPctPreco),
		PenalidadeRNC: d(dto.PenalidadeRNC), FaixaA: d(dto.FaixaA), FaixaB: d(dto.FaixaB), FaixaC: d(dto.FaixaC),
		JanelaMeses: dto.JanelaMeses, MinimoRecebimentos: dto.MinimoRecebimentos,
		PonderarPorValor: dto.PonderarPorValor, DecaimentoMensal: d(dto.DecaimentoMensal),
		EfeitoAvisoB: dto.EfeitoAvisoB, EfeitoAutorizacaoC: dto.EfeitoAutorizacaoC, EfeitoBloqueioD: dto.EfeitoBloqueioD,
	}
	if err := c.Validar(); err != nil {
		return nil, errorsuc.NewValidationError(err.Error())
	}
	if err := uc.Repo.SalvarCriterios(ctx, c, ator); err != nil {
		return nil, err
	}
	out := criteriosResponse(c)
	return &out, nil
}

// avaliar lê e avalia os recebimentos dos fornecedores no período.
func (uc *IQFUseCase) avaliar(ctx context.Context, fornecedores []int64, de, ate time.Time, c iqf.Criterios) (map[int64][]iqf.Avaliacao, map[int64]map[string]int, error) {
	fatos, err := uc.Repo.Recebimentos(ctx, fornecedores, de, ate)
	if err != nil {
		return nil, nil, err
	}
	rnc, err := uc.Repo.RNCPorMes(ctx, fornecedores, de, ate)
	if err != nil {
		return nil, nil, err
	}
	avs := map[int64][]iqf.Avaliacao{}
	for _, f := range fatos {
		avs[f.SupplierCode] = append(avs[f.SupplierCode], iqf.Avaliar(f, c))
	}
	return avs, rnc, nil
}

func somaRNC(porMes map[string]int) int {
	n := 0
	for _, v := range porMes {
		n += v
	}
	return n
}

// Fornecedor é a ficha do IQF: resumo, cada recebimento avaliado e o IQF mês
// a mês do período.
func (uc *IQFUseCase) Fornecedor(ctx context.Context, supplierCode int64, de, ate string) (*response.IQFFornecedor, error) {
	if !uc.Auth.CanGetPurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if supplierCode <= 0 {
		return nil, errorsuc.NewValidationError("informe o fornecedor")
	}
	c, err := uc.Repo.Criterios(ctx)
	if err != nil {
		return nil, err
	}
	inicio, fim, err := uc.periodo(de, ate, c)
	if err != nil {
		return nil, err
	}
	avs, rnc, err := uc.avaliar(ctx, []int64{supplierCode}, inicio, fim, c)
	if err != nil {
		return nil, err
	}
	nome, err := uc.Repo.NomeDoFornecedor(ctx, supplierCode)
	if err != nil {
		return nil, err
	}
	lista := avs[supplierCode]
	out := &response.IQFFornecedor{
		SupplierCode: supplierCode, SupplierName: nome, De: inicio.Format("2006-01-02"), Ate: fim.Format("2006-01-02"),
		Resumo:       resumoResponse(iqf.Consolidar(lista, somaRNC(rnc[supplierCode]), nil, nil, c)),
		Criterios:    criteriosResponse(c),
		Recebimentos: make([]response.IQFRecebimento, 0, len(lista)),
	}
	for i := len(lista) - 1; i >= 0; i-- { // mais recente primeiro
		out.Recebimentos = append(out.Recebimentos, recebimentoResponse(lista[i]))
	}
	meses := mesesEntre(inicio, fim)
	for _, m := range iqf.SerieMensal(lista, rnc[supplierCode], c, fim, meses) {
		out.Meses = append(out.Meses, response.IQFMes{Mes: m.Mes, IQFResumo: resumoResponse(m.Resumo)})
	}
	return out, nil
}

// mesesEntre: quantos meses de calendário o período toca (máximo 36).
func mesesEntre(de, ate time.Time) int {
	n := (ate.Year()-de.Year())*12 + int(ate.Month()-de.Month()) + 1
	if n < 1 {
		n = 1
	}
	if n > 36 {
		n = 36
	}
	return n
}

// Resumos: o IQF de vários fornecedores na janela da empresa (listas).
func (uc *IQFUseCase) Resumos(ctx context.Context, fornecedores []int64) ([]response.IQFDoFornecedor, error) {
	if !uc.Auth.CanGetPurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if len(fornecedores) > 500 {
		return nil, errorsuc.NewValidationError("informe no máximo 500 fornecedores")
	}
	c, err := uc.Repo.Criterios(ctx)
	if err != nil {
		return nil, err
	}
	inicio, fim, err := uc.periodo("", "", c)
	if err != nil {
		return nil, err
	}
	avs, rnc, err := uc.avaliar(ctx, fornecedores, inicio, fim, c)
	if err != nil {
		return nil, err
	}
	out := make([]response.IQFDoFornecedor, 0, len(fornecedores))
	vistos := map[int64]bool{}
	for _, code := range fornecedores {
		if vistos[code] {
			continue
		}
		vistos[code] = true
		out = append(out, response.IQFDoFornecedor{SupplierCode: code,
			IQFResumo: resumoResponse(iqf.Consolidar(avs[code], somaRNC(rnc[code]), nil, nil, c))})
	}
	return out, nil
}

// Periodo calcula o IQF de um fornecedor num período, com comercial e
// atendimento quando informados (scorecard e homologação da VAVF0300).
func (uc *IQFUseCase) Periodo(ctx context.Context, supplierCode int64, de, ate time.Time, comercial, atendimento *decimal.Decimal) (iqf.Resumo, iqf.Criterios, []iqf.Avaliacao, error) {
	c, err := uc.Repo.Criterios(ctx)
	if err != nil {
		return iqf.Resumo{}, c, nil, err
	}
	avs, rnc, err := uc.avaliar(ctx, []int64{supplierCode}, de, ate, c)
	if err != nil {
		return iqf.Resumo{}, c, nil, err
	}
	return iqf.Consolidar(avs[supplierCode], somaRNC(rnc[supplierCode]), comercial, atendimento, c), c, avs[supplierCode], nil
}

func (uc *IQFUseCase) Corrigir(ctx context.Context, dto request.IQFCorrecaoDTO) error {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return errorsuc.ErrUnauthorized
	}
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return errorsuc.ErrUnauthorized
	}
	crit := iqf.Criterio(strings.ToUpper(strings.TrimSpace(dto.Criterio)))
	if !iqf.CriterioValido(crit) {
		return errorsuc.NewValidationError("critério inválido: PRAZO, QUANTIDADE, QUALIDADE, PRECO ou DOCUMENTACAO")
	}
	if dto.Nota < 0 || dto.Nota > 100 {
		return errorsuc.NewValidationError("a nota vai de 0 a 100")
	}
	motivo := strings.TrimSpace(dto.Motivo)
	if motivo == "" {
		return errorsuc.NewValidationError("informe o motivo da correção (fica no registro da avaliação)")
	}
	chave := strings.TrimSpace(dto.Recebimento)
	if chave == "" && dto.FiscalEntryID > 0 {
		chave = fmt.Sprintf("NF:%d", dto.FiscalEntryID)
	}
	if chave == "" {
		return errorsuc.NewValidationError("informe o recebimento corrigido")
	}
	err = uc.Repo.Corrigir(ctx, chave, crit, decimal.NewFromFloat(dto.Nota).Round(2), motivo, ator)
	if errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
		return errorsuc.NewNotFoundError(err.Error())
	}
	return err
}

// RemoverCorrecao: recebimento é a chave do evento (só o número vale como nota).
func (uc *IQFUseCase) RemoverCorrecao(ctx context.Context, recebimento, criterio string) error {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return errorsuc.ErrUnauthorized
	}
	crit := iqf.Criterio(strings.ToUpper(strings.TrimSpace(criterio)))
	if !iqf.CriterioValido(crit) {
		return errorsuc.NewValidationError(fmt.Sprintf("critério inválido: %q", criterio))
	}
	recebimento = strings.TrimSpace(recebimento)
	if _, err := strconv.ParseInt(recebimento, 10, 64); err == nil {
		recebimento = "NF:" + recebimento
	}
	if recebimento == "" {
		return errorsuc.NewValidationError("informe o recebimento")
	}
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return errorsuc.ErrUnauthorized
	}
	return uc.Repo.RemoverCorrecao(ctx, recebimento, crit, ator)
}

// ---- conversão ----

func f64(d *decimal.Decimal) *float64 {
	if d == nil {
		return nil
	}
	v := d.InexactFloat64()
	return &v
}

func criteriosResponse(c iqf.Criterios) response.IQFCriterios {
	return response.IQFCriterios{
		PesoPrazo: c.PesoPrazo.InexactFloat64(), PesoQuantidade: c.PesoQuantidade.InexactFloat64(),
		PesoQualidade: c.PesoQualidade.InexactFloat64(), PesoPreco: c.PesoPreco.InexactFloat64(),
		PesoDocumentacao: c.PesoDocumentacao.InexactFloat64(),
		PesoComercial:    c.PesoComercial.InexactFloat64(), PesoAtendimento: c.PesoAtendimento.InexactFloat64(),
		ToleranciaDias: c.ToleranciaDias, PontosPorDia: c.PontosPorDia.InexactFloat64(),
		PontosPorPctPreco: c.PontosPorPctPreco.InexactFloat64(), PenalidadeRNC: c.PenalidadeRNC.InexactFloat64(),
		FaixaA: c.FaixaA.InexactFloat64(), FaixaB: c.FaixaB.InexactFloat64(), FaixaC: c.FaixaC.InexactFloat64(),
		JanelaMeses: c.JanelaMeses, MinimoRecebimentos: c.MinimoRecebimentos,
		PonderarPorValor: c.PonderarPorValor, DecaimentoMensal: c.DecaimentoMensal.InexactFloat64(),
		EfeitoAvisoB: c.EfeitoAvisoB, EfeitoAutorizacaoC: c.EfeitoAutorizacaoC, EfeitoBloqueioD: c.EfeitoBloqueioD,
	}
}

func resumoResponse(r iqf.Resumo) response.IQFResumo {
	return response.IQFResumo{
		Recebimentos: r.Recebimentos, Divergencias: r.Divergencias, Prazo: f64(r.Prazo), Quantidade: f64(r.Quantidade),
		Qualidade: f64(r.Qualidade), Preco: f64(r.Preco), Documentacao: f64(r.Documentacao),
		Comercial: f64(r.Comercial), Atendimento: f64(r.Atendimento),
		RNC: r.RNC, IQF: f64(r.IQF), Classe: r.Classe, Situacao: r.Situacao, EmAvaliacao: r.EmAvaliacao,
	}
}

func notaResponse(n iqf.Nota) response.IQFNota {
	return response.IQFNota{Valor: f64(n.Valor), Motivo: n.Motivo, Corrigida: n.Corrigida}
}

func recebimentoResponse(a iqf.Avaliacao) response.IQFRecebimento {
	tipo := a.Tipo
	if tipo == "" {
		tipo = iqf.TipoNota
	}
	r := response.IQFRecebimento{
		Recebimento: a.Chave, Tipo: string(tipo), Documento: a.Documento, PedidoCode: a.PedidoCode,
		FiscalEntryID: a.FiscalEntryID, NumeroNF: a.NumeroNF, Serie: a.Serie, DataEntrada: a.DataEntrada.Format("2006-01-02"),
		DiasAtraso: a.DiasAtraso, Valor: a.Valor.InexactFloat64(),
		Prazo: notaResponse(a.Prazo), Quantidade: notaResponse(a.Quantidade), Qualidade: notaResponse(a.Qualidade),
		Preco: notaResponse(a.Preco), Documentacao: notaResponse(a.Documentacao), Atendimento: notaResponse(a.Atendimento),
		Nota: f64(a.Final),
	}
	if a.Checklist != nil {
		r.Checklist = &response.IQFChecklist{Embalagem: a.Checklist.Embalagem, Identificacao: a.Checklist.Identificacao,
			Agendamento: a.Checklist.Agendamento, Observacao: a.Checklist.Observacao}
	}
	if a.Prometida != nil {
		p := a.Prometida.Format("2006-01-02")
		r.Prometida = &p
	}
	return r
}

// ResponderChecklist grava o checklist de atendimento de um recebimento (nota
// ou recebimento pelo pedido).
func (uc *IQFUseCase) ResponderChecklist(ctx context.Context, dto request.IQFChecklistDTO) error {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return errorsuc.ErrUnauthorized
	}
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return errorsuc.ErrUnauthorized
	}
	chave := strings.TrimSpace(dto.Recebimento)
	if chave == "" {
		return errorsuc.NewValidationError("informe o recebimento")
	}
	if strings.HasPrefix(chave, "DV:") {
		return errorsuc.NewValidationError("o checklist de atendimento é da nota ou do recebimento pelo pedido, não da divergência")
	}
	obs := strings.TrimSpace(dto.Observacao)
	if len(obs) > 500 {
		return errorsuc.NewValidationError("a observação do checklist vai até 500 caracteres")
	}
	err = uc.Repo.SalvarChecklist(ctx, chave, iqf.Checklist{Embalagem: dto.Embalagem, Identificacao: dto.Identificacao,
		Agendamento: dto.Agendamento, Observacao: obs}, ator)
	if errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
		return errorsuc.NewNotFoundError(err.Error())
	}
	return err
}

// Ranking é o painel da VAVF0300: os fornecedores com recebimento no período,
// do maior IQF para o menor (em avaliação e sem IQF por último), com a
// tendência (IQF dos últimos 3 meses menos o do período).
func (uc *IQFUseCase) Ranking(ctx context.Context, de, ate, classe string) (*response.IQFRanking, error) {
	if !uc.Auth.CanGetPurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	c, err := uc.Repo.Criterios(ctx)
	if err != nil {
		return nil, err
	}
	inicio, fim, err := uc.periodo(de, ate, c)
	if err != nil {
		return nil, err
	}
	fornecedores, err := uc.Repo.FornecedoresAvaliados(ctx, inicio, fim)
	if err != nil {
		return nil, err
	}
	out := &response.IQFRanking{De: inicio.Format("2006-01-02"), Ate: fim.Format("2006-01-02"),
		PorClasse: map[string]int{}, Linhas: []response.IQFRankingLinha{}, Criterios: criteriosResponse(c)}
	if len(fornecedores) == 0 {
		return out, nil
	}
	codes := make([]int64, len(fornecedores))
	for i, f := range fornecedores {
		codes[i] = f.Code
	}
	avs, rnc, err := uc.avaliar(ctx, codes, inicio, fim, c)
	if err != nil {
		return nil, err
	}
	recente := time.Date(fim.Year(), fim.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2, 0)
	if recente.Before(inicio) {
		recente = inicio
	}
	filtro := strings.ToUpper(strings.TrimSpace(classe))
	semRecorte := c
	semRecorte.MinimoRecebimentos = 0
	for _, f := range fornecedores {
		r := iqf.Consolidar(avs[f.Code], somaRNC(rnc[f.Code]), nil, nil, c)
		chave := r.Classe
		if chave == "" {
			chave = "EM_AVALIACAO"
		}
		out.PorClasse[chave]++
		if filtro != "" && filtro != chave {
			continue
		}
		linha := response.IQFRankingLinha{SupplierCode: f.Code, SupplierName: f.Nome, IQFResumo: resumoResponse(r)}
		var ultimos []iqf.Avaliacao
		for _, a := range avs[f.Code] {
			if !a.DataEntrada.Before(recente) {
				ultimos = append(ultimos, a)
			}
		}
		if rr := iqf.Consolidar(ultimos, 0, nil, nil, semRecorte); rr.IQF != nil && r.IQF != nil && len(ultimos) < len(avs[f.Code]) {
			t, _ := rr.IQF.Sub(*r.IQF).Round(2).Float64()
			linha.Tendencia = &t
		}
		out.Linhas = append(out.Linhas, linha)
	}
	sort.SliceStable(out.Linhas, func(i, j int) bool {
		a, b := out.Linhas[i], out.Linhas[j]
		if (a.Classe == "") != (b.Classe == "") {
			return a.Classe != ""
		}
		if (a.IQF == nil) != (b.IQF == nil) {
			return a.IQF != nil
		}
		if a.IQF != nil && *a.IQF != *b.IQF {
			return *a.IQF > *b.IQF
		}
		return a.SupplierCode < b.SupplierCode
	})
	for i := range out.Linhas {
		out.Linhas[i].Posicao = i + 1
	}
	return out, nil
}

// ClasseDoFornecedor: o IQF da janela da empresa e o efeito da classe nas
// compras (pedido, cotação, geração por requisição/sugestão). Sem
// recebimento ou em avaliação, não há efeito.
func (uc *IQFUseCase) ClasseDoFornecedor(ctx context.Context, supplierCode int64) (iqf.Resumo, iqf.Efeito, error) {
	c, err := uc.Repo.Criterios(ctx)
	if err != nil {
		return iqf.Resumo{}, iqf.Efeito{}, err
	}
	inicio, fim, err := uc.periodo("", "", c)
	if err != nil {
		return iqf.Resumo{}, iqf.Efeito{}, err
	}
	avs, rnc, err := uc.avaliar(ctx, []int64{supplierCode}, inicio, fim, c)
	if err != nil {
		return iqf.Resumo{}, iqf.Efeito{}, err
	}
	r := iqf.Consolidar(avs[supplierCode], somaRNC(rnc[supplierCode]), nil, nil, c)
	efeito := c.Efeito(r.Classe)
	if efeito.BloqueiaPedido {
		// Homologação decidida à mão, com justificativa e válida, libera a
		// compra — que continua pedindo a autorização da alçada.
		liberado, err := uc.Repo.LiberadoPorHomologacao(ctx, supplierCode, uc.hoje())
		if err != nil {
			return r, efeito, err
		}
		if liberado {
			efeito = iqf.Efeito{ExigeAutorizacao: true}
		}
	}
	return r, efeito, nil
}

// EfeitoIQF implementa ports.ClasseIQFProvider (cadastro do fornecedor →
// pedido, cotação, requisição, sugestão).
func (uc *IQFUseCase) EfeitoIQF(ctx context.Context, supplierCode int64) (ports.EfeitoIQF, error) {
	r, e, err := uc.ClasseDoFornecedor(ctx, supplierCode)
	if err != nil {
		return ports.EfeitoIQF{}, err
	}
	return ports.EfeitoIQF{Classe: r.Classe, IQF: f64(r.IQF), Aviso: e.Aviso, ExigeAutorizacao: e.ExigeAutorizacao, BloqueiaPedido: e.BloqueiaPedido}, nil
}

// DetalheDoRecebimento abre um recebimento avaliado (chave NF:, PC: ou DV:; só
// o número vale como nota): o que chegou, a nota e o motivo de cada critério
// (o mesmo cálculo da ficha), a inspeção, a divergência e a trilha.
func (uc *IQFUseCase) DetalheDoRecebimento(ctx context.Context, chave string) (*response.IQFDetalheRecebimento, error) {
	if !uc.Auth.CanGetPurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	chave = strings.TrimSpace(chave)
	if _, err := strconv.ParseInt(chave, 10, 64); err == nil {
		chave = "NF:" + chave
	}
	d, err := uc.Repo.Detalhe(ctx, chave)
	if errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
		return nil, errorsuc.NewNotFoundError(err.Error())
	}
	if err != nil {
		return nil, err
	}
	c, err := uc.Repo.Criterios(ctx)
	if err != nil {
		return nil, err
	}
	fatos, err := uc.Repo.Recebimentos(ctx, []int64{d.SupplierCode}, d.Data, d.Data)
	if err != nil {
		return nil, err
	}
	out := &response.IQFDetalheRecebimento{
		SupplierCode: d.SupplierCode, PedidoNumero: d.PedidoNumero, Modelo: d.Modelo, ChaveAcesso: d.ChaveAcesso,
		TemXML: d.TemXML, Lancamento: registroResponse(d.Lancamento),
		Itens: []response.IQFItemRecebido{}, Inspecoes: []response.IQFInspecao{}, Trilha: []response.IQFEventoDaTrilha{},
	}
	achou := false
	for _, f := range fatos {
		if f.Chave == d.Chave {
			out.Avaliacao = recebimentoResponse(iqf.Avaliar(f, c))
			achou = true
			break
		}
	}
	if !achou {
		return nil, errorsuc.NewNotFoundError(iqf.ErrRecebimentoNaoEncontrado.Error())
	}
	if out.SupplierName, err = uc.Repo.NomeDoFornecedor(ctx, d.SupplierCode); err != nil {
		return nil, err
	}
	if d.Emissao != nil {
		e := d.Emissao.Format("2006-01-02")
		out.Emissao = &e
	}
	if d.Aprovacao != nil {
		a := registroResponse(*d.Aprovacao)
		out.Aprovacao = &a
	}
	for _, it := range d.Itens {
		r := response.IQFItemRecebido{
			ItemCode: it.ItemCode, Descricao: it.Descricao, Mascara: it.Mascara, Quantidade: it.Quantidade,
			Unidade: it.Unidade, PrecoNota: it.PrecoNota, RecebidoAntes: it.RecebidoAntes, PedidoLinha: it.PedidoLinha, LinhaPresumida: it.LinhaPresumida,
			QtdPedida: it.QtdPedida, UnidadePedido: it.UnidadePedido, PrecoPedido: it.PrecoPedido,
			ToleranciaPct: it.ToleranciaPct, Lote: it.Lote, Certificado: it.Certificado,
			ExigeCertificado: it.ExigeCertificado, Almoxarifado: it.Almoxarifado,
		}
		if it.Prometida != nil {
			p := it.Prometida.Format("2006-01-02")
			r.Prometida = &p
		}
		out.Itens = append(out.Itens, r)
	}
	for _, in := range d.Inspecoes {
		r := response.IQFInspecao{
			Numero: in.Numero, Situacao: in.Situacao, ItemCode: in.ItemCode, Lote: in.Lote, Quantidade: in.Quantidade,
			Inspetor: in.Inspetor, Decisao: in.Decisao, Aceita: in.Aceita, Retrabalho: in.Retrabalho,
			Rejeitada: in.Rejeitada, Sucata: in.Sucata, Amostragem: in.Amostragem, AfetaIQF: in.AfetaIQF, Motivo: in.Motivo,
		}
		if in.DecididaPor != nil {
			x := registroResponse(*in.DecididaPor)
			r.DecididaPor = &x
		}
		out.Inspecoes = append(out.Inspecoes, r)
	}
	if dv := d.Divergencia; dv != nil {
		out.Divergencia = &response.IQFDivergenciaDaDoca{
			Aviso: dv.Aviso, Tipo: dv.Tipo, ItemCode: dv.ItemCode, Descricao: dv.Descricao, Esperada: dv.Esperada,
			Real: dv.Real, PrecoEsperado: dv.PrecoEsperado, PrecoReal: dv.PrecoReal, Resolucao: dv.Resolucao,
			ResolvidaEm: dv.ResolvidaEm, Observacao: dv.Observacao,
		}
	}
	for _, e := range d.Trilha {
		out.Trilha = append(out.Trilha, response.IQFEventoDaTrilha{
			Acao: e.Acao, Criterio: e.Criterio, Nota: e.Nota, Motivo: e.Motivo, Embalagem: e.Embalagem,
			Identificacao: e.Identificacao, Agendamento: e.Agendamento, IQFRegistro: registroResponse(e.Registro),
		})
	}
	return out, nil
}

func registroResponse(r iqf.Registro) response.IQFRegistro {
	return response.IQFRegistro{Usuario: r.Usuario, Em: r.Em}
}
