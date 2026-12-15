"""Extraction: Starlight HTML -> Page (contract §2).

The only module that knows docs.stackit.cloud's markup. A site redesign should break this
file and nothing else. Every rule here is written down in contract/README.md §2; when the
two disagree, the contract wins.
"""

from __future__ import annotations

import dataclasses
import html.parser
import re
import urllib.parse

from .contract import Page, Section

# Contract §2.4: ASCII whitespace only. Never `\s`: in Python it also matches U+00A0,
# which Go's RE2 does not, and the goldens are shared.
_WS = re.compile(r"[ \t\n\r\f]+")
_ASCII_WS = " \t\n\r\f"

_VOID = {"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"}
_DROPPED_TAGS = {"script", "style", "svg", "link", "template", "button"}
_INLINE = {
    "a",
    "strong",
    "b",
    "em",
    "i",
    "code",
    "span",
    "time",
    "kbd",
    "abbr",
    "sup",
    "sub",
    "small",
    "mark",
    "s",
    "del",
    "ins",
    "u",
    "q",
    "cite",
    "dfn",
    "var",
    "samp",
    "br",
    "img",
    "starlight-image-zoom-zoomable",  # wraps every content image; its zoom <button> is dropped
}
_HEADINGS = {"h2": 2, "h3": 3, "h4": 4, "h5": 5, "h6": 6}
# Layout lists: a <ul> used to stack components, rendered without bullet markers.
_LAYOUT_LISTS = {"release-note-list", "release-note-group-list", "faq-group-list"}
_ALERTS = {"astro-aside--warning": "WARNING", "astro-aside--danger": "CAUTION", "astro-aside--success": "TIP"}


class ExtractionError(Exception):
    """The page does not have the shape contract §2 describes."""


# ---- a minimal DOM -------------------------------------------------------------------------


@dataclasses.dataclass
class _Node:
    tag: str
    attrs: dict[str, str]
    children: list[_Node | str] = dataclasses.field(default_factory=list)
    parent: _Node | None = None

    @property
    def classes(self) -> set[str]:
        return set(self.attrs.get("class", "").split())

    def elements(self) -> list[_Node]:
        return [c for c in self.children if isinstance(c, _Node)]

    def walk(self):
        for c in self.elements():
            yield c
            yield from c.walk()

    def find(self, pred) -> _Node | None:
        return next((n for n in self.walk() if pred(n)), None)

    def text(self) -> str:
        return "".join(c if isinstance(c, str) else c.text() for c in self.children)


class _TreeBuilder(html.parser.HTMLParser):
    """Starlight output is generated and well-formed, so a stack builder is enough. An end
    tag closes the nearest open element with that name."""

    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.root = _Node("#document", {})
        self._open = self.root

    def handle_starttag(self, tag, attrs):
        node = _Node(tag, {k: v or "" for k, v in attrs}, parent=self._open)
        self._open.children.append(node)
        if tag not in _VOID:
            self._open = node

    def handle_startendtag(self, tag, attrs):
        self._open.children.append(_Node(tag, {k: v or "" for k, v in attrs}, parent=self._open))

    def handle_endtag(self, tag):
        node = self._open
        while node is not self.root and node.tag != tag:
            node = node.parent
        if node is not self.root:
            self._open = node.parent

    def handle_data(self, data):
        self._open.children.append(data)


def _parse(markup: str) -> _Node:
    builder = _TreeBuilder()
    builder.feed(markup)
    builder.close()
    return builder.root


# ---- page ------------------------------------------------------------------------------------


def page(markup: str, url: str) -> Page:
    doc = _parse(markup)
    main = doc.find(lambda n: n.tag == "main")
    # Not doc.find: real pages also carry div.sl-markdown-content inside feedback modals
    # outside <main> (3 per page, measured 2026-12-15). The fixture has such a decoy.
    content = main.find(lambda n: n.tag == "div" and "sl-markdown-content" in n.classes) if main else None
    if main is None or content is None:
        raise ExtractionError(f"{url}: no div.sl-markdown-content inside <main>")
    h1 = main.find(lambda n: n.tag == "h1" and n.attrs.get("id") == "_top")
    if h1 is None:
        raise ExtractionError(f"{url}: no h1#_top")
    title = _collapse(h1.text())
    updated = main.find(lambda n: n.tag == "p" and "last-updated" in n.classes)
    time = updated.find(lambda n: n.tag == "time") if updated else None
    alternates = {
        n.attrs["hreflang"]: n.attrs.get("href", "")
        for n in doc.walk()
        if n.tag == "link" and n.attrs.get("rel") == "alternate" and n.attrs.get("hreflang", "x-default") != "x-default"
    }
    lang = main.attrs.get("lang", "")
    if lang not in ("en", "de"):
        raise ExtractionError(f"{url}: <main lang={lang!r}>, expected en or de")
    return Page(
        url=url,
        lang=lang,
        title=title,
        last_updated=time.attrs.get("datetime") if time else None,
        alternates=dict(sorted(alternates.items())),
        sections=_sections(content, url, title),
    )


