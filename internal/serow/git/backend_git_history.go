package git

// backend_git_history.go is the git backend's history, blame, ref
// decoration and log parsing half.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/antgroup/hugescm/modules/command"
)

func (b *GitBackend) Commits(ctx context.Context, q CommitQuery) ([]CommitRow, error) {
	if q.Limit <= 0 {
		return nil, nil
	}
	if q.Text == "" {
		out, err := b.gitOut(ctx, "log", "--date-order", "--parents",
			fmt.Sprintf("--skip=%d", max(q.Skip, 0)),
			fmt.Sprintf("--max-count=%d", q.Limit),
			"--pretty=format:%H%x1f%P%x1f%an%x1f%at%x1f%s%x1f%b%x1e")
		if err != nil {
			// An unborn HEAD has no history: probe the ref rather than
			// read git's stderr wording, and show the empty graph.
			if !b.headExists(ctx) {
				return nil, nil
			}
			return nil, err
		}
		return parseGitLog(out), nil
	}
	return b.searchCommits(ctx, q)
}

// searchCommits streams HEAD's log and filters message, author and hash
// prefix in Go, so the page keeps the unfiltered walk's exact order and
// Skip counts matches. It stops reading once the page fills; closing the
// pipe ends git. A hash prefix is just another match, which keeps typing
// a short hash from needing a second backend probe.
func (b *GitBackend) searchCommits(ctx context.Context, q CommitQuery) ([]CommitRow, error) {
	cmd := command.New(ctx, b.root, b.gitBin, "log", "--date-order", "--parents",
		"--pretty=format:%H%x1f%P%x1f%an%x1f%at%x1f%s%x1f%b%x1e")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("git log: %v", command.FromError(err))
	}
	waited := false
	defer func() {
		_ = out.Close()
		if !waited {
			_ = cmd.Wait() // a full page closes the pipe; git's SIGPIPE is not an error here
		}
	}()
	needle := strings.ToLower(strings.TrimSpace(q.Text))
	skip := max(q.Skip, 0)
	rows := make([]CommitRow, 0, q.Limit)
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, gitRecordSep[0]); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	for sc.Scan() {
		row, ok := parseGitLogRecord(sc.Text())
		if !ok || !matchesCommit(row, needle) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		rows = append(rows, row)
		if len(rows) >= q.Limit {
			return rows, nil
		}
	}
	if err := sc.Err(); err != nil {
		if !b.headExists(ctx) {
			return nil, nil
		}
		return nil, fmt.Errorf("git log: %w", err)
	}
	_ = out.Close()
	waitErr := cmd.Wait()
	waited = true
	if waitErr != nil {
		// An unborn HEAD has no history; anything else is a real failure.
		if !b.headExists(ctx) {
			return nil, nil
		}
		return nil, fmt.Errorf("git log: %v", command.FromError(waitErr))
	}
	return rows, nil
}

// FileCommits walks HEAD for commits touching path, following renames
// with git's own --follow. --literal-pathspecs keeps a file name with
// glob or magic characters literal; --follow takes the single path, so
// the old exclude-the-directory pathspec is gone (this walk is for a
// file, not a directory).
func (b *GitBackend) FileCommits(ctx context.Context, path string, limit int) ([]CommitRow, error) {
	if limit <= 0 || path == "" {
		return nil, nil
	}
	// keep true parents; simplified walks would poison firstParent
	path = strings.TrimSuffix(path, "/") // fold a trailing slash
	// File history is a file contract: a directory walk answers empty,
	// as the old exclude-the-directory pathspec did.
	if kind, kerr := b.gitOut(ctx, "cat-file", "-t", "HEAD:"+path); kerr == nil && kind != "blob" {
		return nil, nil
	}
	out, err := b.gitOut(ctx, "--literal-pathspecs", "log", "--date-order", "--follow",
		fmt.Sprintf("--max-count=%d", limit),
		"--pretty=format:%H%x1f%P%x1f%an%x1f%at%x1f%s%x1f%b%x1e",
		"--", path)
	if err != nil {
		// The unborn probe rides Commits' own check.
		if !b.headExists(ctx) {
			return nil, nil
		}
		return nil, err
	}
	return parseGitLog(out), nil
}

