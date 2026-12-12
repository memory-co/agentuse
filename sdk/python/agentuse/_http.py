"""Shared transport for generated HTTP operations and convenience methods."""

import json
import re
import secrets
import urllib.error
import urllib.parse
import urllib.request

USER_HEADER = "X-Agentuse-User"


class AgentuseError(Exception):
    """HTTP error returned by AgentUse."""

    def __init__(self, status, message):
        super().__init__(f"agentuse: {status} {message}")
        self.status = status
        self.message = message


def _parameter(key, value):
    parts = str(value).split("/") if key == "path" else [str(value)]
    if value is None or any(part in ("", ".", "..") for part in parts):
        raise ValueError(f"invalid path parameter {key}")
    return "/".join(urllib.parse.quote(part, safe="") for part in parts)


def _multipart(boundary, file, **fields):
    for key, value in fields.items():
        if value is not None:
            yield (
                f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n'
            ).encode()
    yield (
        f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{file.filename}"\r\n'
        "Content-Type: application/octet-stream\r\n\r\n"
    ).encode()
    while True:
        chunk = file.stream.read(65536)
        if not chunk:
            break
        yield chunk
    yield f"\r\n--{boundary}--\r\n".encode()


def request(
    client,
    user,
    method,
    route,
    *,
    path=None,
    query=None,
    body=None,
    raw=None,
    form=None,
    byte_range=None,
    stream=False,
):
    params = {"namespace": client.namespace, **(path or {})}
    url = client.base_url + re.sub(r"{(\w+)}", lambda m: _parameter(m[1], params[m[1]]), route)
    if query:
        encoded = urllib.parse.urlencode(
            {k: str(v).lower() if isinstance(v, bool) else v for k, v in query.items() if v is not None}
        )
        if encoded:
            url += "?" + encoded
    headers = {"Authorization": f"Bearer {client.token}", "Accept": "application/vnd.agentuse.dto+json"}
    if user:
        headers[USER_HEADER] = user
    if client.source:
        for key in ("conversation", "agent", "session", "run"):
            headers["X-Agentuse-" + key.title()] = client.source[key + "_id"]
    if byte_range is not None:
        headers["Range"] = byte_range
    data = None
    if form is not None:
        if not form["file"].filename or any(c in form["file"].filename for c in '\r\n"/\\'):
            raise ValueError("invalid filename")
        boundary = "agentuse-" + secrets.token_hex(24)
        headers["Content-Type"] = "multipart/form-data; boundary=" + boundary
        data = _multipart(boundary, **form)
    elif raw is not None:
        headers["Content-Type"] = "application/octet-stream"
        data = raw
    elif body is not None:
        headers["Content-Type"] = "application/json"
        data = json.dumps(body).encode()
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        resp = urllib.request.urlopen(req, timeout=client.timeout)
    except urllib.error.HTTPError as e:
        with e:
            content = e.read(1 << 20).decode(errors="replace")
        try:
            error = json.loads(content)
        except ValueError:
            error = None
        message = error.get("error") if isinstance(error, dict) else None
        raise AgentuseError(e.code, message or content or e.reason) from None
    if stream:
        return resp
    with resp:
        result = resp.read()
        return json.loads(result) if result else None
