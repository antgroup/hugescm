// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package command

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/cmd/hot/pkg/diff"
	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/diferenco"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/patchview"
	"github.com/antgroup/hugescm/modules/term"
	"github.com/antgroup/hugescm/modules/trace"
)

type Show struct {
	CWD    string `short:"C" name:"cwd" help:"Specify repository location" default:"." type:"path"`
	Commit string `arg:"" name:"commit" help:"Commit, tree or blob to show" optional:"" default:"HEAD"`
	JSON   bool   `name:"json" short:"j" help:"Output in JSON format"`
}

func (c *Show) Run(ctx context.Context, g *Globals) error {
	repoPath := git.RevParseRepoPath(ctx, c.CWD)
	trace.DbgPrint("repository location: %v", repoPath)

	// Resolve full OID + object type once. Tag is dereferenced to its
	// underlying object so the rest of the dispatch only deals with
	// commit/tree/blob.
	oid, objType, err := resolveObject(ctx, c.Commit)
	if err != nil {
		return c.failJSON("resolve object %q: %v", c.Commit, err)
	}
	trace.DbgPrint("object %s type=%s", oid, objType)

	switch objType {
	case "commit":
		return c.runCommit(ctx, repoPath, oid)
	case "tree":
		return c.runTree(ctx, oid)
	case "blob":
		return c.runBlob(ctx, oid)
	default:
		return c.failJSON("unsupported object type %q for %s", objType, oid)
	}
}

// runCommit retains the original commit-rendering behaviour: parse the
// diff produced by `git show --patch --raw` and route to patchview /
// stdout / JSON depending on flags.
func (c *Show) runCommit(ctx context.Context, repoPath, commit string) error {
	formatName, err := git.RevParseHashFormat(ctx, repoPath)
	if err != nil {
		return c.failJSON("detect hash format: %v", err)
	}
	hashFormat := git.HashFormatFromName(formatName)
	trace.DbgPrint("hash format: %s, abbrev: %d", formatName, hashFormat.HexSize())

	args := []string{
		"show",
		"--patch",
		"--raw",
		fmt.Sprintf("--abbrev=%d", hashFormat.HexSize()),
		"--full-index",
		"--find-renames=50%",
		"--format=",
		commit,
	}

	cmd := command.NewFromOptions(ctx, &command.RunOpts{
		Environ: os.Environ(),
	}, "git", args...)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return c.failJSON("create stdout pipe: %v", err)
	}
	defer stdout.Close() // nolint: errcheck

	if err := cmd.Start(); err != nil {
		return c.failJSON("start git show: %v", err)
	}

	parser := diff.NewParser(hashFormat, stdout, diff.Limits{})
	patches := []*diferenco.Patch{}
	for parser.Parse() {
		p := parser.Patch()
		if p.Patch != nil {
			patches = append(patches, p.Patch)
		}
	}
	if err := cmd.Wait(); err != nil {
		return c.failJSON("git show: %v", command.FromError(err))
	}
	if perr := parser.Err(); perr != nil {
		return c.failJSON("parse diff: %v", perr)
	}
	trace.DbgPrint("parsed %d patches", len(patches))

	if c.JSON {
		meta, _ := loadShowMetadata(ctx, commit)
		return emitShowJSON(meta, patches)
	}

	if !term.IsTerminal(os.Stdout.Fd()) {
		if len(patches) == 0 {
			fmt.Println("No changes")
			return nil
		}
		encoder := diferenco.NewUnifiedEncoder(os.Stdout, diferenco.WithVCS("git"))
		return encoder.Encode(patches)
	}

	runOpts := []patchview.Option{}
	if hdr := loadShowHeaderOption(ctx, commit, patches); hdr != nil {
		runOpts = append(runOpts, hdr)
	}
	return patchview.Run(patches, runOpts...)
}

// runTree mirrors `git ls-tree` so callers see the children of a tree.
// The JSON form is an array of entries; the human form is the same plain
// text `git ls-tree` would emit.
func (c *Show) runTree(ctx context.Context, oid string) error {
	cmd := command.NewFromOptions(ctx, &command.RunOpts{
		Environ: os.Environ(),
	}, "git", "ls-tree", "-l", oid)
	out, err := cmd.Output()
	if err != nil {
		return c.failJSON("git ls-tree %s: %v", oid, err)
	}
	if !c.JSON {
		_, _ = os.Stdout.Write(out)
		return nil
	}
	entries := parseLsTree(string(out))
	payload := struct {
		Type    string      `json:"type"`
		OID     string      `json:"oid"`
		Entries []treeEntry `json:"entries"`
	}{Type: "tree", OID: oid, Entries: entries}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(payload)
}

