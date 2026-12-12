"""Normalize the subset of OpenAPI emitted by the Server for all SDK targets."""

import json
import re
from dataclasses import dataclass


@dataclass
class Parameter:
    name: str
    location: str
    schema: dict
    required: bool


@dataclass
class Operation:
    name: str
    summary: str
    method: str
    path: str
    params: list
    output: dict
    response: str

    def fields(self, location):
        return [p for p in self.params if p.location == location]


def nullable_references(doc):
    """Carry a nullable component (e.g. RunUsage) through each reference."""
    nullable = {
        "#/components/schemas/" + name
        for name, schema in doc["components"]["schemas"].items()
        if "null" in schema["type"]
    }

    def visit(value):
        if isinstance(value, list):
            return [visit(v) for v in value]
        if isinstance(value, dict):
            if value.get("$ref") in nullable:
                return {"oneOf": [value, {"enum": [None]}]}
            return {k: visit(v) for k, v in value.items()}
        return value

    return visit(doc)


def operations(doc):
    routes = {
        op["operationId"]: (method.upper(), path, op)
        for path, methods in doc["paths"].items()
        for method, op in methods.items()
    }
    if len(routes) != sum(map(len, doc["paths"].values())):
        raise ValueError("Duplicate operationId")
    for name, (method, path, op) in sorted(routes.items()):
        # A workspace-* alias exposes the same handler under its legacy URL.
        if name.startswith("workspace-") and name[10:] in routes:
            original = routes[name[10:]]
            if original[0] != method or path != "/api/workspaces/{workspace_id}" + original[1][4:]:
                raise ValueError(f"Unexpected workspace alias {name}")
            if "{namespace}" not in original[2].get("x-agentuse-resource-path", ""):
                raise ValueError(f"Missing namespace mapping for {name}")
            continue
        success = [r.get("content", {}) for code, r in op["responses"].items() if code.startswith("2")]
        if not success:
            if "101" in op["responses"] or "426" in op["responses"]:
                continue  # WebSocket upgrades and retired client endpoints
            raise ValueError(f"{name} has no success response")
        if any(content != success[0] for content in success):
            raise ValueError(f"{name} has conflicting success bodies")
        content = success[0]
        output = content.get("application/json", {}).get("schema")
        if not content:
            response = "empty"
        elif not output or output.get("format") == "binary":
            response = "stream"
        elif len(content) > 1:
            if not any(p["name"] == "format" for p in op["parameters"]):
                raise ValueError(f"Unsupported response negotiation for {name}")
            response = "render"
        else:
            response = "json"

        params = []
        for p in op.get("parameters", []):
            key, location = p["name"], p["in"]
            if location == "header":
                if key in (
                    "X-Agentuse-User",
                    "X-Agentuse-Conversation",
                    "X-Agentuse-Session",
                    "X-Agentuse-Run",
                    "X-Agentuse-Agent",
                ):
                    continue  # populated by the client
                if key != "Range":
                    raise ValueError(f"Unhandled header {key}")
            elif location not in ("path", "query"):
                raise ValueError(f"Unhandled parameter {p}")
            params.append(
                Parameter(
                    key.lower() if location == "header" else key,
                    location,
                    p["schema"],
                    p.get("required", False),
                )
            )
        if "requestBody" in op:
            body = op["requestBody"]
            if len(body["content"]) != 1:
                raise ValueError(f"Unsupported request formats in {name}")
            mime, definition = next(iter(body["content"].items()))
            schema = definition["schema"]
            if mime == "multipart/form-data":
                if schema["properties"]["file"].get("format") != "binary":
                    raise ValueError(f"Unsupported upload in {name}")
                for key, prop in sorted(schema["properties"].items()):
                    params.append(Parameter(key, "form", prop, key in schema["required"]))
            else:
                kind = {"application/json": "body", "application/octet-stream": "raw"}[mime]
                params.append(Parameter("body", kind, schema, body.get("required", False)))
        url = op.get("x-agentuse-resource-path", path)
        if set(re.findall(r"{(\w+)}", url)) - {"namespace"} != {
            p.name for p in params if p.location == "path"
        }:
            raise ValueError(f"Invalid path parameters for {name}")
        if len(params) != len({p.name for p in params}):
            raise ValueError(f"Ambiguous parameters in {name}")
        yield Operation(name, op["summary"], method, url, params, output, response)


def type_name(schema, lang):
    """Translate a wire schema without losing nullability or JSON member names."""

    def pick(go, py, ts):
        return {"go": go, "py": py, "ts": ts}[lang]

    if "$ref" in schema:
        return schema["$ref"].split("/")[-1]
    alternatives = schema.get("anyOf") or schema.get("oneOf")
    if alternatives:
        types = [type_name(s, lang) for s in alternatives if s.get("enum") != [None]]
        if len(types) == 1 and len(alternatives) == 2:
            t = types[0]
            return pick("*" + t, f"Optional[{t}]", t + " | null")
        return pick("any", "Union[" + ", ".join(types) + "]", " | ".join(types))
    typ = schema.get("type")
    if isinstance(typ, list):
        (inner,) = [v for v in typ if v != "null"]
        t = type_name(dict(schema, type=inner), lang)
        return pick(t if inner in ("array", "object") else "*" + t, f"Optional[{t}]", t + " | null")
    if schema.get("enum") and lang != "go":
        values = [json.dumps(v, ensure_ascii=False) for v in schema["enum"]]
        return pick("", "Literal[" + ", ".join(values) + "]", " | ".join(values))
    if typ == "array":
        t = type_name(schema["items"], lang)
        return pick("[]" + t, f"List[{t}]", f"Array<{t}>")
    if typ == "object":
        t = type_name(schema.get("additionalProperties", {}), lang)
        return pick("map[string]" + t, f"Dict[str, {t}]", f"Record<string, {t}>")
    return {
        None: pick("any", "Any", "unknown"),
        "number": pick("float64", "float", "number"),
        "integer": pick("int64", "int", "number"),
        "boolean": pick("bool", "bool", "boolean"),
        "string": pick("string", "str", "string"),
    }[typ]


def param_type(p, lang):
    if p.location == "raw":
        return {"go": "io.Reader", "py": "Union[BinaryIO, bytes]", "ts": "UploadBody"}[lang]
    if p.location == "form" and p.name == "file":
        return "Upload"
    return type_name(p.schema, lang)


def pascal(name):
    return "".join(word.capitalize() for word in re.split("[-_]", name))


def fields(schema):
    for name, prop in sorted(schema["properties"].items()):
        yield name, prop, name in schema.get("required", [])
