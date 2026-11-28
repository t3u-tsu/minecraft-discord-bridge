package main

import (
	"crypto/rand"
	"encoding/hex"
)

// Opaque 128-bit token; it carries no server name or other guessable structure.
func GenerateToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
