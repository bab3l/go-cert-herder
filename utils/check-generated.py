#!/usr/bin/env python3
"""Check rules that every generation of go-cert-herder must satisfy.

Run by utils/generate_api.sh after generating, and by CI on the committed code:

1. Tolerant decoding: no model rejects a missing required property or an enum
   value it does not know (utils/templates/; this catches a lost override).
2. Every top-level Go file is listed in .openapi-generator/FILES or is one of
   the hand-written files below.
3. Debug output has no bodies and no credential headers, and errors have the
   status (client.mustache and api.mustache).
4. No response is written to a temporary file: it could be a private key.

Usage: check-generated.py [repo-root]
"""

import os
import sys

HAND_WRITTEN = {
    "certherder.go",
    "certificate.go",
    "errors.go",
    "jobs.go",
    "pages.go",
    "redact.go",
    "retry.go",
    "version.go",
}

# What must not be in any generated file.
FORBIDDEN = {
    "no value given for required property": "rejects responses with a missing required property",
    "%+v is not a valid": "enum rejects unknown values",
    "DisallowUnknownFields": "rejects unknown fields",
    "httputil.": "dumps requests or responses, with their bodies",
    "(*os.File, *http.Response, error)": "writes a response to a temporary file",
}


def check(root):
    """Return a list of problems, empty when everything is fine."""
    files = os.path.join(root, ".openapi-generator", "FILES")
    if not os.path.isfile(files):
        return [f"{files} not found: run utils/generate_api.sh first"]
    with open(files, encoding="utf-8") as f:
        generated = {line.strip() for line in f if line.strip()}

    problems = []
    for name in sorted(os.listdir(root)):
        if not name.endswith(".go"):
            continue
        with open(os.path.join(root, name), encoding="utf-8") as f:
            src = f.read()
        if name not in generated:
            if name not in HAND_WRITTEN and not name.endswith("_test.go"):
                problems.append(f"{name}: not generated and not in HAND_WRITTEN")
            continue
        if name in HAND_WRITTEN:
            problems.append(f"{name}: hand-written, but the generator writes it too")
        for text, why in FORBIDDEN.items():
            # utils.go has the helper for strict decoding, which nothing calls.
            if text in src and not (name == "utils.go" and text == "DisallowUnknownFields"):
                problems.append(f"{name}: {why}")
        if name == "client.go" and "redactCredentials(request.Header)" not in src:
            problems.append("client.go: debug output is not redacted (client.mustache not applied?)")
        if name.startswith("api_") and "status: localVarHTTPResponse.StatusCode" not in src:
            problems.append(f"{name}: errors lack the status (api.mustache not applied?)")
    return problems


def main(argv):
    root = argv[1] if len(argv) > 1 else os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    problems = check(root)
    for problem in problems:
        print(f"check-generated: {problem}", file=sys.stderr)
    if problems:
        return 1
    print("check-generated: ok")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
