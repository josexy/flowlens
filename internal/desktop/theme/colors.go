package theme

import (
	"strings"

	s "github.com/egoist/mygo/style"
)

// URLColors color the parts of a URL shown with syntax highlighting.
type URLColors struct {
	Host, Path, QueryPunct, QueryKey, QueryValue, Hash s.Color
}

var (
	lightURLColors = URLColors{
		Host: s.Hex("#16a34a"), Path: s.Hex("#21a2df"), QueryPunct: s.Hex("#cc3333"),
		QueryKey: s.Hex("#7c3aed"), QueryValue: s.Hex("#f59e0b"), Hash: s.Hex("#ec4899"),
	}
	darkURLColors = URLColors{
		Host: s.Hex("#4ade80"), Path: s.Hex("#38bdf8"), QueryPunct: s.Hex("#f87171"),
		QueryKey: s.Hex("#a78bfa"), QueryValue: s.Hex("#fcd34d"), Hash: s.Hex("#f9a8d4"),
	}
)

// URLPalette returns the URL highlighting colors of a light or dark theme.
func URLPalette(dark bool) URLColors {
	if dark {
		return darkURLColors
	}
	return lightURLColors
}

// WebSocketColors holds the icon and tag text colors for each message direction.
type WebSocketColors struct {
	Send, SendTag, Receive, ReceiveTag s.Color
}

var (
	lightWebSocketColors = WebSocketColors{
		Send: s.Hex("#d97706"), SendTag: s.Hex("#b45309"), Receive: s.Hex("#2563eb"), ReceiveTag: s.Hex("#1d4ed8"),
	}
	darkWebSocketColors = WebSocketColors{
		Send: s.Hex("#fbbf24"), SendTag: s.Hex("#f59e0b"), Receive: s.Hex("#60a5fa"), ReceiveTag: s.Hex("#3b82f6"),
	}
)

// WebSocketPalette returns the WebSocket direction colors of a light or dark
// theme.
func WebSocketPalette(dark bool) WebSocketColors {
	if dark {
		return darkWebSocketColors
	}
	return lightWebSocketColors
}

// methodColors give each common HTTP method its own color.
var methodColors = map[string]string{
	"GET": "#16a34a", "POST": "#2563eb", "PUT": "#d97706", "DELETE": "#dc2626",
	"PATCH": "#7c3aed", "HEAD": "#0891b2", "OPTIONS": "#4f46e5", "CONNECT": "#9333ea",
}

// MethodColor returns the color of an HTTP method, slate for the others.
func MethodColor(method string) s.Color {
	if hex, ok := methodColors[strings.ToUpper(strings.TrimSpace(method))]; ok {
		return s.Hex(hex)
	}
	return s.Hex("#475569")
}
