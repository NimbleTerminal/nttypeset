# nttypeset CHANGELOG

## v0.6.1 - 2026-12-31

- Fix text missing from every picture in programs that do not replace `github.com/srwiley/rasterx` with our fork, which v0.5.0 and v0.6.0 needed without saying so. Text now looks the same with the fork and with upstream, and `task ci` tests both.
- Retract v0.5.0 and v0.6.0 for that bug, so Go warns programs that use them.

## v0.6.0 - 2026-12-30

- **Requires Go 1.27**, up from 1.26.8.
- Update ntmediabox to v0.8.0, ntconfine to v0.5.0 and goldmark to v1.8.8.
- Update the demos to Bubble Tea v2.4.2, ntpicture v0.4.0 and booba v0.16.0.

## v0.5.0 - 2026-12-23

- Wrap inline code with the padding of its chips counted, so that a line of them stays in the content width; size table columns for that padding, and keep chips behind their text in centered and right-aligned cells.
- Draw combining accents over their letters. The rasterizer applied a glyph's offset twice, and a cached accent kept the offset of its first use.
- Set a letter and its accents in one font when any has both, so that they stay together where the look's font has only one of them.
- Center an accent over its letter when the font has no position for the two, such as Literata for x̄.
- Keep scaled images in a cache of at most `Limits.ImageCache` bytes, 32 MiB by default, instead of scaling them for every raster. An `Image.Still`'s pixels must not change while a `Layout` shows it.
- goldmark: Break lines at `<br>`, keep list numbers that start at 0, show the markers of empty list items and of items that begin with an image, table, rule or code, and indent rules in quotes and lists.
- Add `Block.ColumnAlign` to align the columns of a table that has no `TableFormat`. The goldmark adapter fills it from the table's `:---`, `:---:` and `---:` markers, which it ignored.
- Keep words whole in the narrow columns of a wide table: a column gets the room for its longest word from the columns that can spare it. Tables that split no words keep their columns.
- Copy a table the same at every width: cells are parted by a tab and rows by a line break, however their text wraps, and empty cells are counted. Copied code keeps its blank lines.
- Take a point in a table row for the cell it is in, and one above or below a table for its start or end. Dragging past a table could leave out the last cells of its last row, or the header's first ones.
- Select right-to-left text in the order it is read. Copying a line of several styles could repeat and reorder its words, and highlighting part of a run drew nothing.
- Draw right-to-left text of several styles in the order of its paragraph. Each style was ordered on its own, so the words of a Hebrew sentence with a bold one in it ran from left to right.
- Enforce `Limits.Deadline` inside a block, not only between blocks, and `Limits.Operations` while laying out a plain table.
- Bound a raster's glyph tiles by the picture: a glyph or bitmap/SVG run larger than the picture is rendered only where the picture is. Edges of glyphs over about 170 pixels per em can differ from v0.4.0: by 1 of 255 levels at 275 pixels per em, 10 at 875 and about 50 at 4,000.
- Keep a formatted table's background inside its block when the page is too narrow for columns. It was painted over the block before.
- Line numbers beside headings and code blocks with default spacing sit on the line of their text, as they do for blocks with a `Format`.
- Count bookkeeping in the shaped-run and glyph-mask cache budgets, so that each holds no more than its limit. `raster.Stats.Bytes` includes it.

## v0.4.0 - 2026-12-13

- Add the `Code` style for a padded, rounded background on each line of inline code. The goldmark adapter now applies `Mono|Code` to code spans.
- Update Go dependencies, including oksvg v0.1.7, rasterx v0.1.1, x/image v0.49.0, and ntmediabox v0.3.0.
- Update the demos to booba v0.14.0 and ntpicture v0.3.1. Native and WebAssembly builds now use upstream Bubble Tea v2.3.0 without a separate Go workspace.

## v0.3.0 - 2026-11-06

- Add opt-in per-cell table padding, backgrounds, solid borders and horizontal text alignment, preserving existing table defaults when omitted.

## v0.2.0 - 2026-11-05

- Add lazy AST chunk sources with a two-layout cache for long documents and conversations.
- Add bounded UTF-8 line chunks with global line navigation and numbering.

## v0.1.9 - 2026-11-05

- Add `RasterWorker`, `ServeWorker`, and `ServeWorkerWithBuilder` for typesetting in an OS-confined ntmediabox helper.
- Validate worker raster envelopes and layout/link metadata, close invalid worker sessions, and document the security boundary in SECURITY.md.
- Build a pure-Go confinement helper for Linux tests so race-enabled CI can exercise the sandbox without relaxing its policy.
- Add worker view, metadata and render round-trip fuzz targets, with bounded mutation campaigns in CI.
- Split Unicode paragraph separators before shaping and wrapping, fixing a recovered panic on control-character input found by fuzzing.
- Migrate the demos to `nimbleterminal.dev/booba` v0.12.1 and its ntwebterm browser runtime.
- Update oksvg to v0.1.6, ntfonts to v0.3.1, ntpicture to v0.1.5, and terminfo to v1.3.1; pin published ntmediabox and ntconfine releases instead of sibling checkouts.
- Raise the minimum Go version to 1.26.8.
- Update CI to Go 1.27.3, golangci-lint v2.15.0, and govulncheck v1.9.0.

## v0.1.8 - 2026-10-31

- Try optional `FallbackSource` families after Literata or Iosevka, cache loads
  and failures per style, and include used families in `Engine.Fallbacks()`.

## v0.1.7 - 2026-10-30

- Update oksvg to v0.1.4, Goldmark to v1.8.7, and regexp2 to v2.12.0; refresh demo dependencies to ntfonts v0.2.0, ntpicture v0.1.4, go-booba v0.10.7, and terminfo v1.3.0.

