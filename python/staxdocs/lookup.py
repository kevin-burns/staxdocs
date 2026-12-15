"""Lookup: the use cases behind every command (contract §4). The CLI and, later, MCP mode
are thin adapters over `Library`; neither decides anything this module does not."""

from __future__ import annotations

import dataclasses
import datetime
import re
import time
import urllib.parse
from collections.abc import Callable

from . import catalogue, extract, index
from .contract import Catalogue, CatalogueEntry, Page, Section
from .fetch import Emit, Fetcher, FetchError, Validators
from .store import EXTRACTOR_VERSION, Crawl, Store, Stored, UnsafePath

BASE = catalogue.BASE
DEEP = 5  # pages fetched on demand when the index is partial
CATALOGUE_MAX_AGE = datetime.timedelta(days=1)
SNIPPET = 240
UNSAFE = "unsafe page path"  # the reason a sitemap path the store refuses is listed as failed


class LookupError_(Exception):
    """A request that cannot be answered: exit 2, with this message."""


@dataclasses.dataclass(frozen=True)
class IndexState:
    complete: bool
    pages: int
    catalogue: int


@dataclasses.dataclass(frozen=True)
class Hit:
    title: str
    url: str
    section: str
    level: int
    score: float
    retrieved: str
    snippet: str


@dataclasses.dataclass(frozen=True)
class FindResult:
    query: str
    lang: str
    index: IndexState
    hits: list[Hit]


@dataclasses.dataclass(frozen=True)
class OutlineEntry:
    anchor: str
    heading: str
    level: int


@dataclasses.dataclass(frozen=True)
class OutlineResult:
    title: str
    url: str
    lang: str
    last_updated: str | None
    retrieved: str
    alternates: dict[str, str]
    sections: list[OutlineEntry]


@dataclasses.dataclass(frozen=True)
class SectionResult:
    title: str
    url: str
    section: str
    level: int
    retrieved: str
    last_updated: str | None
    markdown: str
    links: list[str]


@dataclasses.dataclass(frozen=True)
class Failure:
    url: str
    error: str


@dataclasses.dataclass(frozen=True)
class IndexResult:
    langs: list[str]
    catalogue: int
    fetched: int
    unchanged: int
    skipped: int
    missing: list[str]
    failed: list[Failure]
    seconds: float


def _utc_now() -> datetime.datetime:
    return datetime.datetime.now(datetime.UTC)


