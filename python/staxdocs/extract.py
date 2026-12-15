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
_DROPPED_TAGS = {"script", "style", "svg", "link", "template"}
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
}
_HEADINGS = {"h2": 2, "h3": 3, "h4": 4, "h5": 5, "h6": 6}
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


def _heading_of(node: _Node) -> _Node | None:
    """A top-level heading, bare or wrapped in Starlight's div.sl-heading-wrapper."""
    if node.tag in _HEADINGS:
        return node
    if node.tag == "div" and "sl-heading-wrapper" in node.classes:
        return next((c for c in node.elements() if c.tag in _HEADINGS), None)
    return None


def _sections(content: _Node, url: str, title: str) -> list[Section]:
    groups: list[tuple[str, str, int, list[_Node | str]]] = [("_top", title, 1, [])]
    for child in content.children:
        heading = _heading_of(child) if isinstance(child, _Node) else None
        if heading is not None:
            groups.append((heading.attrs.get("id", ""), _collapse(heading.text()), _HEADINGS[heading.tag], []))
        else:
            if isinstance(child, _Node) and child.find(lambda n: n.tag in _HEADINGS):
                raise ExtractionError(f"{url}: heading nested in <{child.tag}>; not covered by contract v1")
            groups[-1][3].append(child)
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
        if node.tag in ("ul", "ol"):
            return [self.list(node)]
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
        inner = "".join(c if isinstance(c, str) else self.inline(c) for c in node.children)
        if node.tag in ("strong", "b"):
            return f"**{inner}**"
        if node.tag in ("em", "i"):
            return f"*{inner}*"
        if node.tag == "a" and "href" in node.attrs:
            href = urllib.parse.urljoin(self.page_url, node.attrs["href"])
            if href not in self.links:
                self.links.append(href)
            return f"[{inner}]({href})"
        return inner

    def list(self, node: _Node) -> str:
        items = [self.blocks(li.children) for li in node.elements() if li.tag == "li"]
        rendered = []
        for n, item in enumerate(items, start=1):
            marker = f"{n}. " if node.tag == "ol" else "- "
            first, *rest = item or [""]
            text = marker + _indent(first, len(marker))[len(marker) :]
            rendered.append("\n\n".join([text, *(_indent(b, len(marker)) for b in rest)]))
        tight = all(len(item) <= 1 for item in items)
        return ("\n" if tight else "\n\n").join(rendered)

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
