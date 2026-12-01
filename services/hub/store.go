package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type Proxy map[string]any
type Evidence struct {
	Checked                 time.Time
	Until                   time.Time
	Failures                int
	Status                  string
	ExitRegion              string
	ExitFamily, LastFailure string
	ExitKey                 string
	Service                 ServiceEvidence
}
type ServiceEvidence struct {
	ReachableAt, ReachableUntil, QualifiedAt, QualifiedUntil time.Time
	Status                                                   string
}
type ProbePoint struct{ ID, Name, Asset, Hash string }
type PointReceipt struct {
	Point, Asset, Region string
	At                   time.Time
	Reachable            bool
}
type Asset struct {
	ID, Source, Name, Protocol, Revision string
	Mihomo, Stash                        Proxy
	StashReason                          string
	Evidence                             Evidence
}
type Source struct {
	ID            string
	Name          string
	Kind          string
	Input         string
	Revision      string
	Status        string
	IngestVersion string `json:",omitempty"`
	Snapshot      string `json:",omitempty"`
	FailureCount  int
	Checked       time.Time
	RetryAt       time.Time
	Count         int
	Excluded      map[string]int
	Issues        importIssues `json:",omitempty"`
	PushHash      string
	Sequence      uint64
}
type Rule struct {
	Kind   string
	Value  string
	Policy string
}
type RuleSet struct {
	ID, Name, URL, SHA256, License, Policy string
	Payload                                []string
}
type Channel struct {
	ReceiptVersion, ReceiptStage          string
	ID, Preset, Name, Version             string
	Revoked, Hold                         bool
	Group, Strategy, Display, Entry, Exit string
}
type Version struct {
	ID, Channel, Digest string
	At                  time.Time
	Body                []byte
	Rules               map[string][]byte
	Assets              map[string]string
	Verified            []string
	Revoked             bool
}
type Event struct {
	At             time.Time
	Action, Detail string
}
type Settings struct {
	IntervalMinutes, Budget                 int
	GroupSource, GroupProtocol, ProbeSource string
	ServiceProbe, LimitPerInterval          bool
}
type State struct {
	Templates      map[string]string `json:",omitempty"`
	Incidents      map[string]Incident
	ProbeDegraded  bool
	Password       []byte
	Bootstrap      string
	BootstrapUntil time.Time
	Epoch          string
	Sources        map[string]Source
	Assets         map[string]Asset
	Channels       map[string]Channel
	Versions       []Version
	Rules          []Rule
	RuleSets       map[string]RuleSet
	Events         []Event
	Settings       Settings
	AgentHash      string
	Points         map[string]ProbePoint
	Receipts       map[string]PointReceipt
}
type Store struct {
	mu   sync.Mutex
	db   *sql.DB
	key  []byte
	aead cipher.AEAD
}

func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	kp := filepath.Join(dir, "key")
	key, err := os.ReadFile(kp)
	if errors.Is(err, os.ErrNotExist) {
		f, e := os.OpenFile(kp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e == nil {
			b := make([]byte, 32)
			_, e = rand.Read(b)
			if e == nil {
				_, e = f.Write(b)
			}
			if e == nil {
				e = f.Sync()
			}
			ce := f.Close()
			if e == nil {
				e = ce
			}
			if e != nil {
				return nil, e
			}
		} else if !errors.Is(e, os.ErrExist) {
			return nil, e
		}
		key, err = os.ReadFile(kp)
	}
	if err != nil || len(key) != 32 {
		return nil, errors.New("data key unavailable")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "hub.sqlite"))
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, key: key, aead: g}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL"); err != nil {
		db.Close()
		return nil, err
	}
	var schema int
	if err = db.QueryRow("PRAGMA user_version").Scan(&schema); err != nil || schema > 1 {
		db.Close()
		return nil, errors.New("unsupported database schema")
	}
	if schema == 0 {
		tx, e := db.Begin()
		if e != nil {
			db.Close()
			return nil, e
		}
		if _, e = tx.Exec("CREATE TABLE IF NOT EXISTS state (id INTEGER PRIMARY KEY CHECK(id=1), body BLOB NOT NULL); PRAGMA user_version=1"); e != nil {
			tx.Rollback()
			db.Close()
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			db.Close()
			return nil, e
		}
	}
	if _, err = s.read(); errors.Is(err, sql.ErrNoRows) {
		err = s.save(&State{Epoch: random(24), Sources: map[string]Source{}, Assets: map[string]Asset{}, Channels: map[string]Channel{}, RuleSets: map[string]RuleSet{}, Settings: Settings{IntervalMinutes: 60, Budget: 20}})
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
func (s *Store) read() (*State, error) {
	var b []byte
	if err := s.db.QueryRow("SELECT body FROM state WHERE id=1").Scan(&b); err != nil {
		return nil, err
	}
	n := s.aead.NonceSize()
	if len(b) < n {
		return nil, errors.New("invalid encrypted state")
	}
	p, err := s.aead.Open(nil, b[:n], b[n:], []byte("magichub-state-v1"))
	if err != nil {
		return nil, err
	}
	var st State
	err = json.Unmarshal(p, &st)
	return &st, err
}
func (s *Store) save(st *State) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	n := make([]byte, s.aead.NonceSize())
	if _, err = rand.Read(n); err != nil {
		return err
	}
	b = s.aead.Seal(n, n, b, []byte("magichub-state-v1"))
	_, err = s.db.Exec("INSERT INTO state(id,body) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET body=excluded.body", b)
	return err
}
func (s *Store) change(f func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Reserve the SQLite writer across read and write, including other local CLI processes.
	conn, err := s.db.Conn(context.Background())
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var b []byte
	if err = conn.QueryRowContext(context.Background(), "SELECT body FROM state WHERE id=1").Scan(&b); err != nil {
		return err
	}
	n := s.aead.NonceSize()
	if len(b) < n {
		return errors.New("invalid encrypted state")
	}
	p, err := s.aead.Open(nil, b[:n], b[n:], []byte("magichub-state-v1"))
	if err != nil {
		return err
	}
	var st State
	if err = json.Unmarshal(p, &st); err != nil {
		return err
	}
	if err = f(&st); err != nil {
		return err
	}
	reconcileIncidents(&st, time.Now().UTC())
	p, err = json.Marshal(st)
	if err != nil {
		return err
	}
	nonce := make([]byte, n)
	if _, err = rand.Read(nonce); err != nil {
		return err
	}
	if _, err = conn.ExecContext(context.Background(), "UPDATE state SET body=? WHERE id=1", s.aead.Seal(nonce, nonce, p, []byte("magichub-state-v1"))); err != nil {
		return err
	}
	_, err = conn.ExecContext(context.Background(), "COMMIT")
	return err
}
func event(st *State, action, detail string) {
	st.Events = append(st.Events, Event{time.Now().UTC(), action, detail})
	if len(st.Events) > 500 {
		st.Events = st.Events[len(st.Events)-500:]
	}
}
func (s *Store) token(epoch, id string) string {
	h := hmac.New(sha256.New, s.key)
	fmt.Fprintf(h, "download:%s:%s", epoch, id)
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
