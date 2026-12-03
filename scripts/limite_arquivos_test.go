package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// limite-arquivos.sh: só a VentureERP altera o limite de arquivos da empresa.
func rodarLimite(t *testing.T, docker string, args ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(docker), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", append([]string{filepath.Join("..", "deploy", "production", "limite-arquivos.sh")}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DB_DIR="+dir, "POSTGRES_ADMIN_USER=x", "POSTGRES_ADMIN_PASSWORD=x")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestLimiteArquivosRecusaEntradaInvalidaSemTocarNoBanco(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("scripts de produção são Linux")
	}
	semDocker := "#!/usr/bin/env bash\necho 'o banco não podia ser acessado' >&2\nexit 99\n"
	for _, c := range []struct {
		args []string
		quer string
	}{
		{[]string{"venturerp", "1", "50M", "10M", "--responsavel", "Felipe"}, "entre 100M e 10T"},
		{[]string{"venturerp", "1", "20G", "5G", "--responsavel", "Felipe"}, "entre 1M e 4G"},
		{[]string{"venturerp", "1", "200M", "300M", "--responsavel", "Felipe"}, "não pode passar da cota"},
		{[]string{"venturerp", "1", "20GB", "500M", "--responsavel", "Felipe"}, "tamanho inválido"},
		{[]string{"venturerp", "1", "20G", "500M"}, "--responsavel"},
		{[]string{"venturerp; DROP", "1", "--ver"}, "nome de base inválido"},
		{[]string{"venturerp", "1 OR 1=1", "--ver"}, "empresa inválida"},
	} {
		out, err := rodarLimite(t, semDocker, c.args...)
		if err == nil || !strings.Contains(out, c.quer) || strings.Contains(out, "não podia") {
			t.Errorf("%v: queria erro %q sem acessar o banco, veio %v: %s", c.args, c.quer, err, out)
		}
	}
}

// Contra o banco de teste de verdade: o docker falso troca "docker exec ...
// psql" pelo psql do contêiner de teste (TEST_PG_CONTAINER), com as
// credenciais dele. Sem contêiner de teste, pula.
func TestLimiteArquivosGravaNoBanco(t *testing.T) {
	conteiner, base := os.Getenv("TEST_PG_CONTAINER"), os.Getenv("TEST_PG_DB")
	if runtime.GOOS != "linux" || conteiner == "" || base == "" {
		t.Skip("TEST_PG_CONTAINER e TEST_PG_DB não definidos")
	}
	usuario := os.Getenv("TEST_PG_USER")
	docker := `#!/usr/bin/env bash
# docker exec -i -e PGPASSWORD=x <conteiner> psql ... -U x -d <base> resto
args=("$@"); out=(); pular=0
for ((i=0; i<${#args[@]}; i++)); do
  a="${args[$i]}"
  case "$a" in
    exec|-i) ;;
    -e) i=$((i+1)) ;;
    venturerp-postgres) ;;
    -U) i=$((i+1)) ;;
    *) out+=("$a") ;;
  esac
done
exec /usr/bin/docker exec -i ` + conteiner + ` "${out[0]}" -U ` + usuario + ` "${out[@]:1}"
`
	empresa := os.Getenv("TEST_PG_ENTERPRISE")
	if empresa == "" {
		empresa = "1"
	}
	t.Cleanup(func() { _, _ = rodarLimite(t, docker, base, empresa, "--padrao", "--responsavel", "teste") })

	out, err := rodarLimite(t, docker, base, empresa, "20G", "1G", "--responsavel", "Felipe (VentureERP)", "--motivo", "plano ampliado; it's ok")
	if err != nil || !strings.Contains(out, "cota_bytes=21474836480 tamanho_maximo=1073741824 alterado_por=Felipe_(VentureERP)") {
		t.Fatalf("definir: %v\n%s", err, out)
	}
	if out, err = rodarLimite(t, docker, base, empresa, "--ver"); err != nil || !strings.Contains(out, "cota_bytes=21474836480") {
		t.Fatalf("ver: %v\n%s", err, out)
	}
	if out, err = rodarLimite(t, docker, base, "999999999", "--ver"); err == nil || !strings.Contains(out, "não existe") {
		t.Fatalf("empresa inexistente: %v\n%s", err, out)
	}
	if out, err = rodarLimite(t, docker, base, empresa, "--padrao", "--responsavel", "Felipe (VentureERP)"); err != nil ||
		!strings.Contains(out, "cota_bytes=2147483648 tamanho_maximo=524288000 alterado_por=padrão") {
		t.Fatalf("padrão: %v\n%s", err, out)
	}
}
