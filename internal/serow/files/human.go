package files

import "fmt"

// HumanSize formats a byte count with one decimal.
func HumanSize(n int64) string {
	const kb, mb = 1024, 1024 * 1024
	switch {
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/mb)
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/kb)
	case n == 1:
		return "1 B"
	default:
		return fmt.Sprintf("%d B", n)
	}
}