// BlameFile names the last commit touching every line of path. The
// buffer text feeds --contents -, so unsaved lines answer Uncommitted
// while unchanged lines keep their commits.
func (b *GitBackend) BlameFile(ctx context.Context, path string, text []byte) ([]BlameLine, error) {
	if path == "" {
		return nil, nil
	}
	args := []string{"--literal-pathspecs", "blame", "--line-porcelain"}
	if text != nil {
		args = append(args, "--contents", "-")
	}
	args = append(args, "--", path)
	var cmd *command.Command
	if text != nil {
		cmd = command.NewFromOptions(ctx, &command.RunOpts{RepoPath: b.root, Stdin: bytes.NewReader(text)}, b.gitBin, args...)
	} else {
		cmd = command.New(ctx, b.root, b.gitBin, args...)
	}
	out, err := cmd.Output()
	if err != nil {
		// Same fallback as BlameLine: a path HEAD does not hold is local
		// when known to git, otherwise there is no annotation to show.
		if _, headErr := b.gitOut(ctx, "cat-file", "-e", "HEAD:"+path); headErr != nil {
			if known, _ := b.gitOut(ctx, "ls-files", "--cached", "--others", "--exclude-standard", "--", path); known != "" {
				return uncommittedBlameLines(len(blameTextLines(text))), nil
			}
			return nil, nil
		}
		return nil, fmt.Errorf("git blame: %v", command.FromError(err))
	}
	return parseGitBlameFile(string(out)), nil
}

// uncommittedBlameLines returns one Uncommitted entry per line.
func uncommittedBlameLines(n int) []BlameLine {
	if n <= 0 {
		return nil
	}
	out := make([]BlameLine, n)
	for i := range out {
		out[i] = BlameLine{Uncommitted: true}
	}
	return out
}

