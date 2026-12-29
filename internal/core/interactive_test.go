package core

import (
	"os"
	"testing"
)

// IN-E1: /dev/null é dispositivo de caractere, mas não é um terminal onde alguém responda; pipe e arquivo também não.
func TestIsInteractive(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	for name, f := range map[string]*os.File{"/dev/null": null, "pipe": r, "nil": nil} {
		if IsInteractive(f) {
			t.Errorf("%s não é interativo", name)
		}
	}
}
