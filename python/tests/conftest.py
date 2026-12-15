import json
import pathlib

import pytest

REPO = pathlib.Path(__file__).resolve().parents[2]
SITE = REPO / "testdata" / "site"
GOLDEN = REPO / "testdata" / "golden"
BASE = "https://docs.stackit.cloud"


@pytest.fixture
def fixture_fetch():
    """A fetch port backed by testdata/site: URL -> bytes, as the real fetcher returns."""

    def fetch(url: str) -> bytes:
        assert url.startswith(BASE + "/"), url
        path = url[len(BASE) :]
        file = SITE / path.lstrip("/")
        if path.endswith("/"):
            file = file / "index.html"
        return file.read_bytes()

    return fetch


def golden_bytes(*parts: str) -> bytes:
    return GOLDEN.joinpath(*parts).read_bytes()


def golden_json(*parts: str):
    return json.loads(golden_bytes(*parts))
