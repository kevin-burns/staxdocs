import pytest
from conftest import BASE, golden_bytes
from staxdocs import contract, extract

EN = BASE + "/products/demo/notes/how-tos/rotate-notes-keys/"
DE = BASE + "/de/products/demo/notes/how-tos/rotate-notes-keys/"


@pytest.mark.parametrize(
    ("url", "golden"),
    [
        (EN, "en-rotate-notes-keys.json"),
        (DE, "de-rotate-notes-keys.json"),
        (BASE + "/products/demo/notes/how-tos/manage-notebooks/", "en-manage-notebooks.json"),
        (BASE + "/products/demo/notes/release-notes/", "en-release-notes.json"),
        (BASE + "/products/demo/notes/reference/limits/", "en-limits.json"),
    ],
    ids=lambda x: x.rsplit("/", 2)[-2] if x.startswith("http") else x,
)
def test_page_matches_golden_byte_for_byte(fixture_fetch, url, golden):
    page = extract.page(fixture_fetch(url).decode("utf-8"), url)
    assert contract.dumps(page) == golden_bytes("extract", golden).decode("utf-8")


def test_page_without_content_div_is_an_error():
    with pytest.raises(extract.ExtractionError, match="sl-markdown-content"):
        extract.page("<html><body><main lang='en'><h1 id='_top'>X</h1></main></body></html>", EN)


def test_heading_without_id_is_bold_text_not_a_section():
    html = (
        "<main lang='en'><h1 id='_top'>X</h1><div class='sl-markdown-content'>"
        "<div class='card'><h3>Card title</h3><p>Body.</p></div></div></main>"
    )
    page = extract.page(html, EN)
    assert len(page.sections) == 1
    assert page.sections[0].markdown == "**Card title**\n\nBody."


def test_ordered_list_split_by_a_heading_keeps_numbering():
    html = (
        "<main lang='en'><h1 id='_top'>X</h1><div class='sl-markdown-content'><ol>"
        "<li><p>One.</p></li><li><h3 id='two'>Two</h3><p>Do two.</p></li><li><p>Three.</p></li>"
        "</ol></div></main>"
    )
    secs = extract.page(html, EN).sections
    assert [s.anchor for s in secs] == ["_top", "two"]
    assert secs[0].markdown == "1. One."
    assert secs[1].markdown == "2. Do two.\n3. Three."


def test_nbsp_is_kept_but_ascii_whitespace_collapses():
    html = "<main lang='en'><h1 id='_top'>X</h1><div class='sl-markdown-content'><p>a \t\n b&nbsp;c</p></div></main>"
    assert extract.page(html, EN).sections[0].markdown == "a b c"
