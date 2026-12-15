"""Every golden must match the shape in contract/staxdocs.schema.json."""

import json

import jsonschema
import pytest
from conftest import GOLDEN, REPO

SCHEMA = json.loads((REPO / "contract" / "staxdocs.schema.json").read_text(encoding="utf-8"))
KIND = {"catalogue": "catalogue", "extract": "page", "cli": None}


def test_schema_is_valid():
    jsonschema.Draft202012Validator.check_schema(SCHEMA)


@pytest.mark.parametrize("path", sorted(GOLDEN.glob("*/*.json")), ids=lambda p: f"{p.parent.name}/{p.name}")
def test_golden_matches_schema(path):
    kind = (
        KIND[path.parent.name]
        or {"get": "outline_result", "section": "section_result", "find": "find_result"}[path.name.split("-")[0]]
    )
    schema = {**SCHEMA, "$ref": f"#/$defs/{kind}"}
    jsonschema.validate(json.loads(path.read_text(encoding="utf-8")), schema)


@pytest.mark.parametrize("path", sorted(GOLDEN.glob("*/*.json")), ids=lambda p: f"{p.parent.name}/{p.name}")
def test_golden_serialisation_is_canonical(path):
    raw = path.read_text(encoding="utf-8")
    assert raw == json.dumps(json.loads(raw), ensure_ascii=False, indent=2) + "\n"
