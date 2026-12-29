# Reflow

**A PDF → EPUB converter that measures itself.** A PDF stores positioned glyphs, not a document,
so "reflow" is inference with no single correct answer. Reflow's rule is that it never hands over
a book it has not measured: every conversion carries a fidelity tier, a score, and a list of the
things it lost. A book that fails validation is refused rather than written: EPUBCheck in the CLI,
server and Docker image, and the built-in structural checker in the browser build.

It is built and calibrated against five real books — a 299-page technical book, a 233-page slide
deck, a 250-page novel, a CV and an invoice — and two of those are transcribed to ground truth:
**100.0% character recall on the invoice and 0.0% word error rate on the CV**.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/web-app-dark.png">
  <img src="docs/screenshots/web-app.png" alt="The Reflow start screen: a yellow stage headed 'Drop a PDF. Get a book that fits your screen.' with a Choose a PDF button and a paper-to-tablet illustration">
</picture>

Try it now at <https://reflow-pdf.kusalkalingainfo.workers.dev>: it converts inside your browser, and
your PDF is never uploaded. For OCR and Kindle files, run it with Docker, then open
<http://localhost:8080> and drop in a PDF:

```sh
docker run --rm -p 127.0.0.1:8080:8080 \
  ghcr.io/kusalkalinga00/reflow-pdf-to-epub:latest
```

