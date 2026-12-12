package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	pbkdf2Iterations = 100000
	RoleAdmin        = "admin"
	RoleUser         = "user"
)

var (
	ErrUserExists   = errors.New("username already exists")
	ErrUserNotFound = errors.New("user not found")
	ErrLastAdmin    = errors.New("cannot remove or demote the last admin account")
	ErrInvalidUser  = errors.New("invalid username or password")
)

type User struct {
	Username       string   `json:"username"`
	PasswordHash   string   `json:"passwordHash,omitempty"`
	Role           string   `json:"role"`
	CanEdit        bool     `json:"canEdit"`
	AllAccess      bool     `json:"allAccess"`
	AllowedFolders []string `json:"allowedFolders"`
	DeniedFolders  []string `json:"deniedFolders"`
}

type PublicUser struct {
	Username       string   `json:"username"`
	Role           string   `json:"role"`
	CanEdit        bool     `json:"canEdit"`
	AllAccess      bool     `json:"allAccess"`
	AllowedFolders []string `json:"allowedFolders"`
	DeniedFolders  []string `json:"deniedFolders"`
}

func (u *User) Public() PublicUser {
	return PublicUser{
		Username:       u.Username,
		Role:           u.Role,
		CanEdit:        u.CanEdit,
		AllAccess:      u.AllAccess,
		AllowedFolders: append([]string{}, u.AllowedFolders...),
		DeniedFolders:  append([]string{}, u.DeniedFolders...),
	}
}

func (u *User) IsAdmin() bool {
	return u != nil && u.Role == RoleAdmin
}

// HasDirAccess reports whether the user has direct/inherited permission to access dirPath.
// Most-specific matching rule wins; at equal depth DeniedFolders beats AllowedFolders.
// Notice admins obey their own folder rules too so an admin can hide folders from themselves.
func (u *User) HasDirAccess(dirPath string) bool {
	if u == nil {
		return true
	}
	clean := NormalizeFolder(dirPath)

	allowed := makeSet(u.AllowedFolders)
	denied := makeSet(u.DeniedFolders)

	cur := clean
	for {
		if denied[cur] {
			return false
		}
		if allowed[cur] {
			return true
		}
		if cur == "" {
			break
		}
		parent := path.Dir(cur)
		if parent == "." || parent == "/" {
			cur = ""
		} else {
			cur = parent
		}
	}
	return u.AllAccess
}

// CanAccessFile checks if the user has permission to access a file based on its parent folder.
func (u *User) CanAccessFile(filePath string) bool {
	if u == nil {
		return true
	}
	clean := NormalizeFolder(filePath)
	if clean == "" {
		return u.HasDirAccess("")
	}
	dir := path.Dir(clean)
	if dir == "." || dir == "/" {
		dir = ""
	}
	return u.HasDirAccess(dir)
}

// IsDirVisible reports whether dirPath should appear in the sidebar tree / folder navigation.
// A folder is visible if the user has access to it directly OR has explicit access to any descendant.
// Folders with no permission (and no permitted descendants) do not show at all.
func (u *User) IsDirVisible(dirPath string) bool {
	if u == nil {
		return true
	}
	clean := NormalizeFolder(dirPath)
	if u.HasDirAccess(clean) {
		return true
	}
	// Check if any explicitly allowed folder is a strict descendant of clean
	prefix := clean + "/"
	for _, a := range u.AllowedFolders {
		na := NormalizeFolder(a)
		if clean == "" {
			if na != "" && u.HasDirAccess(na) {
				return true
			}
		} else if strings.HasPrefix(na, prefix) && u.HasDirAccess(na) {
			return true
		}
	}
	return false
}

func NormalizeFolder(p string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	clean := path.Clean("/" + norm)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "." {
		return ""
	}
	return clean
}

func normalizeFolderList(list []string) []string {
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, raw := range list {
		c := NormalizeFolder(raw)
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

func makeSet(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, s := range list {
		m[NormalizeFolder(s)] = true
	}
	return m
}

type userStoreFile struct {
	Users []User `json:"users"`
}

type UserStore struct {
	filePath string
	mu       sync.RWMutex
	users    map[string]*User
}

func NewUserStore(filePath, seedAdminUser, seedAdminPass string) (*UserStore, error) {
	s := &UserStore{
		filePath: filePath,
		users:    make(map[string]*User),
	}

	if filePath != "" {
		if b, err := os.ReadFile(filePath); err == nil && len(b) > 0 {
			var persisted userStoreFile
			if err := json.Unmarshal(b, &persisted); err != nil {
				return nil, fmt.Errorf("failed to parse users file %q: %w", filePath, err)
			}
			for _, u := range persisted.Users {
				uCopy := u
				uCopy.AllowedFolders = normalizeFolderList(u.AllowedFolders)
				uCopy.DeniedFolders = normalizeFolderList(u.DeniedFolders)
				if uCopy.Role != RoleAdmin {
					uCopy.Role = RoleUser
				}
				s.users[strings.ToLower(uCopy.Username)] = &uCopy
			}
		}
	}

	// Seed initial admin from env if store is empty and AUTH_PASSWORD was provided
	if len(s.users) == 0 && seedAdminPass != "" {
		if strings.TrimSpace(seedAdminUser) == "" {
			seedAdminUser = "admin"
		}
		hash, err := HashPassword(seedAdminPass)
		if err != nil {
			return nil, err
		}
		admin := &User{
			Username:       seedAdminUser,
			PasswordHash:   hash,
			Role:           RoleAdmin,
			CanEdit:        true,
			AllAccess:      true,
			AllowedFolders: []string{},
			DeniedFolders:  []string{},
		}
		s.users[strings.ToLower(admin.Username)] = admin
		_ = s.saveLocked()
	}

	return s, nil
}

func (s *UserStore) HasUsers() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.users) > 0
}

