package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"io"
	"strings"
	"time"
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

// Local operator recovery; the caller restarts the server to clear its in-memory sessions.
func resetPassword(s *Store, in io.Reader) error {
	raw, err := io.ReadAll(io.LimitReader(in, 65537))
	if err != nil || len(raw) > 65536 {
		return errors.New("无法读取新密码")
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if !validNewPassword(password) || strings.ContainsAny(password, "\r\n") {
		return errors.New("请通过标准输入提供一行密码，至少 6 位且包含字母和数字")
	}
	h := hashPassword(password)
	return s.change(func(st *State) error {
		if len(st.Password) == 0 {
			return errors.New("管理员尚未初始化，请先使用 bootstrap")
		}
		st.Password = h
		st.Bootstrap = ""
		st.BootstrapUntil = time.Time{}
		event(st, "重置管理员密码", "")
		return nil
	})
}
