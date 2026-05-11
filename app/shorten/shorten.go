// Package shorten generates random base62 short codes.
//
// Codes are drawn from crypto/rand and rejection-sampled to stay uniform
// across the 62-character alphabet (no modulo bias). At the default length
// of 7 characters the space is 62^7 ~= 3.5 trillion, so collisions are
// astronomically rare even at hundreds of millions of links — the store
// still retries on the rare conflict.
package shorten

import (
	"crypto/rand"
	"errors"
	"fmt"
)

const Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

const DefaultLength = 7

// Generator produces short codes. It is stateless and safe for concurrent
// use; the io.Reader source lets tests inject a deterministic RNG.
type Generator struct {
	Length int
	Reader func(b []byte) (int, error)
}

// New returns a Generator that reads from crypto/rand at the default length.
func New() *Generator {
	return &Generator{Length: DefaultLength, Reader: rand.Read}
}

// Generate returns one random code. It rejects bytes >= 248 (the largest
// multiple of 62 under 256) to keep the distribution uniform.
func (g *Generator) Generate() (string, error) {
	if g.Length <= 0 {
		return "", errors.New("shorten: length must be positive")
	}
	read := g.Reader
	if read == nil {
		read = rand.Read
	}
	out := make([]byte, 0, g.Length)
	buf := make([]byte, g.Length)
	for len(out) < g.Length {
		if _, err := read(buf); err != nil {
			return "", fmt.Errorf("shorten: read random: %w", err)
		}
		for _, b := range buf {
			if b >= 248 { // 248 = 4 * 62
				continue
			}
			out = append(out, Alphabet[b%62])
			if len(out) == g.Length {
				break
			}
		}
	}
	return string(out), nil
}
