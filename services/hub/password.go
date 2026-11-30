package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

const (
	passwordFormat   = "argon2id-v1:"
	passwordSaltSize = 16
	passwordHashSize = 32
)

func validNewPassword(password string) bool {
	if utf8.RuneCountInString(password) < 6 {
		return false
	}
	letter, digit := false, false
	for _, char := range password {
		letter = letter || unicode.IsLetter(char)
		digit = digit || unicode.IsDigit(char)
		if letter && digit {
			return true
		}
	}
	return false
}

func passwordKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, passwordHashSize)
}

func hashPassword(password string) []byte {
	salt := make([]byte, passwordSaltSize)
	rand.Read(salt)
	hash := append([]byte(passwordFormat), salt...)
	return append(hash, passwordKey(password, salt)...)
}

func verifyPassword(hash []byte, password string) bool {
	if parts, ok := bytes.CutPrefix(hash, []byte(passwordFormat)); ok {
		if len(parts) != passwordSaltSize+passwordHashSize {
			return false
		}
		salt, key := parts[:passwordSaltSize], parts[passwordSaltSize:]
		return subtle.ConstantTimeCompare(key, passwordKey(password, salt)) == 1
	}
	// Keep existing bcrypt passwords usable without truncating a login attempt.
	return len(password) <= 72 && bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
}
