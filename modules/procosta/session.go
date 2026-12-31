package procosta

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/antgroup/hugescm/modules/strengthen"
	"github.com/antgroup/hugescm/pkg/version"
)

var overrideEnv = map[string]bool{
	"TERM_PROGRAM":         true,
	"TERM_PROGRAM_VERSION": true,
	"TERM":                 true,
	"COLORTERM":            true,
	"OSC7577_TOKEN":        true, // spec: the terminal MUST NOT pass on a token from its own environment — it re-adds its own mint last
	// Windows Terminal's session identity: this host is not WT, and a shell that believes it is
	// emits WT-only OSC (cmd's OSC 9001 command-not-found) that a legacy host renders as glyph text.
	"WT_SESSION":    true,
	"WT_PROFILE_ID": true,
}

// TermDefault is the TERM value exported when the profile names none; exported so pkg/app reports the same XTGETTCAP identity.
const TermDefault = "xterm-256color"

// terminalProgram is the TERM_PROGRAM identity; the init fallback is the invoking binary's basename.
var terminalProgram atomic.Pointer[string]

func init() {
	n := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	terminalProgram.Store(&n)
}

// SetTerminalProgram installs the front end's TERM_PROGRAM identity (cmd/basco → "basco", cmd/serow → "serow"); mergeEnv forces it last.
func SetTerminalProgram(name string) {
	terminalProgram.Store(&name)
}

func terminalProgramName() string {
	if p := terminalProgram.Load(); p != nil && *p != "" {
		return *p
	}
	return "terminal"
}

// TerminalProgramName is the exported read of the front end's TERM_PROGRAM identity.
func TerminalProgramName() string { return terminalProgramName() }

// FindShell resolves the platform's interactive shell (the same fallback Start applies when a spawn leaves it empty).
func FindShell() string { return findShell() }

// mergeEnv builds the shell env: inherited minus owned keys + sanitized PATH, then defaults, profile env, and the terminal identity forced LAST.
func mergeEnv(profileEnv []string) []string {
	originEnv := os.Environ()
	out := make([]string, 0, len(originEnv)+len(profileEnv)+4)
	for _, e := range originEnv {
		k, v, ok := strings.Cut(e, "=")
		if !ok || overrideEnv[k] { // basco-owned keys are re-added below
			continue
		}
		if strings.EqualFold(k, "PATH") {
			out = append(out, "PATH="+cleanupPathEnv(v))
			continue
		}
		out = append(out, e)
	}
	// capability defaults; a profile may override TERM/COLORTERM
	out = append(out, "TERM="+TermDefault, "COLORTERM=truecolor")
	// profile env overrides the above; entries without "=" drop
	for _, e := range profileEnv {
		if _, _, ok := strings.Cut(e, "="); ok {
			out = append(out, e)
		}
	}
	// terminal identity is forced LAST, overriding any profile TERM_PROGRAM*.
	// zeta's version package leaves the string empty in an uninjected build, so
	// the identity carries upstream's "dev" default rather than an empty pair.
	buildVersion := version.GetVersion()
	if buildVersion == "" {
		buildVersion = "dev"
	}
	out = append(out, "TERM_PROGRAM="+terminalProgramName(), "TERM_PROGRAM_VERSION="+buildVersion)
	return dedupEnv(out, runtime.GOOS == "windows")
}

// Session represents an active PTY session connected to a child process.
type Session struct {
	id   string
	cols uint16
	rows uint16
	// title is the spawn-time default tab title ("" keeps the frontend's generic placeholder); OSC 0/2 or a rename still overrides.
	title string

	ptmx io.ReadWriteCloser
	done <-chan struct{}
	mu   sync.Mutex
	// writeMu serializes app writers against ioLoop's reply replay on the same pty fd; only ≤PIPE_BUF writes are atomic.
	writeMu sync.Mutex

	// pid is the child shell's pid, set-once in Start before publication into m.sessions; 0 = never spawned.
	pid int
	// reapExit returns the reaped child exit code (0 clean, 1..127+ non-zero, -1 unknown); nil = never spawned.
	reapExit func() int
	// procEvents carries a hint that the process tree changed (nil = poll only).
	procEvents <-chan struct{}
	// procStop tears the platform watcher down; set-once before publication, nil = none.
	procStop func()
	// modelOwned reports that the backend already applied the output stream to the injected model.
	modelOwned bool
}

// ID returns the session capability token (the Manager-map key).
func (s *Session) ID() string { return s.id }

func (s *Session) Cols() uint16 { return s.cols }

func (s *Session) Rows() uint16 { return s.rows }

// Size returns the live PTY window size, including pixel dimensions when the backend reports them.
func (s *Session) Size() (Size, error) {
	if t, ok := s.ptmx.(*Terminal); ok {
		return t.Size()
	}
	return Size{}, errors.ErrUnsupported
}

