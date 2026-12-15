import pytest
from conftest import BASE, golden_bytes
from staxdocs import contract, extract

EN = BASE + "/products/demo/notes/how-tos/rotate-notes-keys/"
DE = BASE + "/de/products/demo/notes/how-tos/rotate-notes-keys/"


@pytest.mark.parametrize(
    ("url", "golden"),
    [(EN, "en-rotate-notes-keys.json"), (DE, "de-rotate-notes-keys.json")],
)
def test_page_matches_golden_byte_for_byte(fixture_fetch, url, golden):
    page = extract.page(fixture_fetch(url).decode("utf-8"), url)
    assert contract.dumps(page) == golden_bytes("extract", golden).decode("utf-8")


def test_page_without_content_div_is_an_error():
    with pytest.raises(extract.ExtractionError, match="sl-markdown-content"):
        extract.page("<html><body><main lang='en'><h1 id='_top'>X</h1></main></body></html>", EN)


def test_nested_heading_is_an_error_until_the_contract_covers_it():
    html = (
        "<main lang='en'><h1 id='_top'>X</h1><div class='sl-markdown-content'>"
        "<div role='tabpanel'><h2 id='deep'>Deep</h2></div></div></main>"
    )
    with pytest.raises(extract.ExtractionError, match="nested"):
        extract.page(html, EN)


def test_nbsp_is_kept_but_ascii_whitespace_collapses():
    html = "<main lang='en'><h1 id='_top'>X</h1><div class='sl-markdown-content'><p>a \t\n b&nbsp;c</p></div></main>"
    assert extract.page(html, EN).sections[0].markdown == "a b c"
