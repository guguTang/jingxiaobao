#!/usr/bin/env python3
"""Local web service for viewing and replaying captured mini-program APIs."""
import argparse
import json
import os
import re
import ssl
import urllib.error
import urllib.request
from datetime import datetime
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qsl, urlencode, urlparse, urlunparse

import params as param_info

ROOT = os.path.dirname(os.path.abspath(__file__))
if not os.path.exists(os.path.join(ROOT, "index.json")):
    ROOT = os.path.dirname(ROOT)
WEB = os.path.join(ROOT, "web")
SECRET_HEADERS = {"authorization", "cookie", "set-cookie", "x-api-key", "token", "x-dt-accesstoken"}
MASK_TEXT = "••••"
SENSITIVE_BODY_KEYS = {"api_key", "token", "authorization", "password"}
# 响应和个人信息字段：页面展示时隐藏
PRIVATE_KEYS = SENSITIVE_BODY_KEYS | {"contactphone", "address", "activityaddress", "poiaddress"}
SKIP_HEADERS = {"host", "connection", "content-length", "accept-encoding"}
STAMP_RE = re.compile(r"^\d{8}-\d{6}$")


def load_json(path):
    with open(path) as f:
        return json.load(f)


def load_index():
    return load_json(os.path.join(ROOT, "index.json"))


def find_item(req_id):
    for item in load_index()["requests"]:
        if item["id"] == req_id:
            return item
    return None


def load_record(item):
    return load_json(os.path.join(ROOT, item["file"]))


def read_text(rel):
    path = os.path.join(ROOT, rel)
    if not os.path.isfile(path):
        return ""
    with open(path, errors="replace") as f:
        return f.read()


def mask_header_value(name, value):
    if (name or "").lower() in SECRET_HEADERS:
        return "••••"
    return value


def mask_body(body, keys=None):
    keys = keys or SENSITIVE_BODY_KEYS
    if not body:
        return body
    try:
        data = json.loads(body)
    except Exception:
        return re.sub(r'("api_key"\s*:\s*")[^"]*(")', r"\1••••\2", body)

    def walk(node):
        if isinstance(node, dict):
            out = {}
            for k, v in node.items():
                if str(k).lower() in keys:
                    out[k] = "••••"
                else:
                    out[k] = walk(v)
            return out
        if isinstance(node, list):
            return [walk(x) for x in node]
        return node

    return json.dumps(walk(data), ensure_ascii=False)


def public_record(item):
    rec = load_record(item)
    headers = []
    for h in rec.get("headers") or []:
        name = h.get("name") or ""
        headers.append({
            "name": name,
            "value": mask_header_value(name, h.get("value") or ""),
            "secret": name.lower() in SECRET_HEADERS,
        })
    original = read_text(rec.get("originalResponseFile") or "")
    return {
        "id": rec["id"],
        "name": rec.get("name"),
        "capturedAt": rec.get("capturedAt"),
        "method": rec["method"],
        "url": rec["url"],
        "kind": rec.get("kind"),
        "originalStatus": rec.get("originalStatus"),
        "headers": headers,
        "body": mask_body(rec.get("body")),
        "hasBody": bool(rec.get("body")),
        "originalResponse": mask_body(original, PRIVATE_KEYS),
        "title": param_info.endpoint_info(rec["url"])[0],
        "writesData": param_info.endpoint_info(rec["url"])[1],
        "params": public_params(rec),
        "otherSamples": [
            {**s, "response": mask_body(s.get("response", ""), PRIVATE_KEYS)} for s in rec.get("otherSamples") or []
        ],
    }


def public_params(rec):
    out = []
    for p in param_info.describe_params(rec):
        p = dict(p)
        if p["sensitive"]:
            p["example"] = MASK_TEXT
        out.append(p)
    return out


def list_requests():
    index = load_index()
    rows = []
    for item in index["requests"]:
        rows.append({
            "id": item["id"],
            "method": item["method"],
            "url": item["url"],
            "kind": item["kind"],
            "capturedAt": item.get("capturedAt"),
            "originalStatus": item.get("originalStatus"),
            "title": param_info.endpoint_info(item["url"])[0],
            "writesData": param_info.endpoint_info(item["url"])[1],
        })
    return {"appid": index.get("appid"), "name": index.get("name"), "requests": rows}


def diff_paths(a, b, path=""):
    diffs = []
    if type(a) is not type(b):
        return [path or "/"]
    if isinstance(a, dict):
        for key in sorted(set(a) | set(b)):
            child = f"{path}/{key}"
            if key not in a or key not in b:
                diffs.append(child)
            else:
                diffs.extend(diff_paths(a[key], b[key], child))
        return diffs
    if isinstance(a, list):
        if len(a) != len(b):
            diffs.append(f"{path} 长度 {len(a)} 与 {len(b)}")
        for i, (x, y) in enumerate(zip(a, b)):
            diffs.extend(diff_paths(x, y, f"{path}[{i}]"))
        return diffs
    if a != b:
        diffs.append(path or "/")
    return diffs


