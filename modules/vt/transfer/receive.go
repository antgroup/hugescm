package transfer

import (
	"os"
	"path/filepath"
	"strings"
)

type sinkKind uint8

const (
	sinkNotStarted sinkKind = iota
	sinkPlain
	sinkPatch
	sinkLink
	sinkDirectory
)

// destFile is one file of an incoming transfer session.
type destFile struct {
	fileID       string
	name         string
	ftype        fileKind
	ttype        transmission
	blockSize    uint32
	mtime        *int64
	permissions  *uint32
	needsUnlink  bool
	zip          *zlibDecompressor
	zipWanted    bool
	sink         sinkKind
	plain        *os.File
	patch        *patchSink
	bytesWritten uint64
	failed       bool
	closed       bool
	linkTarget   []byte
}

func newDestFile(cmd *ftc, name string) *destFile {
	existing, err := os.Lstat(name)
	needsUnlink := err == nil && (existing.Mode()&os.ModeSymlink != 0 || linkCount(existing) > 1)
	var mtime *int64
	if cmd.mtime != -1 {
		v := cmd.mtime
		mtime = &v
	}
	var perms *uint32
	if cmd.permissions >= 0 && cmd.permissions <= 0xffffffff {
		mode := uint32(cmd.permissions) & 0o7777
		perms = &mode
	}
	sink := sinkNotStarted
	switch cmd.ftype {
	case fileDirectory:
		sink = sinkDirectory
	case fileSymlink, fileLink:
		sink = sinkLink
	}
	return &destFile{
		fileID:      cmd.fileID,
		name:        name,
		ftype:       cmd.ftype,
		ttype:       transmissionSimple,
		mtime:       mtime,
		permissions: perms,
		needsUnlink: needsUnlink,
		zipWanted:   cmd.compression == compressionZlib && cmd.ftype == fileRegular,
		sink:        sink,
		closed:      cmd.ftype == fileDirectory,
	}
}

func (d *destFile) displayName() string { return pathToProtocolString(d.name) }

func (d *destFile) cleanup() {
	if d.zip != nil {
		d.zip.Close()
		d.zip = nil
	}
	if d.plain != nil {
		_ = d.plain.Close()
		d.plain = nil
	}
	if d.patch != nil {
		d.patch.cleanup()
		d.patch = nil
	}
}

func (d *destFile) makeParentDirs() error {
	parent := filepath.Dir(d.name)
	if parent != "" {
		return os.MkdirAll(parent, 0o777)
	}
	return nil
}

func (d *destFile) unlinkExisting(force bool) {
	if force || d.needsUnlink {
		_ = os.Remove(d.name)
		d.needsUnlink = false
	}
}

func (d *destFile) writeData(files map[string]*destFile, data []byte, isLast bool) error {
	if d.ftype == fileDirectory {
		return kindErr(kindIsDir, "Cannot write data to a directory entry")
	}
	if d.closed {
		return kindErr(kindInvalid, "Cannot write to a closed file")
	}
	if d.ftype == fileSymlink || d.ftype == fileLink {
		if len(d.linkTarget)+len(data) > maxPath {
			return kindErr(kindInvalid, "Link target is longer than 4096 bytes")
		}
		d.linkTarget = append(d.linkTarget, data...)
		d.bytesWritten += uint64(len(data))
		if isLast {
			return d.createLink(files)
		}
		return nil
	}
	return d.writeRegular(data, isLast)
}

func (d *destFile) writeRegular(data []byte, isLast bool) error {
	if d.sink == sinkNotStarted {
		if err := d.makeParentDirs(); err != nil {
			return err
		}
		if d.ttype == transmissionRsync {
			d.sink = sinkPatch
			d.patch = &patchSink{target: d.name}
		} else {
			d.unlinkExisting(false)
			mode := uint32(defaultFileMode)
			if d.permissions != nil {
				mode = *d.permissions
			}
			f, err := createFile(d.name, mode)
			if err != nil {
				return err
			}
			d.sink = sinkPlain
			d.plain = f
		}
		if d.zipWanted && d.zip == nil {
			d.zip = newZlibDecompressor()
		}
	}
	if err := d.pushBytes(data, isLast); err != nil {
		return err
	}
	if isLast {
		return d.finish()
	}
	return nil
}

func (d *destFile) pushBytes(data []byte, isLast bool) error {
	switch d.sink {
	case sinkPlain:
		if d.zip != nil {
			return d.zip.decompress(data, isLast, func(chunk []byte) error {
				if err := writeAll(d.plain, chunk); err != nil {
					return err
				}
				d.bytesWritten += uint64(len(chunk))
				return nil
			})
		}
		if err := writeAll(d.plain, data); err != nil {
			return err
		}
		d.bytesWritten += uint64(len(data))
		return nil
	case sinkPatch:
		p, err := d.patch.getPatcher(d.blockSize)
		if err != nil {
			return err
		}
		if d.zip != nil {
			err = d.zip.decompress(data, isLast, func(chunk []byte) error {
				return p.update(chunk)
			})
		} else {
			err = p.update(data)
		}
		if err != nil {
			return err
		}
		d.bytesWritten = p.totalDataBytes()
		return nil
	}
	return kindErr(kindInvalid, "no writable sink")
}

