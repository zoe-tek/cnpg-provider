"""Generate managed APIs from pinned CNPG and Barman schemas."""
from pathlib import Path
from urllib.request import urlopen
import yaml

GROUP = "postgresql.cnpg.zoe-tek.io"
OUT = Path("package/crds")
OUT.mkdir(parents=True, exist_ok=True)
NATIVE = "https://raw.githubusercontent.com/cloudnative-pg/cloudnative-pg/v1.31.0/config/crd/bases/"
BARMAN = "https://raw.githubusercontent.com/cloudnative-pg/plugin-barman-cloud/v0.12.0/config/crd/bases/"
resources = ("clusters databases databaseroles publications subscriptions poolers backups "
             "scheduledbackups imagecatalogs clusterimagecatalogs failoverquorums objectstores")
for plural in resources.split():
    url = (BARMAN + "barmancloud.cnpg.io_" if plural == "objectstores" else
           NATIVE + "postgresql.cnpg.io_") + plural + ".yaml"
    with urlopen(url, timeout=60) as response:
        upstream = yaml.safe_load(response)["spec"]
    kind = upstream["names"]["kind"]
    version = next(v for v in upstream["versions"] if v["name"] == "v1")
    native = version["schema"]["openAPIV3Schema"]["properties"].get("spec")
    spec = {"type": "object", "properties": {}}
    if native:
        spec["required"] = ["forProvider"]
        spec["properties"] = {
            "forProvider": native,
            "mode": {"type": "string", "enum": ["Manage", "Observe"], "default": "Manage",
                     "x-kubernetes-validations": [{"rule": "self == oldSelf"}]},
            "deletionPolicy": {"type": "string", "enum": ["Delete", "Orphan"], "default": "Orphan"},
        }
    if kind == "Cluster":
        spec["properties"]["writeConnectionSecretToRef"] = {
            "type": "object", "required": ["name"],
            "properties": {"name": {"type": "string", "minLength": 1}},
            "x-kubernetes-validations": [{"rule": "self == oldSelf"}]}
    root = {"type": "object", "required": ["spec"], "properties": {
        "apiVersion": {"type": "string"}, "kind": {"type": "string"}, "metadata": {"type": "object"},
        "spec": spec, "status": {"type": "object", "x-kubernetes-preserve-unknown-fields": True}}}
    crd = {"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition",
           "metadata": {"name": plural + "." + GROUP},
           "spec": {"group": GROUP, "scope": upstream["scope"],
                    "names": {"kind": kind, "plural": plural, "singular": upstream["names"]["singular"],
                              "categories": ["crossplane", "managed", "cnpg-provider"]},
                    "versions": [{"name": "v1alpha1", "served": True, "storage": True,
                                  "subresources": {"status": {}}, "schema": {"openAPIV3Schema": root}}]}}
    (OUT / (plural + ".yaml")).write_text(yaml.safe_dump(crd, sort_keys=False), encoding="utf-8", newline="\n")
