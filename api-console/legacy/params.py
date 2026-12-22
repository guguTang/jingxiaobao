#!/usr/bin/env python3
"""识别已记录接口的参数，并给出中文语义。

参数从每条记录的 URL 查询串和 JSON 请求体里自动提取；语义来自下面的说明表，
说明表是根据接口路径、字段名、响应字段和小程序页面上下文整理的，推断的会标注。
"""
import json
from urllib.parse import parse_qsl, urlparse

CACHE_NOTE = "前端生成的随机小数，用来避免缓存，不是业务参数（可选）"

# (路径片段, 位置, 参数名) -> (中文名, 语义, 是否推断)
SEMANTICS = {
    ("getActivityRegistrationDetail", "query", "activityId"): ("活动 ID", "要查看报名详情的活动编号。#1 抓到 44943，#16 抓到 26715「冬藏养正气，护好小脾胃」", False),
    ("front/ops/slot", "query", "targetCode"): ("运营目标编码", "运营位所属的产品/端，样例 JXB，响应里对应 targetName「京小宝」", False),
    ("front/ops/slot", "query", "slotCode"): ("运营位编码", "要取哪个运营位的内容：HOME 为首页，JDRECOMMEND 为京东好物推荐", False),
    ("getDailyQuote", "query", "currentTime"): ("当前时间", "客户端当前时间的毫秒时间戳，服务端按它判断时段并返回对应金句（响应 timePeriod 为 afternoon）", True),
    ("common/treeRegion", "query", "streetFlag"): ("是否包含街道", "0 只返回省/市/区三级；1 额外返回街道一级（响应里多一层 districts）", False),
    ("generateCheckinQrCode", "query", "activityId"): ("活动 ID", "要生成签到二维码的活动编号，样例 26715", False),
    ("getRegistrationDetail", "query", "registrationId"): ("报名记录 ID", "报名成功后返回的报名编号，样例 753106，用来查看这条报名的详情", False),

    ("poi/getSimplePage", "body", "activityType"): ("活动类型筛选", "活动类型编码列表，空数组表示不限", True),
    ("poi/getSimplePage", "body", "activityStatus"): ("活动状态筛选", "活动状态编码列表，空数组表示不限", True),
    ("poi/getSimplePage", "body", "activityRegisterStatus"): ("报名状态筛选", "报名状态编码列表，#12 传了 [\"1\"]，空数组表示不限", True),
    ("poi/getSimplePage", "body", "activityAge"): ("适龄筛选", "适龄段编码列表，样例 [\"2\"]", True),
    ("poi/getSimplePage", "body", "activitySort"): ("排序方式", "列表排序编码，样例 \"2\"；#7 没有这个字段", True),
    ("poi/getSimplePage", "body", "activityTheme"): ("活动主题筛选", "活动主题编码列表，空数组表示不限", True),
    ("poi/getSimplePage", "body", "activityArea"): ("活动区域筛选", "区域编码列表，空数组表示不限", True),
    ("poi/getSimplePage", "body", "activityCycles"): ("活动周期筛选", "按周划分的日期区间列表，例如 20261228—20270103", True),
    ("poi/getSimplePage", "body", "pcode"): ("省级编码", "省行政区划编码，样例 110000 北京市", False),
    ("poi/getSimplePage", "body", "citycode"): ("市级编码", "市行政区划编码，样例 110100", False),
    ("poi/getSimplePage", "body", "adcode"): ("区县编码", "区县行政区划编码，样例 110108 海淀区", False),
    ("poi/getSimplePage", "body", "latitude"): ("地图中心纬度", "当前地图中心点纬度，用来按位置查找附近活动", True),
    ("poi/getSimplePage", "body", "longitude"): ("地图中心经度", "当前地图中心点经度，用来按位置查找附近活动", True),
    ("poi/getSimplePage", "body", "keywords"): ("搜索关键词", "按名称搜索活动或机构，空字符串表示不搜索", False),
    ("poi/getSimplePage", "body", "availableOnly"): ("只看可报名", "true 时只返回当前可报名的活动；#11、#12 为 true", True),
    ("poi/getSimplePage", "body", "dataType"): ("数据类型", "查询的数据类型编码，样例 6，具体含义不确定", True),
    ("poi/getSimplePage", "body", "distance"): ("搜索半径", "以中心点为圆心的搜索距离，单位推测为米，样例 5000", True),
    ("poi/getSimplePage", "body", "isMove"): ("是否移动地图", "标记是否由拖动地图触发，样例 1", True),
    ("poi/getSimplePage", "body", "personLatitude"): ("用户位置纬度", "用户当前定位的纬度，用来计算距离", True),
    ("poi/getSimplePage", "body", "personLongitude"): ("用户位置经度", "用户当前定位的经度，用来计算距离", True),
    ("poi/getSimplePage", "body", "pageIndex"): ("页码", "分页页码，从 1 开始", False),
    ("poi/getSimplePage", "body", "pageSize"): ("每页条数", "每页返回的条数，样例 50", False),

    ("activity/register", "body", "contactName"): ("联系人姓名", "报名联系人姓名", False),
    ("activity/register", "body", "contactPhone"): ("联系人电话", "报名联系人手机号", False),
    ("activity/register", "body", "parentIdentityList"): ("家长身份", "报名家长与宝宝的身份编码列表，样例 [\"baba\"] 即爸爸，取值来自 listIdentityType", False),
    ("activity/register", "body", "district"): ("所在地区文字", "省 市 区 街道的名称拼接，样例「北京市 市直属 海淀区 西三旗街道」", False),
    ("activity/register", "body", "address"): ("详细地址", "报名填写的详细地址", False),
    ("activity/register", "body", "provId"): ("省 ID", "省级地区编号，样例 110000", False),
    ("activity/register", "body", "cityId"): ("市 ID", "市级地区编号，样例 110100", False),
    ("activity/register", "body", "areaId"): ("区 ID", "区县地区编号，样例 110108 海淀区", False),
    ("activity/register", "body", "streetId"): ("街道 ID", "街道编号，样例 1101080016 西三旗街道", False),
    ("activity/register", "body", "activityId"): ("活动 ID", "要报名的活动编号，样例 \"26715\"（字符串）", False),
    ("activity/register", "body", "waitingFlag"): ("是否候补", "true 表示报名候补，false 表示正常报名，样例 false", True),
    ("activity/register", "body", "babyIdList"): ("宝宝 ID 列表", "参与活动的宝宝编号列表，样例为空数组", True),
    ("activity/register", "body", "attachmentList"): ("附件列表", "报名上传的附件列表，样例为空数组", True),

    ("cancelRegistration", "body", "registrationId"): ("报名记录 ID", "要取消的报名编号，样例 753106", False),

    ("xlog.3ren.cn", "body", "api_key"): ("埋点项目密钥", "埋点上报用的项目 key，页面上隐藏", False),
    ("xlog.3ren.cn", "body", "batch"): ("事件批次", "一次上报的埋点事件数组，含事件名、页面路径、设备信息等", False),
}