# ---- sections: lift every boundary heading to the top level -------------------------------
#
# Contract §2.2. A heading with an id starts a section wherever it is nested (tab panels,
# steps, release notes, FAQ groups), except inside a callout. Containers around it are
# split at the heading: each fragment keeps its tag and attributes, so a tab label repeats
# and an <ol> fragment carries a `start` that continues the numbering.


@dataclasses.dataclass(frozen=True)
class _Boundary:
    anchor: str
    heading: str
    level: int


def _is_aside(node: _Node) -> bool:
    return node.tag == "aside" and "astro-aside" in node.classes


def _boundary_of(node: _Node) -> _Boundary | None:
    if node.tag in _HEADINGS and node.attrs.get("id"):
        return _Boundary(node.attrs["id"], _collapse(node.text()), _HEADINGS[node.tag])
    return None


def _has_boundary(node: _Node) -> bool:
    if _boundary_of(node):
        return True
    return not _is_aside(node) and any(_has_boundary(c) for c in node.elements())


def _clone(node: _Node, **attrs: str) -> _Node:
    return _Node(node.tag, {**node.attrs, **attrs}, [], node.parent)


def _lift(node: _Node | str) -> list[_Node | str | _Boundary]:
    if isinstance(node, str):
        return [node]
    if (b := _boundary_of(node)) is not None:
        return [b]
    if _dropped(node) or not _has_boundary(node):
        return [node]
    if node.tag == "starlight-tabs":
        return _lift_tabs(node)
    out: list[_Node | str | _Boundary] = []
    cur = _clone(node)
    start = int(node.attrs.get("start", "1") or 1)
    li_count = 0
    for child in node.children:
        is_li = isinstance(child, _Node) and child.tag == "li"
        li_index = li_count
        li_count += is_li
        for piece in _lift(child):
            if isinstance(piece, _Boundary):
                if _has_content(cur):
                    out.append(cur)
                out.append(piece)
                # The rest of a split <li> keeps that item's number; numbering goes on from there.
                number = start + (li_index if is_li else li_count)
                cur = _clone(node, **({"start": str(number)} if node.tag == "ol" else {}))
            else:
                cur.children.append(piece)
    if _has_content(cur):
        out.append(cur)
    return out


def _lift_tabs(tabs: _Node) -> list[_Node | str | _Boundary]:
    """Tabs that contain sections: every panel after the first also starts a section, headed
    by its tab label, so a later tab's content is not filed under the previous tab's last
    heading. Every fragment keeps the tab list, so labels still resolve."""
    tablist = [c for c in tabs.elements() if c.find(lambda n: n.attrs.get("role") == "tablist")]
    labels = {t.attrs.get("id"): _collapse(t.text()) for t in tabs.walk() if t.attrs.get("role") == "tab"}
    panels = [c for c in tabs.elements() if c.attrs.get("role") == "tabpanel"]
    level = min(b.level for p in panels for b in _boundaries(p))
    out: list[_Node | str | _Boundary] = []
    cur = _clone(tabs)
    cur.children.extend(tablist)
    for i, panel in enumerate(panels):
        pieces = _lift(panel)
        if i > 0:
            pieces = [
                _Boundary(panel.attrs.get("id", ""), labels.get(panel.attrs.get("aria-labelledby"), ""), level),
                *pieces,
            ]
        for piece in pieces:
            if isinstance(piece, _Boundary):
                if _has_content(cur):
                    out.append(cur)
                out.append(piece)
                cur = _clone(tabs)
                cur.children.extend(tablist)
            else:
                cur.children.append(piece)
    if _has_content(cur):
        out.append(cur)
    return out


def _boundaries(node: _Node) -> list[_Boundary]:
    if (b := _boundary_of(node)) is not None:
        return [b]
    if _is_aside(node):
        return []
    return [x for c in node.elements() for x in _boundaries(c)]


