#!/usr/bin/env python3
"""Turn the stored cert-herder document into the one the client is generated from.

Reads openapi/openapi.yaml and writes api/openapi.yaml. The changes only shape
the Go API; what goes over the wire stays as the server describes it:

- Only /api/v1 and /health are kept.
- The description is shortened: the generator copies it into every file.
- Inline objects and enums get a name from HOIST, so that generated type names do
  not move. One without an entry is an error, and so are allOf, anyOf and oneOf,
  which the server's document does not use.
- Integers are int64.
- Defaults are removed: the server applies them, and the client would otherwise
  send them, also in a PATCH.
- additionalProperties: false is removed, so that new fields are accepted.
- Binary bodies are strings: the generator would write them to temporary files,
  and one of them holds the key of a root CA.
"""

import copy
import os
import sys

import yaml

METHODS = ("get", "put", "post", "delete", "options", "head", "patch", "trace")

# Where an inline enum or object is, as "Schema.property", "Schema.property[]" for
# list items or "operationId.request" / "operationId.<status>" for bodies -> the
# name it gets.
HOIST = {
    "Job.kind": "JobKind",
    "Job.state": "JobState",
    "Certificate.source": "CertificateSource",
    "CertificateDetail.source": "CertificateSource",
    "Certificate.delivery_state": "CertificateDeliveryState",
    "CertificateDetail.delivery_state": "CertificateDeliveryState",
    "Delivery.state": "DeliveryState",
    "ImportFinding.code": "FindingCode",
    "ImportFinding.severity": "FindingSeverity",
    "ImportItem.action": "ImportAction",
    "ImportItem.reason": "ImportSkipReason",
    "ImportItem.chain_status": "ChainStatus",
    "ProfileInput.usage": "ProfileUsage",
    "ProfilePatch.usage": "ProfileUsage",
    "Profile.usage": "ProfileUsage",
    "ProfileInput.key_type": "KeyType",
    "ProfilePatch.key_type": "KeyType",
    "Profile.key_type": "KeyType",
    "CSRGenerateBody.key_type": "KeyType",
    "IssuerInput.type": "IssuerType",
    "IssuerPatch.type": "IssuerType",
    "Issuer.type": "IssuerType",
    "DNSZoneInput.provider": "DNSProvider",
    "DNSZonePatch.provider": "DNSProvider",
    "DNSZone.provider": "DNSProvider",
    "DestinationInput.type": "DestinationType",
    "DestinationPatch.type": "DestinationType",
    "Destination.type": "DestinationType",
    "VaultAuth.method": "VaultAuthMethod",
    "PFXInput.format": "PFXFormat",
    "AuthorityInput.method": "AuthorityMethod",
    "AuthorityInput.key_type": "AuthorityKeyType",
    "Authority.state": "AuthorityState",
    "CredentialInput.role": "Role",
    "Credential.role": "Role",
    "CredentialCreated.role": "Role",
}

# Schemas that are renamed: Error would read like the Go interface, and ErrorCode
# is the name of the helper that returns one.
RENAME = {"Error": "ErrorResponse", "ErrorCode": "APIErrorCode"}

# The tag "Configuration" is split by resource: its Go name is too close to the
# client's Configuration type, and five resources in one service are hard to find.
CONFIGURATION_TAGS = {
    "consumers": "Consumers",
    "profiles": "Profiles",
    "issuers": "Issuers",
    "dns-zones": "DNSZones",
    "destinations": "Destinations",
}


class SpecError(Exception):
    """The document has something this script does not know how to shape."""


def _ref(name):
    return {"$ref": f"#/components/schemas/{name}"}


def _ref_name(schema):
    ref = schema.get("$ref", "") if isinstance(schema, dict) else ""
    prefix = "#/components/schemas/"
    return ref[len(prefix):] if ref.startswith(prefix) else None


def _operations(spec):
    for path, item in spec["paths"].items():
        for method in METHODS:
            if method in item:
                yield path, method, item[method]


def shorten_description(spec):
    spec["info"]["description"] = "JSON API of cert-herder."


def select_paths(spec):
    spec["paths"] = {
        path: item for path, item in spec["paths"].items()
        if path == "/health" or path.startswith("/api/v1/")
    }


