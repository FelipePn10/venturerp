package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// Backup e restauração dos arquivos enviados (deploy/production/backup-arquivos.sh
// e restore-arquivos.sh), executados de verdade sobre pastas temporárias.
func TestBackupERestauracaoDosArquivos(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("scripts de produção são Linux")
	}
	for _, bin := range []string{"rsync", "sha256sum", "bash"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s é necessário", bin)
		}
	}
	dir := t.TempDir()
	raiz, backups := filepath.Join(dir, "arquivos"), filepath.Join(dir, "backups")
	env := append(os.Environ(), "ARQUIVOS_ROOT="+raiz, "BACKUP_DIR="+backups, "RETENTION_DAYS=30", "APPUSER_UID="+uidAtual())
	rodar := func(script string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command("bash", append([]string{filepath.Join("..", "deploy", "production", script)}, args...)...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	gravar := func(empresaDir string, conteudo string) string {
		t.Helper()
		soma := sha256.Sum256([]byte(conteudo))
		sha := hex.EncodeToString(soma[:])
		p := filepath.Join(raiz, empresaDir, "1", sha[:2], sha[2:4], sha)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(conteudo), 0o640); err != nil {
			t.Fatal(err)
		}
		return p
	}
	snap := func(empresa string) string {
		t.Helper()
		alvo, err := os.Readlink(filepath.Join(backups, "arquivos", empresa, "ultimo"))
		if err != nil {
			t.Fatalf("sem snapshot de %s: %v", empresa, err)
		}
		return filepath.Join(backups, "arquivos", empresa, alvo)
	}

	// Sem a raiz: não falha (envio de arquivos desligado na VPS).
	if out, err := rodar("backup-arquivos.sh"); err != nil || !strings.Contains(out, "motivo=sem_raiz") {
		t.Fatalf("sem raiz: %v %s", err, out)
	}

	desenho := gravar("principal", "%PDF-1.7 desenho")
	gravar("principal", "solid step")
	gravar("usimac", "outra empresa")
	gravar("training", "dado de exercício")
	envio := filepath.Join(raiz, "principal", ".envios", "x.part")
	_ = os.MkdirAll(filepath.Dir(envio), 0o750)
	_ = os.WriteFile(envio, []byte("parte em andamento"), 0o640)

	// 1. Primeiro snapshot: tudo novo e conferido; .envios fica de fora.
	out, err := rodar("backup-arquivos.sh")
	if err != nil || !strings.Contains(out, "empresa=principal") || !strings.Contains(out, "arquivos=2 novos=2") ||
		!strings.Contains(out, "empresa=usimac") || !strings.Contains(out, "empresas=2 falhas=0") {
		t.Fatalf("primeiro backup: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(backups, "arquivos", "training")); err == nil {
		t.Fatal("treinamento entrou no backup de produção")
	}
	primeiro := snap("principal")
	if _, err := os.Stat(filepath.Join(primeiro, ".envios")); err == nil {
		t.Fatal("upload em andamento entrou no backup")
	}

	// 2. Segundo snapshot: só o arquivo novo ocupa espaço; o resto é hard link.
	novo := gravar("principal", "instrucao rev 1")
	out, err = rodar("backup-arquivos.sh")
	if err != nil || !strings.Contains(out, "arquivos=3 novos=1") {
		t.Fatalf("segundo backup: %v\n%s", err, out)
	}
	segundo := snap("principal")
	if segundo == primeiro {
		// Mesmo segundo: o nome do snapshot repetiria. Não acontece com o timer
		// diário; aqui só garante que o teste não passe por engano.
		t.Fatal("o segundo snapshot não foi criado")
	}
	rel, _ := filepath.Rel(raiz, desenho)
	rel = strings.TrimPrefix(rel, "principal/")
	if inode(t, filepath.Join(primeiro, rel)) != inode(t, filepath.Join(segundo, rel)) {
		t.Fatal("arquivo sem mudança foi copiado de novo em vez de virar hard link")
	}

	// 3. Arquivo corrompido na origem: a empresa falha, o "ultimo" bom fica e a
	//    outra empresa não é afetada.
	ruim := gravar("principal", "conteudo original")
	if err := os.WriteFile(ruim, []byte("corrompido!"), 0o640); err != nil {
		t.Fatal(err)
	}
	out, err = rodar("backup-arquivos.sh")
	if err == nil || !strings.Contains(out, "etapa=verificacao") || !strings.Contains(out, "falhas=1") ||
		snap("principal") != segundo || !strings.Contains(out, "backup_arquivos_ok empresa=usimac") {
		t.Fatalf("corrompido: %v\n%s", err, out)
	}
	_ = os.Remove(ruim)

	// 4. Retenção pelo nome: snapshot antigo sai; o último nunca.
	antigo := filepath.Join(backups, "arquivos", "principal", "20200101T000000Z")
	if err := os.MkdirAll(antigo, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err = rodar("backup-arquivos.sh"); err != nil {
		t.Fatalf("retenção: %v\n%s", err, out)
	}
	if _, err := os.Stat(antigo); err == nil {
		t.Fatal("snapshot com mais de RETENTION_DAYS não saiu")
	}

	// 5. Restauração "repor": volta o apagado e conserta o corrompido (mesmo
	//    tamanho), sem apagar o que entrou depois do snapshot.
	if err := os.Remove(novo); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(desenho, []byte("%PDF-1.7 desenhX"), 0o640); err != nil { // mesmo tamanho
		t.Fatal(err)
	}
	depois := gravar("principal", "entrou depois do backup")
	out, err = rodar("restore-arquivos.sh", "principal")
	if err != nil || !strings.Contains(out, "nao_conferem=0") {
		t.Fatalf("restore: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(desenho); string(b) != "%PDF-1.7 desenho" {
		t.Fatalf("corrompido não foi reposto: %q", b)
	}
	if _, err := os.Stat(novo); err != nil {
		t.Fatal("apagado não voltou")
	}
	if _, err := os.Stat(depois); err != nil {
		t.Fatal("restore sem --espelhar apagou arquivo novo")
	}
	if _, err := os.Stat(envio); err != nil {
		t.Fatal("restore mexeu no upload em andamento")
	}

	// 6. --espelhar: a pasta fica igual ao snapshot.
	out, err = rodar("restore-arquivos.sh", "principal", "ultimo", "--espelhar")
	if err != nil {
		t.Fatalf("espelhar: %v\n%s", err, out)
	}
	if _, err := os.Stat(depois); err == nil {
		t.Fatal("--espelhar manteve arquivo que não está no snapshot")
	}

	// Nome de empresa inválido não vira caminho.
	if _, err := rodar("restore-arquivos.sh", "../etc"); err == nil {
		t.Fatal("empresa com caminho foi aceita")
	}
}

func inode(t *testing.T, p string) uint64 {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.Sys().(*syscall.Stat_t).Ino
}

func uidAtual() string {
	return strings.TrimSpace(func() string { b, _ := exec.Command("id", "-u").Output(); return string(b) }())
}

// backup-databases.sh chama o backup dos arquivos no fim: os desenhos entram
// no mesmo ciclo do banco, e a falta do script com arquivos a proteger é falha
// visível. O docker é falso (só responde o que o script usa).
func TestBackupDoBancoIncluiOsArquivos(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("scripts de produção são Linux")
	}
	for _, bin := range []string{"rsync", "sha256sum", "bash"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s é necessário", bin)
		}
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	docker := `#!/usr/bin/env bash
args="$*"
case "${args}" in
  *"psql"*) echo "venturerp" ;;
  *"pg_dump"*) printf 'PGDMP-falso' ;;
  *"pg_restore --list"*) cat >/dev/null ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(docker), 0o755); err != nil {
		t.Fatal(err)
	}
	raiz, backups := filepath.Join(dir, "arquivos"), filepath.Join(dir, "backups")
	soma := sha256.Sum256([]byte("desenho"))
	sha := hex.EncodeToString(soma[:])
	p := filepath.Join(raiz, "principal", "1", sha[:2], sha[2:4], sha)
	_ = os.MkdirAll(filepath.Dir(p), 0o750)
	_ = os.WriteFile(p, []byte("desenho"), 0o640)

	rodar := func(extra ...string) (string, error) {
		cmd := exec.Command("bash", filepath.Join("..", "deploy", "production", "backup-databases.sh"))
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DB_DIR="+dir, "POSTGRES_ADMIN_USER=x",
			"POSTGRES_ADMIN_PASSWORD=x", "BACKUP_DIR="+backups, "ARQUIVOS_ROOT="+raiz)
		cmd.Env = append(cmd.Env, extra...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := rodar()
	if err != nil || !strings.Contains(out, "backup_ok base=venturerp") || !strings.Contains(out, "backup_arquivos_ok empresa=principal") ||
		!strings.Contains(out, "backup_resumo bases=1 falhas=0") {
		t.Fatalf("banco + arquivos: %v\n%s", err, out)
	}
	out, err = rodar("BACKUP_ARQUIVOS=" + filepath.Join(dir, "nao-instalado.sh"))
	if err == nil || !strings.Contains(out, "motivo=script_ausente") || !strings.Contains(out, "falhas=1") {
		t.Fatalf("script ausente com arquivos a proteger deveria falhar: %v\n%s", err, out)
	}
	// VPS sem envio de arquivos (sem a raiz): o backup do banco segue verde.
	out, err = rodar("BACKUP_ARQUIVOS="+filepath.Join(dir, "nao-instalado.sh"), "ARQUIVOS_ROOT="+filepath.Join(dir, "nao-existe"))
	if err != nil || !strings.Contains(out, "falhas=0") {
		t.Fatalf("sem arquivos: %v\n%s", err, out)
	}
}
