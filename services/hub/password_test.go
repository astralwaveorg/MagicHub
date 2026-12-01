package main

import (
	"bytes"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestPasswordPolicy(t *testing.T) {
	for _, value := range []string{"a1b2c3", "密码示例１２", "a1234!", strings.Repeat("a", 100) + "1"} {
		if !validNewPassword(value) {
			t.Errorf("rejected valid test password %q", value)
		}
	}
	for _, value := range []string{"a1234", "abcdef", "123456", "1🙂🙂🙂🙂🙂"} {
		if validNewPassword(value) {
			t.Errorf("accepted invalid test password %q", value)
		}
	}
}

func TestPasswordHashes(t *testing.T) {
	long := strings.Repeat("a", 100) + "1"
	first, second := hashPassword(long), hashPassword(long)
	if bytes.Equal(first, second) || !verifyPassword(first, long) || verifyPassword(first, long+"2") || verifyPassword(first[:len(first)-1], long) {
		t.Fatal("new hashes must be salted, reject malformed hashes, and verify the full password")
	}
	// A legacy password need not meet the new composition rule.
	legacy := strings.Repeat("b", 72)
	old, err := bcrypt.GenerateFromPassword([]byte(legacy), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if !verifyPassword(old, legacy) || verifyPassword(old, legacy+"c") {
		t.Fatal("legacy passwords must still work without accepting truncated login attempts")
	}
}

func TestRecoverInitializedAccount(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	if resetPassword(s, strings.NewReader("New123")) == nil {
		t.Fatal("recovery initialized a new account")
	}
	if err = s.change(func(st *State) error {
		st.Password = hashPassword("Old123")
		st.Channels["example"] = Channel{ID: "example"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if resetPassword(s, strings.NewReader("short")) == nil {
		t.Fatal("invalid input accepted")
	}
	if err = resetPassword(s, strings.NewReader("New123\n")); err != nil {
		t.Fatal(err)
	}
	st, err := s.read()
	if err != nil || verifyPassword(st.Password, "Old123") || !verifyPassword(st.Password, "New123") || st.Channels["example"].ID != "example" {
		t.Fatal("recovery did not preserve account data")
	}
}
