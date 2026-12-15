"""CLI adapter (contract §4–5): arguments in, Library calls, output out. No decisions here.

stdout is the payload, stderr is status. `--json` makes stdout one JSON document and stderr
JSON Lines events. Exit codes: 0 result, 1 nothing matched, 2 failure, 130 interrupted, 141 stdout closed.
"""

from __future__ import annotations

import argparse
import json
import os
import pathlib
import sys

from . import __version__
from .contract import dumps, escape_separators
from .fetch import MAX_WORKERS, WORKERS, Fetcher
from .lookup import FindResult, IndexResult, Library, LookupError_, OutlineResult, SectionResult
from .store import Store, default_root

EXIT_OK, EXIT_NO_MATCH, EXIT_FAIL, EXIT_INTERRUPTED, EXIT_PIPE = 0, 1, 2, 130, 141


class _Usage(Exception):
    pass


class _Parser(argparse.ArgumentParser):
    def error(self, message):  # argparse would print and exit 2 itself; we keep stderr shape
        raise _Usage(message)


def build_parser() -> argparse.ArgumentParser:
    common = argparse.ArgumentParser(add_help=False)
    common.add_argument("--json", action="store_true", help="JSON on stdout, JSON Lines events on stderr")
    common.add_argument("--lang", choices=("en", "de"), default="en")
    common.add_argument("--cache", type=pathlib.Path, help="cache directory (default: platform cache dir)")

    p = _Parser(
        prog="staxdocs",
        description="Unofficial lookup over the STACKIT documentation (docs.stackit.cloud). "
        "Not affiliated with or endorsed by STACKIT.",
    )
    p.add_argument("--version", action="version", version=f"staxdocs {__version__}")
    sub = p.add_subparsers(dest="command", required=True, parser_class=_Parser)

    f = sub.add_parser("find", parents=[common], help="rank sections across the docs")
    f.add_argument("words", nargs="+")
    f.add_argument("--limit", type=int, default=5)

    g = sub.add_parser("get", parents=[common], help="a page's outline")
    g.add_argument("page", help="URL or path, e.g. /products/storage/object-storage/")

    s = sub.add_parser("section", parents=[common], help="one section with its subsections")
    s.add_argument("page")
    s.add_argument("section", help="#anchor or heading text")

    i = sub.add_parser("index", parents=[common], help="build or refresh the local index")
    i.add_argument("--all", action="store_true", help="both languages (default: --lang only)")
    i.add_argument("--workers", type=int, default=WORKERS)
    return p


def main(argv: list[str] | None = None, *, library: Library | None = None) -> int:
    argv = sys.argv[1:] if argv is None else argv
    as_json = "--json" in argv
    try:
        args = build_parser().parse_args(argv)
    except _Usage as e:
        _status(as_json, {"type": "error", "message": f"usage: {e}"})
        return EXIT_FAIL
    if args.command == "index" and not 1 <= args.workers <= MAX_WORKERS:
        message = f"usage: argument --workers: must be from 1 to {MAX_WORKERS}, not {args.workers}"
        _status(as_json, {"type": "error", "message": message})
        return EXIT_FAIL
    emit = _emitter(args.json)
    lib = library or Library(Store(args.cache or default_root()), Fetcher(emit=emit), emit=emit)
    try:
        if args.command == "find":
            result = lib.find(" ".join(args.words), args.lang, args.limit)
            code = EXIT_OK if result.hits else EXIT_NO_MATCH
        elif args.command == "get":
            result, code = lib.outline(args.page, args.lang), EXIT_OK
        elif args.command == "section":
            result, code = lib.section(args.page, args.section, args.lang), EXIT_OK
        else:
            langs = ["en", "de"] if args.all else [args.lang]
            result = lib.build_index(langs, args.workers)
            code = EXIT_FAIL if result.failed else EXIT_OK
        _out(result, args.json)
        emit({"type": "done"})
        return code
    except LookupError_ as e:
        emit({"type": "error", "message": str(e)})
        return EXIT_FAIL
    except KeyboardInterrupt:  # SIGINT, and SIGTERM through __main__; an `index` crawl stays resumable
        emit({"type": "error", "message": "interrupted"})
        return EXIT_INTERRUPTED
    except BrokenPipeError:
        # Point stdout at devnull so the interpreter's final flush does not raise again.
        os.dup2(os.open(os.devnull, os.O_WRONLY), sys.stdout.fileno())
        return EXIT_PIPE


