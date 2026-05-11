package shorten

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestGenerateDefaultLength(t *testing.T) {
	g := New()
	code, err := g.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(code) != DefaultLength {
		t.Errorf("len = %d, want %d", len(code), DefaultLength)
	}
	for _, r := range code {
		if !strings.ContainsRune(Alphabet, r) {
			t.Errorf("code %q contains non-alphabet rune %q", code, r)
		}
	}
}

func TestGenerateCustomLength(t *testing.T) {
	g := &Generator{Length: 12}
	code, err := g.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(code) != 12 {
		t.Errorf("len = %d, want 12", len(code))
	}
}

func TestGenerateRejectsBiasedBytes(t *testing.T) {
	// Feed a stream of bytes that includes some >= 248 values; the rejection
	// sampler should skip them and still produce a valid code.
	seq := []byte{250, 251, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13}
	idx := 0
	reader := func(b []byte) (int, error) {
		for i := range b {
			b[i] = seq[idx%len(seq)]
			idx++
		}
		return len(b), nil
	}
	g := &Generator{Length: 6, Reader: reader}
	code, err := g.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(code) != 6 {
		t.Errorf("len = %d, want 6", len(code))
	}
	for _, r := range code {
		if !strings.ContainsRune(Alphabet, r) {
			t.Errorf("code %q contains non-alphabet rune %q", code, r)
		}
	}
}

func TestGenerateZeroLengthIsError(t *testing.T) {
	g := &Generator{Length: 0}
	if _, err := g.Generate(); err == nil {
		t.Fatal("expected error for length 0")
	}
}

func TestGeneratePropagatesReaderError(t *testing.T) {
	boom := errors.New("rng broken")
	g := &Generator{Length: 4, Reader: func(b []byte) (int, error) { return 0, boom }}
	_, err := g.Generate()
	if !errors.Is(err, boom) {
		t.Errorf("expected wrapped reader error, got %v", err)
	}
}

func TestGenerateNilReaderFallsBackToCryptoRand(t *testing.T) {
	g := &Generator{Length: 5} // Reader nil -> should default
	code, err := g.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(code) != 5 {
		t.Errorf("len = %d, want 5", len(code))
	}
}

// Compile-time guarantee that Reader matches io.Reader semantics enough for
// readers used in tests.
var _ = func(r io.Reader) func([]byte) (int, error) { return r.Read }
