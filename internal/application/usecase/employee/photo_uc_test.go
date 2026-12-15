package employee

import "testing"

func TestTipoDaImagemPelosBytes(t *testing.T) {
	casos := map[string][]byte{
		"image/jpeg": {0xFF, 0xD8, 0xFF, 0xDB},
		"image/png":  {0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0},
		"image/webp": []byte("RIFF\x00\x00\x00\x00WEBPVP8 "),
		"":           []byte("<svg onload=alert(1)>"),
	}
	for quer, b := range casos {
		if got := tipoDaImagem(b); got != quer {
			t.Fatalf("%q: %q, esperado %q", b, got, quer)
		}
	}
}