# ---- output -------------------------------------------------------------------------------


def _out(result, as_json: bool) -> None:
    if as_json:
        sys.stdout.write(dumps(result))
    else:
        sys.stdout.write(_text(result))
    sys.stdout.flush()


def _text(r) -> str:
    if isinstance(r, FindResult):
        lines = []
        for h in r.hits:
            lines += [f"{h.title} — {h.section}", f"  {h.url}", f"  {h.snippet}", ""]
        if not r.hits:
            lines.append(f"no match for {r.query!r} in {r.index.pages} indexed {r.lang} pages")
        return "\n".join(lines).rstrip("\n") + "\n"
    if isinstance(r, OutlineResult):
        head = [f"{r.title}", f"url: {r.url}", f"retrieved: {r.retrieved}"]
        if r.last_updated:
            head.append(f"last updated: {r.last_updated}")
        body = [f"{'  ' * (s.level - 1)}{s.heading}  #{s.anchor}" for s in r.sections]
        return "\n".join(head + [""] + body) + "\n"
    if isinstance(r, SectionResult):
        head = [f"title: {r.title}", f"url: {r.url}", f"section: {r.section}", f"retrieved: {r.retrieved}"]
        if r.last_updated:
            head.append(f"last updated: {r.last_updated}")
        links = [f"link: {u}" for u in r.links]
        return "\n".join(head + links + ["", r.markdown]) + "\n"
    if isinstance(r, IndexResult):
        summary = (
            f"{'+'.join(r.langs)}: {r.catalogue} pages, {r.fetched} fetched, {r.unchanged} unchanged, "
            f"{r.skipped} excluded by robots.txt, {len(r.missing)} missing, {len(r.failed)} failed, {r.seconds}s"
        )
        lines = [summary]
        lines += [f"missing: {u}" for u in r.missing]
        lines += [f"failed: {f.url}: {f.error}" for f in r.failed]
        return "\n".join(lines) + "\n"
    raise TypeError(type(r))


# ---- stderr -------------------------------------------------------------------------------


def _emitter(as_json: bool):
    tty = sys.stderr.isatty() and not as_json
    state = {"inline": False}

    def emit(event: dict) -> None:
        if as_json:
            _status(True, event)
            return
        kind = event["type"]
        if kind == "progress":
            eta = event["eta_seconds"]
            line = f"fetched {event['done']}/{event['total']} {event['lang']}, {event['failed']} failed" + (
                f", ~{_duration(eta)} left" if eta else ""
            )
            if tty:
                sys.stderr.write("\r\033[K" + line)
                state["inline"] = True
                return
            sys.stderr.write(line + "\n")
            return
        if state["inline"]:
            sys.stderr.write("\n")
            state["inline"] = False
        if kind == "done":
            return
        if kind == "partial-index":
            sys.stderr.write(f"note: {event['message']}. Build the full index with: {event['hint']}\n")
        elif kind == "retry":
            sys.stderr.write(f"retry {event['attempt']}: {event['url']}: {event['message']}\n")
        else:
            sys.stderr.write(f"{kind}: {event.get('message', '')}\n")

    return emit


def _status(as_json: bool, event: dict) -> None:
    if as_json:
        line = json.dumps(event, ensure_ascii=False, separators=(",", ":"))
        sys.stderr.write(escape_separators(line) + "\n")
    else:
        sys.stderr.write(f"{event['type']}: {event.get('message', '')}\n")
    sys.stderr.flush()


def _duration(seconds: float) -> str:
    m, s = divmod(int(seconds), 60)
    return f"{m}m{s:02d}s" if m else f"{s}s"
