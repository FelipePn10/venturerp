package reforma

import "time"

// Recolhivel diz se IBS e CBS de um documento com essa data entram na apuração
// e na contabilização como tributo a recolher (ou crédito a recuperar): só com
// a cobrança iniciada (InicioCobranca). Antes, como no ano de teste de 2026, o
// destaque na NF-e é obrigatório mas não há recolhimento — lançar a pagar
// criaria um imposto que não existe.
func Recolhivel(data time.Time) bool { return CobrancaIniciada(data) }

// RecolhivelNaCompetencia é Recolhivel para a competência "MM/AAAA" da
// apuração. Competência mal formada não é recolhível.
func RecolhivelNaCompetencia(competencia string) bool {
	t, err := time.Parse("01/2006", competencia)
	return err == nil && Recolhivel(t)
}

// VencimentoIBSCBS: o saldo da apuração vence no último dia útil do mês
// seguinte ao da competência "MM/AAAA" (Decreto 12.955/2026 — regulamento da
// CBS). Em 2027 (janeiro a outubro) o Ato Conjunto RFB/CGIBS nº 15/2026 manda
// pagar nessa data o valor estimado e o saldo definitivo depois; o título do
// ERP fica na primeira data, a mais cedo.
//
// shortcut: dia útil = segunda a sexta; feriado nacional ou municipal no último
// dia não é considerado — trocar pelo calendário da empresa se um dia cair nele.
func VencimentoIBSCBS(competencia string) (time.Time, bool) {
	t, err := time.Parse("01/2006", competencia)
	if err != nil {
		return time.Time{}, false
	}
	d := t.AddDate(0, 2, -1) // último dia do mês seguinte
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d, true
}
