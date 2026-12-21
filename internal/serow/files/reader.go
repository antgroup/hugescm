package files

// reader.go — the Files reader's data model: one document per picked
// path (worktree-first text, else the committed blob, or a guard state)
// and the media classification a binary or sniffed binary falls into
// (hex dump or decoded image). The faces that render a Doc live with
// the app; this package only folds backend answers into data.

import (
	"bytes"
	"context"
	"image"
	"path/filepath"
	"strings"

	// The raster formats the media reader accepts (the same set as
	// modules/imgview): stdlib png/jpeg/gif plus x/image's bmp/tiff/webp.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/modules/imgview"
	"github.com/antgroup/hugescm/modules/mime"
)

// MediaKind is a reader doc's surface class.
type MediaKind uint8

const (
	MediaText MediaKind = iota
	MediaHex
	MediaImage
)

// Doc is one Files reader document: worktree-first text, else the
// committed blob, or a guard state.
type Doc struct {
	Path         string
	Head         string   // the commit the tree showed when the doc landed
	Text         string   // the exact bytes read, line endings and final newline included
	Lines        []string // Text split into lines, \r stripped, the final newline's empty tail dropped
	DiffBase     string   // HEAD's text, the gutter's change-bar base ("" when HEAD lacks the path)
	FromWorktree bool     // the text is the worktree file's, not the committed blob's
	Size         int64    // the blob's real size, truncated or not
	Stamp        string   // the read bytes' hash, the save baseline while FromWorktree
	Truncated    bool
	Binary       bool
	Markdown     bool        // the rendered surface rides (MarkdownQualifier); Lines stay the source
	Media        MediaKind   // text, hex or image
	HexText      string      // Media==MediaHex: the formatted dump the editor reads
	HexCut       bool        // the dump is a labeled head (the source outran git.MaxHexBytes)
	Note         string      // Media==MediaHex: why an image fell back ("too large", "could not be decoded")
	Img          *ui.Bitmap  // Media==MediaImage: the GPU-ready bitmap
	ImgSrc       image.Image // its source, kept referenced (ui.NewBitmap's source is weak)
	ImgW, ImgH   int         // the decoded pixel size
	MIME         string      // "image/png" … (the media face's own fact)
}

// Key joins the tree's head with the picked path.
func Key(head, path string) string { return head + "\x00" + path }

// KeyPath reads the file path back out of a Key.
func KeyPath(key string) string {
	if _, after, ok := strings.Cut(key, "\x00"); ok {
		return after
	}
	return ""
}

// NewDoc folds a ReadBlob answer into a doc.
func NewDoc(path, head string, blob git.Blob) *Doc {
	doc := &Doc{Path: path, Head: head, Size: blob.Size, Stamp: git.Stamp(blob.Content),
		Truncated: blob.Truncated, Binary: blob.Binary}
	if blob.Binary || blob.Truncated {
		return doc
	}
	// Text keeps the file's own line endings; the editor's buffer is
	// built from it so a save writes them back unchanged.
	doc.Text = string(blob.Content)
	lines := strings.Split(doc.Text, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1] // the final newline is not a line
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	doc.Lines = lines
	doc.Markdown = MarkdownQualifier(path)
	return doc
}

// Baseline is the doc's save expectation: the worktree bytes' stamp
// when the text came from disk, or MissingStamp when the worktree
// lacked the path (the reader fell back to HEAD).
func (d *Doc) Baseline() string {
	if d == nil {
		return ""
	}
	if d.FromWorktree {
		return d.Stamp
	}
	return git.MissingStamp
}

// AttachMediaDoc turns a binary or sniffed binary into a hex or image
// doc.
func AttachMediaDoc(ctx context.Context, b git.RepoBackend, doc *Doc, rev string) error {
	var raw []byte
	var cut bool
	switch {
	case doc.Binary:
		blob, err := b.ReadRawAt(ctx, rev, doc.Path, git.MaxHexBytes)
		if err != nil {
			return err
		}
		if blob.Missing || len(blob.Content) == 0 {
			return nil // the binary banner stays when the bytes vanished
		}
		raw, cut = blob.Content, blob.Truncated
	case doc.Truncated:
		// Over the text cap: sniff the worktree file for a binary.
		if rev != "" {
			return nil
		}
		probe, err := b.ReadRawAt(ctx, rev, doc.Path, git.BlobSniffLen)
		if err != nil || probe.Missing || !git.PathIsBinary(probe.Content) {
			return err
		}
		blob, err := b.ReadRawAt(ctx, rev, doc.Path, git.MaxHexBytes)
		if err != nil || blob.Missing || len(blob.Content) == 0 {
			return err
		}
		doc.Truncated = false
		doc.Binary = true
		raw, cut = blob.Content, blob.Truncated
	default:
		return nil
	}
	return AttachRawMedia(doc, raw, cut)
}

// AttachRawMedia classifies bytes as an image bitmap or a hex dump.
func AttachRawMedia(doc *Doc, raw []byte, cut bool) error {
	doc.Media = MediaHex
	doc.HexText = HexDumpText(raw)
	doc.HexCut = cut
	meta := mime.Detect(raw)
	if !imgview.IsRenderable(meta) {
		return nil
	}
	if doc.Size > imgview.MaxImageBytes {
		doc.Note = "Image too large to preview — showing hex"
		return nil
	}
	cfg, _, cerr := image.DecodeConfig(bytes.NewReader(raw))
	if cerr != nil {
		doc.Note = "Image could not be decoded — showing hex"
		return nil
	}
	if ImagePixelCapExceeded(cfg.Width, cfg.Height) {
		doc.Note = "Image too large to preview — showing hex"
		return nil
	}
	img, _, derr := image.Decode(bytes.NewReader(raw))
	if derr != nil {
		doc.Note = "Image could not be decoded — showing hex"
		return nil
	}
	doc.Media = MediaImage
	doc.ImgSrc = img
	doc.Img = ui.NewBitmap(img)
	doc.ImgW, doc.ImgH = img.Bounds().Dx(), img.Bounds().Dy()
	doc.MIME = meta.String()
	doc.HexText = ""
	doc.HexCut = false
	doc.Note = ""
	return nil
}

// maxImagePixels bounds the decoded size against pixel bombs.
const maxImagePixels = 32 << 20

// ImagePixelCapExceeded reports a pixel-bomb-sized image.
func ImagePixelCapExceeded(w, h int) bool {
	return int64(w)*int64(h) > maxImagePixels
}

// MarkdownQualifier reports whether the reader renders the file.
func MarkdownQualifier(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdx":
		return true
	}
	return false
}

// FitImageRect places an iw×ih image inside area: scale down to fit
// (never up past 1:1 — a small icon keeps its pixels), centered, with
// pad breathing on every side. ok=false when the area is too small.
func FitImageRect(area ui.Rect, iw, ih int, pad float32) (ui.Rect, bool) {
	if iw <= 0 || ih <= 0 {
		return ui.Rect{}, false
	}
	availW := area.W - 2*pad
	availH := area.H - 2*pad
	if availW <= 0 || availH <= 0 {
		return ui.Rect{}, false
	}
	scale := min(availW/float32(iw), availH/float32(ih), 1)
	w, h := float32(iw)*scale, float32(ih)*scale
	return ui.Rect{
		X: area.X + (area.W-w)/2,
		Y: area.Y + (area.H-h)/2,
		W: w,
		H: h,
	}, true
}
