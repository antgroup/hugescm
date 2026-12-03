// Package tree holds the lazy file tree's entry model and flattening.
package tree

// Entry is one tree listing row as the backend reports it.
type Entry struct {
	Name   string
	Dir    bool
	Sparse bool
	Size   int64
}

// Row is one flattened tree row for the list view.
type Row struct {
	Path, Name        string
	Dir, Sparse, Busy bool
	Level             int
}

// Listing returns one directory's cache state.
type Listing func(dir string) (entries []Entry, loaded, busy, failed bool)

// Flatten folds open directories' listings into render rows. A failed
// directory folds back shut; a loading one carries its busy mark.
func Flatten(prefix string, entries []Entry, level int, listing Listing, open func(string) bool, closeDir func(string, bool), emit func(Row)) {
	for _, e := range entries {
		path := e.Name
		if prefix != "" {
			path = prefix + "/" + e.Name
		}
		_, loaded, busy, failed := listing(path)
		if failed {
			closeDir(path, false)
		}
		isOpen := open(path)
		emit(Row{
			Path: path, Name: e.Name, Dir: e.Dir, Sparse: e.Sparse,
			Level: level, Busy: e.Dir && isOpen && !loaded && busy && !failed,
		})
		if e.Dir && isOpen {
			if sub, subLoaded, _, _ := listing(path); subLoaded {
				Flatten(path, sub, level+1, listing, open, closeDir, emit)
			}
		}
	}
}
