# nttypeset — Typesetting for Nimble Terminal

<p>
    <a href="https://pkg.go.dev/nimbleterminal.dev/nttypeset"><img src="https://pkg.go.dev/badge/nimbleterminal.dev/nttypeset.svg" alt="Go Reference"></a>
    <a href="https://github.com/NimbleTerminal/nttypeset/actions/workflows/ci.yml"><img src="https://github.com/NimbleTerminal/nttypeset/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
    <a href="./CODE_OF_CONDUCT.md"><img src="https://img.shields.io/badge/Contributor%20Covenant-2.1-4baaaa.svg" alt="Code Of Conduct"></a>
</p>

nttypeset is a Go library that lays out a `Document` of blocks and styled spans
and rasters viewports of it into `*image.RGBA`. It lays out incrementally, shapes
text with an engine that keeps bounded caches, draws through a glyph-mask
rasterizer, and reports logical selections along with link and image hit areas.
It was extracted from the `--typeset` view of
[Gloss](https://github.com/NimbleMarkets/gloss).

It draws images and nothing else. It writes nothing to a terminal; show its
output with [ntpicture](https://nimbleterminal.dev/ntpicture). The core does not
parse Markdown: the `nttypeset/goldmark` subpackage takes an already parsed
goldmark tree. Document text faces come from a `FaceSource`, and the
separate module `nimbleterminal.dev/ntfonts` supplies seven embedded OFL families
as `ntfonts.Embedded`.

```sh
go get nimbleterminal.dev/nttypeset nimbleterminal.dev/ntfonts
```

## Long documents

Implement `ChunkSource` to supply independently lay-outable AST documents, for
example conversation turns with stable `SourceID`s. `Engine.NewChunked(source)`
creates a lazy cache; `At(ctx, index, width, options)` loads just that chunk and
returns its document and incremental layout. It retains two recent chunks,
sharing the engine's bounded shaping and raster caches. First/last navigation
does not lay out the intervening history. All normal layout limits still apply
to each chunk. The host owns navigation, source storage and semantic boundaries;
keep the chunk index with anchors or selections, whose places are chunk-local.

`NewLineChunks(ctx, text, language, style)` supplies the same interface for up to
128 MiB of UTF-8 text, indexed without building the whole AST. It packs at most
256 lines and 64 KiB per chunk. Use `LineRange` and `ChunkForLine` for global
navigation, and `LayoutOptions.LineOffset` / `LineCount` for a consistent numbered
gutter. Highlighting starts afresh in each chunk; applications needing lexer or
Markdown context across boundaries should supply parsed AST chunks instead.
An individual line must fit 64 KiB and the ordinary paragraph rune limit.

## SVG rendering dependencies

`nttypeset/raster` imports `github.com/NimbleMarkets/oksvg` (`v0.1.7`) directly
and uses `rasterx` to rasterize glyph outlines and SVG glyphs embedded in fonts.
This repository pins our `rasterx` fork through a `replace` directive in both Go
modules:

```go
replace github.com/srwiley/rasterx => github.com/neomantra/rasterx v0.1.1
```

Go does not inherit replacements from dependencies, so your application gets the
upstream `rasterx` module unless you add this directive to its `go.mod` and run
`go mod tidy`. Text looks the same with either. v0.5.0 and v0.6.0 draw no text
without the fork; use v0.6.1 or later, or add the directive. The pinned release requires no sibling checkouts and applies to this
repository's native and browser builds. The `oksvg` module embeds Go font
fallbacks for text inside SVGs; these do not supply the document's `FaceSource`.

## Quick start

```go
ctx := context.Background()

// ntfonts.Embedded is the separate ntfonts module's embedded OFL subsets.
eng, _ := nttypeset.NewEngine(nttypeset.WithFonts(ntfonts.Embedded))

// A Lines document: highlighted source, one block per line.
doc, _ := nttypeset.Lines(ctx, src, "go", styles.Get("github"))

// Lay it out at 400 layout pixels wide. Nothing is laid out yet.
lay, _ := eng.Layout(doc, 400, nttypeset.LayoutOptions{})

// Raster lays out as far as the view needs, then draws it.
img, _ := lay.Raster(ctx, nttypeset.View{Width: 400, Height: 100, Scale: 1},
    nttypeset.RasterOptions{Palette: nttypeset.LightPalette()})
```

The engine offers four built-in looks (`FontLooks`: readable, editorial,
technical, compact) and asks its `FaceSource` for their families by name:
Literata, Newsreader, IBM Plex Sans, Source Serif 4, Iosevka, IBM Plex Mono and
JetBrains Mono. Any FaceSource that serves these family names works; to use
other fonts, serve them under these names. Custom looks are not supported yet.

For a missing glyph, the engine tries Literata for body text or Iosevka for
mono text, then any families returned by the source's optional
`Fallbacks() []string` method (`FallbackSource`), in order. Each is requested in
the run's variant; unavailable families are skipped and cached. `Engine.Fallbacks()`
reports families actually used, and `Missing()` reports only runes absent from
the whole chain. With ntfonts' source method, this enables its Noto Sans Symbols 2
face for symbols such as ✓ ✗ ⇒ ↔ ●. Mono runs keep Iosevka wherever it has the
glyph; only its missing glyphs fall through to a potentially proportional face.

`img` is an `*image.RGBA` of 400x100 pixels. The runnable form, with test fonts
standing in for `ntfonts.Embedded`, is `ExampleLines` in `example_test.go`.
Handle the errors; they are dropped here for brevity.

## Markdown

The `nimbleterminal.dev/nttypeset/goldmark` subpackage walks a tree you parsed
yourself, so you keep goldmark's parser, extensions and any normalization. Only
this subpackage imports goldmark.

```go
md := goldmark.New(goldmark.WithExtensions(extension.GFM, emoji.Emoji))
root := md.Parser().Parse(text.NewReader(src))

// Images are looked up by destination; the adapter reads no files.
doc, _ := ntgoldmark.Build(ctx, root, src, ntgoldmark.Options{
    Images: map[string]nttypeset.Image{"logo.png": {Key: "logo.png", Still: logo}},
    Syntax: styles.Get("github"),
})
lay, _ := eng.Layout(doc, 800, nttypeset.LayoutOptions{})
img, _ := lay.Raster(ctx, nttypeset.View{Width: 800, Height: 600, Scale: 1},
    nttypeset.RasterOptions{Palette: nttypeset.LightPalette()})
```

`ntgoldmark` is the import `nimbleterminal.dev/nttypeset/goldmark`. A missing
image lays out as the text `[image unavailable: dest]`; `Options.Bounds` sets an
image's size and alignment from its node.

## Security and worker isolation

For untrusted documents, `RasterWorker` can build, lay out and rasterize raw
input in an OS-confined ntmediabox helper. `ServeWorker` handles line documents;
`ServeWorkerWithBuilder` accepts a custom parser inside the worker. The demos
render in-process. See [SECURITY.md](SECURITY.md) for setup, platform support,
resource limits, URL handling and the caller-supplied client contract.

## Demo

`examples/typeset` shows a Markdown or text file in the terminal through
ntpicture, with keys to scroll, cycle the looks, swap the code face and switch
palettes, a mouse drag to select text and `y` to copy it, a tint on the link
under the pointer, or writes the top of the page as a PNG:

```sh
task run-typeset                                        # the embedded sample page
task run-typeset -- -dark -font technical README.md
task run-typeset -- -numbers -select 3.0-5.10 -o page.png layout.go
```

`examples/specimen` shows one row per look from `Preview`:
`task run-specimen -- -dark`, or `-o specimen.png`.

`examples/hackernews` fetches the live Hacker News front page and typesets its
orange header, ranked stories and metadata in the HN palette. Use `j`/`k` to
select a story, `Enter` to open it, `c` for comments, `y` to copy its URL and
`r` to refresh; `+`/`=` zooms in, `-` zooms out, and `0` resets zoom. Zoom
ranges from 50% to 200%, reflowing text while keeping the selected story visible.
Links also respond to the mouse. Run it with
`task run-hackernews`, or export it with `task run-hackernews -- -o hn.png`.
Network access to the official Hacker News API is required. This example is
also available in the browser site as `?demo=hackernews`.

### Browser demos

All three demos run in the browser at `https://nimbleterminal.github.io/nttypeset/`,
compiled to WebAssembly and shown through booba and ntwebterm.
The Hacker News demo fetches the public API directly, with no proxy; browser
links open in a new tab, with a clickable fallback if popups are blocked.
`task serve-wasm-site` serves the same site locally.

## What you get

- Incremental layout: `Layout.Ensure`, `EnsureBlock` and `Complete` lay out only
  what a view needs, and `Raster` does so itself.
- Hit areas: `Links` (each with the runes it covers) and `Images` for a view,
  `Find` for a link target, `Bounds` for each laid block, and `TextAt` for the
  text under a point.
- Selection: `Select` turns two points on the page into logical text and a
  highlight that `Raster` draws; `RasterOptions.Marks` tints any stretches of
  text behind their glyphs in `Palette.Mark`, as the link under a pointer (`Link.Mark`); `View.Unproject` maps a raster pixel back to
  the page.
- `Highlight` and `Lines`: chroma tokens as styled spans, and source as a
  document, with an optional gutter of line numbers or unwrapped lines through
  `LayoutOptions`.
- `Preview`: a font chooser picture of sample rows, one per `FontLook`.
- `nttypeset/goldmark`: a parsed goldmark tree as a `Document`.

Layout is bounded. A document may hold 32,768 blocks, a paragraph 16,384 runes,
a layout 262,144 glyphs and 32,768 display-list entries, and a raster 32 Mi
pixels with text at no more than 4,096 pixels per em; a block's size is at most
1,024 layout pixels and never negative, and layout stops after 15 s. Limits can be lowered with `WithLimits`, never
raised, and exceeding one is a `*LimitError` that matches `ErrLimit`. The shaped
run cache, the glyph-mask cache and the cache of scaled images are each capped
at 32 MiB, and no panic crosses the public API, including on corrupt font bytes.

## Styled sections and source IDs

Nested `Document.Sections` preserve backgrounds, padding and solid borders
around block ranges. `Block.Format` supplies resolved spacing and line height;
blocks and sections can carry opaque `SourceID` values. Use
`Layout.AnchorBounds` for navigation and `Layout.SourceAt` for hit/selection
identity. See [the bridge contract and before/after example](docs/sections.md).

## Styled table cells

Set `Block.Table` to a `TableFormat` whose `Cells` exactly matches rectangular
`Block.Rows`. Each `CellFormat` supplies padding, background, four solid border
edges, and left/center/right text alignment. A zero format means transparent,
undecorated cells with no padding; it does not add header fill or row rules.
Omit `Block.Table` to retain existing table rendering, where
`Block.ColumnAlign` aligns the text of each column; Markdown tables set it.

Column widths remain content-weighted, with room for each column's longest word
where there is enough, and cells align to the row's top. This is not a CSS table
layout engine: spans, border collapse, vertical alignment, fixed column widths
and percentage sizing are not supported. All style values are bounded; styled
cells share the document's `Limits.Blocks` budget. The existing
operation, glyph, height and deadline limits still apply. See
[the cell-style contract](docs/tables.md).

## Acknowledgements

We are very thankful to the [`go-text`](https://github.com/go-text) authors for
[`go-text/typesetting`](https://github.com/go-text/typesetting) and
[`go-text/render`](https://github.com/go-text/render) (from which
`nttypeset/raster`'s shaped-run outline, bitmap, and SVG glyph rendering is
adapted), to Steven R. Wiley for [`oksvg`](https://github.com/srwiley/oksvg)
and [`rasterx`](https://github.com/srwiley/rasterx), and to
[Chroma](https://github.com/alecthomas/chroma),
[Goldmark](https://github.com/yuin/goldmark),
[Charm](https://charm.land), [Kitty](https://sw.kovidgoyal.net/kitty/), and
[Ghostty](https://ghostty.org).

## License

MIT; see [LICENSE](./LICENSE), [NOTICE.md](./NOTICE.md), and
[THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md).

The worker dependencies `ntmediabox` and `ntconfine` have separate dual
AGPL-3.0-only/commercial licenses with a NimbleTerminal open-source linking
exception. Their full terms are included in the third-party notices.