Prefer a terminal? `reflow convert book.pdf -o book.epub` does the same job, and
`-o book.azw3` makes a Kindle file when kindling-cli is installed. See
[Install and run](#install-and-run) for building from source, or
[The browser version](#the-browser-version) for the static site that converts in the visitor's
browser with no server.

---

## Contents

1. [What it does](#what-it-does)
2. [The result](#the-result)
3. [Architecture](#architecture)
4. [How a conversion works](#how-a-conversion-works)
5. [Reading order is decided per band](#reading-order-is-decided-per-band)
6. [Tables are recovered, or named as lost](#tables-are-recovered-or-named-as-lost)
7. [Measuring quality](#measuring-quality)
8. [What it refuses](#what-it-refuses)
9. [Install and run](#install-and-run)
10. [CLI](#cli)
11. [The web app](#the-web-app)
12. [The browser version](#the-browser-version)
13. [Repository layout](#repository-layout)
14. [Configuration](#configuration)
15. [Verifying a build](#verifying-a-build)
16. [Troubleshooting](#troubleshooting)
17. [Known limits](#known-limits)
18. [Licence](#licence)

---

## What it does

One command turns a PDF into an EPUB 3 book that a reader app can reflow:

```sh
reflow convert book.pdf -o book.epub
```

What comes out:

- **Chapters from the PDF's own outline**, and a nested table of contents that keeps the
  document's real depth — the technical book's 109 outline entries become 109 navigation entries
  three levels deep, not 16 flat chapters.
- **Real tables** where the producer ruled them: an invoice's main grid comes back as rows and
  cells, not as a column of loose words.
- **Running headers and footers removed** (566 from the 299-page edition, 693 from the
  370-page revised edition), page numbers masked so the repeated edge is recognised rather than
  guessed; running heads no longer leak into the text as headings.
- **Footnotes kept as footnotes**: a marked, small-type paragraph at the foot of a page becomes an
  EPUB `footnote` aside when the page's text cites it, linked to that reference.
- **Notes, exercises and sidebars as asides**: shaded boxes and inset `NOTE` (or `TIP`, `WARNING`,
  `CAUTION`, `IMPORTANT`) runs become `<aside class="note|exercise|sidebar|summary">` elements with a
  separate `<p class="aside-title">`, keeping any code, table or equation inside the box intact.
- **Printed contents and back-of-book indexes as structure**: a printed contents page becomes a
  depth-tagged list of linked `<li class="toc-depth-N">` entries with `<span class="toc-page-number">`
  labels, and an index page keeps its entry depth (`index-depth-N`) and page links instead of
  collapsing into paragraphs.
- **Code listings keep their margin notes**: notes beside a listing are attached to the one
  verbatim `<pre>` as `<aside class="listing-annotations"><ol><li>…` right after it instead of
  splitting the code into fragments.
- **Code lines stay on one row**: a trailing comment, an assignment or a tree branch set far to the
  right stays on its own code line with its gap restored in whole characters.
- **Bulleted lists as real lists**: bullet lines in body text and summary boxes become nested
  `<ul class="bullets">` lists with one `<li>` per item instead of one paragraph of `•` separators;
  a hyphen or en dash item nests one level under the open item.
- **Boxed monospaced diagrams read box by box**: monospaced labels held in small drawn boxes become
  one `<pre>` block per label in reading order — grid order for a grid, or along connector shafts
  when the boxes form one chain — instead of interleaved source order.
- **Display equations as images**: a formula drawn as dark curved vector paths becomes a cropped
  288 DPI PNG in `<figure class="equation">` with alt text; equations are images, not MathML.
- **Inline maths in Unicode**: Adobe Symbol private-use glyphs map to Unicode (α, ω, •, −∞ and
  their Greek relatives), maths letters and emoji that PDFium splits in two are rejoined, the
  pieces of tall maths brackets map to Unicode, and lowered runs become `<sub>` alongside `<sup>`.
- **Links stay links**: a URL annotation becomes a real `<a href>`, and a link to another page of
  the PDF becomes a link to that page's anchor in whichever chapter holds it.
- **Superscripts and subscripts stay styled** — footnote markers and ordinal suffixes keep their
  raised type, and lowered maths digits keep their lowered type instead of arriving as inline
  digits; first-line indents split paragraphs and wrapped maths lines join into one.
- **A print page list**, so "go to page 42" still works in a reflowed book.
- **Figures stay figures** — captioned diagrams and clear uncaptioned artwork become `<figure>`
  images, with the caption in `<figcaption>` and the diagram's own labels in `alt`; a page-sized
  or whole-page vector cover near the front becomes the EPUB cover. JPEG, PNG, grayscale and CMYK
  images embed, and page breaks carry EPUB `pagebreak` semantics.
- **An accessibility contract the writer enforces**: a document language is required, navigation
  landmarks are always emitted, and an image without `alt` is rejected. `alt=""` is allowed for
  decoration, because that is what empty alt means.
- **A verdict**: tier, score out of 100, and every loss by name.

No OCR is invented, no layout is preserved, and no DRM is touched. Encrypted files are opened
with the password the reader already has; a password Reflow cannot use is an error, not a bypass.

---

## The result

A conversion of the 299-page technical book, verbatim:

```text
299 pages, 6129 blocks, 16 chapters
epubcheck: 0 errors, 0 warnings
  WARN: 3 pages had no extractable text, so any images on them are missing.
  INFO: Recovered 141 detected figures, 139 with captions.
  INFO: Removed 566 running headers and footers.
  INFO: Carried 169 links into the text, 70 of them to the web.
  INFO: Left 10 links unlinked: their target is a script, a local file, or another document.
  INFO: Chapters follow the PDF's own outline (109 entries).
  INFO: Recovered 2 ruled tables as real grids.
wrote book.epub (299 pages, 16 chapters, T1 94/100)
```

The warning is the point: the 3 pages with no extractable text are named rather than quietly
omitted, the unlinked targets are counted, and the 94/100 is the measured cost. A converter that
printed "done" here would be lying.

The table of contents it wrote (excerpt):

```text
3 Implementing an attention mechanism from scratch
  3.4 Implementing self-attention with trainable weights
    3.4.1 A simplified self-attention mechanism
    3.4.2 Implementing a compact self-attention Python class
  3.5 Hiding future words with causal attention
    3.5.1 Applying a causal attention mask
```

What a book carries:

| Element | How it is produced |
|---|---|
| Chapters | The outline entry level that describes the document, located by position or by matching its title in the text |
| Sections | Outline entries below chapter level become anchors inside the chapter file and nested `<ol>`/`navPoint` entries |
| Page list | One anchor per printed page, wherever the page begins |
| Tables | Ruled regions, or a ruled region split at its content change; cells rebuilt from words |
| Figures | A `Figure N` caption anchors a diagram or picture region; captioned regions are kept, while uncaptioned artwork is kept only when it is clearly a diagram or picture. The region is rasterised at 144 DPI unless one upright image can be reused, its caption becomes `<figcaption>`, and text drawn inside it becomes `alt` (capped at 250 runes) instead of body prose |
| Equations | Dark curved vector paths that pass the equation rules become a cropped 288 DPI PNG in `<figure class="equation">` with `alt="Equation"`, inserted in reading order at the formula's position; there is no MathML |
| Asides | Pale boxes and inset `NOTE`/`TIP`/`WARNING`/`CAUTION`/`IMPORTANT` runs become `<aside class="note\|exercise\|sidebar\|summary">` with `<p class="aside-title">` for the title; blocks inside keep their own kind |
| Printed contents | A contents page recognised by its outline entry or title becomes `<ol class="toc">` with `<li class="toc-depth-N">` entries, in-book links and `<span class="toc-page-number">` page labels |
| Index | Pages from an outline `index` entry whose lines mostly end in page references or continue them become `<ul class="index">` with `<li class="index-depth-N">` entries and their page links |
| Code annotations | Margin notes beside a listing become `<aside class="listing-annotations"><ol><li>…` right after the single `<pre>`, which keeps the code verbatim |
| Lists | Bullet lines in body text and inside summary boxes become nested `<ul class="bullets">` lists; a hyphen or en dash item nests one level under the open item |
| Boxed diagrams | Monospaced labels inside small drawn boxes become one `<pre>` block per label in grid reading order, or along connector shafts when the boxes form one chain |
| Inline maths | Lowered runs become `<sub>`; Adobe Symbol private-use glyphs map to Unicode (α, ω, •, −∞ …) |
| Headings | The trusted outline drives h1/h2/h3; unmatched edge running heads and back-cover display text are demoted so they stay out of heading structure. Without an outline match, headings are sized by the font's em size, so a tall bracket or sum in body text is not one |
| Cover | The first page-sized figure near the front, or a page 1–3 vector page whose artwork covers at least 60% with little text, is declared as the cover image and removed from the chapters; cover words are dropped, not left in the reading flow |
| Footnotes | A marked, small-type paragraph at the foot of a page becomes an `aside epub:type="footnote"` when the page's text cites its marker; the reference becomes a noteref link |
| Links | URL annotations become `<a href>`; a link to another page becomes a link to that page's anchor, in the chapter that holds it |
| Running heads | Detected by masked repetition across pages or as a single edge occurrence matching an outline title, removed from the text |
| Metadata | Title, authors, language, publisher, and a content-derived identifier |

---

## Architecture

```mermaid
flowchart LR
  subgraph CLI["cmd/reflow"]
    C["convert · inspect · extract<br/>corpus · serve · version"]
  end

  subgraph PIPE["internal — the pipeline"]
    I["ingest<br/>limits · password · signature"]
    X["extract<br/>PDFium chars · lines · rules · images"]
    N["normalize<br/>ligatures · Unicode · symbols"]
    L["layout<br/>bands · columns · furniture · annotations · diagrams"]
    T["tables<br/>ruled regions · content splits"]
    R["render<br/>paragraphs · lists · asides · equations"]
    E["epub<br/>nav · NCX · OPF · archive"]
    S["score + validate<br/>signals · issues · tiers · checkers"]
  end

  subgraph OUT["Output"]
    B["EPUB 3.3 book"]
    V["tier · score · named losses"]
  end

  C --> I --> X --> N --> L --> T --> R --> E --> B
  R --> S
  E --> S --> V
```

The CLI and the web app drive the same `internal/convert` pipeline; nothing is duplicated for the
server. The browser version compiles that pipeline to WebAssembly and runs PDFium's WebAssembly
module beside it. PDFium is the only native dependency for the CLI and server, reached through
CGO and pkg-config. The original design and the alternatives that were rejected are in
[PROPOSAL.md](PROPOSAL.md).

---

## How a conversion works

| Stage | Package | What it does | The failure it prevents |
|---|---|---|---|
| Ingest | `ingest` | Signature check, byte and page limits, encryption probe, metadata | Renamed archives and 10,000-page uploads reaching the parser |
| Extract | `extract` | Chars with boxes, lines, drawn rules, images, lowered subscript runs, OCR for pages with no text | Trusting a text order that is really drawing order, or losing a subscript |
| Normalize | `normalize` | Ligatures, Unicode forms, soft hyphens, control characters, Adobe Symbol private-use glyphs | "ﬁ" reaching the reader as a glyph that will not select, or a Symbol glyph arriving as tofu |
| Layout | `layout` | Reading order, running headers, single-occurrence edge heads, listing margin annotations, code rows split by a wide gap, and boxed monospaced diagram labels | Two columns read as one interleaved column, notes splitting one code listing, or diagram labels read in source order |
| Boxed diagrams | `layout` | Monospaced labels in small drawn boxes to one `<pre>` per label in grid order or along a connector chain | Diagram labels interleaved or read in the wrong order |
| Tables | `tables` | Ruled regions to grids, content split when the rule is missing | A table flattened into a column of stray words |
| Asides | `asides` | Pale boxes and inset `NOTE` runs to titled note, exercise, sidebar and summary asides | A sidebar title glued to its first paragraph |
| Contents | `toc` | Printed contents pages to linked depth-tagged TOC entries and page labels | A contents page merged into long paragraphs |
| Index | `index` | Back-of-book index pages to entries with depth and kept page links | An index flattened into running prose |
| Equations | `equations` | Dark curved vector formulas to cropped 288 DPI PNGs with alt text | Display equations silently missing |
| Lists | `render` | Bullet lines in body text and summary boxes to nested `<ul class="bullets">` lists; en dashes nest one level | Bullets flattened into one paragraph of `•` separators |
| Render | `render` | Paragraphs (split at first-line indents, wrapped maths joined), chapters, outline headings, footnotes, asides, equations, inline sub/superscripts, section and page anchors | Structure lost between extraction and the EPUB |
| Assemble | `epub` | Container, OPF, nav, NCX, accessibility metadata, archive | A book a reader opens to a blank page |
| Judge | `score`, `validate` | Tiers, score, issues; EPUBCheck in the CLI and server, the built-in structural checker in the browser | A book that validates nowhere but ships anyway |
| Kindle | `kindle` | EPUB to AZW3 with kindling-cli (CLI and server), deterministic PalmDB timestamps, and a decoded comparison of text, images and contents | A Kindle file that silently drops content, differs between identical runs, or is handed over when it does not match |

Every stage is a library call with its own tests, which is why the corpus can convert a 300-page
book inside a unit-test budget.

The structure passes run before paragraph grouping: boxed monospaced diagram labels are regrouped
by their drawn boxes and read in grid order or along a connector chain; a pale box or inset `NOTE`
becomes an aside; printed contents and index pages become lists; listing margin notes leave the
reading flow and attach to their `<pre>`; a dark curved vector cluster between a lead-in and prose
becomes an equation image; and Symbol private-use glyphs and lowered runs become Unicode and
`<sub>`. Paragraph grouping also turns bullet lines in body text and summary boxes into nested
lists. After grouping, once enough outline entries match, the outline drives h1/h2/h3 while
unmatched edge heads are demoted.

---

## Reading order is decided per band

The hard part is not finding words; it is knowing what order a reader would say them in. A page
mixes structures — an invoice carries a two-column header over a one-grid table over paired
totals — and the classic "find the gutter" pass sees their union, which is neither structure.

So the page is cut into **horizontal bands** at its clear vertical gaps. Lines gap by single
digits; structures gap in the high teens and above. Within a band, the shape decides:

| Band shape | Reading |
|---|---|
| No gutter | Lines top-down, left to right within a line |
| Ragged columns (one side runs longer) | Left column whole, then right |
| Paired cells floating off the page's text margin | Row by row, so each label keeps its value |
| A narrow strip beside a column | After the column's margin-aligned header, before its indented body |

Each row exists because a real book failed without it:

- The invoice header's address runs six lines against a two-line date block, so the band is
  ragged and reads column-wise. The date keeps its value.
- The invoice's totals float at the table's amount column, paired label/value on the same lines —
  row-wise, so `Sub Total` sits beside `LKR 15,000.00`.
- A CV's dates sit in a narrow right strip beside an entry whose duties are indented below the
  employer. The strip annotates the header, so it reads after the employer and before the duties —
  not after every duty.
- Two short prose columns at the page's margin are still columns, however short their lines.

Measured against transcribed truth, that took the invoice from 8.2% to **0.7%** word error rate
(one word: the producer's own text layer says "Deployement") and the CV from 15.6% to **0.0%**.

The limits are honest, and in the README's last section: a perfectly balanced narrow pair with no
margin context is ambiguous, and a label/value grid anchored at the margin would read column-wise.

---

## Tables are recovered, or named as lost

A ruled table is the honest case: the producer drew the grid, so the structure is in the file.
Rows come from the horizontal rules and from clustered baselines; columns from the vertical edges
and word extents; each word lands in exactly one cell.

The interesting parts are the refusals:

- A ruled box that also holds prose (the invoice's frame carries an address above the table) is a
  layout box, not a table — rows that fill only one column reject it.
- A ruled region with no rule between its prose and its table is split where the content changes:
  a run of three or more multi-column rows below single-column rows.
- A wrapped title above a centred byline is not a 2×2 table. Each row must cluster into two or
  more columns by itself, or the "table" would eat the slide's title.
- A producer can rule one row as its own band (the invoice's 6 November row). Bands that are
  adjacent, share their x extent, and have words in the gap are one region.

When a table is *not* recovered, the verdict says so — `Flattened 1 table into running text; the
column layout is lost` — and it costs points.

---

## Measuring quality

Accuracy is measured two ways, and the difference matters.

**Synthetic corpus** (runs in CI): every failure mode has a generated PDF and the exact text it
should produce — one and two columns, headings, running heads, a spaced heading, a hyphenated
break, a code listing, vector figures, flipped image tiles, a vector cover, listing margin
annotations, an inset note, inline maths, a printed contents page, an index page, a display
equation, a boxed bullet list with wrapped items, a nested body list with prose after it, a tall
boxed diagram grid read in columns, a boxed diagram read along a connector chain, a panel listing
that must stay code, prose with dashes and mid-line bullet glyphs, a listing with far-right
comments, and a scan. Twenty-four generated PDFs must pass under `make check`.

**Real books** (local, because real PDFs cannot be committed): drop a PDF into `corpus/private/`
and, for truth, a `.txt` transcribed from the visible page. An optional `.expect.json` states what
"correct" means for that document — order markers, chapter titles, and tolerances. A form has no
single linear word order across its columns; it says so, and the metrics are still printed in
full, so a loosened threshold hides nothing. A PDF without a `.txt` still converts as a diagnostic
case with `-no-expect`, or gets pdftotext output as its reference text with `-reference`:

```sh
./bin/reflow corpus -dir corpus/private -reference
```

The five books in `corpus/private`, measured on this branch with
`./bin/reflow corpus -dir corpus/private -reference` (the corpus's LLM is the older 299-page
edition, not the 370-page revised edition):

| Book | Pages | Chapters | Tier / score | Truth |
|---|---|---|---|---|
| Technical book (299-page edition) | 299 | 16 (109 TOC entries, depth 3) | T1 94/100 | reference: 92.4% recall, 22.2% WER |
| Slide deck | 233 | 121 | T1 100/100 | reference: 98.7% recall, 8.8% WER |
| Novel | 250 | 17 | T1 100/100 | reference: 100.0% recall, 0.1% WER |
| CV | 2 | 7 | T1 98/100 | **99.9% recall, 0.0% WER** |
| Invoice | 2 | 1 | T1 95/100 | **100.0% recall, 0.7% WER** |

The three reference rows compare against pdftotext output, which keeps page furniture the pipeline
removes, so their recall and WER are diagnostic rather than transcribed truth; the CV and invoice
are transcribed ground truth.

```text
case                                   recall  wer    order  chapters  tier  score  result
Build-a-large-language-models          92.4%   22.2%  yes    16        T1    94     pass*
Devops+For+Developers+-+Class+Notes    98.7%   8.8%   yes    121       T1    100    pass*
Harry Potter and the Sorcerer's Stone  100.0%  0.1%   yes    17        T1    100    pass*
Invoice 2                              100.0%  0.7%   yes    1         T1    95     pass
kusal_kalinga                          99.9%   0.0%   yes    7         T1    98     pass
5 cases, 0 failed
```

EPUBCheck runs on every CLI and server conversion in the pipeline and again in CI; **zero errors is
the gate**. The browser version has no Java, so it gates on the built-in structural checker (`RFL-001`
and up) instead; its output matches the native build on the synthetic corpus, a locked PDF and a
scan (see [The browser version](#the-browser-version)). The writer's own contracts — `mimetype` first
and stored with no extra field, an OPF that lists every archive member, nav landmarks — are
unit-tested rather than assumed.

Tiers mean exactly what they say:

| Tier | Meaning |
|---|---|
| **T1 Structured** | Chapters and headings were detected |
| **T2 Reflowed** | Clean text, uncertain structure |
| **T3 Facsimile** | No text layer: every page is an image. Layout faithful, text not selectable |

The score is auditable: every deduction is one of a handful of named signals (blank pages, no
headings, generic chapter titles, low-confidence blocks, flattened tables, dropped figures,
skipped images, code left as prose, split words, headings left as body text), and the report
carries the numbers behind it.

---

## What it refuses

| Situation | What happens |
|---|---|
| Encrypted PDF, no password | Asks for one (web and browser) or requires `-password` (CLI), and says so plainly |
| Wrong password | Refused, never an attempt to crack it: the server and browser say `That password did not open the PDF.`; the CLI says the PDF needs a password |
| Scanned pages, Tesseract present (CLI and server) | Reads them with OCR; the report marks the pages it had to |
| No text at all, images present | A T3 page-image book: every page rendered, the loss named |
| No text and no images | Refused: there is nothing to convert |
| Book fails validation | The conversion fails; no file is written. The CLI, server and Docker image use EPUBCheck; the browser version uses the built-in structural checker (`RFL-001` and up) |
| Upload too big | 100 MB / 1,000 pages by default, refused before parsing |
| Image in an unembeddable format | Skipped, counted, and reported by name |
| Table not recoverable | Flattened, counted, and reported by name |
| Non-PDF bytes | Rejected at the signature check |

The pattern: Reflow will lose things, because PDFs make that unavoidable — but it will not lose
them quietly.

---

## Install and run

Reflow is one binary that needs PDFium for rendering and runs two other tools:
Tesseract for scans and EPUBCheck on a JRE. AZW3 output also runs kindling-cli,
which is optional. The container image carries all of them, which is the
shortest path from a clone to a working book.

### Docker (recommended)

```sh
git clone https://github.com/kusalkalinga00/reflow-pdf-to-epub.git
cd reflow-pdf-to-epub
docker compose up -d --build
```

Then open <http://localhost:8080>, drop in a PDF or choose one, and it starts converting at once;
download the EPUB with its quality report. `docker compose logs -f` shows progress;
`docker compose down` stops it.

A prebuilt multi-arch image is published, so you can skip the build entirely:

```sh
docker run --rm -p 127.0.0.1:8080:8080 \
  ghcr.io/kusalkalinga00/reflow-pdf-to-epub:latest
```

The image is about 650 MB: PDFium, Tesseract, a headless JRE and kindling-cli
for AZW3. OCR is English by default — extend the image with
`tesseract-ocr-<lang>` for more languages.
`/healthz` answers for proxies and orchestrators.

The package is public, so no login is needed to pull it. Images are published
from `main` on demand (`gh workflow run edge.yml`) rather than on every push:
the multi-arch build takes about fifteen minutes, and the same machines are
better spent on the test suite.

### Running it safely

Reflow has **no accounts, and no password by default**. It converts whatever it is
given and serves the result to whoever asks. So:

- the compose file publishes the port on `127.0.0.1` only — keep it there, or
- put it behind a proxy that authenticates and terminates TLS, and raise the
  port binding only for that proxy.

A common shape is Caddy or nginx on the same host: it terminates TLS, demands a
login, and proxies to `127.0.0.1:8080`. In compose terms, bind Reflow to the
loopback interface and let the proxy own the public port.

The compose file also runs the container with a read-only root filesystem, no
Linux capabilities, and `no-new-privileges`; only `/tmp` is writable, which is
all Tesseract and the JVM need. `reflow serve` warns on startup whenever it binds
to anything other than a loopback address, which is why the compose logs show
that line. Inside the
container `0.0.0.0` is correct; the protection comes from publishing the port
on `127.0.0.1` only.

If the service has to be reachable by others, put a password on it:

```sh
REFLOW_PASSWORD='something long' docker compose up -d
# or, from source: reflow serve -addr 0.0.0.0:8080 -user reader -password '...'
```

That gates the UI and the API behind HTTP Basic authentication — the health
check stays open for the container's own probe. It is a lock, not encryption:
use it behind TLS, never over plain HTTP on a network you do not control.

Uploads are converted in memory and the finished EPUB is served back; nothing
is written to disk except temporary files the OS cleans up. The job list lives
in memory, so restarting the container discards results. Files bigger than the
ingest limit (100 MB by default) are refused before parsing.

### From source

Go 1.27+, a C toolchain, `pkg-config`, and optionally Tesseract and a JRE:

```sh
make deps       # pinned PDFium SDK into .pdfium/ (gitignored)
make kindling   # optional: pinned kindling-cli into .kindling/ for AZW3
make build      # bin/reflow
make site       # static browser site into dist/site (see The browser version)
make check      # gofmt, go.mod tidy, vet, tests with -race
make up         # or: make docker, then make docker-run

make run -- serve                              # run from source, no build step
make run -- convert book.pdf -o book.epub
make run ARGS='inspect "a file with spaces.pdf"'   # paths with spaces
```

`make run --` forwards the words after it to the CLI; a path with spaces needs
the `ARGS=` form so the shell keeps it together.

`make deps` also fetches EPUBCheck 5.4.0. Tesseract is optional: without it,
scanned pages stay empty and the report says which pages are missing. The browser site in
[The browser version](#the-browser-version) needs Go 1.27+ and `make`; Node 24 runs its tests.
`make kindling` installs the pinned kindling-cli separately and is never part
of `make deps`, so build and test work without it; on Linux arm64 there is no
prebuilt binary, so it builds kindling-mobi with cargo when cargo is installed.
Release archives are produced by `.github/workflows/release.yml` on a `v*` tag
and do not include kindling.

---

## CLI

| Command | What it does |
|---|---|
| `reflow convert [-o file.epub\|file.azw3] [-q] [-password pass] [-ocr] [-validate] <file.pdf>` | Convert a document; `.azw3` makes a Kindle file with kindling-cli |
| `reflow inspect [-json] <file.pdf>` | Pages, version, size, title/author, encryption, tagging, outlines |
| `reflow extract [-json] [-o file] [-layout] <file.pdf>` | The intermediate document model, for debugging extraction |
| `reflow corpus [-dir folder] [-json] [-no-expect] [-reference]` | Run the quality corpus and print metrics |
| `reflow serve [-addr host:port] [-jobs n] [-max-mb n] [-ocr] [-validate] [-user name] [-password pass]` | The local web app |
| `reflow version` | Build metadata |

With `-o book.azw3` (the extension is matched in any case) the same conversion is written as a
Kindle AZW3; any other extension behaves as before and the default stays `.epub`. Every AZW3 is
decoded again and its text, images and contents compared with the EPUB before it is handed over;
a mismatch is refused. If kindling-cli is missing the command says how to install it before
converting anything, and a failed build leaves no file behind.

`inspect` is the cheap first look:

```text
corpus/private/Invoice 2.pdf
  pages      2
  version    1.4
  size       595 x 842 pt
  title      Invoice 2
  author     -
  encrypted  no
  tagged     yes
  outlines   no
```

`extract -layout` prints the reading order the layout stage chose, which is the fastest way to see
why a page came out the way it did.

---

## The web app

```sh
reflow serve
# reflow is listening on http://127.0.0.1:8080
```

A single page: choose a PDF or drop it anywhere and it converts at once — no settings, no Convert
button. Watch the page map fill, cancel if you change your mind, and download the EPUB with its
score, warnings and what carried over. When kindling-cli is available there is also a Download
for Kindle button for the AZW3; copy it to a Kindle over USB, while Send to Kindle takes the EPUB.
The server says at startup whether Kindle downloads are on.

**While it converts**, the page map fills in one cell per page:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/web-converting-dark.png">
  <img src="docs/screenshots/web-converting.png" alt="The Reflow converting screen: field-guide.pdf, Reading page 148 of 299, four steps with Read pages active, a Cancel button, and a page map about half filled">
</picture>

**When it is done**, the score and everything worth checking sit beside the download:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/web-result-dark.png">
  <img src="docs/screenshots/web-result.png" alt="The Reflow result: field-guide.epub ready to download with 299 pages, 16 chapters, 141 figures, 2 tables, 525 code blocks, 169 links, buttons for the EPUB and the Kindle file, 94 out of 100 Structured, one warning under Worth checking and six notes under What carried over">
</picture>

The same server has an API: one request that waits for the book, or a job you can poll and cancel
(the page uses jobs):

| | |
|---|---|
| `POST /api/convert` | multipart `file` (+ optional `password`) → the EPUB in the response |
| `POST /api/jobs` | same upload → `202 {"id": ...}` |
| `GET /api/jobs/{id}` | state, stage, page progress, score, error code |
| `GET /api/jobs/{id}/epub` | the finished book; `409` until ready |
| `GET /api/jobs/{id}/azw3` | the Kindle file, built on first request; `404` no such job or `kindle-unavailable`, `409` `not-ready`, `500` `kindle-failed`, `504` `timeout` |
| `DELETE /api/jobs/{id}` | cancel a running conversion |

A job reports real progress — `reading` with pages done and total (plus `rendering` for page-image
books), then `laying out`, `writing`, `validating`, `done`. While pages are read, the page map
fills one cell per page, larger for short books, beside the stage steps and an elapsed clock;
Cancel returns to the start. An encrypted PDF comes back with code `password` (`422` from
`/api/convert`), and the page asks for the password; a wrong one says it did not open the file.
A failure says what to do and offers Try again when that can help. The result shows the download,
the counts, the score out of 100 with its tier, every warning under "Worth checking" and the rest
under "What carried over". Light and dark follow the system.

There is no history and nothing on disk: jobs hold their bytes in memory, at most 16 exist at
once, and a finished job expires after 15 minutes. Conversions run in a pool of `-jobs`
worker processes, one conversion per child. go-pdfium 1.21.4 calls `FPDFLink_Enumerate` and
`FPDFLink_GetAnnotRect` without its process-wide lock, so two live PDFium instances in one
process corrupt each other; a worker process keeps PDFium safe and returns its memory after
every job.

---

## The browser version

`make site` builds `dist/site`, a static site that converts PDFs in the visitor's browser with no
server. It uses the same page layout and the same conversion pipeline as the web app, compiled to
WebAssembly.

### Build, check and host

The build needs Go 1.27+ and `make`; `make site` downloads the pinned PDFium
first, for its licence files, and writes `dist/site`.
Node 24 runs the browser tests.

```sh
make site
python3 -m http.server 8000 --directory dist/site
# open http://localhost:8000
```

The site must be served over HTTP. Opening `dist/site/index.html` from disk does not work.

Any static host works; the host has to compress responses. The largest file is the app module,
about 25.8 MB. Cloudflare compresses the first visit's download to about 8.4 MB in total.
`scripts/site.sh` fails if either WebAssembly file reaches 25 MiB (26,214,400 bytes), the
Cloudflare Workers limit. All URLs are relative, so the site works under a sub-path.
The two WebAssembly modules are published with content hashes in their names,
`app.<hash>.wasm` and `pdfium.<hash>.wasm`, and cached for a year with
`Cache-Control: public, max-age=31536000, immutable`. A name changes only when its file does. If a
module has not started to arrive after 5 seconds, the page asks for it again.
`dist/site/_headers` sets the Content-Security-Policy and other response headers for hosts that
read it (such as Cloudflare Workers); on any other host, set the same headers by hand, including
that `Cache-Control` header for the two hashed modules.

The live site is a Cloudflare Worker that only serves static files, described by `wrangler.jsonc`.
Cloudflare Workers Builds is connected to this repository: every push to `main` runs `make site`,
then `npx wrangler deploy`. To publish by hand:

```sh
make site
npx wrangler deploy
```

To run the browser tests after `make site`:

```sh
export PKG_CONFIG_PATH=$PWD/.pdfium/lib/pkgconfig
export GOFLAGS=-tags=pdfium_experimental
node --test browser/site/test/*.test.mjs
REFLOW_REQUIRE_SITE=1 node --test browser/site/test/parity.test.mjs
```

The first command runs the page engine and worker tests, including the parity test; the worker and
parity tests skip if `dist/site` is missing. The second requires `dist/site` so CI cannot pass
without it. CI runs both on every pull request.

### How it works

The conversion pipeline is compiled for `GOOS=js` and `GOARCH=wasm` into `app.wasm`, published as
`app.<hash>.wasm`. PDFium's own WebAssembly module, `pdfium.wasm`, published as
`pdfium.<hash>.wasm`, runs directly in the browser through the small bridge in `pdfhost.js`.
The page compiles both modules once and reuses them; each conversion runs in one module web
worker, which the page terminates after the terminal message or on cancel. If a module traps,
runs out of memory or exits early, the conversion stops with an internal error.

go-pdfium has no browser support, so `scripts/site.sh` copies the pinned go-pdfium module out of
the module cache into `.browser/` (gitignored) and patches it with the files in `browser/pdfium/`.
Upgrading go-pdfium means checking `browser/pdfium/` and the version in `scripts/site.sh`.

The PDF never leaves the browser: the page only fetches its own files, and the
Content-Security-Policy allows no other origin. The password is used in the browser and sent
nowhere.

The output matches the native build for 24 synthetic PDFs, a locked PDF and a scan: every text
member byte for byte (the OPF apart from its modified timestamp), and images by format and size.
CI checks this on every pull request.

| Difference | Browser version | CLI, server and Docker image |
|---|---|---|
| Validation | Built-in structural checker (`internal/validate` `Builtin`, rules `RFL-001` and up), which is lighter than EPUBCheck; a broken book is refused rather than written | EPUBCheck (Java) |
| Kindle | No AZW3; the Kindle download button is not shown | AZW3 when kindling-cli is installed |
| OCR | None; scanned pages become page images | Tesseract when installed |
| Limits | 100 MB and 1,000 pages (`ingest.DefaultLimits`), though the device's memory can run out first | 100 MB and 1,000 pages by default |

Measured on the live site on 2026-12-29, all on the development Mac (2.7 s native for the 299-page
technical book; the 897-page file is that book three times over):

| Browser | 299 pages | 897 pages |
|---|---|---|
| Firefox 162 | 16.9 s | 40 s, 1.4 GB peak |
| WebKit 27.2 (Safari's engine) | 14.8 s | 27 s, 1.6 GB peak |
| Safari, iPhone 17 simulator | converted, 0.9 GB peak | not tested |
| Chrome 159, Android emulator with 4 GB | converted | converted |

Simulators use the Mac's processor and do not enforce a real phone's memory limits, so real phones
will be slower and can run out of memory sooner. No physical phone has been tested.

---

## Repository layout

```text
.
├── cmd/reflow/            CLI: convert · inspect · extract · corpus · serve · version
├── internal/
│   ├── ingest/            PDF preflight: limits, signature, password, metadata
│   ├── extract/           PDFium text, line geometry, rules, images, OCR
│   ├── idm/               the intermediate document model (extraction → assembly)
│   ├── normalize/         ligatures, Unicode, whitespace, de-hyphenation, Symbol glyphs
│   ├── layout/            reading order per band, running headers, code annotations
│   ├── tables/            ruled regions and content splits → grids
│   ├── asides/            shaded boxes and inset notes → titled asides
│   ├── toc/               printed contents pages → linked entries
│   ├── index/             back-of-book index pages → entries with depth
│   ├── equations/         vector display formulas → cropped PNGs with alt
│   ├── figures/           captioned diagrams and artwork → images with alt
│   ├── render/            paragraphs, chapters, sections, lists, equations, anchors
│   ├── epub/              EPUB 3 writer: container, OPF, nav, NCX, archive, a11y
│   ├── score/             signals → tier, score, named issues
│   ├── validate/          EPUBCheck runner and built-in structural checker, fail-closed
│   ├── corpus/            synthetic and real-book measurement
│   ├── golden/            structural counts for a private golden book
│   ├── ocr/               Tesseract subprocess
│   ├── convert/           the pipeline
│   ├── worker/            per-conversion child process and framed protocol
│   ├── web/               local server, job API, single-page UI
│   ├── kindle/            AZW3 build via kindling-cli, KF8 decoder, content verifier
│   ├── testpdf/           deterministic PDF fixtures
│   └── version/           build metadata
├── browser/
│   ├── main.go            Go wasm entry point for one conversion
│   ├── pdfium/            patched go-pdfium WebAssembly runtime and bridge
│   ├── sigs/              generates pdfium-signatures.js from pdfium.wasm
│   ├── testgen/           native fixtures and EPUBs for the parity test
│   └── site/              page engine, worker, PDFium host bridge, headers, tests
├── corpus/private/        real books and their truth (gitignored)
├── scripts/               pinned PDFium, EPUBCheck, kindling downloads and the site build
├── Dockerfile             the image: CLI + PDFium + Tesseract + JRE + kindling-cli
└── Makefile               deps · build · site · test · vet · check · docker
```

About 32,700 lines of Go and 41,400 lines of tests in 28 packages; 990 test functions, run with
`-race` in CI.

---

## Configuration

| Variable | Where | Meaning |
|---|---|---|
| `PKG_CONFIG_PATH` | build | Where PDFium's `.pc` file lives; `make` sets it |
| `EPUBCHECK_JAR` | run | The EPUBCheck jar; without it validation is disabled and logged |
| `EPUBCHECK_DIR` / `EPUBCHECK_VERSION` | build | Where `make deps` installs EPUBCheck, and which version |
| `KINDLING_BIN` | run | The `kindling-cli` to use for AZW3 output. Unset, `PATH` and then `.kindling/` are searched; with none, Kindle output is off |
| `KINDLING_DIR` / `KINDLING_VERSION` | build | Where `make kindling` installs kindling-cli, and which pinned version (`0.46.4`) |
| `PDFIUM_DIR` / `PDFIUM_TAG` / `PDFIUM_VERSION` | build | Pinned PDFium (`chromium/8152`, `159.0.8152.0`) |
| `REFLOW_USER` / `REFLOW_PASSWORD` | `serve` | HTTP Basic login for the web app and API; off until a password is set |
| `REFLOW_PDFTOTEXT` | corpus | An alternative `pdftotext` for `-reference` mode |
| `IMAGE` / `VERSION` | `make docker` | Image tag and build version |

Default limits live in `internal/ingest`: 100 MB and 1,000 pages; the browser version uses the same
ones. The server's defaults are `127.0.0.1:8080`, two worker processes, OCR on, validation on.

---

## Verifying a build

| Question | Command |
|---|---|
| Does everything compile and pass, with the race detector? | `make check` |
| Do the synthetic failure modes still pass? | `./bin/reflow corpus` |
| Do the real books still score what they scored? | `./bin/reflow corpus -dir corpus/private -reference` |
| Is the output valid EPUB 3? | `java -jar "$EPUBCHECK_JAR" book.epub` |
| Did extraction find the text it should? | `./bin/reflow extract -layout book.pdf` |
| Does the container actually work? | `docker run --rm reflow:latest version` |
| Does the browser site build and its page engine and worker tests pass? | `make site`, then the test commands in [The browser version](#the-browser-version) |
| Does the browser EPUB match the native build? | `REFLOW_REQUIRE_SITE=1 node --test browser/site/test/parity.test.mjs` (after `make site`, with the build environment) |

`make check` is what CI runs: gofmt, `go mod tidy -diff`, vet, and `go test -race ./...`. Every
pull request also builds the container image and polls `/healthz`, and builds the site and runs
its engine, worker and parity tests, so the Dockerfile and site cannot rot between releases.

---

## Troubleshooting

**`Package 'pdfium' … not found`** — the build cannot see PDFium. `make build` sets
`PKG_CONFIG_PATH` for you; a bare `go build` needs
`PKG_CONFIG_PATH=$PWD/.pdfium/lib/pkgconfig`. Run `make deps` first.

**`epubcheck: validation disabled`** — `EPUBCHECK_JAR` points at nothing and no `epubcheck` is on
`PATH`. Run `make deps`, or export the jar path. Validation is fail-closed only when it can run;
when it cannot, the run says so instead of pretending.

**The Kindle button is missing, or `reflow convert -o book.azw3` cannot find kindling** — kindling-cli was not found in `KINDLING_BIN`, on `PATH` or under `.kindling/`. Run `make kindling`, install kindling-cli, or set `KINDLING_BIN`; the server prints `reflow: Kindle downloads are off: ...` when it is unavailable. Kindle output is optional and EPUB conversion is unaffected.

**A scanned page comes back empty** — Tesseract is not installed, or the language pack is missing.
Install `tesseract-ocr`; the report already counts those pages as blank.

**A table is flattened** — either the producer drew no rules and the content split did not find a
clean single-column-to-multi-column run, or the rows did not form a grid. The verdict names the
table; `extract -layout` shows what the page looked like.

**Text appears in the wrong order** — the layout stage's band decision is the suspect. Run
`extract -layout` to see the bands and the columns chosen; the rules are in "Reading order is
decided per band" above.

**A PDF asks for a password, or says it needs one** — the file is encrypted and no password was
supplied. `reflow convert -password …` or the web prompt. Reflow does not remove DRM, so a
password you do not have is a document Reflow cannot convert.

**The archive binary cannot find `libpdfium`** — the archive must be unpacked as a whole; the
library is found relative to the binary (`lib/` beside it). Moving just the executable breaks that.

**A 300-page book takes a while** — extraction is CPU-bound PDFium work, page by page. The web
job API shows page progress; the CLI prints when it is done. This is not a network wait.

**The browser page says "The converter didn’t download"** — `app.<hash>.wasm`,
`pdfium.<hash>.wasm` or `worker.js` did not load. Serve the `dist/site` directory over HTTP (not
the file from disk), and keep the generated files together; a URL that does not map to that
directory fails the same way. If the host sets its own Content-Security-Policy instead of reading
`_headers`, allow `script-src 'self' 'wasm-unsafe-eval'`, `worker-src 'self'` and
`connect-src 'self'`; a policy that blocks WebAssembly or the worker stops the converter.

**The browser page says "This browser can’t run the converter"** — WebAssembly or module workers
are missing, or a policy blocked the worker. Use a current Chrome, Edge, Firefox or Safari; if you
set the headers by hand, allow same-origin workers and `'wasm-unsafe-eval'`.

**The browser conversion stops with "The conversion stopped"** — the device may have run out of
memory. Close other tabs and try again, split the PDF, or use a computer; phones and smaller
machines can run out before the 100 MB and 1,000 page limits. The same message appears if the
converter crashes unexpectedly.

---

## Known limits

- **Equations are images with alt text, not MathML.** Display formulas drawn as dark curved vector
  paths are cropped at 288 DPI into `<figure class="equation">` PNGs with `alt="Equation"`; the
  formula is not transcribed, so it cannot be searched or read as mathematics, and formulas that
  exist only in a scan or bitmap are not recovered as text. Formulas a PDF stores as ordinary text
  stay in the text flow, where fractions and stacked parts can read out of order.
- **Headings without a PDF outline depend on type size.** Diagram labels and table cells set in
  large type can still pass as headings, and a rotated or unusual-font title that shares its page
  with ordinary text can be missed.
- **A code line split by a wide gap is joined only when the right part clearly belongs to it.** It
  must open with a comment marker, an assignment or arrow, or a tree branch; anything else, such as
  a second value column, keeps its own line. A second column made only of `# ` comments looks the
  same as trailing comments and is joined.
- **A bullet separated from its text by an icon stays on its own.** List items start only when a
  line opens with a bullet glyph followed directly by its text; when an icon sits between the
  bullet and the words, the bullet stays as its own paragraph rather than becoming a list item
  with the text.
- **An arrow chain is read from its first box on the page whatever way the arrows point.** Connectors
  between boxed monospaced labels are followed only when they form one simple chain over every box,
  and the chain starts from the endpoint that comes first in grid order; arrowhead direction is not
  read, and diagonal connectors are not followed. Labels are regrouped only when they sit in small
  drawn boxes on a page without running prose; unboxed or staggered monospaced diagrams still keep
  the order their text appears in the PDF.
- **An indented paragraph right after a wrapped list item with no extra space stays in the item.**
  The list-exit rule needs either a clear vertical gap or a one-line item followed by lines
  returning to the column margin; a wrapped item followed at normal leading by an indented
  paragraph is read as part of that item.
- **Footnote detection is geometric and needs a reference.** A note is a short, small-type
  paragraph in the bottom third of a page that starts with a bare marker (a number, `*`, `†`, `‡`,
  `§`) and closes a sentence, and the page's text must cite that marker (a raised marker or `[3]`).
  Without the citation it is a diagram label, a numbered step or code output — all of them small
  type at the foot of a page — and it stays as body text. Notes above the bottom third, notes
  numbered as `1)`, and notes whose reference the extractor cannot see are kept as text.
- **Links a book cannot offer are skipped by name.** Only `http`, `https` and `mailto` targets are
  carried; `javascript:`, `data:`, `file:` and links to other documents are counted in the report.
  A link to a page that carries no anchor (a blank page) stays as plain text.
- **Vector figures are rasterised and alpha is flattened.** A recovered vector diagram is rendered
  at 144 DPI as one raster image; its vector data is not kept. Labels drawn inside a figure live
  in the image and its `alt` text, capped at 250 runes, not in the reading flow. Only `Figure N`
  captions (including appendix forms such as `Figure A.6`) are recognised, and uncaptioned
  artwork is kept only when it is clearly a diagram or picture. PNG alpha is flattened onto white.
- **Scans without a text layer become T3 page-image books.** Every page is rendered to an image,
  so the layout is faithful but the text is neither selectable nor searchable. In the CLI and
  server, scanned pages that OCR can read still reflow as T2.
- **The browser version is narrower than the CLI and server.** It gates on the built-in structural
  checker (`RFL-001` and up) instead of EPUBCheck, has no AZW3 output and no OCR, so scans become
  T3 page-image books. It shares the 100 MB and 1,000 page limits, though device memory can run out
  first. It has been tested in desktop browsers and phone simulators, not on a physical phone (see
  [The browser version](#the-browser-version)).
- **Balanced narrow columns are ambiguous.** A pair of narrow columns with no margin context reads
  row-wise. The real invoice's header escapes only because its address runs longer.
- **A margin-anchored label/value grid** would read column-wise (labels, then values). Ruled grids
  are recovered as tables first, so the case is untested by the corpus.
- **The strip rule assumes margin-aligned runs are headers.** A narrow sidebar running the whole
  page would misplace it.
- **Kindle output is AZW3 (KF8) only.** There is no MOBI or KFX export. AZW3 is for copying to a
  Kindle over USB, while Send to Kindle takes the EPUB; images over 128 KB are recompressed for
  the standard view, with the originals kept for high-resolution screens.
- **The Kindle contents and verifier have limits.** Contents entries follow their position in the
  book, and labels are cut at 500 bytes. The verifier decodes the AZW3 and compares its text,
  images and contents with the EPUB, but does not render the book, and it has not been checked on
  a physical Kindle.
- **`ace` is not wired.** Its Electron runner crashes on current Node and its Puppeteer runner
  needs a Chrome that is not present; the accessibility contract is enforced in the writer instead.
- **Windows is not built.** PDFium exists for Windows, but the Tesseract and EPUBCheck paths have
  never been exercised there.
- **No accounts and no history.** `serve` is a local, single-user tool with one optional shared
  password; the job store is in memory and expires.

---

## Licence

Apache-2.0 — see [LICENSE](LICENSE) and [NOTICE](NOTICE).

Reflow bundles other people's work: PDFium (BSD-3-Clause), pdfcpu (Apache-2.0),
go-pdfium (MIT), and at runtime Tesseract (Apache-2.0) and EPUBCheck
(BSD-3-Clause). [THIRD_PARTY.md](THIRD_PARTY.md) says what is linked, what is
installed, and where each licence text lives. The container image carries the
full set under `/usr/share/doc/reflow/`. The static site built by `make site`
ships PDFium as WebAssembly, go-pdfium's browser host, and Go's `wasm_exec.js`
and runtime; its `licenses/` directory carries the licence texts of Reflow, Go,
go-pdfium, PDFium and every Go module linked into `app.wasm`.

AZW3 output runs kindling-cli, a separate MIT-licensed program installed
beside Reflow rather than linked into the binary; its own licence and dependency
notices are under `/usr/share/doc/reflow/kindling/` in the image, and release
archives do not include it.
