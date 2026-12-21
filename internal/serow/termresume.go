package serow

// termresume.go owns the host half of the OSC 7577 Program Resume
// Protocol: the per-PTY token, the record store (beside serow.toml) and
// the restore helpers. The surface judges and validates reports; this
// file stores accepted records, drops them when a user closes a shell,
// and keeps surviving records across a reboot.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/antgroup/hugescm/modules/procosta"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

const (
	resumeStoreFile = "program-resume.json"
	resumeJobDir    = "program-resume-jobs"
	resumeMaxRecs   = 16
)

type resumeRecord struct {
	Pid      int64    `json:"pid"`
	Time     int64    `json:"time"`
	Argv     []string `json:"argv"`
	Cwd      string   `json:"cwd,omitempty"`
	UID      int      `json:"uid"`
	OwnerCwd string   `json:"ownercwd,omitempty"`
	Started  int64    `json:"started,omitempty"`
	PPid     int64    `json:"ppid,omitempty"`
	Session  string   `json:"-"`
}

type resumeStore struct {
	mu      sync.Mutex
	saveMu  sync.Mutex
	path    string
	jobDir  string
	uid     int
	records map[int64]*resumeRecord
	order   []int64
}

type resumeFileData struct {
	Version int            `json:"version"`
	Records []resumeRecord `json:"records"`
}

func newResumeStore() *resumeStore {
	s := &resumeStore{uid: os.Getuid(), records: map[int64]*resumeRecord{}}
	if path, err := configFilePath(); err == nil && path != "" {
		dir := filepath.Dir(path)
		s.path = filepath.Join(dir, resumeStoreFile)
		s.jobDir = filepath.Join(dir, resumeJobDir)
	}
	s.load()
	return s
}

// resume returns the process-wide resume store, built once per app.
func (a *App) resumeStore() *resumeStore {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.resume == nil {
		a.resume = newResumeStore()
	}
	return a.resume
}

// resumeToken mints this shell's OSC 7577 token, or "" when the feature
// is off or the host is elevated (a root terminal SHOULD NOT resume).
func (a *App) resumeToken() string {
	if a.newWindow || hostElevated() {
		return ""
	}
	a.mu.Lock()
	on := a.termProgramResume
	a.mu.Unlock()
	if !on {
		return ""
	}
	return procosta.NewToken()
}

// resumeDeliver applies one judged report from a surface.
func (a *App) resumeDeliver(session string, read crosswords.ProgramResumeRead) {
	if session == "" || read.Verdict == crosswords.ProgramResumeIgnore {
		return
	}
	s := a.resumeStore()
	rep := read.Report
	pid := rep.Pid
	if read.Verdict == crosswords.ProgramResumeReject {
		s.mu.Lock()
		if rec := s.records[pid]; rec != nil && rec.Session == session {
			s.removeLocked(pid)
			s.persistLocked()
		}
		s.mu.Unlock()
		return
	}
	if rep.Clear {
		s.mu.Lock()
		if rec := s.records[pid]; rec != nil && rec.Session == session {
			s.removeLocked(pid)
			s.persistLocked()
		}
		s.mu.Unlock()
		return
	}
	if len(rep.Argv) == 0 || !pidAcceptable(pid) {
		return
	}
	snap := procSnapshot(pid)
	rec := &resumeRecord{
		Pid: pid, Time: rep.Time, Argv: append([]string(nil), rep.Argv...),
		Cwd: rep.Cwd, UID: s.uid, Started: snap.started, PPid: snap.ppid,
		Session: session,
	}
	if rep.Cwd == "" {
		rec.OwnerCwd = snap.cwd
	}
	s.mu.Lock()
	if old := s.records[pid]; old != nil {
		if old.Session != session && old.Started == snap.started {
			s.mu.Unlock()
			return
		}
	} else {
		if len(s.order) >= resumeMaxRecs {
			s.removeLocked(s.order[0])
		}
		s.order = append(s.order, pid)
	}
	s.records[pid] = rec
	s.persistLocked()
	s.mu.Unlock()
}

// resumeDrop removes every record owned by a shell the user closed.
func (a *App) resumeDrop(session string) {
	if session == "" {
		return
	}
	s := a.resumeStore()
	s.mu.Lock()
	removed := false
	keep := s.order[:0]
	for _, pid := range s.order {
		rec := s.records[pid]
		if rec != nil && rec.Session == session {
			delete(s.records, pid)
			removed = true
			continue
		}
		keep = append(keep, pid)
	}
	s.order = keep
	if removed {
		s.persistLocked()
	}
	s.mu.Unlock()
}

// resumePending returns the records a fresh launch may restore.
func (a *App) resumePending() []resumeRecord {
	a.mu.Lock()
	on := a.termProgramResume
	a.mu.Unlock()
	if a.newWindow || !on || hostElevated() {
		return nil
	}
	s := a.resumeStore()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]resumeRecord, 0, len(s.order))
	for _, pid := range s.order {
		rec := s.records[pid]
		if rec != nil && len(rec.Argv) > 0 && rec.UID == s.uid {
			out = append(out, *rec)
		}
	}
	// Prefer ancestors: drop a record whose parent also has a record.
	has := make(map[int64]bool, len(out))
	for _, r := range out {
		has[r.Pid] = true
	}
	kept := out[:0]
	for _, r := range out {
		if has[r.PPid] && r.PPid != r.Pid {
			continue
		}
		kept = append(kept, r)
	}
	return kept
}

