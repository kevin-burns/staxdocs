"""Ranking eval: score ranking variants against eval/ranking.json over a crawled cache.

    uv run python eval_ranking.py <cache-dir>

Page-level: a query scores if any section of an expected page is in the top k. Reports
hit@1, hit@3 and MRR@5 per variant, EN and DE apart, plus the misses of the last variant.
Not a test: it needs a live crawl, which the repo never holds.
"""

from __future__ import annotations

import json
import pathlib
import sys
import urllib.parse

from staxdocs import index
from staxdocs.store import Store

REPO = pathlib.Path(__file__).resolve().parents[1]
VARIANTS = {
    # contract §7 v1 before path weighting (German stemming cannot be switched off here)
    "no path": index.Ranking(path_weight=0.0),
    "default": index.DEFAULT,
}


def main(cache: str) -> None:
    store = Store(pathlib.Path(cache))
    pages = {lang: [s.page for s in store.all(lang)] for lang in ("en", "de")}
    queries = json.loads((REPO / "eval" / "ranking.json").read_text(encoding="utf-8"))["queries"]
    for name, ranking in VARIANTS.items():
        line, misses = [], []
        for lang in ("en", "de"):
            qs = [q for q in queries if q["lang"] == lang]
            h1 = h3 = rr = 0.0
            for q in qs:
                want = {("/de" + p) if lang == "de" else p for p in q["expect"]}
                ranked = index.rank_sections(q["query"], pages[lang], lang, 5, ranking)
                got = [urllib.parse.urlsplit(p.url).path for _, p, _ in ranked]
                rank = next((i for i, path in enumerate(got, 1) if path in want), None)
                h1 += rank == 1
                h3 += rank is not None and rank <= 3
                rr += 1 / rank if rank else 0
                if not rank or rank > 1:
                    misses.append(f"  {lang} {q['query']!r}: rank {rank}; top {got[0] if got else '-'}")
            n = len(qs)
            line.append(f"{lang} hit@1 {h1 / n:.2f} hit@3 {h3 / n:.2f} mrr {rr / n:.2f}")
        print(f"{name:12} " + " | ".join(line))
    print("misses (not rank 1) of the last variant:")
    print("\n".join(misses))


if __name__ == "__main__":
    main(sys.argv[1])