def compare_bodies(original, replayed):
    if original == replayed:
        return {"same": True, "diffs": []}
    try:
        left = json.loads(original)
        right = json.loads(replayed)
    except Exception:
        return {"same": False, "diffs": ["响应正文不同"]}
    diffs = diff_paths(left, right)
    return {"same": not diffs, "diffs": diffs}


def send_request(method, url, headers, body, timeout):
    data = None if body is None else body.encode("utf-8")
    req = urllib.request.Request(url, data=data, method=method, headers=headers)
    opener = urllib.request.build_opener(
        urllib.request.ProxyHandler({}),
        urllib.request.HTTPSHandler(context=ssl.create_default_context()),
    )
    try:
        with opener.open(req, timeout=timeout) as resp:
            raw = resp.read()
            status = resp.status
            resp_headers = dict(resp.headers.items())
    except urllib.error.HTTPError as err:
        raw = err.read()
        status = err.code
        resp_headers = dict(err.headers.items()) if err.headers else {}
    return status, resp_headers, raw.decode("utf-8", errors="replace")


def build_headers(record, drop_auth):
    headers = {}
    for h in record.get("headers") or []:
        name = h.get("name") or ""
        if name.lower() in SKIP_HEADERS:
            continue
        if drop_auth and name.lower() in SECRET_HEADERS:
            continue
        headers[name] = h.get("value") or ""
    return headers


def replay_records(ids, overrides, timeout=20, confirm_write=False):
    index = load_index()
    by_id = {item["id"]: item for item in index["requests"]}
    writers = [i for i in ids if i in by_id and param_info.endpoint_info(by_id[i]["url"])[1]]
    if writers and not confirm_write:
        raise PermissionError("、".join("#%d" % i for i in writers) + " 会修改真实的报名数据，需要确认后才能回放")
    missing = [i for i in ids if i not in by_id]
    if missing:
        raise ValueError("没有这些编号: " + ", ".join(str(i) for i in missing))
    stamp = datetime.now().strftime("%Y%m%d-%H%M%S")
    out_dir = os.path.join(ROOT, "replay-results", stamp)
    os.makedirs(out_dir, exist_ok=True)
    results = []
    for req_id in ids:
        item = by_id[req_id]
        record = load_record(item)
        override = overrides.get(str(req_id)) or overrides.get(req_id) or {}
        url = override.get("url") or record["url"]
        parsed = urlparse(url)
        if parsed.scheme not in {"http", "https"} or not parsed.netloc:
            raise ValueError(f"#{req_id} 的地址无效")
        original_host = urlparse(record["url"]).netloc
        drop_auth = parsed.netloc != original_host
        body = record.get("body")
        if "body" in override and override["body"] is not None:
            body = override["body"]
        method = record["method"]
        try:
            status, resp_headers, text = send_request(
                method, url, build_headers(record, drop_auth), body, timeout
            )
            error = None
        except Exception as exc:
            status, resp_headers, text, error = None, {}, "", str(exc)
        original = read_text(record.get("originalResponseFile") or "")
        comparison = compare_bodies(original, text) if error is None else {"same": False, "diffs": ["回放失败"]}
        result = {
            "id": record["id"],
            "method": method,
            "url": url,
            "kind": record.get("kind"),
            "originalStatus": record.get("originalStatus"),
            "replayStatus": status,
            "error": error,
            "droppedAuth": drop_auth,
            "response": text,
            "originalResponse": original,
            "comparison": comparison,
            "replayedAt": datetime.now().isoformat(timespec="seconds"),
        }
        with open(os.path.join(out_dir, f"{record['id']:02d}.json"), "w") as f:
            json.dump({k: result[k] for k in result if k != "originalResponse"}, f, ensure_ascii=False, indent=2)
        results.append(result)
    summary = [
        {k: r[k] for k in ("id", "method", "url", "originalStatus", "replayStatus", "error")}
        for r in results
    ]
    with open(os.path.join(out_dir, "summary.json"), "w") as f:
        json.dump(summary, f, ensure_ascii=False, indent=2)
    return {"stamp": stamp, "results": results}


