// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || windows

package keyring

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antgroup/hugescm/modules/base58"
	"github.com/antgroup/hugescm/modules/strengthen"
	"github.com/pelletier/go-toml/v2"
	"golang.org/x/crypto/hkdf"
)

// credentialStorage implements encrypted file-based credential storage.
// Credentials are stored in TOML format with each field encrypted separately.
//
// Filesystem requirements:
//   - The storage path MUST reside on a local filesystem that provides POSIX
//     semantics for O_CREAT|O_EXCL and atomic rename(2) within the same
//     directory (ext4, xfs, btrfs, APFS, HFS+, NTFS, etc.).
//   - Networked filesystems such as NFS, SMB/CIFS, SSHFS, FUSE-based overlays
//     and similar are NOT a supported configuration. The lockfile-based
//     cross-process synchronization in acquireFileLock relies on atomic
//     O_EXCL creation and trustworthy mtime, neither of which is guaranteed
//     on those filesystems. Using a non-local path may lead to concurrent
//     writers clobbering each other's credentials.
//   - Supporting NFS/SMB is an explicit non-goal; users who need shared
//     credential storage should use the platform-native backend (macOS
//     Keychain, Windows Credential Manager, Secret Service) instead.
type credentialStorage struct {
	mu          sync.Mutex
	configDir   string
	key         []byte
	storagePath string
}

// credentialEntry represents a single encrypted credential entry in TOML
type credentialEntry struct {
	Target   string `toml:"target"`
	Username string `toml:"username"`
	Password string `toml:"password"`
}

// credentialsFile represents the TOML file structure
type credentialsFile struct {
	Credentials []credentialEntry `toml:"credentials"`
}

const (
	defaultCredentialsFileName = "credentials"
	nonceSize                  = 12
	lockRetryInterval          = 20 * time.Millisecond
	// lockStaleAfter is the upper bound used to garbage-collect lock files
	// whose owner cannot be probed (e.g. another host). It is intentionally
	// conservative: any legitimate Store/Erase should complete well under this
	// limit, and crashed owners on the same host are detected much earlier via
	// pid liveness checks (see isLockOwnerAlive).
	lockStaleAfter = 30 * time.Minute
)

// newCredentialStorage creates a new file-based credential storage.
// If encryptionKey is empty, it will be automatically derived from system information.
func newCredentialStorage(encryptionKey, storagePath string) (*credentialStorage, error) {
	configDir, err := getConfigDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get config directory: %w", err)
	}

	key, err := deriveOrValidateKey(encryptionKey)
	if err != nil {
		return nil, err
	}

	// Set storage path
	if storagePath == "" {
		storagePath = filepath.Join(configDir, defaultCredentialsFileName)
	}

	return &credentialStorage{
		configDir:   configDir,
		key:         key,
		storagePath: storagePath,
	}, nil
}

// deriveOrValidateKey derives or validates the encryption key.
// Supports: raw string, base58-encoded, or auto-derived.
func deriveOrValidateKey(encryptionKey string) ([]byte, error) {
	if encryptionKey == "" {
		return deriveEncryptionKey()
	}

	// Try base58 first (project standard). If it decodes to a valid AES key
	// length, use it directly. Otherwise, treat input as raw string and hash it.
	if keyBytes := base58.Decode(encryptionKey); len(keyBytes) > 0 {
		if slices.Contains([]int{16, 24, 32}, len(keyBytes)) {
			// Use HKDF to derive a 32-byte key for AES-256
			// This preserves the full entropy of shorter keys (16 or 24 bytes)
			// rather than zero-padding which reduces effective security.
			if len(keyBytes) < 32 {
				derived := make([]byte, 32)
				kdf := hkdf.New(sha256.New, keyBytes, nil, []byte("zeta-keyring-v1"))
				if _, err := io.ReadFull(kdf, derived); err != nil {
					return nil, fmt.Errorf("failed to derive key: %w", err)
				}
				return derived, nil
			}
			return keyBytes, nil
		}
	}

	// Fallback: hash the raw string
	return hashKey(encryptionKey), nil
}

// hashKey hashes a raw string to a 32-byte key
func hashKey(key string) []byte {
	h := sha256.New()
	h.Write([]byte(key))
	return h.Sum(nil)
}

// getConfigDir returns the configuration directory path
func getConfigDir() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	configDir := filepath.Join(homeDir, ".config", "zeta")
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return "", fmt.Errorf("failed to create config directory: %w", err)
	}

	return configDir, nil
}