// Title returns the spawn-time default tab title ("" = the frontend keeps its generic placeholder).
func (s *Session) Title() string { return s.title }

func (s *Session) Read(p []byte) (int, error) {
	return s.ptmx.Read(p)
}

// Write writes input, serialized by writeMu so the reply replay never splices into a paste mid-write.
func (s *Session) Write(p []byte) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.ptmx.Write(p)
}

// SetReadDeadline sets when Read fails, including a Read already in progress; zero clears it.
func (s *Session) SetReadDeadline(t time.Time) error {
	if d, ok := s.ptmx.(interface{ SetReadDeadline(time.Time) error }); ok {
		return d.SetReadDeadline(t)
	}
	return errors.ErrUnsupported
}

// Close stops the platform watcher and closes the PTY master.
func (s *Session) Close() error {
	if s.procStop != nil {
		s.procStop()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ptmx.Close()
}

// ProcessEvents returns hints that the process tree changed; nil = poll only.
func (s *Session) ProcessEvents() <-chan struct{} {
	return s.procEvents
}

func (s *Session) Done() <-chan struct{} {
	return s.done
}

func (s *Session) exitedYes() bool {
	if s.done == nil {
		return false
	}
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// Pid returns the child shell's pid, or 0 = never spawned; set-once before publication.
func (s *Session) Pid() int {
	return s.pid
}

// ExitCode returns the reaped exit code (0 clean, 1..127+ non-zero, -1 unknown); meaningful after Done() closes.
func (s *Session) ExitCode() int {
	if s.reapExit == nil {
		return -1
	}
	return s.reapExit()
}

// ModelOwned reports that the backend applied output to the injected model, so Read yields a
// redundant copy to drain rather than bytes to parse.
func (s *Session) ModelOwned() bool { return s.modelOwned }

// Resize updates the PTY window size; cellW/cellH are per-cell device pixels so TIOCGWINSZ reports text-area pixels (0/0 = none).
func (s *Session) Resize(cols, rows, cellW, cellH uint16) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.setWinsize(cols, rows, cellW, cellH); err != nil {
		return fmt.Errorf("resize pty: %w", err)
	}
	s.cols = cols
	s.rows = rows
	return nil
}

// Manager manages multiple PTY sessions, one per terminal tab.
type Manager struct {
	// sessions is keyed by capability token; the value is the SessionPort seam so callers never unwrap the transport.
	sessions map[string]SessionPort
	mu       sync.Mutex

	usePipeless bool

	// verbose enables wcp.* slog traces in the ConPTY backend; no-op on non-Windows.
	verbose bool
}

func NewManager() *Manager {
	return &Manager{
		sessions: make(map[string]SessionPort),
		// Windows ConPTY default = sidecar (conhost child runs the io-loop in its own process).
		usePipeless: false,
	}
}

// SetPipeless selects the Windows ConPTY backend (false = sidecar default, true = in-process); affects subsequent spawns only.
func (m *Manager) SetPipeless(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.usePipeless = on
}

// SetVerbose toggles wcp.* slog traces in the ConPTY backend; affects subsequent spawns only.
func (m *Manager) SetVerbose(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.verbose = on
}

// startResult is one platform backend's spawn outcome.
type startResult struct {
	pty        io.ReadWriteCloser
	done       <-chan struct{}
	shell      string
	pid        int
	reapExit   func() int
	modelOwned bool
}

// Start creates a PTY session; empty shell/args take platform defaults, and an empty cwd inherits basco's.
func (m *Manager) Start(ctx context.Context, shell, cwd string, args []string, env []string, cols, rows uint16, opts ...StartOption) (*Session, error) {
	var so startOptions
	for _, opt := range opts {
		opt(&so)
	}
	id := so.token
	if id == "" {
		id = NewToken()
	}

	// startSession resolves an empty shell to the platform default so the tab title can name the actual command.
	res, err := m.startSession(ctx, shell, cwd, args, env, cols, rows, so)
	if err != nil {
		return nil, err
	}

	session := &Session{
		id:         id,
		cols:       cols,
		rows:       rows,
		title:      titleFor(res.shell, cwd),
		ptmx:       res.pty,
		done:       res.done,
		pid:        res.pid,
		reapExit:   res.reapExit,
		modelOwned: res.modelOwned,
	}
	session.startProcWatch()

	m.mu.Lock()
	m.sessions[id] = session
	m.mu.Unlock()

	return session, nil
}

func (m *Manager) Get(id string) (SessionPort, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

// GetByCap resolves an opaque capability token to its session so the call site never handles the guessable "pty-N" form.
func (m *Manager) GetByCap(capName string) (SessionPort, bool) {
	return m.Get(capName)
}

// CwdOf returns the live working directory of the child shell (Linux /proc, mac libproc; "" on any miss).
func (m *Manager) CwdOf(id string) string {
	s, ok := m.Get(id)
	if !ok {
		return ""
	}
	// a remote lane has no local cwd concept
	ls, ok := s.(*Session)
	if !ok || ls.pid == 0 {
		return ""
	}
	select {
	case <-ls.Done():
		// shell exited: its pid may be reused, so don't read a stranger's cwd
		return ""
	default:
	}
	return strengthen.ProcCwd(ls.pid)
}

// InspectOf resolves a session by id and returns its live foreground-process snapshot; unknown id or never-spawned = Available=false.
func (m *Manager) InspectOf(id string) InspectInfo {
	s, ok := m.Get(id)
	if !ok {
		return InspectInfo{}
	}
	// pid==0 is a local-session concern; a remote lane answers for itself through Inspect.
	if ls, isLocal := s.(*Session); isLocal && ls.pid == 0 {
		return InspectInfo{}
	}
	return s.Inspect()
}

// NewToken mints an unguessable 128-bit session capability (base64url, no padding), doubling as the Manager-map key.
func NewToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	// The leading letter keeps an opaque id from parsing as a command-line flag.
	return "s" + base64.RawURLEncoding.EncodeToString(b[:])
}

func (m *Manager) List() []SessionPort {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SessionPort, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	return out
}

func (m *Manager) Remove(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok {
		_ = s.Close() // best-effort close
		delete(m.sessions, id)
	}
}

// Forget drops the bookkeeping entry without closing (a stale entry makes GetByCap hand out a dying session).
func (m *Manager) Forget(id string) {
	m.mu.Lock()
	delete(m.sessions, id)
	m.mu.Unlock()
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		_ = s.Close() // best-effort close
	}
	m.sessions = nil
}

