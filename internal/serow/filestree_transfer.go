package serow

// filestree_transfer.go — Cut, Copy and Paste on the Files tree. The
// clipboard carries a custom MIME with the repository-relative paths,
// plus the absolute paths as text for other apps; paste copies or moves
// them into the target directory through the fenced worktree root.

import (
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/worktree"
)

// transferFilesFormat is the clipboard MIME a serow file copy rides.
const transferFilesFormat transfer.Format = "application/vnd.serow.files+json"

// The native clipboard calls are variables so tests can stand in for the
// main loop the headless tester cannot service from inside an input
// handler. Production calls mygo's, synchronously, as the reference
// explorer does.
var (
	clipboardWrite = mygo.Clipboard.Write
	clipboardRead  = mygo.Clipboard.ReadFormat
)

// fileTransfer is the clipboard payload.
type fileTransfer struct {
	Root  string   `json:"root"` // the repository the paths are relative to
	Paths []string `json:"paths"`
	Cut   bool     `json:"cut"`
}

// copyFiles puts paths on the clipboard. Cut marks a move on paste.
func (a *App) copyFiles(paths []string, cut bool) {
	root := a.repoRoot()
	if root == "" || len(paths) == 0 {
		return
	}
	raw, err := json.Marshal(fileTransfer{Root: root, Paths: append([]string(nil), paths...), Cut: cut})
	if err != nil {
		a.toast("error", i18n.Sprintf("Copy: %s", err.Error()))
		return
	}
	text := make([]string, len(paths))
	for i, p := range paths {
		text[i] = filepath.Join(root, filepath.FromSlash(p))
	}
	// Clipboard.Write is safe from any goroutine and runs inline on the
	// main thread, which is where the keys and menus call this.
	if err := clipboardWrite(transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.Text, []byte(strings.Join(text, "\n"))),
		transfer.Bytes(transferFilesFormat, raw),
	))); err != nil {
		a.toast("error", i18n.Sprintf("Copy: %s", err.Error()))
		return
	}
	if cut {
		if len(paths) == 1 {
			a.toast("info", i18n.Sprintf("Cut %s", paths[0]))
		} else {
			a.toast("info", i18n.Sprintf("Cut %d items", len(paths)))
		}
	}
}

// clipboardFile reads serow's payload off the clipboard. ok is false
// when there is none or it names another repository, so the Paste verb
// hides exactly as the reference explorer's does.
func (a *App) clipboardFile() (fileTransfer, bool) {
	payload, ok := readFileTransfer()
	if !ok || payload.Root != a.repoRoot() {
		return fileTransfer{}, false
	}
	return payload, true
}

// readFileTransfer reads and parses the payload, whoever its repository.
func readFileTransfer() (fileTransfer, bool) {
	raw, err := clipboardRead(transferFilesFormat)
	if err != nil {
		return fileTransfer{}, false
	}
	var payload fileTransfer
	if json.Unmarshal(raw, &payload) != nil || payload.Root == "" || len(payload.Paths) == 0 {
		return fileTransfer{}, false
	}
	return payload, true
}

// pasteInto copies or moves the clipboard's files into dir.
func (a *App) pasteInto(t *workspaceTab, dir string) {
	if t == nil {
		return
	}
	payload, ok := readFileTransfer()
	if !ok {
		a.toast("info", "The clipboard holds no files to paste")
		return
	}
	if payload.Root != a.repoRoot() {
		a.toast("info", "Those files come from another repository")
		return
	}
	if payload.Cut {
		// A move must not abandon unsaved text on either side.
		for _, p := range payload.Paths {
			if a.blockDirty(t, p) {
				return
			}
		}
	}
	a.startPaste(t, payload, dir)
}

// startPaste runs the batch off the frame and parks its landing.
func (a *App) startPaste(t *workspaceTab, payload fileTransfer, dir string) {
	root := t.root
	if root == "" {
		return
	}
	go func() {
		moves, err := pasteFiles(root, payload, dir)
		a.mu.Lock()
		a.fileOpResult = &fileOpResult{kind: fileOpPaste, root: root, base: dir, target: dir, moves: moves, err: err}
		a.mu.Unlock()
		a.wake()
	}()
}

// pasteFiles copies or moves each path into dir, naming collisions by
// the verb's own refusal.
func pasteFiles(root string, payload fileTransfer, dir string) (moves [][2]string, err error) {
	r, err := worktree.Open(root)
	if err != nil {
		return nil, err
	}
	defer r.Close() //nolint:errcheck
	for _, src := range payload.Paths {
		rel, rerr := worktree.Rel(src)
		if rerr != nil {
			return moves, rerr
		}
		target := joinRel(dir, path.Base(rel))
		if target == rel {
			continue // pasting beside itself is a no-op
		}
		if payload.Cut {
			rerr = r.Move(rel, target)
		} else {
			rerr = r.Copy(rel, target)
		}
		if rerr != nil {
			return moves, fmt.Errorf("%s: %w", path.Base(rel), rerr)
		}
		moves = append(moves, [2]string{rel, target})
	}
	return moves, nil
}

// pasteDir answers where a paste under a row lands: a directory itself,
// a file's parent, the repository root for none.
func pasteDir(p string, dir bool) string {
	if p == "" {
		return ""
	}
	if dir {
		return p
	}
	return parentDir(p)
}
