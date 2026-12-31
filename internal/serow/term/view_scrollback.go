package term

// TrimScrollback caps live scrollback history to limit lines.
func (tv *View) TrimScrollback(limit int) {
	if tv == nil || tv.Surf == nil || limit <= 0 {
		return
	}
	tv.Surf.TrimHistoryTo(limit)
	tv.scheduleRepaint()
}
