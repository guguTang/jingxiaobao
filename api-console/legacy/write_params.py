#!/usr/bin/env python3
"""根据 records/ 重新生成 params.json（敏感样例隐藏）。"""
import json
import os

import params

ROOT = os.path.dirname(os.path.abspath(__file__))
if not os.path.exists(os.path.join(ROOT, "index.json")):
    ROOT = os.path.dirname(ROOT)
index = json.load(open(os.path.join(ROOT, 'index.json')))
out = []
for it in index['requests']:
    r = json.load(open(os.path.join(ROOT, it['file'])))
    ps = params.describe_params(r)
    title, writes = params.endpoint_info(r['url'])
    for p in ps:
        if p['sensitive']:
            p['example'] = '••••'
    out.append({'id': it['id'], 'method': r['method'], 'url': r['url'].split('?')[0], 'title': title, 'writesData': writes, 'params': ps})
with open(os.path.join(ROOT, 'params.json'), 'w') as f:
    json.dump({'note': '各接口参数识别结果。example 为抓包样例；敏感字段的样例已隐藏。', 'endpoints': out}, f, ensure_ascii=False, indent=2)
print('params.json:', len(out), '条')
