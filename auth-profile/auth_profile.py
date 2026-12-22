#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
京小宝接口：鉴权配置提取与按配置调用工具（仅标准库）。

子命令：
  extract  从 Charles / Proxyman 导出的 HAR 中提取 Authorization 和 X-DT-accessToken，保存为命名配置（权限 600）
  list     列出已保存配置（只显示打码后的前后少量字符）
  records  列出回放目录里已记录的接口
  call     用指定配置调用某条已记录接口，可覆盖参数

所有输出都会打码，不打印完整凭据、手机号、地址。请求不走系统代理。
"""
import argparse
import base64
import datetime as dt
import gzip
import json
import os
import re
import ssl
import stat
import sys
import urllib.error
import urllib.parse
import urllib.request
import zlib
from pathlib import Path

HERE = Path(__file__).resolve().parent
DEFAULT_PROFILES = HERE / "profiles"
DEFAULT_REPLAY = HERE.parent / "api-console"
DEFAULT_HOST = "api.3ren.cn"

AUTH_HEADERS = ["Authorization", "X-DT-accessToken"]
SKIP_HEADERS = {"host", "connection", "content-length", "accept-encoding", "proxy-connection", "transfer-encoding"}
WRITE_FRAGS = ["activity/register", "cancelregistration"]

SENSITIVE_KEYS = {
    "authorization", "x-dt-accesstoken", "accesstoken", "access_token", "token", "refreshtoken",
    "api_key", "apikey", "password", "cookie", "secret",
    "contactphone", "phone", "mobile", "phonenumber", "tel",
    "address", "activityaddress", "poiaddress", "detailaddress", "contactname",
}
PHONE_RE = re.compile(r"(?<!\d)(1[3-9]\d)\d{4}(\d{4})(?!\d)")
NAME_RE = re.compile(r"^[A-Za-z0-9_\-\u4e00-\u9fff]{1,64}$")

LOADED_SECRETS = []  # 已加载的凭据值，用于输出前兜底替换


# ---------------------------------------------------------------- 打码
def mask_value(v):
    if v is None:
        return "（无）"
    s = str(v)
    scheme = ""
    m = re.match(r"^(Basic|Bearer)\s+(.*)$", s, re.I)
    if m:
        scheme, s = m.group(1) + " ", m.group(2)
    if len(s) <= 10:
        return scheme + "••••"
    return f"{scheme}{s[:4]}…{s[-4:]}（长度 {len(s)}）"


def mask_obj(o):
    if isinstance(o, dict):
        out = {}
        for k, v in o.items():
            if str(k).lower() in SENSITIVE_KEYS and v not in (None, "", [], {}):
                out[k] = "••••"
            else:
                out[k] = mask_obj(v)
        return out
    if isinstance(o, list):
        return [mask_obj(x) for x in o]
    if isinstance(o, str):
        return PHONE_RE.sub(r"\1••••\2", o)
    return o


def scrub_text(text):
    if text is None:
        return text
    s = str(text)
    for sec in LOADED_SECRETS:
        if sec and len(sec) >= 6:
            s = s.replace(sec, "••••")
            m = re.match(r"^(?:Basic|Bearer)\s+(.*)$", sec, re.I)
            if m and len(m.group(1)) >= 6:
                s = s.replace(m.group(1), "••••")
    try:
        data = json.loads(s)
        s = json.dumps(mask_obj(data), ensure_ascii=False, indent=2)
    except Exception:
        s = PHONE_RE.sub(r"\1••••\2", s)
    return s


def out(msg=""):
    print(scrub_text(msg))


def die(msg, code=1):
    print("错误：" + scrub_text(msg), file=sys.stderr)
    sys.exit(code)


# ---------------------------------------------------------------- 配置文件
def profiles_dir(args):
    d = Path(args.profiles_dir).expanduser()
    d.mkdir(parents=True, exist_ok=True)
    try:
        os.chmod(d, 0o700)
    except OSError:
        pass
    return d


def check_name(name):
    if not NAME_RE.match(name or ""):
        die("配置名只能包含字母、数字、下划线、短横线和中文，长度 1–64")


def profile_path(args, name):
    check_name(name)
    return profiles_dir(args) / f"{name}.json"


def write_private(path, data):
    tmp = path.with_suffix(".tmp")
    fd = os.open(str(tmp), os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=2)
    os.chmod(tmp, 0o600)
    os.replace(tmp, path)
    os.chmod(path, 0o600)


def load_profile(args, name):
    p = profile_path(args, name)
    if not p.exists():
        die(f"没有名为 {name} 的配置，用 list 查看已有配置")
    mode = stat.S_IMODE(p.stat().st_mode)
    if mode & 0o077:
        print(f"提示：配置 {name} 的权限是 {oct(mode)}，建议 chmod 600", file=sys.stderr)
    d = json.loads(p.read_text(encoding="utf-8"))
    for h in AUTH_HEADERS:
        v = (d.get("headers") or {}).get(h)
        if v:
            LOADED_SECRETS.append(v)
    return d


# ---------------------------------------------------------------- extract
def header_map(headers):
    m = {}
    for h in headers or []:
        m[h.get("name", "").lower()] = h.get("value", "")
    return m


def jwt_info(token):
    """只解析 JWT 的过期时间，不输出内容。非 JWT 返回 None。"""
    parts = str(token).split(".")
    if len(parts) != 3:
        return None
    try:
        pad = parts[1] + "=" * (-len(parts[1]) % 4)
        payload = json.loads(base64.urlsafe_b64decode(pad))
    except Exception:
        return None
    info = {}
    if isinstance(payload, dict) and "exp" in payload:
        try:
            info["exp"] = dt.datetime.fromtimestamp(int(payload["exp"])).astimezone().isoformat(timespec="seconds")
        except Exception:
            pass
    return info


def cmd_extract(args):
    har_path = Path(args.har).expanduser()
    if not har_path.exists():
        die(f"找不到文件 {har_path}")
    try:
        har = json.loads(har_path.read_text(encoding="utf-8"))
        entries = har["log"]["entries"]
    except Exception as e:
        die(f"不是可解析的 HAR 文件：{e}")
    creator = (har.get("log", {}).get("creator") or {}).get("name", "未知")

    total = len(entries)
    connect = 0
    host_entries = 0
    candidates = []
    for e in entries:
        req = e.get("request", {})
        if req.get("method", "").upper() == "CONNECT":
            connect += 1
            continue
        url = req.get("url", "")
        host = urllib.parse.urlparse(url).hostname or ""
        if args.host and host != args.host:
            continue
        host_entries += 1
        hm = header_map(req.get("headers"))
        auth = hm.get("authorization")
        xdt = hm.get("x-dt-accesstoken")
        if not auth and not xdt:
            continue
        candidates.append({
            "time": e.get("startedDateTime", ""),
            "path": urllib.parse.urlparse(url).path,
            "status": (e.get("response") or {}).get("status"),
            "Authorization": auth,
            "X-DT-accessToken": xdt,
        })

    if not candidates:
        msg = [f"{har_path.name}（导出工具：{creator}）里没有找到带登录头的 {args.host} 请求。",
               f"共 {total} 条，其中 CONNECT 隧道 {connect} 条，{args.host} 的已解密请求 {host_entries} 条。"]
        if connect and not host_entries:
            msg.append("只有 CONNECT 说明 HTTPS 没有被解密：需要安装并信任抓包工具的 CA 证书，并对相关域名开启 SSL 解密后再抓一次。")
        die("\n".join(msg))

    candidates.sort(key=lambda c: c["time"])
    distinct = {}
    for c in candidates:
        distinct.setdefault((c["Authorization"], c["X-DT-accessToken"]), []).append(c)

    if args.pick == "latest":
        chosen = candidates[-1]
    elif args.pick == "first":
        chosen = candidates[0]
    else:
        try:
            idx = int(args.pick)
            chosen = candidates[idx]
        except Exception:
            die("--pick 只能是 latest、first 或候选序号（从 0 开始）")

    if len(distinct) > 1:
        out(f"注意：这份 HAR 里有 {len(distinct)} 组不同的登录头，下面列出（已打码）。默认取时间最晚的一组；可用 --pick first 或 --pick <序号> 选择。")
        for i, c in enumerate(candidates):
            mark = "  <- 选中" if c is chosen else ""
            out(f"  [{i}] {c['time']} {c['path']}  Authorization={mask_value(c['Authorization'])}  X-DT-accessToken={mask_value(c['X-DT-accessToken'])}{mark}")

    headers = {}
    for h in AUTH_HEADERS:
        if chosen.get(h):
            headers[h] = chosen[h]
            LOADED_SECRETS.append(chosen[h])

    p = profile_path(args, args.name)
    if p.exists() and not args.force:
        die(f"配置 {args.name} 已存在，加 --force 覆盖")

    prof = {
        "name": args.name,
        "createdAt": dt.datetime.now().astimezone().isoformat(timespec="seconds"),
        "note": args.note or "",
        "source": {
            "file": str(har_path),
            "exporter": creator,
            "host": args.host,
            "entryTime": chosen["time"],
            "entryPath": chosen["path"],
            "matchedEntries": len(candidates),
            "distinctAuthSets": len(distinct),
        },
        "headers": headers,
    }
    write_private(p, prof)
    out(f"已保存配置 {args.name} -> {p}（权限 {oct(stat.S_IMODE(p.stat().st_mode))}）")
    out(f"  来源：{har_path.name}（{creator}），取样请求 {chosen['time']} {chosen['path']}，匹配 {len(candidates)} 条")
    for h in AUTH_HEADERS:
        out(f"  {h}: {'有  ' + mask_value(headers[h]) if h in headers else '无'}")
    if "X-DT-accessToken" not in headers:
        out("  提示：取样请求没有 X-DT-accessToken。调用时会去掉记录里原有的 X-DT-accessToken，避免混用两个账号。")


def cmd_list(args):
    d = profiles_dir(args)
    files = sorted(d.glob("*.json"))
    if not files:
        out(f"{d} 下还没有配置")
        return
    for f in files:
        try:
            p = json.loads(f.read_text(encoding="utf-8"))
        except Exception:
            out(f"- {f.name}: 无法解析")
            continue
        hs = p.get("headers") or {}
        for h in AUTH_HEADERS:
            if hs.get(h):
                LOADED_SECRETS.append(hs[h])
        src = p.get("source") or {}
        mode = oct(stat.S_IMODE(f.stat().st_mode))
        out(f"- {p.get('name', f.stem)}  权限 {mode}  创建于 {p.get('createdAt', '')}")
        out(f"    来源：{Path(src.get('file', '')).name}（{src.get('exporter', '')}） 取样 {src.get('entryTime', '')}")
        for h in AUTH_HEADERS:
            out(f"    {h}: {'有  ' + mask_value(hs[h]) if hs.get(h) else '无'}")
        if p.get("note"):
            out(f"    备注：{p['note']}")


# ---------------------------------------------------------------- records
def replay_root(args):
    r = Path(args.replay_dir).expanduser()
    if not (r / "index.json").exists():
        die(f"{r} 下没有 index.json，请用 --replay-dir 指定回放目录")
    return r


def load_index(args):
    return json.loads((replay_root(args) / "index.json").read_text(encoding="utf-8"))


def load_record(args, rid):
    idx = load_index(args)
    for it in idx["requests"]:
        if it["id"] == rid:
            return json.loads((replay_root(args) / it["file"]).read_text(encoding="utf-8"))
    die(f"没有编号为 {rid} 的记录")


def is_write(url):
    low = url.lower()
    return any(f in low for f in WRITE_FRAGS)


def cmd_records(args):
    idx = load_index(args)
    for it in idx["requests"]:
        flags = []
        if is_write(it["url"]):
            flags.append("会改数据")
        if it.get("kind") == "analytics":
            flags.append("埋点")
        u = urllib.parse.urlsplit(it["url"])
        out(f"{it['id']:>2}  {it['method']:<4} {u.netloc}{u.path}  {' '.join(flags)}")


# ---------------------------------------------------------------- 参数覆盖
def split_query(raw):
    pairs = []
    if not raw:
        return pairs
    for part in raw.split("&"):
        if part == "":
            continue
        if "=" in part:
            k, v = part.split("=", 1)
        else:
            k, v = part, ""
        pairs.append([urllib.parse.unquote(k), urllib.parse.unquote(v)])
    return pairs


def parse_set(items):
    res = []
    for s in items or []:
        if "=" not in s:
            die(f"--set 格式应为 [query.|body.]名称=值，收到：{s}")
        k, v = s.split("=", 1)
        loc = None
        if k.startswith("query."):
            loc, k = "query", k[6:]
        elif k.startswith("body."):
            loc, k = "body", k[5:]
        res.append((loc, k, v))
    return res


def coerce(text, original):
    if isinstance(original, bool):
        return text.lower() in ("1", "true", "yes")
    if isinstance(original, int) and not isinstance(original, bool):
        try:
            return int(text)
        except ValueError:
            return text
    if isinstance(original, float):
        try:
            return float(text)
        except ValueError:
            return text
    if isinstance(original, (list, dict)) or original is None:
        try:
            return json.loads(text)
        except Exception:
            return text
    return text


def apply_overrides(rec, sets, omits):
    u = urllib.parse.urlsplit(rec["url"])
    pairs = split_query(u.query)
    body = rec.get("body")
    body_obj = None
    if body:
        try:
            body_obj = json.loads(body)
        except Exception:
            body_obj = None

    def qnames():
        return [p[0] for p in pairs]

    for loc, k, v in sets:
        in_q = k in qnames()
        in_b = isinstance(body_obj, dict) and k in body_obj
        if loc is None:
            if in_q:
                loc = "query"
            elif in_b:
                loc = "body"
            elif isinstance(body_obj, dict) and not pairs:
                loc = "body"
            else:
                loc = "query"
        if loc == "query":
            done = False
            for p in pairs:
                if p[0] == k:
                    p[1] = v
                    done = True
            if not done:
                pairs.append([k, v])
        else:
            if not isinstance(body_obj, dict):
                die(f"记录 {rec['id']} 没有 JSON 对象请求体，不能设置 body.{k}")
            body_obj[k] = coerce(v, body_obj.get(k))

    for o in omits or []:
        loc = None
        k = o
        if o.startswith("query."):
            loc, k = "query", o[6:]
        elif o.startswith("body."):
            loc, k = "body", o[5:]
        if loc in (None, "query"):
            pairs = [p for p in pairs if p[0] != k]
        if loc in (None, "body") and isinstance(body_obj, dict):
            body_obj.pop(k, None)

    new_query = "&".join(urllib.parse.quote(k, safe="") + "=" + urllib.parse.quote(v, safe="") for k, v in pairs)
    new_url = urllib.parse.urlunsplit((u.scheme, u.netloc, u.path, new_query, u.fragment))
    new_body = body
    if isinstance(body_obj, dict) and (sets or omits):
        new_body = json.dumps(body_obj, ensure_ascii=False, separators=(",", ":"))
    return new_url, new_body


# ---------------------------------------------------------------- call
def decode_body(raw, encoding):
    enc = (encoding or "").lower()
    try:
        if "gzip" in enc:
            raw = gzip.decompress(raw)
        elif "deflate" in enc:
            raw = zlib.decompress(raw)
    except Exception:
        pass
    return raw.decode("utf-8", errors="replace")


def cmd_call(args):
    rec = load_record(args, args.id)
    prof = load_profile(args, args.profile)
    ph = prof.get("headers") or {}
    if not ph.get("Authorization") and not ph.get("X-DT-accessToken"):
        die(f"配置 {args.profile} 里没有任何登录头")

    write = is_write(rec["url"])
    if write and not args.confirm_write and not args.dry_run:
        die(f"记录 #{args.id} 会修改真实数据（报名或取消报名）。确认要执行时加 --confirm-write，或先用 --dry-run 只看将要发送的内容。", 3)

    url, body = apply_overrides(rec, parse_set(args.set), args.omit)

    headers = {}
    order = []
    rec_has = set()
    for h in rec.get("headers", []):
        low = h["name"].lower()
        rec_has.add(low)
        if low in SKIP_HEADERS:
            continue
        if low in ("authorization", "x-dt-accesstoken"):
            continue  # 登录头一律由配置决定
        headers[h["name"]] = h["value"]
        order.append(h["name"])

    applied = []
    if ph.get("Authorization"):
        headers["Authorization"] = ph["Authorization"]
        applied.append("Authorization")
    if ph.get("X-DT-accessToken"):
        headers["X-DT-accessToken"] = ph["X-DT-accessToken"]
        applied.append("X-DT-accessToken")
    removed = []
    if "x-dt-accesstoken" in rec_has and not ph.get("X-DT-accessToken"):
        removed.append("X-DT-accessToken")
    if "authorization" in rec_has and not ph.get("Authorization"):
        removed.append("Authorization")

    host = urllib.parse.urlsplit(url).hostname
    out(f"记录 #{rec['id']} {rec.get('name', '')}")
    out(f"配置：{args.profile}（来源 {Path((prof.get('source') or {}).get('file', '')).name}）")
    out(f"使用的登录头：{', '.join(applied) or '无'}" + (f"；去掉记录里原有的：{', '.join(removed)}" if removed else ""))
    for h in applied:
        out(f"  {h}: {mask_value(headers[h])}")
    out(f"请求：{rec['method']} {url}")
    if body:
        out("请求体：" + scrub_text(body))
    if write:
        out("注意：这个接口会修改真实数据。")
    if args.dry_run:
        out("dry-run：没有发送请求。")
        return

    data = body.encode("utf-8") if body else None
    req = urllib.request.Request(url, data=data, method=rec["method"])
    for k, v in headers.items():
        req.add_header(k, v)
    # 不使用系统代理（ProxyHandler({}) 禁用代理），避免被 Proxyman / Charles 拦截
    handlers = [urllib.request.ProxyHandler({})]
    opener = urllib.request.build_opener(*handlers)
    status = None
    text = ""
    err = None
    try:
        with opener.open(req, timeout=args.timeout) as resp:
            status = resp.status
            text = decode_body(resp.read(), resp.headers.get("Content-Encoding"))
    except urllib.error.HTTPError as e:
        status = e.code
        text = decode_body(e.read(), e.headers.get("Content-Encoding") if e.headers else None)
    except (urllib.error.URLError, ssl.SSLError, TimeoutError, OSError) as e:
        err = str(getattr(e, "reason", e))

    if err:
        out(f"请求失败：{err}")
        sys.exit(2)
    out(f"HTTP 状态：{status}")
    biz = None
    try:
        j = json.loads(text)
        if isinstance(j, dict):
            biz = {k: j.get(k) for k in ("code", "status", "success", "msg", "message") if k in j}
    except Exception:
        pass
    if biz:
        out("业务返回：" + json.dumps(mask_obj(biz), ensure_ascii=False))
    shown = scrub_text(text)
    if args.max_chars and len(shown) > args.max_chars:
        shown = shown[: args.max_chars] + f"\n…（已截断，共 {len(shown)} 字符）"
    out("响应（已打码）：")
    out(shown)

    if args.save:
        rd = HERE / "results"
        rd.mkdir(exist_ok=True)
        stamp = dt.datetime.now().strftime("%Y%m%d-%H%M%S")
        fp = rd / f"{stamp}-{args.id}-{args.profile}.json"
        payload = {"id": rec["id"], "profile": args.profile, "method": rec["method"], "sentUrl": url,
                   "status": status, "biz": mask_obj(biz) if biz else None,
                   "response": json.loads(scrub_text(text)) if _is_json(text) else scrub_text(text)}
        fp.write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")
        out(f"结果已保存（已打码）：{fp}")


def _is_json(t):
    try:
        json.loads(t)
        return True
    except Exception:
        return False


# ---------------------------------------------------------------- main
def main():
    ap = argparse.ArgumentParser(description="京小宝接口鉴权配置工具：从 HAR 提取登录头，保存为命名配置，并用配置调用已记录接口。")
    ap.add_argument("--profiles-dir", default=str(DEFAULT_PROFILES), help="配置保存目录，默认 ./profiles")
    ap.add_argument("--replay-dir", default=str(DEFAULT_REPLAY), help="回放目录，默认 " + str(DEFAULT_REPLAY))
    sub = ap.add_subparsers(dest="cmd", required=True)

    e = sub.add_parser("extract", help="从 HAR 提取登录头并保存为命名配置")
    e.add_argument("--har", required=True, help="Charles 或 Proxyman 导出的 HAR 文件")
    e.add_argument("--name", required=True, help="配置名")
    e.add_argument("--host", default=DEFAULT_HOST, help=f"只看这个域名的请求，默认 {DEFAULT_HOST}")
    e.add_argument("--pick", default="latest", help="latest（默认）、first 或候选序号")
    e.add_argument("--note", default="", help="备注，例如“同事张三同意提供，仅用于测试”")
    e.add_argument("--force", action="store_true", help="覆盖同名配置")
    e.set_defaults(func=cmd_extract)

    l = sub.add_parser("list", help="列出已保存配置（打码）")
    l.set_defaults(func=cmd_list)

    r = sub.add_parser("records", help="列出已记录接口")
    r.set_defaults(func=cmd_records)

    c = sub.add_parser("call", help="用指定配置调用已记录接口")
    c.add_argument("--profile", required=True)
    c.add_argument("--id", type=int, required=True, help="记录编号 1–26")
    c.add_argument("--set", action="append", default=[], help="覆盖参数，如 activityId=44943、query.streetFlag=1、body.pageIndex=2，可重复")
    c.add_argument("--omit", action="append", default=[], help="去掉参数，如 query.v，可重复")
    c.add_argument("--confirm-write", action="store_true", help="确认调用会改数据的报名 / 取消报名")
    c.add_argument("--dry-run", action="store_true", help="只显示将发送的内容，不发送")
    c.add_argument("--timeout", type=float, default=20)
    c.add_argument("--max-chars", type=int, default=3000, help="响应最多显示字符数，0 表示不截断")
    c.add_argument("--save", action="store_true", help="把打码后的结果保存到 ./results")
    c.set_defaults(func=cmd_call)

    args = ap.parse_args()
    args.func(args)


if __name__ == "__main__":
    main()

