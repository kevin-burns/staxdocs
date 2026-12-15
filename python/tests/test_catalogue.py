from conftest import BASE, golden_bytes
from staxdocs import catalogue, contract


def test_catalogue_matches_golden_byte_for_byte(fixture_fetch):
    cat = catalogue.load(fixture_fetch)
    assert contract.dumps(cat).encode() == golden_bytes("catalogue", "site.json")


def test_robots_prefix_match_blocks_longer_paths():
    rules = catalogue.Robots.parse("User-agent: *\nDisallow: /platform/cost-and-billing/labels\n")
    assert not rules.allowed("/platform/cost-and-billing/labels/")
    assert not rules.allowed("/platform/cost-and-billing/labels-overview/")
    assert rules.allowed("/platform/cost-and-billing/label-free-reports/")


def test_robots_longest_match_wins_over_earlier_allow():
    # RFC 9309 2.2.2: the most specific rule wins, not the first. `Allow: /` comes first here.
    rules = catalogue.Robots.parse("User-agent: *\nAllow: /\nDisallow: /partials\n")
    assert not rules.allowed("/partials/x/")
    assert rules.allowed("/products/")


def test_robots_blank_line_does_not_end_the_group():
    # The live robots.txt has a blank line after `User-agent: *`; urllib.robotparser
    # mis-reads exactly that shape (measured 2026-12-15).
    rules = catalogue.Robots.parse("User-agent: *\n\nAllow: /\n\nDisallow: /partials\n")
    assert not rules.allowed("/partials/")


def test_robots_equal_length_tie_goes_to_allow():
    rules = catalogue.Robots.parse("User-agent: *\nDisallow: /a/\nAllow: /a/\n")
    assert rules.allowed("/a/b/")


def test_robots_ignores_groups_for_other_agents():
    rules = catalogue.Robots.parse("User-agent: badbot\nDisallow: /\n\nUser-agent: *\nDisallow: /x\n")
    assert rules.allowed("/products/")
    assert not rules.allowed("/x/")


def test_lang_from_path():
    assert catalogue.lang_of("/de/") == "de"
    assert catalogue.lang_of("/de/products/") == "de"
    assert catalogue.lang_of("/") == "en"
    assert catalogue.lang_of("/design/") == "en"


def test_entries_keep_sitemap_order(fixture_fetch):
    urls = [e.url for e in catalogue.load(fixture_fetch).entries]
    assert urls[0] == BASE + "/"
    assert urls[2] == BASE + "/de/"
