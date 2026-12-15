package middleware

import "testing"

func TestTelaExigidaNoRH(t *testing.T) {
	casos := []struct {
		caminho string
		telas   []string
		falta   string
	}{
		{"/api/employee-rh/payroll/12", nil, ""},                          // sem telas escolhidas: vale o módulo
		{"/api/employee-rh/payroll/12", []string{"VCOM0100"}, ""},         // tela de outro módulo não limita o RH
		{"/api/employee-rh/payroll/12", []string{"VFUN0300"}, "VFUN0200"}, // quem lança o ponto não lê a folha
		{"/api/employee-rh/1002/personal", []string{"VFUN0300"}, "VFUN0100"},
		{"/api/employee-rh/ponto/month/1002", []string{"VFUN0300"}, ""},
		{"/api/employee-rh/health/labor-charges", []string{"VFUN0200"}, ""},
		{"/api/employee-rh/health/absences", []string{"VFUN0200"}, "VFUN0100"},
		{"/api/employee/1002", []string{"VFUN0300"}, ""}, // cadastro básico não é RH
	}
	for _, c := range casos {
		tela, falta := TelaExigida(c.caminho, c.telas)
		if (c.falta != "") != falta || (falta && tela != c.falta) {
			t.Errorf("%s %v: tela %q falta %v, esperava %q", c.caminho, c.telas, tela, falta, c.falta)
		}
	}
}
