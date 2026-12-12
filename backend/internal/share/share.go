package share

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"viewer/internal/auth"
)

var (
	ErrNotFound  = errors.New("share link not found or expired")
	ErrForbidden = errors.New("not allowed to revoke this share link")
)

type Share struct {
	Token        string `json:"token"`
	Path         string `json:"path"`
	IsDir        bool   `json:"isDir"`
	CreatedBy    string `json:"createdBy"`
	CreatedAt    int64  `json:"createdAt"`
	ExpiresAt    *int64 `json:"expiresAt,omitempty"`
	PasswordHash string `json:"passwordHash,omitempty"`
}

type PublicShare struct {
	Token       string `json:"token"`
	Path        string `json:"path"`
	IsDir       bool   `json:"isDir"`
	CreatedBy   string `json:"createdBy"`
	CreatedAt   int64  `json:"createdAt"`
	ExpiresAt   *int64 `json:"expiresAt,omitempty"`
	HasPassword bool   `json:"hasPassword"`
}

func (s Share) Public() PublicShare {
	return PublicShare{
		Token:       s.Token,
		Path:        s.Path,
		IsDir:       s.IsDir,
		CreatedBy:   s.CreatedBy,
		CreatedAt:   s.CreatedAt,
		ExpiresAt:   s.ExpiresAt,
		HasPassword: s.PasswordHash != "",
	}
}

func (s Share) IsExpired(now time.Time) bool {
	return s.ExpiresAt != nil && now.UnixMilli() > *s.ExpiresAt
}

func (s Share) RequiresPassword() bool {
	return s.PasswordHash != ""
}

func (s Share) CheckPassword(password string) bool {
	if s.PasswordHash == "" {
		return true
	}
	return auth.VerifyPassword(password, s.PasswordHash)
}

type storeFile struct {
	Shares []Share `json:"shares"`
}

type Manager struct {
	filePath string
	mu       sync.RWMutex
	shares   map[string]Share
}

func NewManager(filePath string) *Manager {
	m := &Manager{
		filePath: filePath,
		shares:   make(map[string]Share),
	}
	if filePath != "" {
		if b, err := os.ReadFile(filePath); err == nil && len(b) > 0 {
			var sf storeFile
			if json.Unmarshal(b, &sf) == nil {
				now := time.Now()
				for _, s := range sf.Shares {
					if s.Token != "" && !s.IsExpired(now) {
						m.shares[s.Token] = s
					}
				}
			}
		}
	}
	return m
}

func (m *Manager) Create(relPath string, isDir bool, createdBy string, expiresInHours int, password string) (Share, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return Share{}, err
	}
	token := hex.EncodeToString(buf)
	now := time.Now().UTC()
	var expPtr *int64
	if expiresInHours > 0 {
		exp := now.Add(time.Duration(expiresInHours) * time.Hour).UnixMilli()
		expPtr = &exp
	}

	var passHash string
	if pw := strings.TrimSpace(password); pw != "" {
		var err error
		passHash, err = auth.HashPassword(pw)
		if err != nil {
			return Share{}, err
		}
	}

	s := Share{
		Token:        token,
		Path:         relPath,
		IsDir:        isDir,
		CreatedBy:    createdBy,
		CreatedAt:    now.UnixMilli(),
		ExpiresAt:    expPtr,
		PasswordHash: passHash,
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.shares[token] = s
	if err := m.saveLocked(); err != nil {
		delete(m.shares, token)
		return Share{}, err
	}
	return s, nil
}

func (m *Manager) GetValid(token string) (Share, bool) {
	m.mu.RLock()
	s, ok := m.shares[token]
	m.mu.RUnlock()
	if !ok {
		return Share{}, false
	}
	if s.IsExpired(time.Now()) {
		m.mu.Lock()
		delete(m.shares, token)
		_ = m.saveLocked()
		m.mu.Unlock()
		return Share{}, false
	}
	return s, true
}

func (m *Manager) List(username string, isAdmin bool, filterPath string) []PublicShare {
	now := time.Now()
	m.mu.Lock()
	pruned := false
	out := make([]PublicShare, 0)
	for tok, s := range m.shares {
		if s.IsExpired(now) {
			delete(m.shares, tok)
			pruned = true
			continue
		}
		if filterPath != "" && s.Path != filterPath {
			continue
		}
		if !isAdmin && !strings.EqualFold(s.CreatedBy, username) {
			continue
		}
		out = append(out, s.Public())
	}
	if pruned {
		_ = m.saveLocked()
	}
	m.mu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

func (m *Manager) Revoke(token, requester string, isAdmin bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.shares[token]
	if !ok {
		return ErrNotFound
	}
	if !isAdmin && !strings.EqualFold(s.CreatedBy, requester) {
		return ErrForbidden
	}
	delete(m.shares, token)
	return m.saveLocked()
}

func (m *Manager) saveLocked() error {
	if m.filePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(m.filePath), 0o755); err != nil {
		return err
	}
	list := make([]Share, 0, len(m.shares))
	for _, s := range m.shares {
		list = append(list, s)
	}
	b, err := json.MarshalIndent(storeFile{Shares: list}, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.filePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.filePath)
}