// resumeFlush writes the store synchronously (the app-exit lane).
func (a *App) resumeFlush() {
	if a.newWindow {
		return
	}
	a.mu.Lock()
	s := a.resume
	a.mu.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	s.persistLocked()
	s.mu.Unlock()
}

func (s *resumeStore) removeLocked(pid int64) {
	delete(s.records, pid)
	for i, v := range s.order {
		if v == pid {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
}

func (s *resumeStore) persistLocked() {
	if s.path == "" {
		return
	}
	out := resumeFileData{Version: 1}
	for _, pid := range s.order {
		if rec := s.records[pid]; rec != nil {
			out.Records = append(out.Records, *rec)
		}
	}
	body, err := json.Marshal(out)
	if err != nil {
		log.Printf("resume store marshal: %v", err)
		return
	}
	path := s.path
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		log.Printf("resume store write: %v", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		log.Printf("resume store rename: %v", err)
	}
}

func (s *resumeStore) load() {
	if s.path == "" {
		return
	}
	info, err := os.Stat(s.path)
	if err != nil || info.Size() > 1<<20 {
		return
	}
	body, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var data resumeFileData
	if err := json.Unmarshal(body, &data); err != nil || data.Version != 1 {
		return
	}
	for i := range data.Records {
		rec := data.Records[i]
		if rec.Pid == 0 || len(rec.Argv) == 0 || rec.UID != s.uid {
			continue
		}
		if _, dup := s.records[rec.Pid]; dup {
			continue
		}
		if len(s.order) >= resumeMaxRecs {
			break
		}
		s.records[rec.Pid] = &rec
		s.order = append(s.order, rec.Pid)
	}
}

// resumeRestoreCwd validates a record for the restoring user and picks
// its cwd: the report's cwd wins (and a vanished one refuses resume);
// the accept-time snapshot falls back to the caller's seed directory.
func resumeRestoreCwd(rec resumeRecord) (cwd string, fromReport bool, err error) {
	if len(rec.Argv) == 0 {
		return "", false, errors.New("empty command")
	}
	if rec.UID != os.Getuid() {
		return "", false, errors.New("record belongs to another user")
	}
	cwd, fromReport = rec.Cwd, rec.Cwd != ""
	if !fromReport {
		cwd = rec.OwnerCwd
	}
	if cwd != "" {
		info, statErr := os.Stat(cwd)
		if statErr != nil || !info.IsDir() {
			if fromReport {
				return "", false, fmt.Errorf("cwd %q is gone", cwd)
			}
			return "", false, nil
		}
	}
	return cwd, fromReport, nil
}

// resumeJobFile lays the argv as pure data beside the config and returns
// the reader line typed into an interactive shell.
func (s *resumeStore) resumeJobFile(shell string, rec resumeRecord) (path, line string, ok bool) {
	if s.jobDir == "" {
		return "", "", false
	}
	line = resumeJobLine(shell)
	if line == "" {
		return "", "", false
	}
	if err := os.MkdirAll(s.jobDir, 0o700); err != nil {
		return "", "", false
	}
	path = filepath.Join(s.jobDir, fmt.Sprintf("resume-%d-%d.cmd", rec.Pid, rec.Time))
	var sb strings.Builder
	for _, a := range rec.Argv {
		sb.WriteString(a)
		sb.WriteString("\n")
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o600); err != nil {
		return "", "", false
	}
	return path, line, true
}

func resumeJobLine(shell string) string {
	base := strings.TrimSuffix(filepath.Base(shell), ".exe")
	switch base {
	case "sh", "bash", "dash", "ksh", "mksh", "ash", "zsh":
		return `_f="$OSC7577_RESUME_FILE";unset OSC7577_RESUME_FILE;set --;` +
			`while IFS= read -r _a || [ -n "$_a" ]; do set -- "$@" "$_a"; done < "$_f";` +
			`rm -f "$_f";unset _f _a;command "$@"`
	case "fish":
		return `set -l _f $OSC7577_RESUME_FILE;set -e OSC7577_RESUME_FILE;set -l _args;` +
			`while read -l _a; set -a _args $_a;end < $_f;` +
			`rm -f $_f;command $_args`
	}
	return ""
}

// resumeWrapArgv returns the shell-wrapped argv (`exec "$@"` with the
// stored argv as data), or nil when the shell is not a $@ family.
func resumeWrapArgv(shell string, profileArgs, argv []string) []string {
	base := strings.TrimSuffix(filepath.Base(shell), ".exe")
	switch base {
	case "sh", "bash", "dash", "ksh", "mksh", "ash", "zsh":
	default:
		return nil
	}
	wrap := make([]string, 0, len(profileArgs)+3+len(argv))
	wrap = append(wrap, profileArgs...)
	wrap = append(wrap, "-c", `exec "$@"`, base)
	return append(wrap, argv...)
}

// resumeConsume drops a restored record once its shell has started; the
// resumed program reports again under its new pid.
func (a *App) resumeConsume(pid int64) {
	s := a.resumeStore()
	s.mu.Lock()
	if s.records[pid] != nil {
		s.removeLocked(pid)
		s.persistLocked()
	}
	s.mu.Unlock()
}