// deriveEncryptionKey derives an AES-256 key from system-specific information.
// Key = SHA-256(home_dir || hostname || username)
//
// SECURITY WARNING: This provides obfuscation-level protection, NOT cryptographic security.
// The key is derived from publicly accessible system information (home directory, hostname,
// username), which can be easily obtained by an attacker with local access. This prevents
// casual snooping but NOT a determined attacker.
//
// For production use requiring real security, provide an explicit encryption key via
// WithEncryptionKey() option, stored securely (e.g., hardware security module, secure
// enclave, or user-provided passphrase through a KDF like Argon2 or scrypt).
func deriveEncryptionKey() ([]byte, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "unknown"
	}

	username := "unknown"
	if currentUser, err := user.Current(); err == nil {
		username = currentUser.Username
	}

	h := sha256.New()
	h.Write([]byte(homeDir))
	h.Write([]byte(hostname))
	h.Write([]byte(username))
	return h.Sum(nil), nil
}

// encrypt encrypts plaintext using AES-256-GCM and returns base58-encoded ciphertext
func (s *credentialStorage) encrypt(plaintext string) (string, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM: %w", err)
	}

	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("failed to generate nonce: %w", err)
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base58.Encode(ciphertext), nil
}

// decrypt decrypts base58-encoded ciphertext using AES-256-GCM
func (s *credentialStorage) decrypt(ciphertext string) (string, error) {
	data := base58.Decode(ciphertext)
	if len(data) == 0 {
		return "", errors.New("failed to decode base58")
	}

	if len(data) < nonceSize {
		return "", errors.New("ciphertext too short")
	}

	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM: %w", err)
	}

	nonce, ciphertextBytes := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertextBytes, nil)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt: %w", err)
	}

	return string(plaintext), nil
}

// readCredentials reads all credentials from the TOML file
func (s *credentialStorage) readCredentials() (map[string]*Cred, error) {
	file, err := os.Open(s.storagePath)
	if err != nil {
		if os.IsNotExist(err) {
			return make(map[string]*Cred), nil
		}
		return nil, fmt.Errorf("failed to open credentials file: %w", err)
	}
	defer file.Close() // nolint

	var credFile credentialsFile
	if err := toml.NewDecoder(file).Decode(&credFile); err != nil {
		return nil, fmt.Errorf("failed to parse credentials file: %w", err)
	}

	credentials := make(map[string]*Cred, len(credFile.Credentials))
	for _, entry := range credFile.Credentials {
		cred, ok := s.decryptCredentialEntry(entry)
		if !ok {
			continue // Skip unparseable entries
		}
		credentials[cred.target] = cred.Cred
	}

	return credentials, nil
}

// decryptedCredential holds a decrypted credential with its target
type decryptedCredential struct {
	*Cred
	target string
}

// decryptCredentialEntry decrypts a credential entry
func (s *credentialStorage) decryptCredentialEntry(entry credentialEntry) (*decryptedCredential, bool) {
	target, err := s.decrypt(entry.Target)
	if err != nil {
		return nil, false
	}

	username, err := s.decrypt(entry.Username)
	if err != nil {
		return nil, false
	}

	password, err := s.decrypt(entry.Password)
	if err != nil {
		return nil, false
	}

	cred := parseTargetName(target)
	cred.UserName = username
	cred.Password = password

	return &decryptedCredential{Cred: cred, target: target}, true
}

