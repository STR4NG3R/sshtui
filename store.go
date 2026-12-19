package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Host is a saved SSH destination. Password holds the encrypted password
// (see Vault); it is never stored in clear text.
type Host struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Addr     string `json:"addr"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password,omitempty"`
	KeyPath  string `json:"key_path,omitempty"`
}

func (h Host) Target() string {
	return h.User + "@" + h.Addr + ":" + itoa(h.Port)
}

// NodeSpec is the serialisable form of a layout tree.
// Dir is "h" (left|right), "v" (top/bottom) or "" for a leaf.
type NodeSpec struct {
	Dir    string    `json:"dir,omitempty"`
	Ratio  float64   `json:"ratio,omitempty"`
	A      *NodeSpec `json:"a,omitempty"`
	B      *NodeSpec `json:"b,omitempty"`
	HostID string    `json:"host_id,omitempty"`
}

type TabSpec struct {
	Name  string    `json:"name"`
	Root  *NodeSpec `json:"root"`
	Focus int       `json:"focus"` // index of the focused leaf (depth-first)
	Zoom  bool      `json:"zoom,omitempty"`
}

// Session is a named layout: tabs, splits and the host of each pane.
// It never contains passwords.
type Session struct {
	Name   string    `json:"name"`
	Saved  time.Time `json:"saved"`
	Active int       `json:"active"`
	Tabs   []TabSpec `json:"tabs"`
}

func (s Session) PaneCount() int {
	n := 0
	for _, t := range s.Tabs {
		n += t.Root.leaves()
	}
	return n
}

func (n *NodeSpec) leaves() int {
	if n == nil {
		return 0
	}
	if n.Dir == "" {
		return 1
	}
	return n.A.leaves() + n.B.leaves()
}

type Config struct {
	Lang   string `json:"lang"`
	NoEasy bool   `json:"no_easy,omitempty"` // easy mode is on unless disabled
	// Scrollback is the history kept per pane, in lines (0 = default).
	Scrollback int `json:"scrollback,omitempty"`
}

const (
	defaultScrollback = 5000
	minScrollback     = 100
	maxScrollback     = 100000
)

// scrollbackLines is the history size used for new panes.
var scrollbackLines = defaultScrollback

// validScrollback reports whether n is an accepted history size.
func validScrollback(n int) bool { return n >= minScrollback && n <= maxScrollback }

// applyScrollback sets the history size from the config (or the default).
func applyScrollback(n int) {
	scrollbackLines = defaultScrollback
	if validScrollback(n) {
		scrollbackLines = n
	}
}

const lastSessionName = "__last__"

type Store struct {
	Dir      string
	Cfg      Config
	Hosts    []Host
	Sessions []Session
}

func configDir() (string, error) {
	if d := os.Getenv("SSHTUI_HOME"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "sshtui"), nil
}

func OpenStore() (*Store, error) {
	dir, err := configDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{Dir: dir}
	for name, v := range map[string]any{
		"config.json":   &s.Cfg,
		"hosts.json":    &s.Hosts,
		"sessions.json": &s.Sessions,
	} {
		if err := readJSON(filepath.Join(dir, name), v); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return s, nil
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON writes atomically with 0600 permissions.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil && !isWindows() {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (s *Store) SaveConfig() error { return writeJSON(filepath.Join(s.Dir, "config.json"), s.Cfg) }
func (s *Store) SaveHosts() error  { return writeJSON(filepath.Join(s.Dir, "hosts.json"), s.Hosts) }
func (s *Store) SaveSessions() error {
	return writeJSON(filepath.Join(s.Dir, "sessions.json"), s.Sessions)
}

func (s *Store) HostByID(id string) (Host, bool) {
	for _, h := range s.Hosts {
		if h.ID == id {
			return h, true
		}
	}
	return Host{}, false
}

func (s *Store) UpsertHost(h Host) error {
	if h.ID == "" {
		h.ID = newID()
		s.Hosts = append(s.Hosts, h)
	} else {
		found := false
		for i := range s.Hosts {
			if s.Hosts[i].ID == h.ID {
				s.Hosts[i] = h
				found = true
			}
		}
		if !found {
			s.Hosts = append(s.Hosts, h)
		}
	}
	sort.SliceStable(s.Hosts, func(i, j int) bool {
		return strings.ToLower(s.Hosts[i].Name) < strings.ToLower(s.Hosts[j].Name)
	})
	return s.SaveHosts()
}

func (s *Store) DeleteHost(id string) error {
	out := s.Hosts[:0]
	for _, h := range s.Hosts {
		if h.ID != id {
			out = append(out, h)
		}
	}
	s.Hosts = out
	return s.SaveHosts()
}

// PutSession inserts or replaces a session by name.
func (s *Store) PutSession(sess Session) error {
	sess.Saved = time.Now()
	for i := range s.Sessions {
		if s.Sessions[i].Name == sess.Name {
			s.Sessions[i] = sess
			return s.SaveSessions()
		}
	}
	s.Sessions = append(s.Sessions, sess)
	return s.SaveSessions()
}

func (s *Store) DeleteSession(name string) error {
	out := s.Sessions[:0]
	for _, x := range s.Sessions {
		if x.Name != name {
			out = append(out, x)
		}
	}
	s.Sessions = out
	return s.SaveSessions()
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