def _has_content(node: _Node) -> bool:
    """Anything that would render: text, or an element that is not dropped and not a tab
    list. A heading wrapper's leftover after lifting is only its dropped anchor link."""
    for c in node.children:
        if isinstance(c, str):
            if c.strip(_ASCII_WS):
                return True
        elif _dropped(c) or c.attrs.get("role") == "tablist":
            continue
        elif not c.children or _has_content(c):
            return True
    return False


def _release_notes(content: _Node) -> None:
    """Contract §2.4: a release note's badges and date become the first line of its section,
    `*feature · 2026-11-20*`, placed after its heading so they are filed with the note."""
    for art in [n for n in content.walk() if n.tag == "article" and "release-note" in n.classes]:
        top = art.find(lambda n: "release-note__top" in n.classes)
        if top is None:
            continue
        badges = top.find(lambda n: "release-note__badges" in n.classes)
        time = top.find(lambda n: n.tag == "time" and "release-note__date" in n.classes)
        words = [_collapse(b.text()) for b in badges.elements()] if badges else []
        if time is not None and time.attrs.get("datetime"):
            words.append(time.attrs["datetime"][:10])
        for n in (badges, time):
            if n is not None:
                n.parent.children.remove(n)
        if words:
            line = _Node("p", {}, parent=top)
            line.children.append(_Node("em", {}, [" · ".join(w for w in words if w)], line))
            top.children.append(line)


def _sections(content: _Node, url: str, title: str) -> list[Section]:
    _release_notes(content)
    groups: list[tuple[str, str, int, list[_Node | str]]] = [("_top", title, 1, [])]
    for child in content.children:
        for piece in _lift(child):
            if isinstance(piece, _Boundary):
                groups.append((piece.anchor, piece.heading, piece.level, []))
            else:
                groups[-1][3].append(piece)
    sections = []
    for anchor, heading, level, nodes in groups:
        r = _Renderer(url)
        sections.append(Section(anchor, heading, level, "\n\n".join(r.blocks(nodes)), r.links))
    return sections


# ---- markdown --------------------------------------------------------------------------------


def _collapse(text: str) -> str:
    return _WS.sub(" ", text).strip(_ASCII_WS)


def _dropped(node: _Node) -> bool:
    return (
        node.tag in _DROPPED_TAGS
        or "sr-only" in node.classes
        or "data-pagefind-ignore" in node.attrs
        or (node.tag == "a" and "sl-anchor-link" in node.classes)
    )


def _indent(block: str, width: int) -> str:
    pad = " " * width
    return "\n".join(pad + line if line else line for line in block.split("\n"))


