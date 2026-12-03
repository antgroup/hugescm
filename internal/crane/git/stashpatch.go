package git

// stashpatch.go parses the stash patch the views render.

import "github.com/egoist/mygo/ui/editor"

// StashFileDiff is one file's slice of a stash patch.
type StashFileDiff struct {
	Path       string // the file's show name (new name, else old)
	Patch      editor.FilePatch
	Ed         *editor.DiffState
	Binary     bool
	Adds, Dels int
}

// ParseStashPatch splits a stash patch into per-file diffs.
func ParseStashPatch(text string) ([]*StashFileDiff, int, int, error) {
	patches, err := editor.ParsePatch(text)
	if err != nil {
		return nil, 0, 0, err
	}
	out, adds, dels := make([]*StashFileDiff, 0, len(patches)), 0, 0
	for _, p := range patches {
		s := &StashFileDiff{
			Path:   p.NewName,
			Patch:  p,
			Binary: p.Binary,
		}
		if s.Path == "" {
			s.Path = p.OldName
		}
		for _, h := range p.Hunks {
			for _, l := range h.Lines {
				switch {
				case l != "" && l[0] == '+':
					adds++
					s.Adds++
				case l != "" && l[0] == '-':
					dels++
					s.Dels++
				}
			}
		}
		out = append(out, s)
	}
	return out, adds, dels, nil
}
