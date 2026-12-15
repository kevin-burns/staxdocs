import json

import pytest
from conftest import golden_bytes
from staxdocs.cli import main

EN_PATH = "/products/demo/notes/how-tos/rotate-notes-keys/"


def run(capsys, library, *argv):
    code = main(list(argv), library=library)
    out, err = capsys.readouterr()
    return code, out, err


def test_get_json_matches_golden(capsys, library):
    code, out, _ = run(capsys, library, "get", EN_PATH, "--json")
    assert code == 0
    assert out.encode() == golden_bytes("cli", "get-en-rotate-notes-keys.json")


def test_section_json_matches_golden(capsys, library):
    code, out, _ = run(capsys, library, "section", EN_PATH, "#rotate-the-key", "--json")
    assert code == 0
    assert out.encode() == golden_bytes("cli", "section-en-rotate-the-key.json")


def test_section_json_without_a_page_date_has_null_last_updated(capsys, library):
    code, out, _ = run(capsys, library, "section", "/products/demo/notes/reference/limits/", "#plans", "--json")
    assert code == 0
    result = json.loads(out)
    assert list(result)[:5] == ["title", "url", "section", "level", "retrieved"]
    assert list(result)[5] == "last_updated" and result["last_updated"] is None


def test_section_text_prints_last_updated_after_retrieved(capsys, library):
    code, out, _ = run(capsys, library, "section", EN_PATH, "#rotate-the-key")
    assert code == 0
    assert "retrieved: 2026-12-15\nlast updated: 2026-11-02T10:00:00.000Z\n" in out


def test_find_no_match_exits_1_and_still_prints_what_was_searched(capsys, library):
    code, out, _ = run(capsys, library, "find", "kubernetes", "--json")
    assert code == 1
    result = json.loads(out)
    assert result["hits"] == [] and result["query"] == "kubernetes"


def test_failure_exits_2_with_json_error_on_stderr_and_empty_stdout(capsys, library):
    code, out, err = run(capsys, library, "get", "/no/such/page/", "--json")
    assert code == 2 and out == ""
    events = [json.loads(line) for line in err.splitlines()]
    assert events[-1]["type"] == "error" and "not in the catalogue" in events[-1]["message"]


def test_usage_error_exits_2_without_argparse_printing(capsys, library):
    code, out, err = run(capsys, library, "find", "--json")
    assert code == 2 and out == ""
    assert json.loads(err.splitlines()[-1])["type"] == "error"


def test_successful_json_run_ends_with_done_event(capsys, library):
    library.emit = lambda e: None  # the CLI's own emitter is what we test here
    code, _, err = run(capsys, library, "find", "rotate", "--json")
    assert code == 0
    assert json.loads(err.splitlines()[-1]) == {"type": "done"}


def test_text_section_carries_citation_fields(capsys, library):
    code, out, _ = run(capsys, library, "section", EN_PATH, "prerequisites")
    assert code == 0
    assert out.startswith("title: Rotate the Demo Notes key\nurl: https://docs.stackit.cloud")
    assert "link: https://docs.stackit.cloud/products/demo/notes/how-tos/create-a-notes-project/" in out


def test_index_with_only_missing_pages_exits_0_and_lists_them(capsys, library):
    code, out, _ = run(capsys, library, "index", "--all", "--json")
    result = json.loads(out)
    assert code == 0
    assert (
        result["failed"] == [] and len(result["missing"]) == 5
    )  # /, /cookie-notice/, /de/, label-free-reports, %-escaped


def test_find_cold_cache_json_matches_golden(capsys, library):
    # Partial index: slug ranking picks the pages to fetch (contract §7.3), then BM25 (§7.2).
    code, out, _ = run(capsys, library, "find", "create", "a", "notebook", "--limit", "3", "--json")
    assert code == 0
    assert out.encode() == golden_bytes("cli", "find-en-create-a-notebook.json")


def test_find_german_after_full_index_matches_golden(capsys, library):
    # German stemming (Sicherung), nbsp kept in the snippet, the 240-character snippet cut.
    run(capsys, library, "index", "--all", "--json")
    code, out, _ = run(
        capsys, library, "find", "Sicherung", "Schlüssel", "rotieren", "--lang", "de", "--limit", "2", "--json"
    )
    assert code == 0
    assert out.encode() == golden_bytes("cli", "find-de-schluessel-rotieren.json")


def test_keyboard_interrupt_exits_130_with_an_interrupted_event(capsys, library, site):
    def interrupted(*_args, **_kw):
        raise KeyboardInterrupt

    site.get = interrupted
    code, out, err = run(capsys, library, "get", EN_PATH, "--json")
    assert code == 130 and out == ""
    assert err == '{"type":"error","message":"interrupted"}\n'


def test_status_events_escape_line_separators(capsys, library):
    # Contract §3: U+2028 and U+2029 are escaped in JSON Lines events as in documents.
    code, _, err = run(capsys, library, "get", "/x y z/", "--json")
    assert code == 2
    assert " " not in err and " " not in err
    assert json.loads(err)["message"].startswith("/x y z/ is not in the catalogue")
    assert "\\u2028" in err and "\\u2029" in err


@pytest.mark.parametrize("workers", ["0", "9", "-1"])
def test_workers_outside_one_to_eight_is_a_usage_error(workers, capsys):
    assert main(["index", "--json", "--workers", workers]) == 2
    event = json.loads(capsys.readouterr().err.splitlines()[-1])
    assert event == {"type": "error", "message": f"usage: argument --workers: must be from 1 to 8, not {workers}"}
