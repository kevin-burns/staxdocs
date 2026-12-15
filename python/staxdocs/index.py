"""Index: ranking with no I/O. BM25 over sections, and slug ranking for a partial index.

Every rule here is contract §7. The choices were measured with eval_ranking.py against
eval/ranking.json on the 2026-12-15 crawl; the numbers are in the contract.
"""

from __future__ import annotations

import dataclasses
import json
import math
import pathlib
import re
import urllib.parse

from .contract import CatalogueEntry, Page, Section

# Letters and digits in any script, including ä ö ü ß. Explicit class, not \w, because \w
# also matches "_" and its Unicode coverage differs between Python and Go.
_TOKEN = re.compile(r"[0-9a-zà-öø-ÿſß]+")

# Ranking data shared with the Go port, so it lives with the contract, not in either codebase.
STOPWORDS: dict[str, frozenset[str]] = {
    lang: frozenset(words)
    for lang, words in json.loads(
        (pathlib.Path(__file__).resolve().parents[2] / "contract" / "stopwords.json").read_text(encoding="utf-8")
    ).items()
}
# Crude suffix strips, first match wins, the stem kept at least 3 (EN) / 4 (DE) characters.
# German compounds stay whole (Zugangsschlüssel does not reach Anmeldeinformationen).
_SUFFIXES_EN = ("ations", "ation", "ings", "ing", "als", "al", "ed", "es", "s", "e")


_SUFFIXES_DE = ("ungen", "ung", "en", "er", "es", "e", "n", "s")


def stem(word: str, lang: str) -> str:
    suffixes, keep = (_SUFFIXES_EN, 3) if lang == "en" else (_SUFFIXES_DE, 4)
    for suffix in suffixes:
        if word.endswith(suffix) and len(word) - len(suffix) >= keep:
            return word[: -len(suffix)]
    return word


def tokens(text: str, lang: str) -> list[str]:
    stop = STOPWORDS.get(lang, set())
    return [stem(t, lang) for t in _TOKEN.findall(text.lower()) if t not in stop]


@dataclasses.dataclass(frozen=True)
class Ranking:
    """Every knob that changes which hit comes first. Defaults are the measured choice; the
    eval harness (python/eval_ranking.py over eval/ranking.json) compares alternatives."""

    title_weight: float = 0.5  # x BM25 of the page title, added to each of its sections
    path_weight: float = 1.0  # x BM25 of the URL path tokens, added the same way
    path_langs: tuple[str, ...] = ("en",)  # slugs are English even under /de/
    heading_repeat: int = 2  # the heading's tokens count this many times in its section


DEFAULT = Ranking()


def section_tokens(section: Section, lang: str, ranking: Ranking = DEFAULT) -> list[str]:
    # The page title is NOT mixed in: it is in every section of the page, which drove its
    # IDF to ~0 and let the shortest section win (measured 2026-12-15 on the DE fixture).
    return tokens(section.heading, lang) * ranking.heading_repeat + tokens(section.markdown, lang)


def path_tokens(url: str, lang: str) -> list[str]:
    path = urllib.parse.urlsplit(url).path
    if lang == "de":
        path = path.removeprefix("/de")
    return tokens(path.replace("-", " ").replace("/", " ").replace("_", " "), lang)


def bm25(query: dict[str, float], docs: list[list[str]], k1: float = 1.5, b: float = 0.75) -> list[float]:
    if not docs:
        return []
    n = len(docs)
    avg = sum(len(d) for d in docs) / n or 1.0
    df: dict[str, int] = {}
    for d in docs:
        for t in set(d):
            df[t] = df.get(t, 0) + 1
    terms = sorted(query)  # fixed summation order, so Python and Go add floats alike
    scores = []
    for d in docs:
        tf: dict[str, int] = {}
        for t in d:
            tf[t] = tf.get(t, 0) + 1
        s = 0.0
        for q in terms:
            if q in tf:
                idf = math.log(1 + (n - df[q] + 0.5) / (df[q] + 0.5))
                s += query[q] * idf * tf[q] * (k1 + 1) / (tf[q] + k1 * (1 - b + b * len(d) / avg))
        scores.append(s)
    return scores


def rank_sections(
    query: str, pages: list[Page], lang: str, limit: int, ranking: Ranking = DEFAULT
) -> list[tuple[float, Page, Section]]:
    """BM25 over section heading + body, plus weighted BM25 of the page title and URL path.
    Sections with no markdown are never hits: there is nothing in them to cite."""
    q = tokens(query, lang)
    pairs = [(p, s) for p in pages for s in p.sections if s.markdown]
    section_docs = [section_tokens(s, lang, ranking) for _, s in pairs]
    title_docs = [tokens(p.title, lang) for p in pages]
    path_docs = [path_tokens(p.url, lang) for p in pages]
    weights = {t: 1.0 for t in q}
    path_weight = ranking.path_weight if lang in ranking.path_langs else 0.0
    page_score = {
        p.url: ranking.title_weight * t + path_weight * u
        for p, t, u in zip(pages, bm25(weights, title_docs), bm25(weights, path_docs), strict=True)
    }
    scored = (
        (score + page_score[p.url], p, s)
        for score, (p, s) in zip(bm25(weights, section_docs), pairs, strict=True)
        if score + page_score[p.url] > 0
    )
    return sorted(scored, key=lambda x: (-x[0], x[1].url, x[2].anchor))[:limit]


def rank_slugs(query: str, entries: list[CatalogueEntry], lang: str, limit: int) -> list[CatalogueEntry]:
    """For a partial index: which unfetched pages to fetch first, judged by URL path alone."""
    q = set(tokens(query, lang))
    scored = []
    for e in entries:
        words = path_tokens(e.url, lang)  # contract §7.3: the §7.2 path tokens
        hits = sum(1 for w in words if w in q)
        if hits:
            scored.append((-hits, len(words), e.path, e))
    return [e for *_, e in sorted(scored)[:limit]]
