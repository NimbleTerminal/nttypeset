module nimbleterminal.dev/nttypeset

go 1.27.0

// Draws no text, with no error, unless the program also adds our rasterx fork.
retract [v0.5.0, v0.6.0]

// SVG glyph rendering fork; keep this replacement in sync with examples/go.mod.
replace github.com/srwiley/rasterx => github.com/neomantra/rasterx v0.1.1

require (
	github.com/NimbleMarkets/oksvg v0.1.7
	github.com/alecthomas/chroma/v2 v2.27.0
	github.com/go-text/typesetting v0.3.5
	github.com/srwiley/rasterx v0.0.0-20261128054241-78f2104be592
	github.com/yuin/goldmark v1.8.8
	github.com/yuin/goldmark-emoji v1.0.6
	golang.org/x/image v0.49.0
	nimbleterminal.dev/ntmediabox v0.8.0
)

require (
	github.com/dlclark/regexp2/v2 v2.14.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	nimbleterminal.dev/ntconfine v0.5.0 // indirect
	nimbleterminal.dev/ntconfine/pkg/confine v0.5.0 // indirect
	nimbleterminal.dev/ntmediabox/pkg/mediabox v0.8.0 // indirect
)