def coerce_value(raw, original, typ, name):
    """把页面传来的值转成和抓包样例一致的类型。页面统一以字符串传来。"""
    if not isinstance(raw, str):
        return raw
    text = raw.strip()
    if typ in {"array", "object"} or isinstance(original, (list, dict)):
        try:
            return json.loads(text)
        except Exception:
            raise ValueError(f"参数 {name} 需要是合法的 JSON")
    if isinstance(original, bool) or typ == "boolean":
        if text.lower() in {"true", "1"}:
            return True
        if text.lower() in {"false", "0"}:
            return False
        raise ValueError(f"参数 {name} 需要是 true 或 false")
    if isinstance(original, int) and not isinstance(original, bool):
        try:
            return int(text)
        except ValueError:
            raise ValueError(f"参数 {name} 需要是整数")
    if isinstance(original, float):
        try:
            return float(text)
        except ValueError:
            raise ValueError(f"参数 {name} 需要是数字")
    if original is None and typ in {"integer", "number"}:
        try:
            return int(text) if typ == "integer" else float(text)
        except ValueError:
            return raw
    return raw


def build_param_request(record, values, omit):
    """按页面填写的参数生成新的 URL 和请求体，没填的参数沿用抓包值。"""
    defs = {p["key"]: p for p in param_info.describe_params(record)}
    unknown = [k for k in list(values) + list(omit) if k not in defs]
    if unknown:
        raise ValueError("这个接口没有这些参数: " + ", ".join(unknown))
    omit = set(omit)
    originals = {}
    body_data = None
    if record.get("body"):
        try:
            body_data = json.loads(record["body"])
        except Exception:
            body_data = None
    if isinstance(body_data, dict):
        for k, v in body_data.items():
            originals["body." + k] = v

    parsed = urlparse(record["url"])
    pairs = parse_qsl(parsed.query, keep_blank_values=True)
    new_pairs = []
    for name, value in pairs:
        key = "query." + name
        if key in omit:
            continue
        if key in values:
            raw = values[key]
            if defs[key]["sensitive"] and raw == MASK_TEXT:
                new_pairs.append((name, value))
                continue
            new_pairs.append((name, raw if isinstance(raw, str) else json.dumps(raw, ensure_ascii=False)))
        else:
            new_pairs.append((name, value))
    url = urlunparse(parsed._replace(query=urlencode(new_pairs)))

    body = record.get("body")
    if isinstance(body_data, dict):
        new_body = {}
        for name, value in body_data.items():
            key = "body." + name
            if key in omit:
                continue
            if key in values:
                raw = values[key]
                if defs[key]["sensitive"] and raw == MASK_TEXT:
                    new_body[name] = value
                    continue
                new_body[name] = coerce_value(raw, value, defs[key]["type"], name)
            else:
                new_body[name] = value
        body = json.dumps(new_body, ensure_ascii=False, separators=(",", ":"))
    return url, body


def invoke_with_params(req_id, values, omit, confirm_write=False, timeout=20):
    item = find_item(req_id)
    if not item:
        raise ValueError("没有这条记录")
    record = load_record(item)
    title, writes = param_info.endpoint_info(record["url"])
    if writes and not confirm_write:
        raise PermissionError(f"#{req_id} {title} 会修改真实数据，需要确认后才能请求")
    if not isinstance(values, dict):
        raise ValueError("参数格式不对")
    if not isinstance(omit, list):
        raise ValueError("omit 格式不对")
    url, body = build_param_request(record, values, omit)
    try:
        status, resp_headers, text = send_request(
            record["method"], url, build_headers(record, False), body, timeout
        )
        error = None
    except Exception as exc:
        status, text, error = None, "", str(exc)
    original = read_text(record.get("originalResponseFile") or "")
    comparison = compare_bodies(original, text) if error is None else {"same": False, "diffs": ["请求失败"]}
    result = {
        "id": record["id"],
        "method": record["method"],
        "title": title,
        "writesData": writes,
        "sentUrl": url,
        "sentBody": mask_body(body) if body else body,
        "capturedUrl": record["url"],
        "status": status,
        "error": error,
        "response": mask_body(text),
        "originalResponse": mask_body(original, PRIVATE_KEYS),
        "comparison": comparison,
        "requestedAt": datetime.now().isoformat(timespec="seconds"),
    }
    stamp = datetime.now().strftime("%Y%m%d-%H%M%S")
    out_dir = os.path.join(ROOT, "param-results")
    os.makedirs(out_dir, exist_ok=True)
    with open(os.path.join(out_dir, f"{stamp}-{record['id']:02d}.json"), "w") as f:
        json.dump({k: v for k, v in result.items() if k != "originalResponse"}, f, ensure_ascii=False, indent=2)
    return result