// runBlob prints the blob contents (text) or a metadata-only summary
// (binary). JSON mode emits a structured payload with content base64-
// encoded so binary blobs can also round-trip through the pipe.
func (c *Show) runBlob(ctx context.Context, oid string) error {
	size, err := blobSize(ctx, oid)
	if err != nil {
		return c.failJSON("inspect blob %s: %v", oid, err)
	}
	cmd := command.NewFromOptions(ctx, &command.RunOpts{
		Environ: os.Environ(),
	}, "git", "cat-file", "-p", oid)
	content, err := cmd.Output()
	if err != nil {
		return c.failJSON("git cat-file -p %s: %v", oid, err)
	}
	binary := isBinary(content)
	if !c.JSON {
		if binary {
			fmt.Fprintf(os.Stderr, "* binary blob %s, size: %d bytes\n", oid, size)
			return nil
		}
		_, _ = os.Stdout.Write(content)
		return nil
	}
	payload := struct {
		Type     string `json:"type"`
		OID      string `json:"oid"`
		Size     int64  `json:"size"`
		Binary   bool   `json:"binary"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}{Type: "blob", OID: oid, Size: size, Binary: binary}
	if binary {
		payload.Encoding = "base64"
		payload.Content = base64.StdEncoding.EncodeToString(content)
	} else {
		payload.Encoding = "utf-8"
		payload.Content = string(content)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(payload)
}

// resolveObject normalises rev to a (full OID, object type) pair. Tags
// are peeled to the underlying commit/tree/blob so callers don't have
// to handle the indirection.
func resolveObject(ctx context.Context, rev string) (string, string, error) {
	// `^{}` peels through any tag chain.
	oidCmd := command.NewFromOptions(ctx, &command.RunOpts{Environ: os.Environ()},
		"git", "rev-parse", "--verify", rev+"^{}")
	oidOut, err := oidCmd.Output()
	if err != nil {
		return "", "", err
	}
	oid := strings.TrimSpace(string(oidOut))

	typeCmd := command.NewFromOptions(ctx, &command.RunOpts{Environ: os.Environ()},
		"git", "cat-file", "-t", oid)
	typeOut, err := typeCmd.Output()
	if err != nil {
		return "", "", err
	}
	return oid, strings.TrimSpace(string(typeOut)), nil
}

// blobSize returns the blob size via `git cat-file -s`.
func blobSize(ctx context.Context, oid string) (int64, error) {
	cmd := command.NewFromOptions(ctx, &command.RunOpts{Environ: os.Environ()},
		"git", "cat-file", "-s", oid)
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
}

// isBinary applies the same first-8KiB NUL-byte heuristic git uses for
// `core.binary` detection.
func isBinary(data []byte) bool {
	limit := min(len(data), 8000)
	return bytes.IndexByte(data[:limit], 0x00) >= 0
}

type treeEntry struct {
	Mode string `json:"mode"`
	Type string `json:"type"`
	OID  string `json:"oid"`
	Size string `json:"size,omitempty"`
	Path string `json:"path"`
}

// parseLsTree parses the output of `git ls-tree -l <tree>`. Each line:
//
//	<mode> SP <type> SP <oid> [SP* <size>] TAB <path>
func parseLsTree(out string) []treeEntry {
	entries := []treeEntry{}
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			continue
		}
		before, after, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		head, path := before, after
		fields := strings.Fields(head)
		if len(fields) < 3 {
			continue
		}
		entry := treeEntry{Mode: fields[0], Type: fields[1], OID: fields[2], Path: path}
		if len(fields) >= 4 {
			entry.Size = fields[3]
		}
		entries = append(entries, entry)
	}
	return entries
}

// loadShowHeaderOption returns a patchview.Option populated with the
// commit metadata for `commit`, or nil if the metadata cannot be
// resolved. Errors are intentionally swallowed: a missing header is
// strictly better than failing the whole `hot show`.
func loadShowHeaderOption(ctx context.Context, commit string, patches []*diferenco.Patch) patchview.Option {
	// Use %H (full hash) to match `git show` / `git log` defaults; the
	// patchview will left-truncate if the terminal is too narrow.
	format := "--format=%H%x09%an <%ae>%x09%aD%x09%s"
	cmd := command.NewFromOptions(ctx, &command.RunOpts{
		Environ: os.Environ(),
	}, "git", "log", "-1", format, commit)

	out, err := cmd.Output()
	if err != nil {
		trace.DbgPrint("load show header: %v", err)
		return nil
	}

	line := strings.TrimRight(string(out), "\n")
	parts := strings.SplitN(line, "\t", 4)
	if len(parts) < 4 {
		return nil
	}
	hash, author, date, subject := parts[0], parts[1], parts[2], parts[3]

	// Add the patch summary as its own "Files:" row in the header so the
	// user gets the same +X -Y info `git show --stat` would surface, with
	// the same Addition/Deletion colors used in the file list.
	files := patchview.ColorizedPatchSummary(patchview.DefaultStyle(), patches)
	return patchview.WithCommitHeaderWithFiles(hash, author, date, subject, files)
}

// emitShowJSON serialises commit metadata plus its diff patches as a
// stable, indented JSON object. patches is normalised to `[]` so
// consumers never see `null`.
func emitShowJSON(meta *showMetadata, patches []*diferenco.Patch) error {
	if patches == nil {
		patches = []*diferenco.Patch{}
	}
	out := struct {
		Type      string             `json:"type"`
		Commit    string             `json:"commit,omitempty"`
		Parents   []string           `json:"parents,omitempty"`
		Tree      string             `json:"tree,omitempty"`
		Author    *showSignature     `json:"author,omitempty"`
		Committer *showSignature     `json:"committer,omitempty"`
		Subject   string             `json:"subject,omitempty"`
		Body      string             `json:"body,omitempty"`
		Patches   []*diferenco.Patch `json:"patches"`
	}{Type: "commit", Patches: patches}
	if meta != nil {
		out.Commit = meta.Hash
		out.Parents = meta.Parents
		out.Tree = meta.Tree
		out.Author = meta.Author
		out.Committer = meta.Committer
		out.Subject = meta.Subject
		out.Body = meta.Body
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(out)
}

// failJSON keeps the original `die`-then-return behaviour. In `--json`
// mode the human-readable error still goes to stderr; stdout is left
// untouched (instead of half-written) so callers can rely on a non-zero
// exit code to detect failure without parsing partial output.
func (c *Show) failJSON(format string, a ...any) error {
	die(format, a...)
	return fmt.Errorf(format, a...)
}

type showSignature struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Date  string `json:"date,omitempty"`
}

type showMetadata struct {
	Hash      string         `json:"commit"`
	Parents   []string       `json:"parents,omitempty"`
	Tree      string         `json:"tree,omitempty"`
	Author    *showSignature `json:"author,omitempty"`
	Committer *showSignature `json:"committer,omitempty"`
	Subject   string         `json:"subject,omitempty"`
	Body      string         `json:"body,omitempty"`
}

// loadShowMetadata pulls commit metadata via a single `git log -1`. Field
// values are separated by US (\x1f) and the record is terminated by RS
// (\x1e), so newlines inside the body don't confuse parsing.
func loadShowMetadata(ctx context.Context, commit string) (*showMetadata, error) {
	const sep = "\x1f"
	const eol = "\x1e"
	format := "--format=%H" + sep + "%P" + sep + "%T" + sep +
		"%an" + sep + "%ae" + sep + "%aI" + sep +
		"%cn" + sep + "%ce" + sep + "%cI" + sep +
		"%s" + sep + "%b" + eol
	cmd := command.NewFromOptions(ctx, &command.RunOpts{
		Environ: os.Environ(),
	}, "git", "log", "-1", format, commit)
	out, err := cmd.Output()
	if err != nil {
		trace.DbgPrint("load show metadata: %v", err)
		return nil, err
	}
	raw := string(out)
	if idx := strings.Index(raw, eol); idx >= 0 {
		raw = raw[:idx]
	}
	parts := strings.Split(raw, sep)
	if len(parts) < 11 {
		return nil, fmt.Errorf("unexpected git log output: %d fields", len(parts))
	}
	meta := &showMetadata{
		Hash:      parts[0],
		Tree:      parts[2],
		Author:    &showSignature{Name: parts[3], Email: parts[4], Date: parts[5]},
		Committer: &showSignature{Name: parts[6], Email: parts[7], Date: parts[8]},
		Subject:   parts[9],
		Body:      strings.TrimRight(parts[10], "\n"),
	}
	if p := strings.TrimSpace(parts[1]); p != "" {
		meta.Parents = strings.Split(p, " ")
	}
	return meta, nil
}
