package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const cookieName = "clutter_session"

type contextKey int

const userContextKey contextKey = 1

type Config struct {
	Username     string
	Password     string
	UsersFile    string
	Secret       string
	CookieSecure bool
	SessionTTL   time.Duration
}

type Manager struct {
	cfg    Config
	store  *UserStore
	secret []byte

	mu       sync.Mutex
	attempts map[string][]time.Time
}

func NewManager(cfg Config) (*Manager, error) {
	if cfg.Username == "" {
		cfg.Username = "admin"
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 7 * 24 * time.Hour
	}

	store, err := NewUserStore(cfg.UsersFile, cfg.Username, cfg.Password)
	if err != nil {
		return nil, err
	}

	var secret []byte
	if cfg.Secret != "" {
		secret = []byte(cfg.Secret)
	} else {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err == nil {
			secret = []byte(hex.EncodeToString(buf))
		} else {
			secret = []byte("fallback-ephemeral-secret-change-me")
		}
	}

	return &Manager{
		cfg:      cfg,
		store:    store,
		secret:   secret,
		attempts: make(map[string][]time.Time),
	}, nil
}

func (m *Manager) Store() *UserStore {
	return m.store
}

func (m *Manager) Enabled() bool {
	return m.store.HasUsers()
}

func (m *Manager) AllowAttempt(r *http.Request) bool {
	ip := clientIP(r)
	now := time.Now()
	cutoff := now.Add(-1 * time.Minute)

	m.mu.Lock()
	defer m.mu.Unlock()

	recent := m.attempts[ip][:0]
	for _, t := range m.attempts[ip] {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	m.attempts[ip] = recent
	return len(recent) < 12
}

func (m *Manager) RecordFailure(r *http.Request) {
	ip := clientIP(r)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.attempts[ip] = append(m.attempts[ip], time.Now())
}

func (m *Manager) Authenticate(username, password string) (*User, bool) {
	if !m.Enabled() {
		return anonymousAdmin(), true
	}
	return m.store.Authenticate(username, password)
}

func (m *Manager) IssueSession(w http.ResponseWriter, username string) {
	exp := time.Now().Add(m.cfg.SessionTTL)
	payload := username + "|" + strconv.FormatInt(exp.Unix(), 10)
	token := m.sign(payload)

	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		MaxAge:   int(m.cfg.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   m.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (m *Manager) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (m *Manager) CheckRequest(r *http.Request) (*User, bool) {
	if !m.Enabled() {
		return anonymousAdmin(), true
	}
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil, false
	}
	payload, ok := m.verify(c.Value)
	if !ok {
		return nil, false
	}
	parts := strings.SplitN(payload, "|", 2)
	if len(parts) != 2 {
		return nil, false
	}
	expUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > expUnix {
		return nil, false
	}
	u, exists := m.store.Get(parts[0])
	if !exists {
		return nil, false
	}
	return u, true
}

func (m *Manager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := m.CheckRequest(r)
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "authentication required"})
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func UserFromContext(ctx context.Context) *User {
	if u, ok := ctx.Value(userContextKey).(*User); ok {
		return u
	}
	return nil
}

func anonymousAdmin() *User {
	return &User{
		Username:       "guest",
		Role:           RoleAdmin,
		CanEdit:        true,
		AllAccess:      true,
		AllowedFolders: []string{},
		DeniedFolders:  []string{},
	}
}

func (m *Manager) sign(payload string) string {
	encPayload := base64.RawURLEncoding.EncodeToString([]byte(payload))
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(encPayload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encPayload + "." + sig
}

func (m *Manager) verify(token string) (string, bool) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return "", false
	}
	encPayload, encSig := parts[0], parts[1]
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(encPayload))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(encSig), []byte(expected)) != 1 {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encPayload)
	if err != nil {
		return "", false
	}
	return string(raw), true
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			return strings.TrimSpace(first)
		}
		return strings.TrimSpace(xff)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