class _Renderer:
    """Renders one section's nodes; collects the links it renders (contract §2.2)."""

    def __init__(self, page_url: str) -> None:
        self.page_url = page_url
        self.links: list[str] = []

    def blocks(self, nodes: list[_Node | str]) -> list[str]:
        out: list[str] = []
        inline: list[str] = []

        def flush() -> None:
            text = _collapse("".join(inline))
            inline.clear()
            if text:
                out.append(text)

        for node in nodes:
            if isinstance(node, str):
                inline.append(node)
            elif _dropped(node):
                continue
            elif node.tag in _INLINE:
                inline.append(self.inline(node))
            else:
                flush()
                out.extend(self.block(node))
        flush()
        return out

    def block(self, node: _Node) -> list[str]:
        if node.tag in _HEADINGS or node.tag == "h1":
            # Not a section boundary (no id, or inside a callout): bold text in place.
            text = _collapse(self.inline_children(node))
            return [f"**{text}**"] if text else []
        if node.tag in ("ul", "ol") and node.classes & _LAYOUT_LISTS:
            return [b for li in node.elements() for b in self.blocks(li.children)]
        if node.tag in ("ul", "ol"):
            return [self.list(node)]
        if node.tag == "table":
            return [self.table(node)]
        if node.tag == "div" and "expressive-code" in node.classes:
            return [self.code(node)]
        if node.tag == "aside" and "astro-aside" in node.classes:
            return [self.alert(node)]
        if node.tag == "starlight-tabs":
            return self.tabs(node)
        return self.blocks(node.children)

    def inline(self, node: _Node) -> str:
        if _dropped(node):
            return ""
        if node.tag == "code":
            return f"`{node.text()}`"
        if node.tag == "br":
            return "<br>"
        if node.tag == "img":
            src = urllib.parse.urljoin(self.page_url, node.attrs.get("src", ""))
            return f"![{_collapse(node.attrs.get('alt', ''))}]({src})"
        inner = self.inline_children(node)
        if node.tag in ("strong", "b"):
            return f"**{inner}**"
        if node.tag in ("em", "i"):
            return f"*{inner}*"
        if node.tag == "a" and "href" in node.attrs:
            href = urllib.parse.urljoin(self.page_url, node.attrs["href"])
            if href not in self.links:
                self.links.append(href)
            return f"[{_collapse(inner)}]({href})"
        return inner

    def inline_children(self, node: _Node) -> str:
        """Block elements inside inline context (a Starlight link card is an <a> holding
        divs and a heading) are separated by spaces, so their texts do not run together."""
        parts = []
        for c in node.children:
            if isinstance(c, str):
                parts.append(c)
            elif c.tag in _INLINE:
                parts.append(self.inline(c))
            elif not _dropped(c):
                parts.append(" " + self.inline_children(c) + " ")
        return "".join(parts)

    def list(self, node: _Node) -> str:
        items = [self.blocks(li.children) for li in node.elements() if li.tag == "li"]
        rendered = []
        for n, item in enumerate(items, start=int(node.attrs.get("start", "1") or 1)):
            marker = f"{n}. " if node.tag == "ol" else "- "
            first, *rest = item or [""]
            text = marker + _indent(first, len(marker))[len(marker) :]
            rendered.append("\n\n".join([text, *(_indent(b, len(marker)) for b in rest)]))
        tight = all(len(item) <= 1 for item in items)
        return ("\n" if tight else "\n\n").join(rendered)

    def table(self, node: _Node) -> str:
        """GFM table (contract §2.4). Header = the <thead> row, or the first row without one.
        Alignment comes from the header cells' text-align. Short rows are padded."""
        rows = [tr for tr in node.walk() if tr.tag == "tr"]
        if not rows:
            return ""
        head = next((tr for tr in rows if tr.parent and tr.parent.tag == "thead"), rows[0])
        body = [tr for tr in rows if tr is not head]
        header_cells = [c for c in head.elements() if c.tag in ("th", "td")]
        width = len(header_cells)
        align = {"left": ":---", "center": ":---:", "right": "---:"}

        def alignment(cell: _Node) -> str:
            style = cell.attrs.get("style", "").replace(" ", "")
            value = next((v for k, v in align.items() if f"text-align:{k}" in style), "---")
            return value

        def row(cells: list[str]) -> str:
            cells = cells + [""] * (width - len(cells))
            return "| " + " | ".join(cells) + " |"

        out = [row([self.cell(c) for c in header_cells]), row([alignment(c) for c in header_cells])]
        out += [row([self.cell(c) for c in tr.elements() if c.tag in ("th", "td")]) for tr in body]
        return "\n".join(out)

    def cell(self, node: _Node) -> str:
        """One table cell on one line: its blocks joined with <br>, newlines inside a block
        become <br>, and | is escaped everywhere, code spans included (GFM requires it)."""
        text = "<br>".join(b.replace("\n", "<br>") for b in self.blocks(node.children))
        return text.replace("|", "\\|")

    def code(self, node: _Node) -> str:
        pre = node.find(lambda n: n.tag == "pre")
        lang = pre.attrs.get("data-language", "") if pre else ""
        if lang == "plaintext":
            lang = ""
        lines = []
        for line in node.walk():
            if line.tag == "div" and "ec-line" in line.classes:
                code = line.find(lambda n: n.tag == "div" and "code" in n.classes)
                text = code.text() if code else ""
                lines.append(text.removesuffix("\n"))
        return "\n".join([f"```{lang}", *lines, "```"])

    def alert(self, node: _Node) -> str:
        kind = next((v for k, v in _ALERTS.items() if k in node.classes), "NOTE")
        body = "\n\n".join(self.blocks(node.children))
        return "\n".join([f"> [!{kind}]", *(f"> {line}" if line else ">" for line in body.split("\n"))])

    def tabs(self, node: _Node) -> list[str]:
        labels = {t.attrs.get("id"): _collapse(t.text()) for t in node.walk() if t.attrs.get("role") == "tab"}
        out = []
        for panel in node.walk():
            if panel.attrs.get("role") == "tabpanel":
                out.append(f"**Tab: {labels.get(panel.attrs.get('aria-labelledby'), '')}**")
                out.extend(self.blocks(panel.children))
        return out
