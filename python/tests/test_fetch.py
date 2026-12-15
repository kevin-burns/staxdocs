"""The real Fetcher against a local HTTP server: headers, retries, 304, redirects, gzip."""

import gzip
import http.client
import http.server
import threading

import pytest
from staxdocs.fetch import USER_AGENT, Fetcher, FetchError, Validators

BASE = "https://docs.stackit.cloud"


class Script:
    """Per-path queue of (status, headers, body); the last entry repeats."""

    def __init__(self) -> None:
        self.routes: dict[str, list[tuple[int, dict, bytes]]] = {}
        self.seen: list[dict] = []

    def add(self, path, *responses):
        self.routes[path] = list(responses)


@pytest.fixture
def server():
    script = Script()

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            script.seen.append({"path": self.path, **{k.lower(): v for k, v in self.headers.items()}})
            queue = script.routes.get(self.path, [(404, {}, b"not found")])
            status, headers, body = queue.pop(0) if len(queue) > 1 else queue[0]
            self.send_response(status)
            for k, v in headers.items():
                self.send_header(k, v)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args):
            pass

    httpd = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=httpd.serve_forever, kwargs={"poll_interval": 0.02}, daemon=True).start()
    port = httpd.server_address[1]
    sleeps: list[float] = []
    fetcher = Fetcher(
        connect=lambda host: http.client.HTTPConnection("127.0.0.1", port, timeout=5), sleep=sleeps.append
    )
    yield script, fetcher, sleeps
    httpd.shutdown()


def test_sends_honest_user_agent_and_gzip(server):
    script, fetcher, _ = server
    script.add("/a/", (200, {"Content-Encoding": "gzip", "ETag": '"e1"'}, gzip.compress(b"<html>a</html>")))
    resp = fetcher.get(BASE + "/a/")
    assert resp.body == b"<html>a</html>"
    assert resp.validators.etag == '"e1"'
    assert script.seen[0]["user-agent"] == USER_AGENT
    assert "unofficial" in USER_AGENT and "Mozilla" not in USER_AGENT
    assert script.seen[0]["accept-encoding"] == "gzip"


def test_retries_5xx_with_backoff_then_succeeds(server):
    script, fetcher, sleeps = server
    script.add("/b/", (503, {}, b""), (503, {}, b""), (200, {}, b"ok"))
    assert fetcher.get(BASE + "/b/").body == b"ok"
    assert sleeps == [1.0, 2.0]


def test_honours_retry_after_capped(server):
    script, fetcher, sleeps = server
    script.add("/c/", (429, {"Retry-After": "7"}, b""), (429, {"Retry-After": "999"}, b""), (200, {}, b"ok"))
    fetcher.get(BASE + "/c/")
    assert sleeps == [7.0, 60.0]


def test_gives_up_after_three_attempts(server):
    script, fetcher, sleeps = server
    script.add("/d/", (500, {}, b""))
    with pytest.raises(FetchError, match="HTTP 500 after 3 attempts"):
        fetcher.get(BASE + "/d/")
    assert len(sleeps) == 2


def test_404_is_not_retried(server):
    script, fetcher, sleeps = server
    with pytest.raises(FetchError, match="HTTP 404"):
        fetcher.get(BASE + "/missing/")
    assert sleeps == [] and len(script.seen) == 1


def test_conditional_get_sends_validators_and_keeps_them_on_304(server):
    script, fetcher, _ = server
    script.add("/e/", (304, {}, b""))
    v = Validators('"e2"', "Tue, 15 Dec 2026 15:42:39 GMT")
    resp = fetcher.get(BASE + "/e/", v)
    assert resp.status == 304 and resp.validators == v
    assert script.seen[0]["if-none-match"] == '"e2"'
    assert script.seen[0]["if-modified-since"] == "Tue, 15 Dec 2026 15:42:39 GMT"


def test_follows_same_host_redirect_and_reports_final_url(server):
    script, fetcher, _ = server
    script.add("/old/", (301, {"Location": "/new/"}, b""))
    script.add("/new/", (200, {}, b"new"))
    resp = fetcher.get(BASE + "/old/")
    assert resp.url == BASE + "/new/" and resp.body == b"new"


def test_refuses_off_site_redirect(server):
    script, fetcher, _ = server
    script.add("/away/", (302, {"Location": "https://example.invalid/x"}, b""))
    with pytest.raises(FetchError, match="off-site"):
        fetcher.get(BASE + "/away/")


def test_many_returns_every_url_once(server):
    script, fetcher, _ = server
    for i in range(10):
        script.add(f"/p{i}/", (200, {}, f"p{i}".encode()))
    out = dict(fetcher.many([(f"{BASE}/p{i}/", None) for i in range(10)] + [(BASE + "/gone/", None)], workers=4))
    assert len(out) == 11
    assert out[BASE + "/p3/"].body == b"p3"
    assert isinstance(out[BASE + "/gone/"], FetchError)