func (d *destFile) finish() error {
	if d.sink == sinkPatch {
		if err := d.patch.persist(); err != nil {
			return err
		}
		if info, err := os.Stat(d.name); err == nil {
			d.bytesWritten = uint64(info.Size())
		}
	}
	if d.sink == sinkPlain && d.plain != nil {
		if err := d.plain.Close(); err != nil {
			return err
		}
		d.plain = nil
	}
	d.closed = true
	return d.applyMetadata(false)
}

func (d *destFile) createLink(files map[string]*destFile) error {
	target, err := d.linkTargetPath(files)
	if err != nil {
		return err
	}
	if err := d.makeParentDirs(); err != nil {
		return err
	}
	d.unlinkExisting(true)
	if d.ftype == fileSymlink {
		if err := os.Symlink(target, d.name); err != nil {
			return err
		}
	} else {
		if err := os.Link(target, d.name); err != nil {
			return err
		}
	}
	d.closed = true
	return d.applyMetadata(true)
}

func (d *destFile) linkTargetPath(files map[string]*destFile) (string, error) {
	text := strings.ToValidUTF8(string(d.linkTarget), "�")
	if fid, ok := strings.CutPrefix(text, "fid:"); ok {
		other, ok := files[fid]
		if !ok {
			return "", kindErr(kindInvalid, "Unknown link target type: "+fid)
		}
		if d.ftype == fileSymlink {
			base := filepath.Dir(d.name)
			if base == "" {
				base = string(filepath.Separator)
			}
			return relativePath(other.name, base), nil
		}
		return other.name, nil
	}
	if fid, ok := strings.CutPrefix(text, "fid_abs:"); ok {
		other, ok := files[fid]
		if !ok {
			return "", kindErr(kindInvalid, "Unknown link target type: "+fid)
		}
		return other.name, nil
	}
	if rest, ok := strings.CutPrefix(text, "path:"); ok {
		if filepath.IsAbs(rest) || d.ftype == fileSymlink {
			return rest, nil
		}
		base := filepath.Dir(d.name)
		if base == "" {
			base = string(filepath.Separator)
		}
		return filepath.Join(base, rest), nil
	}
	return "", kindErr(kindInvalid, "Unknown link target type: "+text)
}

func (d *destFile) applyMetadata(symlink bool) error {
	if d.permissions != nil {
		if err := setMode(d.name, *d.permissions, symlink); err != nil && !symlink {
			return err
		}
	}
	if d.mtime != nil {
		if err := setTimes(d.name, *d.mtime, symlink); err != nil && !symlink {
			return err
		}
	}
	return nil
}

// patchSink applies an rsync delta in a temporary file that replaces the target.
type patchSink struct {
	target    string
	patcher   *patcher
	tempPath  string
	persisted bool
}

func (p *patchSink) getPatcher(blockSize uint32) (*patcher, error) {
	if p.patcher != nil {
		return p.patcher, nil
	}
	dir := filepath.Dir(p.target)
	if dir == "" {
		dir = "."
	}
	tempPath := createTempPath(dir)
	out, err := createFile(tempPath, 0o600)
	if err != nil {
		return nil, err
	}
	src, err := os.Open(p.target)
	if err != nil {
		_ = out.Close()
		_ = os.Remove(tempPath)
		return nil, err
	}
	p.tempPath = tempPath
	p.patcher = newPatcher(src, out, blockSize)
	return p.patcher, nil
}

func (p *patchSink) persist() error {
	if p.patcher == nil {
		return kindErr(kindInvalid, "no patched file")
	}
	if err := p.patcher.finish(); err != nil {
		return err
	}
	if p.patcher.out != nil {
		if err := p.patcher.out.Close(); err != nil {
			return err
		}
		p.patcher.out = nil
	}
	// Windows refuses to replace a file that still has an open handle.
	if p.patcher.src != nil {
		if err := p.patcher.src.Close(); err != nil {
			return err
		}
		p.patcher.src = nil
	}
	if err := os.Rename(p.tempPath, p.target); err != nil {
		return err
	}
	p.persisted = true
	p.patcher.close()
	p.patcher = nil
	return nil
}

func (p *patchSink) cleanup() {
	if p.patcher != nil {
		p.patcher.close()
		p.patcher = nil
	}
	if !p.persisted && p.tempPath != "" {
		_ = os.Remove(p.tempPath)
		p.tempPath = ""
	}
}
