package transfer

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

const (
	maxListingEntries = 32768
	maxListingDepth   = 64
)

type inodeGroup struct {
	dev, ino uint64
}

type listing struct {
	items        []ftc
	firstOfGroup []int
	groupOfEntry []int
	groupMembers [][]int
	groups       map[inodeGroup]int
	limitErr     *transferError
}

type listingItem struct {
	err *transferError
	ftc ftc
}

func listFiles(specs []fileSpec, home string) []listingItem {
	var errs []listingItem
	l := listing{groups: make(map[inodeGroup]int)}
	for _, spec := range specs {
		path, terr := resolvePath(spec.name, home)
		if terr != nil {
			errs = append(errs, listingItem{err: terr.forFile(spec.fileID)})
			continue
		}
		meta, err := os.Lstat(path)
		if err != nil {
			errs = append(errs, listingItem{err: transferErrorFromIO(err, "Failed to read spec").forFile(spec.fileID)})
			continue
		}
		if !pathReadable(path, meta) {
			errs = append(errs, listingItem{err: newTransferError("EPERM", "No permission to read spec").forFile(spec.fileID)})
			continue
		}
		if terr := l.addDepth(spec.fileID, path, meta, "", 0); terr != nil {
			if terr != l.limitErr {
				errs = append(errs, listingItem{err: terr.forFile(spec.fileID)})
			}
		}
	}
	if l.limitErr != nil {
		errs = append(errs, listingItem{err: l.limitErr})
	}
	l.resolveLinks()
	out := make([]listingItem, 0, len(errs)+len(l.items))
	out = append(out, errs...)
	for i := range l.items {
		out = append(out, listingItem{ftc: l.items[i]})
	}
	return out
}

func (l *listing) addDepth(fileID, path string, meta os.FileInfo, parent string, depth int) *transferError {
	if depth > maxListingDepth {
		return newTransferError("EINVAL", "Directory tree too deep").forFile(fileID)
	}
	if len(l.items) >= maxListingEntries {
		return l.overLimit(fileID)
	}
	if !validUTF8Path(path) {
		return newTransferError("EINVAL", "Path is not valid UTF-8")
	}
	mode := meta.Mode()
	var ftype fileKind
	switch {
	case mode&os.ModeSymlink != 0:
		ftype = fileSymlink
	case mode.IsDir():
		ftype = fileDirectory
	case mode.IsRegular():
		ftype = fileRegular
	default:
		return newTransferError("EINVAL", "Not a valid filetype")
	}
	status := strconv.Itoa(len(l.items))
	item := newFtc(actFile, "")
	item.fileID = fileID
	item.status = status
	item.name = path
	item.mtime = meta.ModTime().UnixNano()
	item.permissions = int64(modeBits(meta))
	item.size = meta.Size()
	item.ftype = ftype
	item.parent = parent
	index := len(l.items)
	l.items = append(l.items, item)
	keyDev, keyIno := inodeKey(path, meta)
	key := inodeGroup{dev: keyDev, ino: keyIno}
	nextGroup := len(l.firstOfGroup)
	group, ok := l.groups[key]
	if !ok {
		group = nextGroup
		l.groups[key] = group
		l.firstOfGroup = append(l.firstOfGroup, index)
		l.groupMembers = append(l.groupMembers, nil)
	}
	l.groupOfEntry = append(l.groupOfEntry, group)
	l.groupMembers[group] = append(l.groupMembers[group], index)
	if ftype == fileDirectory {
		l.addDirectory(fileID, path, status, depth)
	}
	return nil
}

func (l *listing) overLimit(fileID string) *transferError {
	if l.limitErr == nil {
		l.limitErr = newTransferError("ENOSPC", "Too many files to list").forFile(fileID)
	}
	return l.limitErr
}

func (l *listing) addDirectory(fileID, path, parent string, depth int) {
	if depth >= maxListingDepth {
		if l.limitErr == nil {
			l.limitErr = newTransferError("EINVAL", "Directory tree too deep").forFile(fileID)
		}
		return
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return
	}
	children := make([]string, 0, len(entries))
	for _, e := range entries {
		children = append(children, filepath.Join(path, e.Name()))
	}
	sort.Strings(children)
	for _, child := range children {
		if len(l.items) >= maxListingEntries {
			l.overLimit(fileID)
			return
		}
		meta, err := os.Lstat(child)
		if err != nil {
			continue
		}
		if terr := l.addDepth(fileID, child, meta, parent, depth+1); terr != nil && l.limitErr != nil {
			return
		}
	}
}

func (l *listing) resolveLinks() {
	for group := 0; group < len(l.firstOfGroup); group++ {
		base := l.firstOfGroup[group]
		if l.items[base].ftype == fileSymlink {
			if target, ok := l.symlinkTargetIndex(l.items[base].name); ok {
				l.items[base].data = []byte(l.items[target].status)
			}
		}
		if l.items[base].ftype != fileRegular {
			continue
		}
		baseStatus := l.items[base].status
		for _, index := range l.groupMembers[group] {
			if index != base && l.items[index].ftype == fileRegular {
				l.items[index].ftype = fileLink
				l.items[index].data = []byte(baseStatus)
			}
		}
	}
}

func (l *listing) symlinkTargetIndex(name string) (int, bool) {
	realPath, err := filepath.EvalSymlinks(name)
	if err != nil {
		return 0, false
	}
	meta, err := os.Lstat(realPath)
	if err != nil {
		return 0, false
	}
	dev, ino := inodeKey(realPath, meta)
	group, ok := l.groups[inodeGroup{dev: dev, ino: ino}]
	if !ok {
		return 0, false
	}
	index := l.firstOfGroup[group]
	if l.items[index].ftype == fileSymlink {
		return 0, false
	}
	return index, true
}