## v0.1.6 - 2026-10-28

- Inline shaped-run outline, bitmap, and SVG glyph rendering into `nttypeset/raster` (adapted from `github.com/go-text/render` v0.2.1) and remove the `github.com/go-text/render` dependency.
- Import `github.com/NimbleMarkets/oksvg` v0.1.3 directly instead of replacing `github.com/srwiley/oksvg`.
- Deploy GitHub Pages on release tag pushes matching `v*`, as well as pushes to `main`.

## v0.1.5 - 2026-10-28

- Pin SVG glyph rendering to the oksvg v0.1.3 and rasterx v0.1.0 forks through module replacements; document how consumers enable the same forks.
- Update the browser runtime to go-booba v0.10.5, and refresh Go dependencies including Bubble Tea, ntpicture, Goldmark, and goldmark-emoji.

## v0.1.4 - 2026-10-26

- `Document.Sections` adds nested backgrounds, padding, spacing, and independent solid borders, painted incrementally across viewports.
- `Block.Format` supplies resolved line height, spacing, padding, and background. Nonzero `Block.Size` now also controls table text and missing-image placeholders; zero keeps their existing sizes.
- Blocks and sections carry opaque `SourceID` values. `Layout.AnchorBounds` resolves laid or explicitly requested geometry, and `Layout.SourceAt` maps hit/selection positions to source identity across reflow.
- The public model structs gained fields; use keyed literals. Nil formatting and absent sections preserve existing defaults. See [the supported styling subset and bridge contract](docs/sections.md).
- `examples/hackernews` reads the live Hacker News front page in the terminal, as a PNG, or in the browser site, with story/comment links, direct API fetching, and retryable loading.
- The Hacker News demo supports 50–200% zoom with `+`/`=`, `-`, and `0`, plus browser action buttons. Text reflows while the selected story stays visible.

## v0.1.3 - 2026-10-23

- `RasterOptions.Marks` tints stretches of text behind their glyphs, in `Palette.Mark`, or when that is left zero the selection's color halfway to the page, as for the link under a pointer; `Link.Mark` gives a link line's `Mark`.
- `LightPalette` and `DarkPalette` are written with field names; a palette written by position needs `Mark` before `Syntax`.
- `examples/typeset` tints the link under the pointer, every line of it, and turns the mouse off a moment before quitting, so no mouse report is left at the shell prompt.

## v0.1.2 - 2026-10-22

- `Link` says where it comes from: its block, paragraph and runes, the same at every width, so a caller can tell the lines of one wrapped link from two links to one URL.
- `Layout.TextAt` gives the text under a page point, its paragraph and rune, or nothing off the text, as for finding a web address written out in a paragraph.
- `Layout.Bounds` gives the page rectangle around what each laid block drew, so a caller can find a table or a heading without knowing the spacing between blocks.

## v0.1.1 - 2026-10-19

- `View.Unproject` maps a raster pixel back to the page point it was projected from, the inverse of `Project`.
- `examples/typeset` selects text with a left drag, copies it with `y` and clears it with `Esc` or a click, natively and on the site.
- The site runs on go-booba v0.10.2, whose browser runtime copies OSC 52 writes from wasm programs and carries the ghostty-web fixes for wheel scrolling under mouse tracking, Ctrl+V forwarding and runtime cursor shapes.
- `examples/specimen`, a font specimen from `Preview`, one row per look.
- A browser demo site at nimbleterminal.github.io/nttypeset: both demos compiled to WebAssembly and run through booba and ghostty-web, built and checked by `task ci` and deployed by GitHub Pages. The demos publish their keys as booba actions and gain a `t` glyph/Kitty toggle. `THIRD_PARTY_NOTICES.md` now credits the demos' dependencies and the browser runtime.
- `examples/typeset`, a demo in its own module: a Markdown or text file in the terminal through ntpicture, with keys for scrolling, looks, the code face and the palette, or the top of the page as a PNG with `-o`.
- `THIRD_PARTY_NOTICES.md` credits the modules linked on every supported platform, not only the generating machine's: it now includes `golang.org/x/sys`, which `x/image/vector` uses on amd64.

## v0.1.0 - 2026-10-18

- Extracted from gloss's `--typeset` view: the block and span model with layout limits, font looks and glyph fallback over a `FaceSource`, the shaping engine, incremental layout, and the glyph-mask rasterizer (`raster`).
- Logical selection and caret placement, link and image hit areas, chroma highlighting, `Lines` documents and the `Preview` font chooser picture.
- `nttypeset/goldmark` turns a parsed goldmark tree into a Document.
- Hardened the public boundary: corrupt font bytes are an error, not a panic, in `NewEngine`, `SetFonts` and glyph fallback; `Limits.Em` (4,096 raster pixels per em) and a 1,024-pixel `Block.Size` cap bound glyph tiles; a `Layout` made before a font change returns an error.
- `LimitError.Limit` is an `int64`, so the layout deadline in nanoseconds fits on 32-bit and wasm targets.
- An `Image.Still` holding a nil pointer is a placeholder like a nil interface, not a layout error; a negative `Block.Size` is a `*LimitError`; `ResolveFont` errors carry the `nttypeset:` prefix; `Lines` documents that a cancelled context disables highlighting and still returns the document.
- Renamed the `Kind` constants uniformly: `KindParagraph`, `KindHeading`, `KindQuote`, `KindCode`, `KindLine`, `KindRule`, `KindImage`, `KindTable`.

### Known limitations

- Only the four built-in looks are accepted; a `FaceSource` serves their family names. `WithFontLook`, for custom looks, is planned for a later release.