// parseGitBlameFile reads --line-porcelain for every line. Each line
// carries a header row (hash, original line, final line, count) followed
// by metadata; content rows start with a tab.
func parseGitBlameFile(out string) []BlameLine {
	rows := strings.Split(out, "\n")
	var lines []BlameLine
	cur := -1
	for _, row := range rows {
		if row == "" || strings.HasPrefix(row, "\t") {
			continue
		}
		fields := strings.Fields(row)
		// A header is "<sha> <orig> <final> [<count>]": --line-porcelain
		// omits the count when it is one.
		if len(fields) == 3 || len(fields) == 4 {
			if len(fields) >= 3 && blameHex(fields[0]) {
				orig, e1 := strconv.Atoi(fields[1])
				final, e2 := strconv.Atoi(fields[2])
				if e1 == nil && orig >= 0 && e2 == nil && final > 0 {
					idx := final - 1
					for len(lines) <= idx {
						lines = append(lines, BlameLine{})
					}
					if strings.Trim(fields[0], "0") == "" {
						lines[idx] = BlameLine{Uncommitted: true}
					} else {
						lines[idx] = BlameLine{Hash: fields[0]}
					}
					cur = idx
					continue
				}
			}
		}
		if cur < 0 || cur >= len(lines) {
			continue
		}
		key, val, _ := strings.Cut(row, " ")
		switch key {
		case "author":
			lines[cur].Author = val
		case "summary":
			lines[cur].Summary = val
		case "author-time":
			if sec, err := strconv.ParseInt(val, 10, 64); err == nil {
				lines[cur].When = time.Unix(sec, 0)
			}
		}
	}
	for len(lines) > 0 && lines[len(lines)-1] == (BlameLine{}) {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// blameHex reports whether s is a non-empty hexadecimal object id.
func blameHex(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// BlameLine names the last commit touching one line. The buffer text
// feeds --contents -, so an unsaved edit blames the line the face shows
// (git answers a zero hash for a line HEAD never held).
func (b *GitBackend) BlameLine(ctx context.Context, path string, line int, text []byte) (BlameLine, error) {
	if path == "" || line < 0 {
		return BlameLine{}, nil
	}
	if text != nil && line >= len(blameTextLines(text)) {
		return BlameLine{}, nil // past the last line: the phantom final row
	}
	n := strconv.Itoa(line + 1)
	args := []string{"--literal-pathspecs", "blame", "--line-porcelain"}
	if text != nil {
		args = append(args, "--contents", "-")
	}
	args = append(args, "-L", n+","+n, "--", path)
	var cmd *command.Command
	if text != nil {
		cmd = command.NewFromOptions(ctx, &command.RunOpts{RepoPath: b.root, Stdin: bytes.NewReader(text)}, b.gitBin, args...)
	} else {
		cmd = command.New(ctx, b.root, b.gitBin, args...)
	}
	out, err := cmd.Output()
	if err != nil {
		// git blame refuses paths HEAD does not hold. A staged or
		// untracked file's lines are local, not a failure; a path in
		// HEAD keeps the real error.
		if _, headErr := b.gitOut(ctx, "cat-file", "-e", "HEAD:"+path); headErr != nil {
			if known, _ := b.gitOut(ctx, "ls-files", "--cached", "--others", "--exclude-standard", "--", path); known != "" {
				return BlameLine{Uncommitted: true}, nil
			}
			return BlameLine{}, nil
		}
		return BlameLine{}, fmt.Errorf("git blame: %v", command.FromError(err))
	}
	return parseGitBlame(string(out)), nil
}

// parseGitBlame reads --line-porcelain's header fields for one line.
func parseGitBlame(out string) BlameLine {
	rows := strings.Split(out, "\n")
	head := strings.Fields(rows[0])
	if len(head) == 0 {
		return BlameLine{}
	}
	if strings.Trim(head[0], "0") == "" {
		return BlameLine{Uncommitted: true} // HEAD does not hold this line
	}
	bl := BlameLine{Hash: head[0]}
	for _, row := range rows[1:] {
		key, val, _ := strings.Cut(row, " ")
		switch key {
		case "author":
			bl.Author = val
		case "summary":
			bl.Summary = val
		case "author-time":
			if sec, err := strconv.ParseInt(val, 10, 64); err == nil {
				bl.When = time.Unix(sec, 0)
			}
		}
	}
	return bl
}

// changeset diffs against it, name-status and numstat included.
const gitEmptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// CommitFiles asks git for the changeset twice — name-status for the
// letters (--no-renames keeps every row one path wide: renames read as
// they truly are, a delete plus an add), numstat for the counts — and
// joins them by path. A merge diffs against nothing here: the caller
// passes the FIRST parent as from (first-parent-relative changesets),
// or "" for a root commit, which then diffs against the empty tree.
func (b *GitBackend) CommitFiles(ctx context.Context, hash, firstParent string) ([]CommitFile, error) {
	if hash == "" {
		return nil, nil
	}
	from := firstParent
	if from == "" {
		from = gitEmptyTree
	}
	status, err := b.gitOut(ctx, "diff", "--name-status", "-z", "--no-renames", from, hash)
	if err != nil || status == "" {
		return nil, err
	}
	num, err := b.gitOut(ctx, "diff", "--numstat", "-z", "--no-renames", from, hash)
	if err != nil {
		return nil, err
	}
	return joinCommitFiles(status, num), nil
}

// joinCommitFiles merges git's two -z answers by path (status rows:
// letter, then old + new when a rename slips through; numstat rows:
// adds, dels, path — renames arrive under the NEW name there).
// joinCommitFiles merges git's two -z answers by path. Both come back
// as NUL-TERMINATED record runs (`M\x00path\x00`, `adds\tdels\tpath\x00`):
// the records are walked by INDEX, not by a shrinking field slice — the
// slice form advanced one element per record while a record owns two
// (letter + path), which fed every path back in as a bogus letter. The
// numstat pass calls --no-renames into play (the same flag rides the
// git answers above), so rename rows honestly arrive as one delete and
// one add, never a scored R record to split.
func joinCommitFiles(status, num string) []CommitFile {
	files := []CommitFile{}
	byPath := map[string]int{}
	index := func(path string) int {
		if i, ok := byPath[path]; ok {
			return i
		}
		files = append(files, CommitFile{Path: path})
		byPath[path] = len(files) - 1
		return len(files) - 1
	}
	recs := splitNUL(status)
	for i := 0; i < len(recs); i++ {
		letter := recs[i]
		i++
		if len(letter) == 0 || i >= len(recs) {
			break
		}
		fi := index(recs[i])
		files[fi].Mark = letter[:1]
	}
	recs = splitNUL(num)
	for _, line := range recs {
		adds, rest, ok1 := strings.Cut(line, "\t")
		dels, path, ok2 := strings.Cut(rest, "\t")
		if !ok1 || !ok2 {
			break
		}
		i := index(path)
		files[i].Adds = parseNumstatCount(adds)
		files[i].Dels = parseNumstatCount(dels)
	}
	return files
}

// RefDecorations maps every branch head and (peeled) tag onto its
// commit: one for-each-ref pass, tab-separated objectname / peeled
// objectname / refname. Short names are stripped by hand — for-each-ref
// grew a short-name atom only in newer gits, and the CI pins none.
func (b *GitBackend) RefDecorations(ctx context.Context) (map[string][]Ref, error) {
	out, err := b.gitOut(ctx, "for-each-ref",
		"--format=%(objectname)%09%(*objectname)%09%(refname)",
		"refs/heads", "refs/tags")
	if err != nil {
		return nil, err
	}
	refs := map[string][]Ref{}
	for line := range strings.SplitSeq(out, "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) != 3 || parts[2] == "" {
			continue
		}
		kind := RefBranch
		var name string
		switch {
		case strings.HasPrefix(parts[2], "refs/heads/"):
			name = strings.TrimPrefix(parts[2], "refs/heads/")
		case strings.HasPrefix(parts[2], "refs/tags/"):
			kind, name = RefTag, strings.TrimPrefix(parts[2], "refs/tags/")
		default:
			continue
		}
		if name == "" || name == "HEAD" {
			continue
		}
		// A lightweight tag's objectname and peeled field are the same
		// commit — appending both would chip the tag twice over.
		targets := parts[:2]
		if targets[0] == targets[1] {
			targets = targets[:1]
		}
		for _, h := range targets {
			if h == "" {
				continue
			}
			refs[h] = append(refs[h], Ref{Name: name, Kind: kind})
		}
	}
	return refs, nil
}

// parseGitLog reads --parents --pretty=format framed commits.
func parseGitLog(out string) []CommitRow {
	var rows []CommitRow
	for rec := range strings.SplitSeq(out, gitRecordSep) {
		if row, ok := parseGitLogRecord(rec); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

// parseGitLogRecord parses one %x1e-terminated log record.
func parseGitLogRecord(rec string) (CommitRow, bool) {
	if strings.TrimSpace(rec) == "" {
		return CommitRow{}, false
	}
	fields := strings.SplitN(rec, gitFieldSep, 6)
	// %b may end the record without a trailing separator when empty,
	// so five fields is a subject-only commit.
	if len(fields) < 5 {
		return CommitRow{}, false
	}
	body := ""
	if len(fields) == 6 {
		body = strings.TrimSpace(fields[5])
	}
	row := CommitRow{
		Hash:    strings.TrimSpace(fields[0]),
		Parents: strings.Fields(fields[1]),
		Author:  strings.TrimSpace(fields[2]),
		When:    time.Unix(parseDecimal(fields[3]), 0),
		Message: strings.TrimSpace(fields[4]),
		Body:    body,
	}
	if row.Hash == "" {
		return CommitRow{}, false
	}
	return row, true
}

// splitSubject cuts the message into subject and body at the first
// newline, as a one-line log does.
func splitSubject(msg string) (string, string) {
	msg = strings.TrimSpace(msg)
	if j := strings.IndexByte(msg, '\n'); j >= 0 {
		return msg[:j], strings.TrimSpace(msg[j+1:])
	}
	return msg, ""
}

// parseDecimal reads a decimal count field; malformed input counts as 0.
func parseDecimal(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n
}