// writeCredentials writes all credentials to the TOML file
func (s *credentialStorage) writeCredentials(credentials map[string]*Cred) error {
	credFile := credentialsFile{
		Credentials: make([]credentialEntry, 0, len(credentials)),
	}

	// Use maps.Keys for deterministic iteration (Go 1.23+)
	// Build entries in sorted order for reproducible output
	keys := slices.Sorted(maps.Keys(credentials))
	for _, target := range keys {
		cred := credentials[target]
		entry, err := s.encryptCredentialEntry(target, cred)
		if err != nil {
			return err
		}
		credFile.Credentials = append(credFile.Credentials, entry)
	}

	storageDir := filepath.Dir(s.storagePath)
	if err := os.MkdirAll(storageDir, 0700); err != nil {
		return fmt.Errorf("failed to create storage directory: %w", err)
	}

	// Write to a temporary fd and rename atomically to avoid partial/truncated writes.
	fd, err := os.CreateTemp(storageDir, filepath.Base(s.storagePath)+".tmp-*")
	if err != nil {
		return fmt.Errorf("failed to create temporary credentials file: %w", err)
	}
	tmpPath := fd.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if err := fd.Chmod(0600); err != nil {
		_ = fd.Close()
		return fmt.Errorf("failed to set temporary credentials file permission: %w", err)
	}

	if err := toml.NewEncoder(fd).Encode(credFile); err != nil {
		_ = fd.Close()
		return fmt.Errorf("failed to encode credentials to TOML: %w", err)
	}

	if err := fd.Sync(); err != nil {
		_ = fd.Close()
		return fmt.Errorf("failed to sync temporary credentials file: %w", err)
	}

	if err := fd.Close(); err != nil {
		return fmt.Errorf("failed to close temporary credentials file: %w", err)
	}

	if err := strengthen.FinalizeObject(tmpPath, s.storagePath); err != nil {
		return fmt.Errorf("failed to replace credentials file: %w", err)
	}

	return nil
}

// acquireFileLock acquires a cross-process lock by creating an exclusive lock file.
//
// This implementation assumes the storage directory lives on a local POSIX
// filesystem (see the doc comment on credentialStorage). Specifically it
// requires:
//
//   - Atomic O_CREAT|O_EXCL semantics so that only one process can create
//     the lockfile at a time.
//   - A trustworthy mtime so that the fallback stale-lock detection based on
//     the local clock vs. the file mtime is meaningful.
//
// The lock file body is "<hostname>\n<pid>\n". When another process appears
// to own the lock we first try to verify liveness:
//
//   - Same hostname: use isLockOwnerAlive to probe the pid. If the pid is
//     gone the lock is considered stale and removed immediately.
//   - Different hostname (or unreadable lock file): fall back to the
//     lockStaleAfter timeout based on mtime.
//
// NFS, SMB/CIFS and similar networked filesystems do not reliably provide
// O_EXCL atomicity or trustworthy mtime, and cross-host liveness cannot be
// verified. Running on such a filesystem is unsupported and may cause
// concurrent writers to overwrite each other.
func (s *credentialStorage) acquireFileLock(ctx context.Context) (func(), error) {
	lockPath := s.storagePath + ".lock"
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "unknown"
	}

	for {
		lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			// Best-effort write of identity for the stale-lock heuristic.
			// Failure here is non-fatal: the mtime-based fallback still works.
			_, _ = io.WriteString(lockFile, fmt.Sprintf("%s\n%d\n", hostname, os.Getpid()))
			if closeErr := lockFile.Close(); closeErr != nil {
				_ = os.Remove(lockPath)
				return nil, fmt.Errorf("failed to finalize lock file: %w", closeErr)
			}
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf("failed to acquire file lock: %w", err)
		}

		if s.lockOwnerIsDead(lockPath, hostname) {
			_ = os.Remove(lockPath)
			continue
		}

		if err := ctx.Err(); err != nil {
			return nil, err
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(lockRetryInterval):
		}
	}
}

// lockOwnerIsDead reports whether the existing lockfile can be safely
// considered abandoned. It prefers a pid liveness probe (when the lock was
// taken on the same host) and otherwise falls back to a conservative
// mtime-based timeout.
func (s *credentialStorage) lockOwnerIsDead(lockPath, currentHost string) bool {
	staleInfo, statErr := os.Stat(lockPath)
	if statErr != nil {
		// Either the lock was just released or we cannot inspect it;
		// the next OpenFile attempt will resolve the race.
		return false
	}

	lockHost, lockPid, ok := readLockFile(lockPath)
	if ok && lockHost == currentHost && lockPid > 0 && !isLockOwnerAlive(lockPid) {
		return true
	}

	// Fallback: lock file is from another host, or unreadable. Use the mtime
	// timeout as the last resort.
	return time.Since(staleInfo.ModTime()) > lockStaleAfter
}

// readLockFile parses the "<hostname>\n<pid>\n" body written by
// acquireFileLock. Empty / malformed files return ok=false so callers fall
// back to the mtime heuristic.
func readLockFile(lockPath string) (host string, pid int, ok bool) {
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return "", 0, false
	}
	lines := strings.SplitN(strings.TrimRight(string(data), "\n"), "\n", 2)
	if len(lines) != 2 {
		return "", 0, false
	}
	parsedPid, err := strconv.Atoi(strings.TrimSpace(lines[1]))
	if err != nil || parsedPid <= 0 {
		return "", 0, false
	}
	return strings.TrimSpace(lines[0]), parsedPid, true
}