def list_history():
    base = os.path.join(ROOT, "replay-results")
    if not os.path.isdir(base):
        return []
    runs = []
    for name in sorted(os.listdir(base), reverse=True):
        if not STAMP_RE.match(name):
            continue
        folder = os.path.join(base, name)
        if not os.path.isdir(folder):
            continue
        summary_path = os.path.join(folder, "summary.json")
        summary = load_json(summary_path) if os.path.isfile(summary_path) else []
        runs.append({"stamp": name, "count": len(summary), "summary": summary})
    return runs


def load_history(stamp):
    if not STAMP_RE.match(stamp or ""):
        raise ValueError("结果编号无效")
    folder = os.path.join(ROOT, "replay-results", stamp)
    if not os.path.isdir(folder):
        raise FileNotFoundError(stamp)
    items = []
    for name in sorted(os.listdir(folder)):
        if not name.endswith(".json") or name == "summary.json":
            continue
        items.append(load_json(os.path.join(folder, name)))
    return {"stamp": stamp, "results": items}


class Handler(BaseHTTPRequestHandler):
    server_version = "JingxiaobaoReplay/1.0"

    def log_message(self, fmt, *args):
        print("[%s] %s" % (self.log_date_time_string(), fmt % args))

    def send_json(self, code, payload):
        raw = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(raw)

    def send_file(self, path, content_type):
        with open(path, "rb") as f:
            raw = f.read()
        self.send_response(200)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(raw)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self):
        path = urlparse(self.path).path
        try:
            if path in {"/", "/index.html"}:
                self.send_file(os.path.join(WEB, "index.html"), "text/html; charset=utf-8")
                return
            if path == "/api/requests":
                self.send_json(200, list_requests())
                return
            m = re.fullmatch(r"/api/requests/(\d+)", path)
            if m:
                item = find_item(int(m.group(1)))
                if not item:
                    self.send_json(404, {"error": "没有这条记录"})
                    return
                self.send_json(200, public_record(item))
                return
            if path == "/api/params":
                self.send_json(200, {"requests": [
                    {"id": it["id"], "params": public_params(load_record(it))}
                    for it in load_index()["requests"]
                ]})
                return
            if path == "/api/history":
                self.send_json(200, {"runs": list_history()})
                return
            m = re.fullmatch(r"/api/history/(\d{8}-\d{6})", path)
            if m:
                self.send_json(200, load_history(m.group(1)))
                return
            self.send_json(404, {"error": "没有这个地址"})
        except FileNotFoundError:
            self.send_json(404, {"error": "没有这次回放结果"})
        except Exception as exc:
            self.send_json(500, {"error": str(exc)})

    def do_POST(self):
        path = urlparse(self.path).path
        if path == "/api/invoke":
            length = int(self.headers.get("Content-Length") or 0)
            if length > 1_000_000:
                self.send_json(413, {"error": "请求太大"})
                return
            try:
                payload = json.loads(self.rfile.read(length) or b"{}")
                req_id = int(payload.get("id"))
                result = invoke_with_params(
                    req_id,
                    payload.get("params") or {},
                    payload.get("omit") or [],
                    confirm_write=payload.get("confirmWrite") is True,
                )
                self.send_json(200, result)
            except PermissionError as exc:
                self.send_json(409, {"error": str(exc), "needConfirm": True})
            except (ValueError, TypeError) as exc:
                self.send_json(400, {"error": str(exc)})
            except Exception as exc:
                self.send_json(500, {"error": str(exc)})
            return
        if path != "/api/replay":
            self.send_json(404, {"error": "没有这个地址"})
            return
        length = int(self.headers.get("Content-Length") or 0)
        if length > 1_000_000:
            self.send_json(413, {"error": "请求太大"})
            return
        try:
            payload = json.loads(self.rfile.read(length) or b"{}")
            ids = payload.get("ids")
            if not isinstance(ids, list) or not ids:
                self.send_json(400, {"error": "请选择要回放的接口"})
                return
            ids = [int(i) for i in ids]
            overrides = payload.get("overrides") or {}
            if not isinstance(overrides, dict):
                self.send_json(400, {"error": "修改内容格式不对"})
                return
            self.send_json(200, replay_records(ids, overrides, confirm_write=payload.get("confirmWrite") is True))
        except PermissionError as exc:
            self.send_json(409, {"error": str(exc), "needConfirm": True})
        except ValueError as exc:
            self.send_json(400, {"error": str(exc)})
        except Exception as exc:
            self.send_json(500, {"error": str(exc)})


def main():
    parser = argparse.ArgumentParser(description="京小宝接口回放网页服务")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=8765)
    args = parser.parse_args()
    httpd = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"回放页面: http://{args.host}:{args.port}/", flush=True)
    httpd.serve_forever()


if __name__ == "__main__":
    main()
