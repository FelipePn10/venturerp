package armazenamento

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// leitorQueCai entrega n bytes e falha, como a conexão que cai no meio da parte.
type leitorQueCai struct {
	r io.Reader
	n int
}

func (l *leitorQueCai) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, errors.New("conexão caiu")
	}
	if len(p) > l.n {
		p = p[:l.n]
	}
	n, err := l.r.Read(p)
	l.n -= n
	return n, err
}

func TestDiscoEnvioRetomadoDeduplicadoERemovido(t *testing.T) {
	ctx := context.Background()
	d, err := NovoDisco(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	conteudo := bytes.Repeat([]byte("ISO-10303-21;peça "), 1000)
	soma := sha256.Sum256(conteudo)
	esperado := hex.EncodeToString(soma[:])
	envio := uuid.New()

	// Parte 1 inteira; parte 2 cai no meio (bytes a mais ficam no disco) e é
	// reenviada do mesmo início: o resultado não tem lixo nem buraco.
	metade := int64(len(conteudo) / 2)
	if n, err := d.GravarParte(ctx, envio, 0, bytes.NewReader(conteudo[:metade]), metade); err != nil || n != metade {
		t.Fatalf("parte 1: %d %v", n, err)
	}
	resto := conteudo[metade:]
	if _, err := d.GravarParte(ctx, envio, metade, &leitorQueCai{r: bytes.NewReader(resto), n: 100}, int64(len(resto))); err == nil {
		t.Fatal("a parte que caiu deveria falhar")
	}
	if n, err := d.GravarParte(ctx, envio, metade, bytes.NewReader(resto), int64(len(resto))); err != nil || n != int64(len(resto)) {
		t.Fatalf("parte 2 reenviada: %d %v", n, err)
	}
	// Parte maior que o declarado é recusada sem sujar o envio.
	if _, err := d.GravarParte(ctx, envio, int64(len(conteudo)), strings.NewReader("abc"), 2); err == nil {
		t.Fatal("parte maior que o máximo passou")
	}
	cab, err := d.Cabecalho(ctx, envio, 12)
	if err != nil || string(cab) != "ISO-10303-21" {
		t.Fatalf("cabeçalho: %q %v", cab, err)
	}
	sha, n, err := d.Calcular(ctx, envio)
	if err != nil || sha != esperado || n != int64(len(conteudo)) {
		t.Fatalf("calcular: %s %d %v", sha, n, err)
	}
	if err := d.Mover(ctx, envio, 7, sha); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(d.raiz, "7", sha[:2], sha[2:4], sha)
	if _, err := os.Stat(final); err != nil {
		t.Fatalf("conteúdo não foi para %s: %v", final, err)
	}
	if _, err := os.Stat(d.caminhoEnvio(envio)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("o envio ficou na pasta temporária")
	}

	// Mesmo conteúdo de novo na mesma empresa: deduplicado (o envio some, o
	// conteúdo continua um só).
	outro := uuid.New()
	if _, err := d.GravarParte(ctx, outro, 0, bytes.NewReader(conteudo), int64(len(conteudo))); err != nil {
		t.Fatal(err)
	}
	if err := d.Mover(ctx, outro, 7, sha); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d.caminhoEnvio(outro)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("envio deduplicado ficou na pasta temporária")
	}

	// Leitura com salto (Range) devolve exatamente o conteúdo.
	r, tam, err := d.Abrir(ctx, 7, sha)
	if err != nil || tam != int64(len(conteudo)) {
		t.Fatalf("abrir: %d %v", tam, err)
	}
	if _, err := r.Seek(metade, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	lido, _ := io.ReadAll(r)
	_ = r.Close()
	if !bytes.Equal(lido, resto) {
		t.Fatal("leitura a partir do meio divergiu")
	}
	// A empresa 8 não enxerga o conteúdo da 7, mesmo sabendo o sha256.
	if _, _, err := d.Abrir(ctx, 8, sha); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("outra empresa abriu o conteúdo: %v", err)
	}
	if err := d.Remover(ctx, 7, sha); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Abrir(ctx, 7, sha); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("conteúdo removido ainda abre: %v", err)
	}
}

func TestDiscoRecusaEnderecoMalicioso(t *testing.T) {
	ctx := context.Background()
	d, err := NovoDisco(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, sha := range []string{"../../etc/passwd", strings.Repeat("A", 64), strings.Repeat("a", 63), ""} {
		if _, _, err := d.Abrir(ctx, 1, sha); err == nil || errors.Is(err, ErrNaoEncontrado) {
			t.Errorf("sha %q deveria ser recusado como endereço inválido, veio %v", sha, err)
		}
	}
	if _, _, err := d.Abrir(ctx, 0, strings.Repeat("a", 64)); err == nil || errors.Is(err, ErrNaoEncontrado) {
		t.Error("empresa 0 deveria ser recusada")
	}
}

func TestNovoDiscoExigePastaGravavel(t *testing.T) {
	if _, err := NovoDisco(""); err == nil {
		t.Fatal("sem pasta deveria falhar")
	}
	if os.Geteuid() == 0 {
		t.Skip("root grava em qualquer pasta")
	}
	ro := t.TempDir()
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(ro, 0o700)
	if _, err := NovoDisco(filepath.Join(ro, "arquivos")); err == nil {
		t.Fatal("pasta sem permissão deveria falhar")
	}
}