func resolveCWD(cwd string) (string, error) {
	if cwd == "" {
		return "", nil
	}
	return strengthen.PathResolve(cwd)
}

// ResolveCWD is the exported probe: expand "~"/$VAR and stat the result so a host can pre-flight a spawn cwd.
func ResolveCWD(cwd string) (string, error) {
	return resolveCWD(cwd)
}

// titleFor builds a default tab title from shell basename + $HOME-contracted cwd (e.g. "zsh ~/projects"); "" keeps the generic placeholder.
func titleFor(shell, cwd string) string {
	base := filepath.Base(shell)
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = ""
	}
	if runtime.GOOS == "windows" && base != "" && strings.HasSuffix(strings.ToLower(base), ".exe") {
		base = base[:len(base)-len(".exe")]
	}

	wd, err := resolveCWD(cwd)
	if err != nil || wd == "" {
		wd = ""
	} else {
		wd = contractHome(wd)
	}

	switch {
	case base != "" && wd != "":
		return base + " " + wd
	case base != "":
		return base
	case wd != "":
		return wd
	default:
		return ""
	}
}

// NoVendorBannerArgs prepends -NoLogo for the powershell family (pwsh's banner FailFast's below 137 cols); never appends, so -File stays intact.
func NoVendorBannerArgs(shell string, args []string) []string {
	if !powershellFamily(shell) {
		return args
	}
	for _, a := range args {
		switch switchName(a) {
		case "nologo", "logo", "nl":
			return args
		}
	}
	out := make([]string, 0, len(args)+1)
	out = append(out, "-NoLogo")
	return append(out, args...)
}

// powershellFamily matches pwsh/powershell across slashes/casing/".exe".
func powershellFamily(shell string) bool {
	n := strings.ToLower(strings.ReplaceAll(shell, "\\", "/"))
	if i := strings.LastIndexByte(n, '/'); i >= 0 {
		n = n[i+1:]
	}
	n, _ = strings.CutSuffix(n, ".exe")
	return n == "pwsh" || n == "powershell"
}

// switchName reduces one argv item to a lowercase switch name (leading -, / off; any ":value" tail off).
func switchName(a string) string {
	s := strings.ToLower(strings.TrimLeft(a, "-/"))
	if i := strings.IndexByte(s, ':'); i >= 0 {
		s = s[:i]
	}
	return s
}

// contractHome rewrites a leading home prefix to "~"; the trailing separator is required so "/home/meX" isn't false-prefixed.
func contractHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || p == "" {
		return p
	}
	clean := filepath.Clean(p)
	h := filepath.Clean(home)
	same := func(a, b string) bool {
		if runtime.GOOS == "windows" {
			return strings.EqualFold(a, b)
		}
		return a == b
	}
	if same(clean, h) {
		return "~"
	}
	if len(clean) > len(h) && clean[len(h)] == os.PathSeparator && same(clean[:len(h)], h) {
		return "~" + clean[len(h):]
	}
	return clean
}
