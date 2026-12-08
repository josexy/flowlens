package logic

import "unicode/utf8"

// TrafficCellPreviewBytes bounds text before shaping, including the ellipsis.
const TrafficCellPreviewBytes = 256

// TrafficCellPreview is only for table labels. Search, sorting and actions must
// keep using the original value, including text beyond the displayed prefix.
func TrafficCellPreview(text string) string { return PreviewPrefix(text, TrafficCellPreviewBytes) }

// PreviewPrefix returns text when it fits in maxBytes, and otherwise its
// longest prefix that ends on a rune boundary and, with "…" appended, fits
// in maxBytes. It bounds text before shaping; actions keep the original.
func PreviewPrefix(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	const ellipsis = "…"
	end := max(maxBytes-len(ellipsis), 0)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + ellipsis
}
