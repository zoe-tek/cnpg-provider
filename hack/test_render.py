"""Run the composition's Sprig template through Helm and validate all outputs."""
from pathlib import Path
import subprocess
import tempfile

import jsonschema
import yaml


def read(path):
    return yaml.safe_load(Path(path).read_bytes())


def schema(doc):
    return doc["spec"]["versions"][0]["schema"]["openAPIV3Schema"]


schemas = {d["spec"]["names"]["kind"]: schema(d) for d in
           map(read, Path("package/crds").glob("*.yaml"))}
assert len(schemas) == 12
xr_schema = schema(read("configuration/definition.yaml"))
template = read("configuration/composition.yaml")["spec"]["pipeline"][0]["input"]["inline"]["template"]


def render(xr):
    spec = xr["spec"]
    for obj, props in [(spec, xr_schema["properties"]["spec"]["properties"]),
                       (spec["parameters"], xr_schema["properties"]["spec"]["properties"]["parameters"]["properties"])]:
        for key, definition in props.items():
            if "default" in definition:
                obj.setdefault(key, definition["default"])
    jsonschema.Draft4Validator(xr_schema).validate(xr)
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        (root / "Chart.yaml").write_text("apiVersion: v2\nname: test\nversion: 0.1.0\n")
        (root / "templates").mkdir()
        (root / "templates/render.yaml").write_text(template.replace(".observed.", ".Values.observed."))
        (root / "values.yaml").write_text(yaml.safe_dump({"observed": {"composite": {"resource": xr}}}))
        output = subprocess.check_output(["helm", "template", "test", tmp])
    docs = {}
    for d in yaml.safe_load_all(output):
        if d["kind"] == "PostgreSQLInstance":
            assert d["status"]["clusterName"] == "orders"
            continue
        jsonschema.Draft4Validator(schemas[d["kind"]]).validate(d)
        assert d["metadata"]["namespace"] == "ecommerce"
        docs[d["kind"]] = d["spec"]
    return docs


example = read("examples/orders.yaml")
result = render(example)
assert set(result) == {"ObjectStore", "ScheduledBackup", "Cluster", "Pooler", "Database"}
cluster = result["Cluster"]["forProvider"]
assert cluster["instances"] == 3
assert cluster["postgresql"]["parameters"]["max_connections"] == "250"
assert cluster["resources"]["requests"]["memory"] == "16Gi"
assert result["Cluster"]["writeConnectionSecretToRef"]["name"] == "orders-credentials"
assert result["ScheduledBackup"]["forProvider"]["cluster"]["name"] == "orders"
assert result["ObjectStore"]["forProvider"]["retentionPolicy"] == "14d"
for size in ["x-small", "small", "medium", "large", "x-large"]:
    example["spec"]["parameters"] = dict(engineVersion=17, masterUsername="app",
                                         dbInstanceClass=size, backupRetentionPeriod=0)
    result = render(example)
    assert list(result) == ["Cluster"]
    spec = result["Cluster"]["forProvider"]
    assert spec["instances"] == 1 and "plugins" not in spec
print("Validated backup and standalone renders across all five classes")
