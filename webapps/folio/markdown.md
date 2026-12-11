Markdown in gserver
===================

This page is a sample of the Markdown that gserver renders (with the
`document` package of golib), and a list of where it still differs from
standard Markdown ([CommonMark](https://commonmark.org) and GitHub's
extensions to it). It is rendered by the `document` template in
`.conf/config.ogdl`, which wraps it in the same header, navbar and footer
as `index.htm`, and adds the print icon at the top: the `print` template
shows the page as A4 pages made by Folio, ready to print or to save as PDF.

## Standard Markdown

### Paragraphs and emphasis

Paragraphs are separated by a blank line. A line that wraps
.like this one, or starts with :a colon, stays in its paragraph.

Text can be *italic* or _italic_, **bold** or __bold__, ***both***,
~~struck~~ or `monospace`. Underscores inside words are text:
snake_case_name. So is a lone star, as in 2 * 3 * 4, and an escaped
one: \*not italic\*.

A line ending in two spaces  
or in a backslash\
breaks the line.

### Headers

Headers are written with `#` to `######`, or underlined with `===`
(level 1, like the title of this page) or `---` (level 2):

Underlined header
-----------------

### Lists

- a bullet list, with `-`, `*` or `+`
- items can be nested
  - indented to the text of the parent item
    - at any depth
- the other one

1. a numbered list, with `1.` or `1)`
2. second item
   - a bullet list inside a numbered one
3. third item

A numbered list may start at any number:

5. fifth
6. sixth

- A loose list (items separated by blank lines)

- renders its items as paragraphs.

  An item may hold several paragraphs.

### Quotes

> Block quotes are
> written like so.
>
> They can span several paragraphs
> and hold other blocks:
>
> - like this list
>
> > or another quote.

### Code

```
for i in 1 .. 10 {
    do_something(i)
}
```

### Tables

| Name  | Value |
|:------|------:|
| alpha | 1     |
| beta  | 2     |

### Links and images

[A link to the home page](/ "with a title"). An image is written `![alt](/path/to/image.png)`.

### Rules

Three or more `-`, `*` or `_` on a line of their own make a rule:

---

## Extensions

These are not standard Markdown.

### Header attributes {#attributes}

A header may set its id with `{#id}` (this one is `attributes`) and a
type with `{!type}`, which the data view of a document uses. Without
`{#id}` the id is the header text with underscores:
`header_attributes`.

### Task lists

- [ ] an open task
- [/] a task done
- [x] a task rejected

### Tables with a header column

|| Parameter | Min | Max |
|---|---|---|
| Vbat | 6 | 18 |
| Idd | 0.03 | 0.1 |

### Definitions

: A paragraph that starts with a colon in the first column is a
definition.

### Variables

The `.var` command inserts a value from the template context. This page
is at:

.var R.url

### Math

Formulas are written in TeX between dollars, as in Pandoc, and shown by
Folio (see the [math sample](/math.htm) for what it does): $e^{i\pi} + 1 = 0$
inline, and display math between `$$` lines:

$$
\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi}
$$

Markdown does not apply inside a formula, so $a_1 + a_2$ and
$x * y * z$ are not italics, and a line of a formula may start with `+`,
`-` or `>` without becoming a list or a quote:

$$
S_n = a_1 + a_2
+ \cdots
+ a_n
$$

Numbered equations and references work as in HTML pages:

$$
\begin{equation}\label{eq:energy}
E = mc^2
\end{equation}
$$

Equation \eqref{eq:energy} is numbered. In a table cell a `|` inside a
formula does not end the cell:

| Norm | Formula |
|------|---------|
| absolute value | $|x|$ |
| Euclidean | $\|x\|_2 = \sqrt{x_1^2 + x_2^2}$ |

Prices such as $20 and $30 stay text.

A dollar that would open a formula is written `\$`: \$x$ is text.

## Differences with standard Markdown

What still differs, to be worked on. The codes stay the same when an
item is fixed and removed, so they can be referred to.

### Code {#diff_code}

