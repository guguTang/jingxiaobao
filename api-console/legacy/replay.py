#!/usr/bin/env python3
"""Replay captured 育见京小宝 mini-program requests."""
import argparse
import json
import os
import ssl
import sys
import urllib.error
import urllib.request
from datetime import datetime

ROOT = os.path.dirname(os.path.abspath(__file__))
if not os.path.exists(os.path.join(ROOT, "index.json")):
    ROOT = os.path.dirname(ROOT)


def load_index():
    with open(os.path.join(ROOT, "index.json")) as f:
        return json.load(f)


def load_record(rel):
    with open(os.path.join(ROOT, rel)) as f:
        return json.load(f)


def replay_one(record, timeout):
    headers = {}
    for h in record.get("headers") or []:
        name = h.get("name") or ""
        if name.lower() in {"host", "connection", "content-length", "accept-encoding"}:
            continue
        headers[name] = h.get("value") or ""
    body = record.get("body")
    data = None if body is None else body.encode("utf-8")
    req = urllib.request.Request(record["url"], data=data, method=record["method"], headers=headers)
    ctx = ssl.create_default_context()
    # 直连源站，避开本机 Charles 代理签发的证书。
    opener = urllib.request.build_opener(
        urllib.request.ProxyHandler({}),
        urllib.request.HTTPSHandler(context=ctx),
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
    text = raw.decode("utf-8", errors="replace")
    return status, resp_headers, text


def main():
    parser = argparse.ArgumentParser(description="回放已记录的京小宝小程序接口")
    parser.add_argument("ids", nargs="*", type=int, help="要回放的编号，不填则回放全部业务接口")
    parser.add_argument("--all", action="store_true", help="连同埋点请求一起回放")
    parser.add_argument("--list", action="store_true", help="只列出已记录的接口")
    parser.add_argument("--timeout", type=float, default=20)
    args = parser.parse_args()

    index = load_index()
    items = index["requests"]
    if args.list:
        for item in items:
            print(f"{item['id']:>2}  {item['method']:<4}  {item['kind']:<9}  {item['url']}")
        return 0

    if args.ids:
        wanted = set(args.ids)
        chosen = [item for item in items if item["id"] in wanted]
        missing = wanted - {item["id"] for item in chosen}
        if missing:
            print("没有这些编号:", ", ".join(str(i) for i in sorted(missing)), file=sys.stderr)
            return 2
    else:
        chosen = items if args.all else [item for item in items if item["kind"] != "analytics"]

    stamp = datetime.now().strftime("%Y%m%d-%H%M%S")
    out_dir = os.path.join(ROOT, "replay-results", stamp)
    os.makedirs(out_dir, exist_ok=True)
    summary = []
    failed = 0
    for item in chosen:
        record = load_record(item["file"])
        try:
            status, headers, text = replay_one(record, args.timeout)
            error = None
        except Exception as exc:
            status, headers, text, error = None, {}, "", str(exc)
            failed += 1
        result = {
            "id": record["id"],
            "method": record["method"],
            "url": record["url"],
            "originalStatus": record["originalStatus"],
            "replayStatus": status,
            "error": error,
            "response": text,
        }
        path = os.path.join(out_dir, f"{record['id']:02d}.json")
        with open(path, "w") as f:
            json.dump(result, f, ensure_ascii=False, indent=2)
        ok = error is None and status == record["originalStatus"]
        if not ok and error is None:
            failed += 1
        mark = "OK" if ok else "FAIL"
        print(f"{mark}  #{record['id']}  {record['method']}  {status}  {record['url']}")
        summary.append({k: result[k] for k in ("id", "method", "url", "originalStatus", "replayStatus", "error")})

    with open(os.path.join(out_dir, "summary.json"), "w") as f:
        json.dump(summary, f, ensure_ascii=False, indent=2)
    print("结果目录:", out_dir)
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