def retag(spec):
    for path, _, op in _operations(spec):
        if op.get("tags") != ["Configuration"]:
            continue
        resource = path.split("/")[3]
        if resource not in CONFIGURATION_TAGS:
            raise SpecError(f"{path}: no tag for {resource} in CONFIGURATION_TAGS")
        op["tags"] = [CONFIGURATION_TAGS[resource]]
    spec.pop("tags", None)


def _shape(schema):
    """A schema without its documentation, to compare two of them."""
    if isinstance(schema, dict):
        return {k: _shape(v) for k, v in schema.items() if k != "description"}
    if isinstance(schema, list):
        return [_shape(v) for v in schema]
    return schema


def hoist(spec):
    """Moves inline objects and enums into named component schemas."""
    schemas = spec["components"]["schemas"]
    used = {}

    def walk(schema, place, component=False):
        """Returns the schema to use at place."""
        if not isinstance(schema, dict) or "$ref" in schema:
            return schema
        if {"allOf", "anyOf", "oneOf"} & schema.keys():
            raise SpecError(f"{place}: allOf, anyOf and oneOf are not handled")
        properties = schema.get("properties", {})
        for name, value in properties.items():
            properties[name] = walk(value, f"{place}.{name}")
        for key, suffix in (("items", "[]"), ("additionalProperties", "{}")):
            if isinstance(schema.get(key), dict):
                schema[key] = walk(schema[key], place + suffix)
        if component or not ("properties" in schema or "enum" in schema):
            return schema
        if place not in HOIST:
            raise SpecError(f"{place}: inline object or enum without a name in HOIST")
        name = HOIST[place]
        if name not in used:
            if name in schemas:
                raise SpecError(f"{name}: a component schema has this name already")
            used[name] = _shape(schema)
            schemas[name] = schema
        elif used[name] != _shape(schema):
            raise SpecError(f"{name}: two different schemas have this name")
        return _ref(name)

    for name in list(schemas):
        schemas[name] = walk(schemas[name], name, component=True)
    for _, _, op in _operations(spec):
        bodies = [("request", op.get("requestBody", {}))]
        bodies += list(op.get("responses", {}).items())
        for part, body in bodies:
            for media in body.get("content", {}).values():
                if "schema" in media:
                    media["schema"] = walk(media["schema"], f"{op['operationId']}.{part}")


def normalize(node):
    """int64 integers, no defaults and no binary strings, everywhere."""
    if isinstance(node, list):
        for value in node:
            normalize(value)
    if not isinstance(node, dict):
        return
    kind = node.get("type")
    if isinstance(kind, str):
        if kind == "integer":
            node["format"] = "int64"
        if node.get("format") == "binary":
            del node["format"]
        node.pop("default", None)
        # A response of a newer server must not be rejected for a new field.
        if node.get("additionalProperties") is False:
            del node["additionalProperties"]
    for value in node.values():
        normalize(value)


def rename(spec):
    schemas = spec["components"]["schemas"]
    for old, new in RENAME.items():
        if old in schemas:
            if new in schemas:
                raise SpecError(f"{new}: a component schema has this name already")
            schemas[new] = schemas.pop(old)

    def rewrite(node):
        if isinstance(node, list):
            for value in node:
                rewrite(value)
        elif isinstance(node, dict):
            name = _ref_name(node)
            if name in RENAME:
                node["$ref"] = _ref(RENAME[name])["$ref"]
            for value in node.values():
                rewrite(value)

    rewrite(spec)


def fix(spec):
    """Returns the fixed document; spec is not changed."""
    spec = copy.deepcopy(spec)
    shorten_description(spec)
    select_paths(spec)
    retag(spec)
    hoist(spec)
    normalize(spec)
    rename(spec)
    return spec


class _Dumper(yaml.SafeDumper):
    def ignore_aliases(self, data):
        return True


def main(argv):
    root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    source = argv[1] if len(argv) > 1 else os.path.join(root, "openapi", "openapi.yaml")
    target = argv[2] if len(argv) > 2 else os.path.join(root, "api", "openapi.yaml")
    with open(source, encoding="utf-8") as f:
        spec = yaml.safe_load(f)
    try:
        spec = fix(spec)
    except SpecError as err:
        print(f"fix-spec: {err}", file=sys.stderr)
        return 1
    os.makedirs(os.path.dirname(target), exist_ok=True)
    with open(target, "w", encoding="utf-8") as f:
        yaml.dump(spec, f, Dumper=_Dumper, sort_keys=False, allow_unicode=True, width=1000)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
