package term

// view_links.go resolves hyperlink hits and the underline hairline.

// hyperlinkAt resolves the OSC 8 URI under a viewport cell.
func (tv *TermView) hyperlinkAt(line, col int) string {
	if tv.Surf == nil || line < 0 || col < 0 {
		return ""
	}
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	if line >= tv.RS.Lines() || col >= tv.RS.Columns() {
		return ""
	}
	cell := tv.RS.Row(line)[col]
	if cell.Extra == nil || cell.Extra.Hyperlink == nil {
		return ""
	}
	return cell.Extra.Hyperlink.URI()
}

// linkHairline is the link underline thickness: one DIP.
func linkHairline(tv *TermView) float32 {
	return 1
}