class Library:
    def __init__(
        self,
        store: Store,
        fetcher: Fetcher,
        *,
        emit: Emit = lambda event: None,
        now: Callable[[], datetime.datetime] = _utc_now,
        monotonic: Callable[[], float] = time.monotonic,
    ) -> None:
        self.store, self.fetcher, self.emit, self.now, self.monotonic = store, fetcher, emit, now, monotonic

    # -- catalogue -----------------------------------------------------------------------------

    def catalogue(self, *, refresh: bool = False) -> Catalogue:
        cached = self.store.catalogue()
        if cached and not refresh:
            cat, retrieved = cached
            if self.now() - datetime.datetime.fromisoformat(retrieved) < CATALOGUE_MAX_AGE:
                return cat
        try:
            cat = catalogue.load(self.fetcher)
        except FetchError as e:
            if cached:  # stale beats nothing; say so
                self.emit({"type": "error", "message": f"catalogue refresh failed, using cached copy: {e}"})
                return cached[0]
            raise LookupError_(f"cannot load the sitemap: {e}") from e
        self.store.put_catalogue(cat, self._stamp())
        return cat

    def resolve(self, ref: str, lang: str) -> CatalogueEntry:
        """A URL, a path, or a path without slashes -> the catalogue entry it names."""
        path = urllib.parse.urlsplit(ref).path if ref.startswith(("http://", "https://")) else ref
        path = "/" + path.strip("/") + "/" if path.strip("/") else "/"
        if lang == "de" and not path.startswith("/de/"):
            path = "/de" + path
        for e in self.catalogue().entries:
            if e.path == path:
                return e
        raise LookupError_(f"{path} is not in the catalogue (not in the sitemap, or excluded by robots.txt)")

    # -- one page ------------------------------------------------------------------------------

    def page(self, entry: CatalogueEntry) -> Stored:
        """The stored copy if retrieved today and current; otherwise a (conditional) fetch."""
        try:
            stored = self.store.get(entry.path)
        except UnsafePath as e:
            raise LookupError_(str(e)) from e
        if stored and stored.extractor == EXTRACTOR_VERSION and stored.retrieved[:10] == self._today():
            return stored
        return self._fetch_one(entry, stored)

    def _fetch_one(self, entry: CatalogueEntry, stored: Stored | None) -> Stored:
        current = stored if stored and stored.extractor == EXTRACTOR_VERSION else None
        validators = Validators(current.etag, current.last_modified) if current else None
        try:
            resp = self.fetcher.get(entry.url, validators)
        except FetchError as e:
            raise LookupError_(str(e)) from e
        return self._absorb(entry, current, resp)

    def _absorb(self, entry: CatalogueEntry, current: Stored | None, resp) -> Stored:
        if resp.status == 304 and current:
            new = dataclasses.replace(current, retrieved=self._stamp())
        else:
            try:
                page = extract.page(resp.body.decode("utf-8"), resp.url)
            except extract.ExtractionError as e:
                raise LookupError_(str(e)) from e  # already names the URL
            except UnicodeDecodeError as e:
                raise LookupError_(f"{entry.url}: not UTF-8: {e}") from e
            v = resp.validators
            new = Stored(page, self._stamp(), v.etag, v.last_modified, EXTRACTOR_VERSION)
        try:
            self.store.put(entry.path, new)
        except UnsafePath as e:
            raise LookupError_(UNSAFE) from e
        return new

    def outline(self, ref: str, lang: str) -> OutlineResult:
        s = self.page(self.resolve(ref, lang))
        p = s.page
        return OutlineResult(
            p.title,
            p.url,
            p.lang,
            p.last_updated,
            s.retrieved[:10],
            p.alternates,
            [OutlineEntry(x.anchor, x.heading, x.level) for x in p.sections],
        )

    def section(self, ref: str, which: str, lang: str) -> SectionResult:
        s = self.page(self.resolve(ref, lang))
        secs = s.page.sections
        i = _find_section(secs, which)
        if i is None:
            raise LookupError_(f"no section {which!r}; sections: " + ", ".join(f"#{x.anchor}" for x in secs))
        head = secs[i]
        parts, links = [head.markdown] if head.markdown else [], list(head.links)
        for sub in secs[i + 1 :]:
            if sub.level <= head.level:
                break
            parts.append("#" * sub.level + " " + sub.heading + ("\n\n" + sub.markdown if sub.markdown else ""))
            links += [u for u in sub.links if u not in links]
        return SectionResult(
            s.page.title,
            _anchor_url(s.page, head),
            head.heading,
            head.level,
            s.retrieved[:10],
            s.page.last_updated,
            "\n\n".join(parts),
            links,
        )

    # -- find ----------------------------------------------------------------------------------

    def find(self, query: str, lang: str, limit: int, deep: int = DEEP) -> FindResult:
        entries = [e for e in self.catalogue().entries if e.lang == lang]
        stored = {s.page.url: s for s in self.store.all(lang)}
        indexed_paths = {urllib.parse.urlsplit(u).path for u in stored}
        crawl = self.store.crawl()
        # Complete = the latest crawl that covered this lang ran to the end. Not "every page
        # stored": a sitemap page that 404s for good would otherwise keep the index partial
        # for ever.
        complete = bool(crawl and lang in crawl.langs)
        if not complete:
            missing = [e for e in entries if e.path not in indexed_paths]
            for entry in index.rank_slugs(query, missing, lang, deep):
                try:
                    s = self._fetch_one(entry, None)
                except LookupError_ as e:
                    self.emit({"type": "error", "message": str(e)})
                    continue
                stored[s.page.url] = s
            self.emit(
                {
                    "type": "partial-index",
                    "message": f"index is partial ({len(stored)} of {len(entries)} {lang} pages); "
                    "results may miss pages",
                    "hint": "staxdocs index",
                }
            )
        ranked = index.rank_sections(query, [s.page for s in stored.values()], lang, limit)
        hits = [
            Hit(
                p.title,
                _anchor_url(p, sec),
                sec.heading,
                sec.level,
                round(score, 4),
                stored[p.url].retrieved[:10],
                _snippet(sec.markdown),
            )
            for score, p, sec in ranked
        ]
        return FindResult(query, lang, IndexState(complete, len(stored), len(entries)), hits)

    # -- index ---------------------------------------------------------------------------------

    def build_index(self, langs: list[str], workers: int) -> IndexResult:
        start = self.monotonic()
        crawl = self.store.crawl()
        resuming = crawl is not None and not crawl.complete
        started = crawl.started if resuming else self._stamp()
        # The languages of this run are being rebuilt: partial until it ends (contract §7.3).
        kept = set(crawl.langs) - set(langs) if crawl else set()
        self.store.put_crawl(Crawl(started, False, sorted(kept)))
        cat = self.catalogue(refresh=not resuming)
        entries = [e for e in cat.entries if e.lang in langs]
        todo: list[tuple[CatalogueEntry, Stored | None]] = []
        failed: list[Failure] = []
        for e in entries:
            try:
                s = self.store.get(e.path)
            except UnsafePath:  # sitemap input we cannot store: this page fails, the run goes on
                failed.append(Failure(e.url, UNSAFE))
                continue
            if resuming and s and s.extractor == EXTRACTOR_VERSION and s.retrieved >= started:
                continue  # done earlier in this same crawl
            todo.append((e, s if s and s.extractor == EXTRACTOR_VERSION else None))
        by_url = {e.url: (e, s) for e, s in todo}
        fetched = unchanged = 0
        missing: list[str] = []
        total, last = len(todo), 0.0
        work = ((e.url, Validators(s.etag, s.last_modified) if s else None) for e, s in todo)
        for done, (url, result) in enumerate(self.fetcher.many(work, workers), start=1):
            entry, current = by_url[url]
            if isinstance(result, FetchError) and result.missing:
                missing.append(url)
            elif isinstance(result, FetchError):
                failed.append(Failure(url, result.reason))
            else:
                try:
                    self._absorb(entry, current, result)
                    if result.status == 304:
                        unchanged += 1
                    else:
                        fetched += 1
                except LookupError_ as e:
                    failed.append(Failure(url, str(e)))
            elapsed = self.monotonic() - start
            if elapsed - last >= 0.5 or done == total:
                last = elapsed
                eta = round(elapsed / done * (total - done), 1) if done else None
                self.emit(
                    {
                        "type": "progress",
                        "lang": entry.lang,
                        "done": done,
                        "total": total,
                        "failed": len(failed),
                        "eta_seconds": eta,
                    }
                )
        self.store.put_crawl(
            Crawl(started, True, sorted(kept | set(langs)))
        )  # ran to the end; failures are in the result
        skipped = sum(1 for path in cat.excluded if catalogue.lang_of(path) in langs)
        return IndexResult(
            langs,
            len(entries),
            fetched,
            unchanged,
            skipped,
            sorted(missing),
            failed,
            round(self.monotonic() - start, 1),
        )

    # -- time ----------------------------------------------------------------------------------

    def _stamp(self) -> str:
        return self.now().isoformat(timespec="seconds")

    def _today(self) -> str:
        return self.now().date().isoformat()


def _anchor_url(page: Page, section: Section) -> str:
    return page.url if section.anchor == "_top" else f"{page.url}#{section.anchor}"


def _find_section(secs: list[Section], which: str) -> int | None:
    want = which.removeprefix("#")
    for i, s in enumerate(secs):
        if s.anchor == want:
            return i
    folded = want.casefold()
    for i, s in enumerate(secs):
        if s.heading.casefold() == folded:
            return i
    return None


def _snippet(markdown: str) -> str:
    text = re.sub(r"[ \t\n\r\f]+", " ", markdown).strip(" \t\n\r\f")  # ASCII only: keep U+00A0
    if len(text) <= SNIPPET:
        return text
    cut = text[:SNIPPET].rsplit(" ", 1)[0]
    return cut + " …"
