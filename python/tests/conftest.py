import datetime
import hashlib
import json
import pathlib

import pytest
from staxdocs.fetch import FetchError, Response, Validators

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


# ---- a fake Fetcher over testdata/site: real conditional-GET semantics, no network --------


class SiteFetcher:
    """Serves testdata/site. ETag = sha256 of the file; a matching If-None-Match gets 304.
    Records every request so tests can assert what was (not) fetched."""

    def __init__(self) -> None:
        self.requests: list[tuple[str, Validators | None]] = []

    def _file(self, url: str):
        path = url[len(BASE) :]
        file = SITE / path.lstrip("/")
        return file / "index.html" if path.endswith("/") else file

    def get(self, url: str, validators: Validators | None = None) -> Response:
        self.requests.append((url, validators))
        file = self._file(url)
        if not file.is_file():
            raise FetchError(url, "HTTP 404", 404)
        body = file.read_bytes()
        etag = '"' + hashlib.sha256(body).hexdigest()[:16] + '"'
        if validators and validators.etag == etag:
            return Response(url, 304, b"", validators)
        return Response(url, 200, body, Validators(etag, None))

    def __call__(self, url: str) -> bytes:
        return self.get(url).body

    def many(self, items, workers=4):
        for url, v in items:
            try:
                yield url, self.get(url, v)
            except FetchError as e:
                yield url, e


class Clock:
    def __init__(self, start: str = "2026-12-15T09:00:00+00:00") -> None:
        self.t = datetime.datetime.fromisoformat(start)

    def __call__(self) -> datetime.datetime:
        return self.t

    def advance(self, **kw) -> None:
        self.t += datetime.timedelta(**kw)


@pytest.fixture
def site():
    return SiteFetcher()


@pytest.fixture
def clock():
    return Clock()


@pytest.fixture
def library(tmp_path, site, clock):
    from staxdocs.lookup import Library
    from staxdocs.store import Store

    events: list[dict] = []
    lib = Library(Store(tmp_path / "cache"), site, emit=events.append, now=clock, monotonic=lambda: 0.0)
    lib.events = events
    return lib
