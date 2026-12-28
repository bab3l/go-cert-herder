import pathlib
import shutil

import pytest

from test_fix_spec import ROOT, load

check_generated = load("check-generated")


@pytest.fixture
def tree(tmp_path):
    for path in [*ROOT.glob("*.go"), ROOT / ".openapi-generator" / "FILES"]:
        target = tmp_path / path.relative_to(ROOT)
        target.parent.mkdir(exist_ok=True)
        shutil.copy(path, target)
    return tmp_path


def test_the_committed_code_passes(tree):
    assert check_generated.check(str(tree)) == []


@pytest.mark.parametrize("name, old, new, problem", [
    ("model_job.go", "_ = requiredProperty", 'return fmt.Errorf("no value given for required property")', "required"),
    ("model_job_state.go", "*v = enumTypeValue", 'return fmt.Errorf("%+v is not a valid JobState", value)', "enum"),
    ("client.go", "redactCredentials(request.Header)", "request.Header", "redacted"),
    ("client.go", "// Allow modification", "// httputil.DumpResponse", "dumps"),
    ("api_jobs.go", "status: localVarHTTPResponse.StatusCode,", "", "status"),
])
def test_a_lost_override_is_found(tree, name, old, new, problem):
    path = tree / name
    source = path.read_text()
    assert old in source
    path.write_text(source.replace(old, new))
    assert any(problem in p for p in check_generated.check(str(tree)))


def test_an_unlisted_file_is_found(tree):
    (tree / "extra.go").write_text("package certherder\n")
    assert check_generated.check(str(tree)) == ["extra.go: not generated and not in HAND_WRITTEN"]
