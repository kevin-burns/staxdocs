import pytest
from staxdocs.contract import Page, Section
from staxdocs.store import EXTRACTOR_VERSION, Store, Stored


def _stored(url: str, lang: str = "en") -> Stored:
    page = Page(url, lang, "T", None, {}, [Section("_top", "T", 1, "x", [])])
    return Stored(page, "2026-12-15T09:00:00+00:00", None, None, EXTRACTOR_VERSION)


def test_all_includes_the_root_page(tmp_path):
    # Regression, live crawl 2026-12-15: the root page's directory became "/./" and the path
    # guard rejected it, crashing every `find` once "/" was stored.
    store = Store(tmp_path)
    store.put("/", _stored("https://docs.stackit.cloud/"))
    store.put("/products/x/", _stored("https://docs.stackit.cloud/products/x/"))
    assert sorted(s.page.url for s in store.all("en")) == [
        "https://docs.stackit.cloud/",
        "https://docs.stackit.cloud/products/x/",
    ]


@pytest.mark.parametrize("path", ["/../etc/", "/a/../../b/", "/./", "relative/", "/a\\\\b/"])
def test_page_paths_cannot_escape_the_store(tmp_path, path):
    with pytest.raises(ValueError):
        Store(tmp_path).page_file(path)


def test_all_selects_by_url_locale_not_content_language(tmp_path):
    # /de/ pages that are untranslated carry <main lang="en">; they belong to --lang de only.
    store = Store(tmp_path)
    store.put("/a/", _stored("https://docs.stackit.cloud/a/", "en"))
    store.put("/de/a/", _stored("https://docs.stackit.cloud/de/a/", "en"))  # fallback
    assert [s.page.url for s in store.all("en")] == ["https://docs.stackit.cloud/a/"]
    assert [s.page.url for s in store.all("de")] == ["https://docs.stackit.cloud/de/a/"]


def test_unsafe_path_has_its_own_type(tmp_path):
    from staxdocs.store import UnsafePath

    with pytest.raises(UnsafePath):
        Store(tmp_path).get("/a/../b/")


def test_percent_encoded_dots_are_an_ordinary_name(tmp_path):
    store = Store(tmp_path)
    store.put("/a/%2E%2E/b/", _stored("https://docs.stackit.cloud/a/%2E%2E/b/"))
    assert store.get("/a/%2E%2E/b/") is not None


def test_crawl_roundtrips_langs_and_old_files_cover_none(tmp_path):
    from staxdocs.store import Crawl

    store = Store(tmp_path)
    store.put_crawl(Crawl("t", True, ["de", "en"]))
    assert store.crawl() == Crawl("t", True, ["de", "en"])
    assert '"langs": [\n    "de",\n    "en"\n  ]' in (tmp_path / "crawl.json").read_text()
    (tmp_path / "crawl.json").write_text('{\n  "started": "t",\n  "complete": true\n}\n')
    assert store.crawl() == Crawl("t", True, [])
