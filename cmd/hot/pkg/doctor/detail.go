// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import (
	"bufio"
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/git"
)

// commitInfo is one commit touching the selected path.
type commitInfo struct {
	OID     string
	Date    string
	Author  string
	Subject string
}

// fileDetail is the selected file's history summary. It is built on demand so
// the main report scan stays cheap.
type fileDetail struct {
	Path             string
	Size             int64
	Revisions        int
	InHead           bool
	Kind             string
	Origin           string
	First            commitInfo // oldest
	Last             commitInfo // newest
	Sources          []string
	SourcesTruncated bool
}

const detailSourceLimit = 20

// fileDetailOf walks one path's history. The path is passed as a literal
// argument after "--", so it cannot be interpreted as a revision.
func fileDetailOf(ctx context.Context, repoPath string, f File) (*fileDetail, error) {
	d := &fileDetail{
		Path:      f.Path,
		Size:      f.Size,
		Revisions: f.Count,
		InHead:    f.InHead,
		Kind:      f.Kind,
		Origin:    f.Origin,
	}
	r, err := git.NewReader(ctx, &command.RunOpts{RepoPath: repoPath},
		"-c", "core.quotePath=false", "log", "--all", "--source",
		"--format=%S%x00%H%x00%ct%x00%an%x00%s", "--", f.Path)
	if err != nil {
		return d, err
	}
	sources := map[string]bool{}
	count := 0
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		fields := strings.SplitN(scanner.Text(), "\x00", 5)
		if len(fields) != 5 {
			continue
		}
		ci := commitInfo{
			OID:     fields[1],
			Date:    unixDate(fields[2]),
			Author:  fields[3],
			Subject: fields[4],
		}
		if count == 0 {
			d.Last = ci
		}
		d.First = ci
		if src := strings.TrimSpace(fields[0]); src != "" {
			sources[src] = true
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		_ = r.Close()
		return d, err
	}
	if err := r.Close(); err != nil {
		return d, err
	}
	d.Revisions = count
	d.Sources = make([]string, 0, len(sources))
	for src := range sources {
		d.Sources = append(d.Sources, src)
	}
	sort.Strings(d.Sources)
	if len(d.Sources) > detailSourceLimit {
		d.Sources = d.Sources[:detailSourceLimit]
		d.SourcesTruncated = true
	}
	return d, nil
}

func unixDate(raw string) string {
	sec, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return raw
	}
	return time.Unix(sec, 0).Format("2006-01-02")
}
