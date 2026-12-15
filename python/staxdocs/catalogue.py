"""Catalogue: sitemap + robots.txt -> the list of pages to index (contract §1).

No I/O of its own: `load` takes a `fetch(url) -> bytes` callable, so tests run against
testdata/site and the real fetcher (retries, User-Agent, concurrency) lives elsewhere.
"""

from __future__ import annotations

import dataclasses
import urllib.parse
from collections.abc import Callable

import defusedxml.ElementTree as SafeET

from .contract import Catalogue, CatalogueEntry, Lang

BASE = "https://docs.stackit.cloud"
SITEMAP_INDEX = BASE + "/sitemap-index.xml"
ROBOTS = BASE + "/robots.txt"
_NS = "{http://www.sitemaps.org/schemas/sitemap/0.9}"

Fetch = Callable[[str], bytes]


def load(fetch: Fetch) -> Catalogue:
    robots = Robots.parse(fetch(ROBOTS).decode("utf-8"))
    entries, excluded = [], []
    for sitemap in _locs(fetch(SITEMAP_INDEX), "sitemap"):
        for url in _locs(fetch(sitemap), "url"):
            path = urllib.parse.urlsplit(url).path or "/"
            if robots.allowed(path):
                entries.append(CatalogueEntry(url=url, path=path, lang=lang_of(path)))
            else:
                excluded.append(path)
    return Catalogue(entries=entries, excluded=excluded)


def lang_of(path: str) -> Lang:
    return "de" if path.startswith("/de/") else "en"


def _locs(xml: bytes, element: str) -> list[str]:
    root = SafeET.fromstring(xml)
    return [loc.text.strip() for loc in root.findall(f"{_NS}{element}/{_NS}loc") if loc.text]


@dataclasses.dataclass(frozen=True)
class Robots:
    """RFC 9309 for the `User-agent: *` group: plain prefix rules, longest match wins, a
    tie goes to Allow, blank lines do not end a group. Wildcards (`*`, `$`) are not
    supported; docs.stackit.cloud uses none (measured 2026-12-15)."""

    rules: tuple[tuple[str, bool], ...]  # (path prefix, allowed)

    @classmethod
    def parse(cls, text: str) -> Robots:
        rules: list[tuple[str, bool]] = []
        agents: list[str] = []
        in_rules = False  # a user-agent line after rules starts a new group
        for raw in text.splitlines():
            line = raw.split("#", 1)[0].strip()
            if ":" not in line:
                continue
            key, _, value = line.partition(":")
            key, value = key.strip().lower(), value.strip()
            if key == "user-agent":
                if in_rules:
                    agents, in_rules = [], False
                agents.append(value)
            elif key in ("allow", "disallow"):
                in_rules = True
                if "*" in agents and value:
                    rules.append((value, key == "allow"))
        return cls(rules=tuple(rules))

    def allowed(self, path: str) -> bool:
        best_len, verdict = -1, True
        for prefix, allow in self.rules:
            if path.startswith(prefix) and (len(prefix) > best_len or (len(prefix) == best_len and allow)):
                best_len, verdict = len(prefix), allow
        return verdict