# 接口说明与是否会改数据
ENDPOINTS = {
    "getActivityRegistrationDetail": ("活动报名详情", False),
    "mini-program-configs": ("小程序配置（跳转的第三方小程序）", False),
    "front/ops/slot": ("运营位内容", False),
    "getDailyQuote": ("每日金句", False),
    "xlog.3ren.cn": ("埋点上报", False),
    "poi/getSimplePage": ("地图活动/机构分页列表", False),
    "personal-sign/front/records": ("个人签到记录", False),
    "common/treeRegion": ("地区树", False),
    "listIdentityType": ("家长与宝宝身份类型列表", False),
    "parent/last/registration/info": ("上次报名信息", False),
    "credit-score/eligibility": ("信用分报名资格", False),
    "representation/unread-summary": ("社区代言未读汇总", False),
    "activity/register": ("报名活动（会新增报名）", True),
    "generateCheckinQrCode": ("生成活动签到二维码", False),
    "getRegistrationDetail": ("报名详情", False),
    "getMyActivities": ("我的活动列表", False),
    "cancelRegistration": ("取消报名（会取消报名）", True),
}

SENSITIVE_PARAMS = {"contactPhone", "address", "api_key"}


def endpoint_info(url):
    for key, (title, writes) in ENDPOINTS.items():
        if key in url:
            return title, writes
    return "", False


def value_type(value):
    if isinstance(value, bool):
        return "boolean"
    if isinstance(value, int):
        return "integer"
    if isinstance(value, float):
        return "number"
    if isinstance(value, list):
        return "array"
    if isinstance(value, dict):
        return "object"
    if value is None:
        return "null"
    return "string"


def query_type(text):
    if text.lower() in ("true", "false"):
        return "boolean"
    try:
        int(text)
        return "integer"
    except ValueError:
        pass
    try:
        float(text)
        return "number"
    except ValueError:
        return "string"


def lookup(url, location, name):
    for (frag, loc, pname), info in SEMANTICS.items():
        if loc == location and pname == name and frag in url:
            return info
    return None


def describe_params(record):
    url = record["url"]
    params = []
    parsed = urlparse(url)
    for name, value in parse_qsl(parsed.query, keep_blank_values=True):
        if name == "v":
            label, meaning, inferred, cache = "缓存随机数", CACHE_NOTE, False, True
        else:
            info = lookup(url, "query", name)
            label, meaning, inferred = info if info else (name, "语义未识别", True)
            cache = False
        params.append({
            "key": "query." + name, "name": name, "location": "query", "type": query_type(value),
            "example": value, "label": label, "meaning": meaning, "inferred": inferred,
            "cache": cache, "sensitive": name in SENSITIVE_PARAMS,
        })
    body = record.get("body")
    if body:
        try:
            data = json.loads(body)
        except Exception:
            data = None
        if isinstance(data, dict):
            for name, value in data.items():
                info = lookup(url, "body", name)
                label, meaning, inferred = info if info else (name, "语义未识别", True)
                params.append({
                    "key": "body." + name, "name": name, "location": "body", "type": value_type(value),
                    "example": value, "label": label, "meaning": meaning, "inferred": inferred,
                    "cache": False, "sensitive": name in SENSITIVE_PARAMS,
                })
    return params