func (s *UserStore) Get(username string) (*User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[strings.ToLower(strings.TrimSpace(username))]
	if !ok {
		return nil, false
	}
	copyU := *u
	copyU.AllowedFolders = append([]string{}, u.AllowedFolders...)
	copyU.DeniedFolders = append([]string{}, u.DeniedFolders...)
	return &copyU, true
}

func (s *UserStore) Authenticate(username, password string) (*User, bool) {
	u, ok := s.Get(username)
	if !ok {
		return nil, false
	}
	if !VerifyPassword(password, u.PasswordHash) {
		return nil, false
	}
	return u, true
}

func (s *UserStore) List() []PublicUser {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]PublicUser, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u.Public())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Role != out[j].Role {
			return out[i].Role == RoleAdmin
		}
		return strings.ToLower(out[i].Username) < strings.ToLower(out[j].Username)
	})
	return out
}

func (s *UserStore) Create(username, password, role string, canEdit, allAccess bool, allowed, denied []string) (PublicUser, error) {
	username = strings.TrimSpace(username)
	if len(username) < 2 || len(username) > 64 || strings.ContainsAny(username, " /\\:@|") || len(password) < 4 {
		return PublicUser{}, ErrInvalidUser
	}
	if role != RoleAdmin {
		role = RoleUser
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := strings.ToLower(username)
	if _, exists := s.users[key]; exists {
		return PublicUser{}, ErrUserExists
	}
	hash, err := HashPassword(password)
	if err != nil {
		return PublicUser{}, err
	}
	u := &User{
		Username:       username,
		PasswordHash:   hash,
		Role:           role,
		CanEdit:        canEdit,
		AllAccess:      allAccess,
		AllowedFolders: normalizeFolderList(allowed),
		DeniedFolders:  normalizeFolderList(denied),
	}
	s.users[key] = u
	if err := s.saveLocked(); err != nil {
		delete(s.users, key)
		return PublicUser{}, err
	}
	return u.Public(), nil
}

type UpdateUserInput struct {
	Password       *string
	Role           *string
	CanEdit        *bool
	AllAccess      *bool
	AllowedFolders *[]string
	DeniedFolders  *[]string
}

func (s *UserStore) Update(username string, in UpdateUserInput) (PublicUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := strings.ToLower(strings.TrimSpace(username))
	u, ok := s.users[key]
	if !ok {
		return PublicUser{}, ErrUserNotFound
	}

	prev := *u
	if in.Role != nil {
		nextRole := RoleUser
		if *in.Role == RoleAdmin {
			nextRole = RoleAdmin
		}
		if u.Role == RoleAdmin && nextRole != RoleAdmin && s.adminCountLocked() <= 1 {
			return PublicUser{}, ErrLastAdmin
		}
		u.Role = nextRole
	}
	if in.Password != nil && *in.Password != "" {
		if len(*in.Password) < 4 {
			*u = prev
			return PublicUser{}, ErrInvalidUser
		}
		hash, err := HashPassword(*in.Password)
		if err != nil {
			*u = prev
			return PublicUser{}, err
		}
		u.PasswordHash = hash
	}
	if in.CanEdit != nil {
		u.CanEdit = *in.CanEdit
	}
	if in.AllAccess != nil {
		u.AllAccess = *in.AllAccess
	}
	if in.AllowedFolders != nil {
		u.AllowedFolders = normalizeFolderList(*in.AllowedFolders)
	}
	if in.DeniedFolders != nil {
		u.DeniedFolders = normalizeFolderList(*in.DeniedFolders)
	}

	if err := s.saveLocked(); err != nil {
		*u = prev
		return PublicUser{}, err
	}
	return u.Public(), nil
}

func (s *UserStore) Delete(username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := strings.ToLower(strings.TrimSpace(username))
	u, ok := s.users[key]
	if !ok {
		return ErrUserNotFound
	}
	if u.Role == RoleAdmin && s.adminCountLocked() <= 1 {
		return ErrLastAdmin
	}
	delete(s.users, key)
	if err := s.saveLocked(); err != nil {
		s.users[key] = u
		return err
	}
	return nil
}

func (s *UserStore) adminCountLocked() int {
	n := 0
	for _, u := range s.users {
		if u.Role == RoleAdmin {
			n++
		}
	}
	return n
}

func (s *UserStore) saveLocked() error {
	if s.filePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o755); err != nil {
		return err
	}
	list := make([]User, 0, len(s.users))
	for _, u := range s.users {
		list = append(list, *u)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Username) < strings.ToLower(list[j].Username)
	})
	b, err := json.MarshalIndent(userStoreFile{Users: list}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

// HashPassword computes a salted PBKDF2-HMAC-SHA256 password hash using Go stdlib only.
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk := pbkdf2SHA256([]byte(password), salt, pbkdf2Iterations, 32)
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s", pbkdf2Iterations, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < 1000 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	expected, err := hex.DecodeString(parts[3])
	if err != nil {
		return false
	}
	actual := pbkdf2SHA256([]byte(password), salt, iters, len(expected))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// pbkdf2SHA256 implements RFC 2898 PBKDF2 with HMAC-SHA256.
func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	hashLen := sha256.Size
	numBlocks := (keyLen + hashLen - 1) / hashLen
	dk := make([]byte, 0, numBlocks*hashLen)

	var blockBuf [4]byte
	for block := 1; block <= numBlocks; block++ {
		binary.BigEndian.PutUint32(blockBuf[:], uint32(block))
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		mac.Write(blockBuf[:])
		u := mac.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)

		for i := 1; i < iter; i++ {
			mac.Reset()
			mac.Write(u)
			u = mac.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}
