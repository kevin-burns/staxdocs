"""The shapes in contract/staxdocs.schema.json and their byte-exact JSON form (contract §3).

Field order in each dataclass IS the key order in the output: keep it in step with the
order of `properties` in the schema.
"""

from __future__ import annotations

import dataclasses
import json
from typing import Literal

Lang = Literal["en", "de"]


@dataclasses.dataclass(frozen=True)
class CatalogueEntry:
    url: str
    path: str
    lang: Lang


@dataclasses.dataclass(frozen=True)
class Catalogue:
    entries: list[CatalogueEntry]
    excluded: list[str]  # paths robots.txt rules out, in sitemap order


@dataclasses.dataclass(frozen=True)
class Section:
    anchor: str
    heading: str
    level: int
    markdown: str
    links: list[str]


@dataclasses.dataclass(frozen=True)
class Page:
    url: str
    lang: Lang
    title: str
    last_updated: str | None
    alternates: dict[str, str]
    sections: list[Section]


def dumps(obj: object) -> str:
    """Contract §3: UTF-8 as-is, no HTML escaping, two-space indent, one trailing newline."""
    return escape_separators(json.dumps(_plain(obj), ensure_ascii=False, indent=2)) + "\n"


def escape_separators(text: str) -> str:
    """Go's encoder always escapes U+2028 and U+2029, so both implementations do (§3). They
    only occur inside JSON strings, so replacing them in the whole text is safe."""
    return text.replace("\u2028", "\\u2028").replace("\u2029", "\\u2029")


def _plain(obj: object) -> object:
    # dataclasses.asdict would also work, but it deep-copies and hides the key-order rule.
    if dataclasses.is_dataclass(obj) and not isinstance(obj, type):
        return {f.name: _plain(getattr(obj, f.name)) for f in dataclasses.fields(obj)}
    if isinstance(obj, list):
        return [_plain(x) for x in obj]
    if isinstance(obj, dict):
        return {k: _plain(v) for k, v in obj.items()}
    return obj
