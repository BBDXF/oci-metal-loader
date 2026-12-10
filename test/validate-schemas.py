#!/usr/bin/env python3
"""Validates the shipped YAML files against schema/*.json (needs: pip install jsonschema pyyaml)."""
import glob, json, os, sys
import jsonschema, yaml
root = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
jobs = [("omloader", f) for f in ["configs/defaults.yaml", *sorted(glob.glob("examples/*.yaml"))]]
jobs += [("sources", "configs/sources.yaml")] + [("image", f) for f in sorted(glob.glob("examples/*/image.yaml"))]
bad = 0
for sch, f in jobs:
    schema = json.load(open(os.path.join(root, "schema", sch + ".schema.json")))
    errs = list(jsonschema.Draft7Validator(schema).iter_errors(yaml.safe_load(open(os.path.join(root, f)))))
    print(("FAIL " if errs else "ok   ") + f + " (" + sch + ")")
    for e in errs[:5]:
        print("   ", "/".join(map(str, e.absolute_path)), e.message[:160])
    bad += bool(errs)

# kvm.ports.excludes: a real per-machine opt-out list must validate against the schema (the Go
# validator checks entries with the same sysfs USB path pattern -- see kvm_validate.go).
ports_schema = json.load(open(os.path.join(root, "schema", "omloader.schema.json")))["properties"]["kvm"]["properties"]["ports"]
for doc, want_ok in [
    ({"policy": "all", "excludes": {"4c4f3d2a-9b1c-4e5f-8a6b-7c8d9e0f1a2b": ["1-6", "2-8.1"]}}, True),
    ({"policy": "all", "excludes": {"4c4f3d2a-9b1c-4e5f-8a6b-7c8d9e0f1a2b": ["not-a-port"]}}, False),
    ({"policy": "all", "excludes": {"4c4f3d2a-9b1c-4e5f-8a6b-7c8d9e0f1a2b": "1-6"}}, False),
]:
    errs = list(jsonschema.Draft7Validator(ports_schema).iter_errors(doc))
    good = (not errs) == want_ok
    print(("ok   " if good else "FAIL ") + "kvm.ports schema excludes " + ("accepts" if want_ok else "rejects"))
    bad += not good
rc = 1 if bad else 0

# kvm-vm fixtures (internal/config/testdata/kvm): valid-*/unimpl-* must pass the schema (unimpl-* are rejected by the Go
# validator only), invalid-* must fail it unless listed in GO_ONLY (rejected by the Go validator only).
GO_ONLY = {"invalid-secureboot-bios.yaml"}
schema = json.load(open(os.path.join(root, "schema", "image.schema.json")))
bad = 0
for f in sorted(glob.glob(os.path.join(root, "internal/config/testdata/kvm/*.yaml"))):
    b = os.path.basename(f)
    errs = list(jsonschema.Draft7Validator(schema).iter_errors(yaml.safe_load(open(f))))
    want_ok = b.startswith(("valid-", "unimpl-")) or b in GO_ONLY
    good = (not errs) == want_ok
    print(("ok   " if good else "FAIL ") + "kvm fixture " + b)
    bad += not good
sys.exit(1 if bad or rc else 0)