- **C1.** Code is not HTML-escaped, in code spans or in fenced blocks: a
  tag written in code is sent to the browser as a tag and disappears.
- **C2.** Indented code blocks (4 spaces) are not supported; the lines
  are a paragraph. In list items too.
- **C3.** Fences with `~~~` are not supported, only with backticks.
- **C4.** A code block is closed by any line starting with three
  backticks, also by a longer fence or one followed by text; and the
  content is not unindented by the indentation of the opening fence.
- **C5.** The info string after the opening fence becomes the CSS class
  (`code` when there is none); standard is `language-xxx` on the inner
  `code` element.

### Links and images {#diff_links}

- **L1.** Reference links (`[text][ref]` with a `[ref]: url` line) are
  not supported.
- **L2.** Autolinks in angle brackets, and bare URLs (GitHub), are not
  links.
- **L3.** A link URL may contain spaces without angle brackets
  (extension: CommonMark would not make it a link).
- **L4.** In `![alt](src)` the alt text is dropped. Whatever follows the
  source goes into the `style` attribute of the image (an extension,
  for example `width: 32px`), where the standard has a title.
- **L5.** `[](url)` is a link whose text is the URL (extension).

### Raw HTML and text

- **H1.** There are no HTML blocks: a line starting with a tag is part
  of a paragraph and gets wrapped in a `p` element, and Markdown inside
  the HTML is still processed.
- **H2.** `<`, `>` and `&` in text are sent as they are, not escaped
  (browsers mostly cope).

### Tables (GitHub extension)

- **T1.** Column alignment (`:--`, `:-:`, `--:` in the separator line)
  is not applied.
- **T3.** Any line starting with `|` starts a table, even without a
  separator line (standard: then it is a paragraph); without one the
  first row is not a header.
- **T5.** `||` at the start of the header makes the first column a header
  column (extension).

### Lists and quotes

- **Q1.** Task lists: `[x]` renders ☒ (rejected) and `[/]` ☑ (done);
  GitHub renders `[x]` as a checked checkbox, and has no `[/]`.
- **Q2.** Whether a list is loose (paragraphs in `p` elements) is decided
  with a simplified rule, which may differ from the standard in corner
  cases.
- **Q3.** Tabs are only handled in indentation (as 4 columns).

### Headers {#diff_headers}

- **E1.** Ids use underscores (`a_b_c`); GitHub uses hyphens (`a-b-c`).
  The data view and `Part()` paths depend on them.
- **E2.** `#! Title` and `##! Subtitle` render a title and a subtitle
  (extension).

### Other extensions that take over standard syntax

- **X1.** A paragraph that starts with `:` in the first column is a
  definition.
- **X2.** A paragraph that starts with `.` in the first column is a
  command (`.var`, `.csv`, `.bp`, `.page`); an unknown command is sent
  to the page as it is. The output of `.var` is not wrapped in a
  paragraph.
- **X3.** A line starting with `{` in the first column starts an OGDL
  data block that runs to the next `}` line. It is part of the data
  view of the document and does not show in the page.
- **X4.** A line of the form `name[N]{a | b}:` starts a TOON table.
- **X5.** `___?` and `_ok_?` are a text input and a submit button.
- **X6.** A link whose text is `-implements` or `-tests` is replaced by
  icons.
- **X7.** Dollars delimit math, as in Pandoc: `$…$` inline, `$$…$$`
  display, and a formula between `$$` lines is a block of its own.
  Markdown does not apply inside a formula. The page gets the TeX between
  `\(` `\)` or `\[` `\]`, for a script such as Temml to typeset. A dollar
  is text when a space follows the opening one or comes before the closing
  one, or a digit follows the closing one (`$20 and $30`); otherwise
  write `\$`.

### Not supported

- **N1.** Footnotes (GitHub).
- **N2.** Strikethrough with a single tilde (GitHub accepts `~x~`).
- **N3.** Entity and numeric character references are sent as they are
  (which works in HTML), and backslash escapes are not applied in link
  URLs.
