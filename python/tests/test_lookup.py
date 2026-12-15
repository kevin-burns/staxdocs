import pytest
from conftest import BASE
from staxdocs.lookup import LookupError_

EN_PATH = "/products/demo/notes/how-tos/rotate-notes-keys/"
EN = BASE + EN_PATH


def test_resolve_accepts_url_path_and_bare_path(library):
    for ref in (EN, EN_PATH, "products/demo/notes/how-tos/rotate-notes-keys"):
        assert library.resolve(ref, "en").url == EN


def test_resolve_with_lang_de_prefixes_de(library):
    assert library.resolve(EN_PATH, "de").path == "/de" + EN_PATH


def test_robots_excluded_page_is_refused_with_the_reason(library):
    with pytest.raises(LookupError_, match="robots.txt"):
        library.resolve("/platform/cost-and-billing/labels/", "en")


def test_page_uses_the_stored_copy_on_the_same_day(library, site):
    library.outline(EN_PATH, "en")
    pages_fetched = [u for u, _ in site.requests if u == EN]
    library.outline(EN_PATH, "en")
    assert [u for u, _ in site.requests if u == EN] == pages_fetched


def test_next_day_revalidates_with_a_conditional_get(library, site, clock):
    library.outline(EN_PATH, "en")
    clock.advance(days=1)
    result = library.outline(EN_PATH, "en")
    url, validators = site.requests[-1]
    assert url == EN and validators is not None and validators.etag
    assert result.retrieved == "2026-12-16"


def test_section_by_heading_is_case_insensitive(library):
    assert library.section(EN_PATH, "delete OLD keys", "en").section == "Delete old keys"


def test_unknown_section_lists_the_anchors(library):
    with pytest.raises(LookupError_, match="#rotate-the-key"):
        library.section(EN_PATH, "#nope", "en")


def test_top_section_is_the_whole_page(library):
    md = library.section(EN_PATH, "_top", "en").markdown
    assert "## Prerequisites" in md and "### Verify the rotation" in md and "## Delete old keys" in md


def test_find_on_empty_index_fetches_top_slugs_and_says_partial(library):
    result = library.find("rotate notes keys", "en", limit=3)
    assert result.index.complete is False
    assert result.hits and result.hits[0].url.startswith(EN)
    partial = [e for e in library.events if e["type"] == "partial-index"]
    assert partial and partial[0]["hint"] == "staxdocs index"


def test_find_german_on_cold_cache_finds_nothing_and_says_why(library):
    # DE pages keep English slugs (/de/.../rotate-notes-keys/), so German words cannot rank
    # them by URL. The honest answer is no hits plus the hint to build the index.
    result = library.find("Schlüssel rotieren", "de", limit=3)
    assert result.hits == [] and result.index.complete is False
    assert any(e["type"] == "partial-index" for e in library.events)


def test_find_german_once_the_page_is_stored(library):
    library.outline(EN_PATH, "de")
    result = library.find("Schlüssel rotieren", "de", limit=3)
    assert result.hits[0].url == BASE + "/de" + EN_PATH + "#schlüssel-rotieren"


def test_find_without_match_returns_no_hits(library):
    assert library.find("kubernetes", "en", limit=3).hits == []


def test_index_reports_fetched_failed_and_robots_skips(library):
    result = library.build_index(["en"], workers=2)
    assert result.catalogue == 6  # /, /cookie-notice/, label-free-reports, three Demo Notes pages
    assert result.fetched == 3
    assert result.skipped == 2  # labels/, labels-overview/
    # 404s in the sitemap are missing pages, not failures: they must not make index exit 2.
    assert result.missing == [
        BASE + "/",
        BASE + "/cookie-notice/",
        BASE + "/platform/cost-and-billing/label-free-reports/",
    ]
    assert result.failed == []
    progress = [e for e in library.events if e["type"] == "progress"]
    assert progress[-1]["done"] == progress[-1]["total"] == 6


def test_second_index_run_is_all_304_for_stored_pages(library):
    library.build_index(["en", "de"], workers=2)
    result = library.build_index(["en", "de"], workers=2)
    assert result.fetched == 0 and result.unchanged == 4


def test_interrupted_crawl_resumes_without_refetching_done_pages(library, site, clock):
    from staxdocs.store import Crawl

    library.store.put_crawl(Crawl("2026-12-15T09:00:00+00:00", False))
    library.outline(EN_PATH, "en")  # stored during this crawl
    before = len(site.requests)
    library.build_index(["en"], workers=2)
    assert EN not in [u for u, _ in site.requests[before:]]


def test_index_is_complete_once_a_crawl_ran_to_the_end_even_with_404s(library):
    library.build_index(["en"], workers=1)
    result = library.find("rotate", "en", limit=1)
    assert result.index.complete is True
    assert not any(e["type"] == "partial-index" for e in library.events)


def test_index_is_partial_while_a_crawl_is_unfinished(library):
    from staxdocs.store import Crawl

    library.store.put_crawl(Crawl("2026-12-15T09:00:00+00:00", False))
    assert library.find("rotate", "en", limit=1).index.complete is False
