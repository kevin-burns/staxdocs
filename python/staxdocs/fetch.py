"""Fetch: polite HTTP for docs.stackit.cloud (contract §6).

Honest User-Agent, bounded concurrency, retries with backoff, conditional GETs, redirects
kept on the same host. Progress goes to an `emit(event)` callback; nothing here prints.
"""

from __future__ import annotations

import concurrent.futures
import dataclasses
import gzip
import http.client
import threading
import time
import urllib.parse
from collections.abc import Callable, Iterable, Iterator

from . import __version__

USER_AGENT = f"staxdocs/{__version__} (+https://github.com/kevin-burns/staxdocs; unofficial)"
HOST = "docs.stackit.cloud"
TIMEOUT = 30
ATTEMPTS = 3
WORKERS = 4
MAX_WORKERS = 8  # contract §6: nobody points a large pool at the site
MAX_REDIRECTS = 5
MAX_RETRY_AFTER = 60
RETRY_STATUS = {429, 500, 502, 503, 504}

Emit = Callable[[dict], None]
Connect = Callable[[str], http.client.HTTPConnection]


# The server says there is no page: listed as missing, not failed (contract §4.3). The live
# sitemap lists DE pages that only exist in EN, and the CDN answers them with 403
# (measured 2026-12-15: 29 URLs; a browser User-Agent gets the same 403).
MISSING_STATUS = {403, 404, 410}


class FetchError(Exception):
    def __init__(self, url: str, reason: str, status: int | None = None) -> None:
        super().__init__(f"{url}: {reason}")
        self.url, self.reason, self.status = url, reason, status

    @property
    def missing(self) -> bool:
        return self.status in MISSING_STATUS


@dataclasses.dataclass(frozen=True)
class Validators:
    etag: str | None = None
    last_modified: str | None = None


@dataclasses.dataclass(frozen=True)
class Response:
    url: str  # final URL, after redirects
    status: int  # 200 or 304
    body: bytes
    validators: Validators


def _https(host: str) -> http.client.HTTPConnection:
    return http.client.HTTPSConnection(host, timeout=TIMEOUT)


class Fetcher:
    def __init__(
        self,
        *,
        connect: Connect = _https,
        user_agent: str = USER_AGENT,
        attempts: int = ATTEMPTS,
        sleep: Callable[[float], None] = time.sleep,
        emit: Emit = lambda event: None,
    ) -> None:
        self._connect, self._ua, self._attempts, self._sleep, self._emit = connect, user_agent, attempts, sleep, emit
        self._local = threading.local()  # one keep-alive connection per worker thread

    def __call__(self, url: str) -> bytes:
        """The plain `fetch(url) -> bytes` port that catalogue.load takes."""
        return self.get(url).body

    def get(self, url: str, validators: Validators | None = None) -> Response:
        for _ in range(MAX_REDIRECTS + 1):
            status, headers, body = self._with_retries(url, validators)
            if status in (301, 302, 303, 307, 308):
                target = urllib.parse.urljoin(url, headers.get("location", ""))
                if urllib.parse.urlsplit(target).hostname != urllib.parse.urlsplit(url).hostname:
                    raise FetchError(url, f"redirect off-site to {target}")
                url = target
                continue
            if status == 304:
                return Response(url, 304, b"", validators or Validators())
            if status != 200:
                raise FetchError(url, f"HTTP {status}", status)
            if headers.get("content-encoding") == "gzip":
                body = gzip.decompress(body)
            return Response(url, 200, body, Validators(headers.get("etag"), headers.get("last-modified")))
        raise FetchError(url, f"more than {MAX_REDIRECTS} redirects")

    def many(
        self, items: Iterable[tuple[str, Validators | None]], workers: int = WORKERS
    ) -> Iterator[tuple[str, Response | FetchError]]:
        """Fetch concurrently; yield (requested url, response or error) as each finishes."""
        with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
            futures = {pool.submit(self._safe_get, url, v): url for url, v in items}
            for future in concurrent.futures.as_completed(futures):
                yield futures[future], future.result()

    def _safe_get(self, url: str, validators: Validators | None) -> Response | FetchError:
        try:
            return self.get(url, validators)
        except FetchError as e:
            return e

    def _with_retries(self, url: str, validators: Validators | None) -> tuple[int, dict[str, str], bytes]:
        reason = ""
        for attempt in range(1, self._attempts + 1):
            delay = 2.0 ** (attempt - 1)
            try:
                status, headers, body = self._once(url, validators)
            except (OSError, http.client.HTTPException) as e:
                self._local.__dict__.pop("conn", None)
                reason = f"{type(e).__name__}: {e}"
            else:
                if status not in RETRY_STATUS:
                    return status, headers, body
                reason = f"HTTP {status}"
                retry_after = headers.get("retry-after", "")
                if retry_after.isdigit():
                    delay = min(float(retry_after), MAX_RETRY_AFTER)
            if attempt < self._attempts:
                self._emit({"type": "retry", "url": url, "attempt": attempt, "message": reason})
                self._sleep(delay)
        raise FetchError(url, f"{reason} after {self._attempts} attempts")

    def _once(self, url: str, validators: Validators | None) -> tuple[int, dict[str, str], bytes]:
        parts = urllib.parse.urlsplit(url)
        conn = self._local.__dict__.get("conn")
        if conn is None or self._local.__dict__.get("host") != parts.netloc:
            conn = self._connect(parts.netloc)
            self._local.conn, self._local.host = conn, parts.netloc
        headers = {"User-Agent": self._ua, "Accept-Encoding": "gzip", "Accept": "text/html,application/xml,text/plain"}
        if validators and validators.etag:
            headers["If-None-Match"] = validators.etag
        if validators and validators.last_modified:
            headers["If-Modified-Since"] = validators.last_modified
        conn.request("GET", parts.path + (f"?{parts.query}" if parts.query else ""), headers=headers)
        resp = conn.getresponse()
        body = resp.read()
        return resp.status, {k.lower(): v for k, v in resp.getheaders()}, body
