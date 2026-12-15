"""Index: ranking with no I/O. BM25 over sections, and slug ranking for a partial index.

NOT YET IN THE CONTRACT. Tokenising and stemming rules decide which hits come first, so
they must be written into contract/README.md (with a find golden) before the Go port, or
the two will rank differently. Measure on the real crawl first; this is the tracer.
"""

from __future__ import annotations

import json
import math
import pathlib
import re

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
# English only: a crude suffix strip, as docs-lookup. German compounds need more than
# suffixes (Schlüsselrotation vs Schlüssel rotieren); left unstemmed until measured.
_SUFFIXES_EN = ("ations", "ation", "ings", "ing", "als", "al", "ed", "es", "s", "e")


def stem(word: str, lang: str) -> str:
    if lang != "en":
        return word
    for suffix in _SUFFIXES_EN:
        if word.endswith(suffix) and len(word) - len(suffix) >= 3:
            return word[: -len(suffix)]
    return word


def tokens(text: str, lang: str) -> list[str]:
    stop = STOPWORDS.get(lang, set())
    return [stem(t, lang) for t in _TOKEN.findall(text.lower()) if t not in stop]


def section_tokens(section: Section, lang: str) -> list[str]:
    # The heading counts twice: it says what the section is about. The page title is NOT
    # mixed in: it is in every section of the page, which drove its IDF to ~0 and let the
    # shortest section win (measured 2026-12-15 on the DE fixture). It is scored on its own.
    return tokens(section.heading, lang) * 2 + tokens(section.markdown, lang)


TITLE_WEIGHT = 0.5


def bm25(query: list[str], docs: list[list[str]], k1: float = 1.5, b: float = 0.75) -> list[float]:
    if not docs:
        return []
    n = len(docs)
    avg = sum(len(d) for d in docs) / n or 1.0
    df: dict[str, int] = {}
    for d in docs:
        for t in set(d):
            df[t] = df.get(t, 0) + 1
    scores = []
    for d in docs:
        tf: dict[str, int] = {}
        for t in d:
            tf[t] = tf.get(t, 0) + 1
        s = 0.0
        for q in set(query):
            if q in tf:
                idf = math.log(1 + (n - df[q] + 0.5) / (df[q] + 0.5))
                s += idf * tf[q] * (k1 + 1) / (tf[q] + k1 * (1 - b + b * len(d) / avg))
        scores.append(s)
    return scores


def rank_sections(query: str, pages: list[Page], lang: str, limit: int) -> list[tuple[float, Page, Section]]:
    """BM25 over section heading + body, plus TITLE_WEIGHT x BM25 of the page title.
    Sections with no markdown are never hits: there is nothing in them to cite."""
    q = tokens(query, lang)
    title_score = dict(zip((p.url for p in pages), bm25(q, [tokens(p.title, lang) for p in pages]), strict=True))
    pairs = [(p, s) for p in pages for s in p.sections if s.markdown]
    scores = bm25(q, [section_tokens(s, lang) for _, s in pairs])
    ranked = sorted(
        (
            (score + TITLE_WEIGHT * title_score[p.url], p, s)
            for score, (p, s) in zip(scores, pairs, strict=True)
            if score + title_score[p.url] > 0
        ),
        key=lambda x: (-x[0], x[1].url, x[2].anchor),
    )
    return ranked[:limit]


def rank_slugs(query: str, entries: list[CatalogueEntry], lang: str, limit: int) -> list[CatalogueEntry]:
    """For a partial index: which unfetched pages to fetch first, judged by URL path alone."""
    q = set(tokens(query, lang))
    scored = []
    for e in entries:
        words = tokens(e.path.replace("-", " ").replace("/", " "), lang)
        hits = sum(1 for w in words if w in q)
        if hits:
            scored.append((-hits, len(words), e.path, e))
    return [e for *_, e in sorted(scored)[:limit]]
