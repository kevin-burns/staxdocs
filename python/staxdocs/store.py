"""Store: the local cache of extracted pages, the catalogue and crawl state.

One JSON file per page, mirroring the URL path, so the cache is inspectable with ls and cat.
Fetched documentation lives here and only here: never in the repo (see .gitignore).

Paths come from STACKIT's sitemap, which is input we do not control, so every file path is
checked to stay inside the store root before it is read or written.
"""

from __future__ import annotations

import dataclasses
import json
import os
import pathlib
import sys
import tempfile

from .contract import Catalogue, CatalogueEntry, Page, Section, dumps

# Bump when extraction output changes: stored pages of an older version are re-fetched
# unconditionally, because a 304 would keep markdown the new rules never produced.
EXTRACTOR_VERSION = 3


def default_root() -> pathlib.Path:
    if env := os.environ.get("STAXDOCS_CACHE"):
        return pathlib.Path(env)
    if sys.platform == "darwin":
        return pathlib.Path.home() / "Library" / "Caches" / "staxdocs"
    if xdg := os.environ.get("XDG_CACHE_HOME"):
        return pathlib.Path(xdg) / "staxdocs"
    return pathlib.Path.home() / ".cache" / "staxdocs"


@dataclasses.dataclass(frozen=True)
class Stored:
    page: Page
    retrieved: str  # ISO 8601 UTC datetime of the last successful 200 or 304
    etag: str | None
    last_modified: str | None
    extractor: int


class UnsafePath(ValueError):
    """A page path the store refuses. Sitemap paths are untrusted input: this fails that one
    page, never the run (contract §4.3)."""


@dataclasses.dataclass(frozen=True)
class Crawl:
    started: str
    complete: bool
    # Languages whose latest crawl ran to the end, sorted. A crawl removes its own languages
    # when it starts and adds them when it completes. A crawl.json from before they were
    # recorded has none (contract §7.3).
    langs: list[str] = dataclasses.field(default_factory=list)


class Store:
    def __init__(self, root: pathlib.Path) -> None:
        self.root = root.resolve()

    # -- pages ---------------------------------------------------------------------------------

    def page_file(self, path: str) -> pathlib.Path:
        if not path.startswith("/") or any(seg in ("..", ".") for seg in path.split("/")) or "\\" in path:
            raise UnsafePath(f"unsafe page path {path!r}")
        file = (self.root / "pages" / path.strip("/") / "index.json").resolve()
        if not file.is_relative_to(self.root / "pages"):
            raise UnsafePath(f"page path {path!r} escapes the store")
        return file

    def get(self, path: str) -> Stored | None:
        file = self.page_file(path)
        if not file.is_file():
            return None
        d = json.loads(file.read_text(encoding="utf-8"))
        p = d["page"]
        page = Page(
            url=p["url"],
            lang=p["lang"],
            title=p["title"],
            last_updated=p["last_updated"],
            alternates=p["alternates"],
            sections=[Section(**s) for s in p["sections"]],
        )
        return Stored(page, d["retrieved"], d["etag"], d["last_modified"], d["extractor"])

    def put(self, path: str, stored: Stored) -> None:
        self._write(self.page_file(path), dumps(stored))

    def all(self, lang: str) -> list[Stored]:
        """Stored pages whose URL locale is `lang` (contract §1), NOT whose content language
        is: 178 /de/ pages are untranslated English fallbacks (measured 2026-12-15), and
        selecting by content language returned them twice for --lang en."""
        base = self.root / "pages"
        out = []
        for file in sorted(base.rglob("index.json")) if base.is_dir() else []:
            parts = file.parent.relative_to(base).parts  # () for the root page
            rel = "/" + "".join(p + "/" for p in parts)
            stored = self.get(rel)
            if stored and ("de" if rel.startswith("/de/") else "en") == lang:
                out.append(stored)
        return out

    # -- catalogue and crawl state ------------------------------------------------------------

    def catalogue(self) -> tuple[Catalogue, str] | None:
        file = self.root / "catalogue.json"
        if not file.is_file():
            return None
        d = json.loads(file.read_text(encoding="utf-8"))
        return Catalogue([CatalogueEntry(**e) for e in d["entries"]], d["excluded"]), d["retrieved"]

    def put_catalogue(self, cat: Catalogue, retrieved: str) -> None:
        self._write(
            self.root / "catalogue.json",
            dumps({"retrieved": retrieved, "entries": cat.entries, "excluded": cat.excluded}),
        )

    def crawl(self) -> Crawl | None:
        file = self.root / "crawl.json"
        return Crawl(**json.loads(file.read_text(encoding="utf-8"))) if file.is_file() else None

    def put_crawl(self, crawl: Crawl) -> None:
        self._write(self.root / "crawl.json", dumps(crawl))

    # -- atomic write --------------------------------------------------------------------------

    def _write(self, file: pathlib.Path, text: str) -> None:
        """Write to a temp file and rename, so an interrupted crawl never leaves half a page."""
        file.parent.mkdir(parents=True, exist_ok=True)
        fd, tmp = tempfile.mkstemp(dir=file.parent, prefix=".tmp-")
        try:
            with os.fdopen(fd, "w", encoding="utf-8") as f:
                f.write(text)
            os.replace(tmp, file)
        except BaseException:
            pathlib.Path(tmp).unlink(missing_ok=True)
            raise
