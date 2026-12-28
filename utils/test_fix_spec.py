import importlib.util
import pathlib

import pytest
import yaml

ROOT = pathlib.Path(__file__).resolve().parent.parent


def load(name):
    spec = importlib.util.spec_from_file_location(name.replace("-", "_"), ROOT / "utils" / f"{name}.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


fix_spec = load("fix-spec")


def document(schemas, paths=None):
    return {"openapi": "3.0.3", "info": {}, "paths": paths or {}, "components": {"schemas": schemas}}


def body(schema):
    return {"content": {"application/json": {"schema": schema}}}


def ref(name):
    return {"$ref": f"#/components/schemas/{name}"}


def test_inline_enums_are_named_once():
    enum = {"type": "string", "enum": ["a"]}
    schemas = fix_spec.fix(document({
        "Profile": {"type": "object", "properties": {"usage": dict(enum, description="d")}},
        "ProfilePatch": {"type": "object", "properties": {"usage": dict(enum)}},
    }))["components"]["schemas"]
    assert schemas["Profile"]["properties"]["usage"] == ref("ProfileUsage")
    assert schemas["ProfilePatch"]["properties"]["usage"] == ref("ProfileUsage")
    assert schemas["ProfileUsage"]["enum"] == ["a"]


def test_schemas_are_renamed_with_their_references():
    schemas = fix_spec.fix(document({
        "Error": {"type": "object", "properties": {"code": ref("ErrorCode")}},
        "ErrorCode": {"type": "string", "enum": ["a"]},
    }))["components"]["schemas"]
    assert schemas["ErrorResponse"]["properties"]["code"] == ref("APIErrorCode")
    assert set(schemas) == {"ErrorResponse", "APIErrorCode"}


def test_integers_defaults_and_binary():
    fixed = fix_spec.fix(document({"T": {"type": "object", "additionalProperties": False, "properties": {
        "n": {"type": "integer", "default": 3},
        "default": {"type": "boolean", "default": False},
        "b": {"type": "string", "format": "binary"},
    }}}))["components"]["schemas"]["T"]
    assert fixed == {"type": "object", "properties": {
        "n": {"type": "integer", "format": "int64"},
        "default": {"type": "boolean"},
        "b": {"type": "string"},
    }}


@pytest.mark.parametrize("schema", [
    {"type": "object", "properties": {"a": {"type": "string", "enum": ["x"]}}},
    {"type": "object", "properties": {"a": {"type": "array", "items": {"type": "object", "properties": {}}}}},
    {"type": "object", "properties": {"a": {"oneOf": [ref("X"), ref("Y")]}}},
    {"allOf": [ref("X")]},
])
def test_unnamed_inline_schemas_are_refused(schema):
    with pytest.raises(fix_spec.SpecError):
        fix_spec.fix(document({"Unknown": schema}))


def test_one_name_for_two_shapes_is_refused():
    enum = lambda *values: {"type": "object", "properties": {"usage": {"type": "string", "enum": list(values)}}}
    with pytest.raises(fix_spec.SpecError, match="ProfileUsage"):
        fix_spec.fix(document({"Profile": enum("a"), "ProfilePatch": enum("b")}))


def test_only_the_api_and_health_are_kept_and_tags_are_split():
    op = {"get": {"operationId": "x", "tags": ["Configuration"]}}
    paths = fix_spec.fix(document({}, {"/metrics": {}, "/health": {}, "/api/v1/dns-zones/{id}": op}))["paths"]
    assert list(paths) == ["/health", "/api/v1/dns-zones/{id}"]
    assert paths["/api/v1/dns-zones/{id}"]["get"]["tags"] == ["DNSZones"]


@pytest.fixture(scope="module")
def stored():
    with open(ROOT / "openapi" / "openapi.yaml", encoding="utf-8") as f:
        raw = yaml.safe_load(f)
    return raw, fix_spec.fix(raw)


def test_no_property_of_the_stored_document_is_lost(stored):
    raw, fixed = stored
    new = fixed["components"]["schemas"]
    for name, schema in raw["components"]["schemas"].items():
        kept = new[fix_spec.RENAME.get(name, name)]
        assert set(schema.get("properties", {})) == set(kept.get("properties", {})), name


def test_every_name_is_used(stored):
    _, fixed = stored
    assert set(fix_spec.HOIST.values()) <= set(fixed["components"]["schemas"])