// encryptCredentialEntry encrypts a credential entry
func (s *credentialStorage) encryptCredentialEntry(target string, cred *Cred) (credentialEntry, error) {
	encryptedTarget, err := s.encrypt(target)
	if err != nil {
		return credentialEntry{}, fmt.Errorf("failed to encrypt target: %w", err)
	}

	encryptedUsername, err := s.encrypt(cred.UserName)
	if err != nil {
		return credentialEntry{}, fmt.Errorf("failed to encrypt username: %w", err)
	}

	encryptedPassword, err := s.encrypt(cred.Password)
	if err != nil {
		return credentialEntry{}, fmt.Errorf("failed to encrypt password: %w", err)
	}

	return credentialEntry{
		Target:   encryptedTarget,
		Username: encryptedUsername,
		Password: encryptedPassword,
	}, nil
}

// cloneCred returns a defensive copy of a Cred so that internal storage and
// external callers do not share the same pointer.
func cloneCred(c *Cred) *Cred {
	if c == nil {
		return nil
	}
	dup := *c
	return &dup
}

// Get retrieves credentials from the file storage. The returned *Cred is
// always a fresh copy so the caller may freely mutate it without affecting
// other callers or the on-disk state.
func (s *credentialStorage) Get(ctx context.Context, cred *Cred) (*Cred, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if cred == nil {
		return nil, errors.New("credential cannot be nil")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	credentials, err := s.readCredentials()
	if err != nil {
		return nil, err
	}

	target := buildTargetName(cred)
	stored, ok := credentials[target]
	if !ok {
		return nil, ErrNotFound
	}

	return cloneCred(stored), nil
}

// Store saves credentials to the file storage.
//
// Lock ordering: the cross-process file lock is acquired FIRST and only then
// the in-process mutex is taken. The opposite order would let a single
// goroutine that is sleeping inside acquireFileLock starve every other
// goroutine sharing the same credentialStorage instance, since they would
// all be blocked on s.mu without ever being able to observe ctx
// cancellation.
func (s *credentialStorage) Store(ctx context.Context, cred *Cred) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if err := validateCredForStore(cred); err != nil {
		return err
	}

	releaseLock, err := s.acquireFileLock(ctx)
	if err != nil {
		return err
	}
	defer releaseLock()

	s.mu.Lock()
	defer s.mu.Unlock()

	credentials, err := s.readCredentials()
	if err != nil {
		return err
	}

	// Defensive copy: the caller retains ownership of cred and may mutate
	// it after Store returns. Without this copy a later mutation would
	// silently change what subsequent in-memory Get calls observe (until
	// the file is re-read).
	credentials[buildTargetName(cred)] = cloneCred(cred)
	return s.writeCredentials(credentials)
}

// Erase removes credentials from the file storage. The same lock-ordering
// invariant as Store applies: file lock first, in-process mutex second.
func (s *credentialStorage) Erase(ctx context.Context, cred *Cred) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if cred == nil {
		return errors.New("credential cannot be nil")
	}
	if cred.Server == "" {
		return errors.New("server cannot be empty")
	}

	releaseLock, err := s.acquireFileLock(ctx)
	if err != nil {
		return err
	}
	defer releaseLock()

	s.mu.Lock()
	defer s.mu.Unlock()

	credentials, err := s.readCredentials()
	if err != nil {
		return err
	}

	target := buildTargetName(cred)
	if _, ok := credentials[target]; !ok {
		return nil
	}

	delete(credentials, target)
	return s.writeCredentials(credentials)
}

// validateCredForStore performs defense-in-depth validation of credentials
// before they are written. The platform-level Store functions already
// validate inputs, but credentialStorage may be reached through other
// entry points in the future, so the checks are duplicated here.
func validateCredForStore(cred *Cred) error {
	if cred == nil {
		return errors.New("credential cannot be nil")
	}
	if cred.UserName == "" {
		return errors.New("username cannot be empty")
	}
	if cred.Password == "" {
		return errors.New("password cannot be empty")
	}
	if cred.Server == "" {
		return errors.New("server cannot be empty")
	}
	if strings.ContainsRune(cred.UserName, '\x00') {
		return errors.New("invalid username: contains null byte")
	}
	return nil
}

// Name returns the storage name
func (s *credentialStorage) Name() string {
	return "file"
}
