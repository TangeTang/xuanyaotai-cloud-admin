<script setup>
import { ref, computed } from 'vue'
import Icon from '../components/Icon.vue'
import { copyText } from '../ui'

const base = computed(() => window.location.origin + '/huhu_api')

const quickLinks = [
  { id: 'flow', label: '接入流程' },
  { id: 'api', label: '接口说明' },
  { id: 'examples', label: '多语言示例' },
  { id: 'errors', label: '错误码' },
  { id: 'faq', label: '常见问题' },
  { id: 'crypto', label: '授权密文（可选）' }
]
function scrollTo(id) {
  const el = document.getElementById(id)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

const endpoints = [
  {
    method: 'POST',
    path: '/api/v1/client/activate',
    tag: '激活',
    desc: '首次使用卡密时调用：校验卡密、绑定设备、计算到期时间并返回授权 token。同一设备重复激活是幂等的，会返回同一个 token；多设备卡密可在设备数上限内绑定多台设备。',
    params: [
      { name: 'app_id', type: 'string', req: '建议', desc: '应用标识，后台「应用管理」里的 App ID，默认 default' },
      { name: 'key', type: 'string', req: '是', desc: '卡密，例如 pa4x25f8' },
      { name: 'device', type: 'string', req: '是', desc: '设备唯一标识，同一设备必须保持稳定（建议首次生成后本地持久化）' },
      { name: 'device_name', type: 'string', req: '否', desc: '设备名称，便于后台识别' },
      { name: 'model / os / version', type: 'string', req: '否', desc: '设备型号、系统版本、客户端版本（用于后台设备信息展示）' }
    ],
    response: `{
  "ok": true,
  "key": "pa4x25f8",
  "token": "3f1a9c...（请持久化保存）",
  "expire_at": 1799999999,
  "message": "授权成功",
  "app_id": "default",
  "plan_name": "月卡",
  "days": 30,
  "activated_at": 1797400000,
  "server_time": 1797400000,
  "lease_ttl_hours": 72,
  "max_devices": 1,
  "max_concurrent": 0,
  "device_count": 1
}`,
    notes: [
      'expire_at 为 Unix 秒级时间戳，0 表示长期有效。',
      'token 与卡密、设备、到期时间绑定，请保存到配置/文件，后续校验直接使用。',
      '常见失败：ok=false，code 为 invalid / revoked / expired / blocked / device_limit，message 为可直接展示的中文提示。'
    ]
  },
  {
    method: 'POST',
    path: '/api/v1/client/verify',
    tag: '校验',
    desc: '校验授权是否有效（推荐每 5 分钟调用一次，或在启动/关键操作前调用）。返回最新到期时间、套餐信息；失败时客户端应提示重新激活或退出。',
    params: [
      { name: 'app_id', type: 'string', req: '建议', desc: '应用标识' },
      { name: 'key', type: 'string', req: '是', desc: '卡密' },
      { name: 'device', type: 'string', req: '是', desc: '设备唯一标识' },
      { name: 'token', type: 'string', req: '是', desc: '激活时返回的 token' }
    ],
    response: `{
  "ok": true,
  "key": "pa4x25f8",
  "expire_at": 1799999999,
  "message": "授权有效",
  "app_id": "default",
  "plan_name": "月卡",
  "days": 30,
  "server_time": 1797400300
}`,
    notes: [
      '失败返回：ok=false，code 为 invalid / bound / revoked / expired / blocked / concurrency_limit。',
      'code=invalid 表示卡密、设备或 token 不匹配，需要重新调用 activate。',
      'code=concurrency_limit 表示同时在线设备数已达上限。'
    ]
  },
  {
    method: 'POST',
    path: '/api/v1/client/heartbeat',
    tag: '心跳',
    desc: '保活并获取维护状态、公告、应用配置。如果客户端需要展示公告或检查维护模式，可用心跳替代普通 verify（同样会校验授权并刷新在线状态）。',
    params: [
      { name: 'app_id / key / device / token', type: 'string', req: '是', desc: '与 verify 相同' }
    ],
    response: `{
  "ok": true,
  "key": "pa4x25f8",
  "expire_at": 1799999999,
  "server_time": 1797400600,
  "app_id": "default",
  "plan_name": "月卡",
  "days": 30,
  "maintenance": false,
  "maintenance_message": "",
  "config": {
    "app_name": "智启-武林-hh助手",
    "version": "1.1.2",
    "min_version": "1.0.0",
    "download_url": "https://q.vbitai.com/huhu_api/dl/...",
    "notice": ""
  },
  "announcements": []
}`,
    notes: ['maintenance=true 时客户端可按维护提示暂停功能。']
  },
  {
    method: 'POST',
    path: '/api/v1/client/lease',
    tag: '离线租约',
    desc: '获取 Ed25519 签名的离线授权租约，用于客户端在断网时本地校验授权。默认租约时长由后台「系统设置」决定（默认 72 小时）。',
    params: [
      { name: 'app_id / key / device / token', type: 'string', req: '是', desc: '与 verify 相同' },
      { name: 'ttl_hours', type: 'int', req: '否', desc: '期望租约小时数，不能超过后台配置上限' }
    ],
    response: `{
  "ok": true,
  "algorithm": "Ed25519",
  "key_id": "a1b2c3d4",
  "payload": "Base64URL(租约内容)",
  "signature": "Base64URL(Ed25519签名)",
  "public_key": "Base64(原始公钥)",
  "public_key_pem": "-----BEGIN PUBLIC KEY-----...",
  "lease_expires_at": 1797660000,
  "card_expires_at": 1799999999,
  "server_time": 1797400600
}`,
    notes: [
      '验签方式：对 payload 的 Base64URL 解码后的原始字节做 Ed25519 验签，签名使用 signature 解码后的 64 字节。',
      '公钥也可通过 GET /api/v1/client/public-key 获取，后台轮换密钥后 key_id 会变化。',
      '离线期间客户端检查当前时间不超过 lease_expires_at，且不超过 card_expires_at。'
    ]
  },
  {
    method: 'GET',
    path: '/api/v1/client/announcements?app_id=default',
    tag: '公告',
    desc: '获取当前应用已发布且在有效期内的公告列表（置顶优先）。',
    params: [
      { name: 'app_id', type: 'query', req: '否', desc: '应用标识，默认 default' }
    ],
    response: `{
  "ok": true,
  "items": [
    {
      "id": 1,
      "app_id": "default",
      "title": "版本更新通知",
      "content": "请更新到最新版本",
      "level": "info",
      "pinned": true,
      "starts_at": 0,
      "expires_at": 0,
      "created_at": 1797400000
    }
  ],
  "server_time": 1797400600
}`,
    notes: []
  },
  {
    method: 'GET',
    path: '/api/v1/client/app/update?app_id=default&version_code=1&device=设备ID&package=包名',
    tag: '版本更新',
    desc: '检查是否有新版本（支持灰度发布：按百分比和设备白名单命中）。客户端把当前版本号传给 version_code。',
    params: [
      { name: 'app_id', type: 'query', req: '否', desc: '应用标识，默认 default' },
      { name: 'version_code', type: 'query', req: '建议', desc: '当前客户端版本号（整数）' },
      { name: 'device', type: 'query', req: '建议', desc: '设备唯一标识，用于灰度白名单判断' },
      { name: 'package', type: 'query', req: '否', desc: '当前应用包名，与后台不一致时不会返回更新' }
    ],
    response: `{
  "ok": true,
  "app_id": "default",
  "has_update": true,
  "force_update": false,
  "latest": {
    "id": 6,
    "app_id": "default",
    "package_name": "com.example.app",
    "version_name": "1.1.2",
    "version_code": 112,
    "changelog": "修复问题并优化体验",
    "force_update": false,
    "min_supported_code": 100,
    "download_url": "https://q.vbitai.com/huhu_api/dl/...",
    "size": 12345678,
    "sha256": "64位sha256",
    "file_name": "app-1.1.2.apk",
    "gray_percent": 100,
    "gray_devices": ""
  }
}`,
    notes: ['has_update=false 时 latest 为 null；force_update=true 表示必须更新（低于最低支持版本也会强制更新）。']
  },
  {
    method: 'POST',
    path: '/api/v1/client/control/poll',
    tag: '远程指令',
    desc: '拉取后台「远程控制」下发给当前设备的待执行指令；执行完成后调用 /api/v1/client/control/ack 回执。',
    params: [
      { name: 'app_id / key / device / token', type: 'string', req: '是', desc: '与 verify 相同' }
    ],
    response: `{
  "ok": true,
  "commands": [
    { "id": 12, "action": "reload_config", "payload": { "key": "value" }, "created_at": 1797400500 }
  ],
  "server_time": 1797400600
}`,
    notes: [
      '回执：POST /api/v1/client/control/ack，参数同上并加 id、status（默认 ok）、result（可选文本）。',
      '旧版兼容接口：GET /activate?key=卡密&device=设备ID 与 GET /verify?key=卡密&device=设备ID&token=TOKEN，新接入建议使用上面的 POST JSON 接口。'
    ]
  }
]

const langs = [
  { id: 'node', label: 'Node.js', hint: 'Node.js 18+（内置 fetch，无需安装依赖）' },
  { id: 'python', label: 'Python', hint: 'Python 3，需要 pip install requests' },
  { id: 'mq', label: '按键精灵', hint: '按键精灵移动版 MQ · Q语法（Url.Request + Encode.JsonToTable）' },
  { id: 'lua', label: 'Lua', hint: 'Lua 5.1+/LuaJIT，依赖 luasocket + luasec + lua-cjson' },
  { id: 'yida', label: '易语言', hint: '易语言 + 精易模块（网页_访问_对象、类_json）' }
]
const lang = ref('node')
const activeLang = computed(() => langs.find((l) => l.id === lang.value) || langs[0])

const examples = computed(() => ({
  node: `// Node.js 18+ 对接示例：激活 -> 保存 token -> 每 5 分钟校验
const BASE = '${base.value}';
const APP_ID = 'default';
const CARD_KEY = '你的卡密';
const DEVICE_ID = '设备唯一标识'; // 同一设备必须固定不变

let token = '';

async function api(path, body) {
  const res = await fetch(BASE + path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error('HTTP ' + res.status + ': ' + (data.message || '请求失败'));
  return data;
}

async function activate() {
  const data = await api('/api/v1/client/activate', {
    app_id: APP_ID,
    key: CARD_KEY,
    device: DEVICE_ID,
    device_name: 'Node 客户端'
  });
  if (!data.ok) throw new Error('[' + data.code + '] ' + data.message);
  token = data.token;
  console.log('激活成功，到期时间：', new Date(data.expire_at * 1000).toLocaleString());
}

async function verify() {
  const data = await api('/api/v1/client/verify', {
    app_id: APP_ID,
    key: CARD_KEY,
    device: DEVICE_ID,
    token
  });
  if (!data.ok) throw new Error('校验失败 [' + data.code + '] ' + data.message);
  console.log('授权有效，套餐：', data.plan_name);
}

(async () => {
  await activate();
  await verify();
  setInterval(() => verify().catch((e) => console.error(e.message)), 5 * 60 * 1000);
})().catch((e) => {
  console.error(e.message);
  process.exit(1);
});`,

  python: `# Python 3 对接示例：激活 -> 保存 token -> 每 5 分钟校验
# 安装依赖：pip install requests
import time
import requests

BASE = '${base.value}'
APP_ID = 'default'
CARD_KEY = '你的卡密'
DEVICE_ID = '设备唯一标识'  # 同一设备必须固定不变
TOKEN = ''


def api(path, payload):
    r = requests.post(BASE + path, json=payload, timeout=10)
    r.raise_for_status()
    return r.json()


def activate():
    global TOKEN
    data = api('/api/v1/client/activate', {
        'app_id': APP_ID,
        'key': CARD_KEY,
        'device': DEVICE_ID,
        'device_name': 'Python 客户端',
    })
    if not data.get('ok'):
        raise RuntimeError('[' + str(data.get('code')) + '] ' + str(data.get('message')))
    TOKEN = data['token']
    exp = time.strftime('%Y-%m-%d %H:%M:%S', time.localtime(data['expire_at'])) if data['expire_at'] else '长期有效'
    print('激活成功，到期时间：', exp)


def verify():
    data = api('/api/v1/client/verify', {
        'app_id': APP_ID,
        'key': CARD_KEY,
        'device': DEVICE_ID,
        'token': TOKEN,
    })
    if not data.get('ok'):
        raise RuntimeError('[' + str(data.get('code')) + '] ' + str(data.get('message')))
    print('授权有效，套餐：', data.get('plan_name'))


if __name__ == '__main__':
    activate()
    while True:
        try:
            verify()
        except Exception as e:
            print('校验失败：', e)
        time.sleep(300)`,

  mq: `// 功能：玄钥平台卡密激活与定时校验（按键精灵移动版 MQ · Q语法）
// 说明：使用 Url.Request，需助手 4.1.1+ / 客户端 5.0.0+
// 把 base、app_id、card_key、device 换成你自己的值；device 首次生成后请固定保存
Dim CFG = {null}
CFG["base"] = "${base.value}"
CFG["app_id"] = "default"
CFG["card_key"] = "你的卡密"
CFG["device"] = "设备唯一标识"
CFG["token"] = ""

Function ApiPost(path, data)
    Dim req = {null}
    Dim resp
    req["url"] = CFG["base"] & path
    req["method"] = "POST"
    req["headers"] = {"Content-Type": "application/json"}
    req["params"] = Encode.TableToJson(data)
    req["timeout"] = 10
    resp = Url.Request(req)
    If resp["code"] = 0 Then
        ApiPost = resp["data"]
    Else
        TracePrint "网络请求失败：" & resp["msg"]
        ApiPost = ""
    End If
End Function

Function QyActivate()
    Dim payload = {null}
    Dim raw, res
    payload["app_id"] = CFG["app_id"]
    payload["key"] = CFG["card_key"]
    payload["device"] = CFG["device"]
    payload["device_name"] = "MQ设备"
    raw = ApiPost("/api/v1/client/activate", payload)
    If raw = "" Then
        QyActivate = False
        Exit Function
    End If
    res = Encode.JsonToTable(raw)
    If res["ok"] = True Then
        CFG["token"] = res["token"]
        TracePrint "激活成功，到期时间戳：" & res["expire_at"]
        QyActivate = True
    Else
        TracePrint "激活失败：" & res["code"] & " - " & res["message"]
        QyActivate = False
    End If
End Function

Function QyVerify()
    Dim payload = {null}
    Dim raw, res
    payload["app_id"] = CFG["app_id"]
    payload["key"] = CFG["card_key"]
    payload["device"] = CFG["device"]
    payload["token"] = CFG["token"]
    raw = ApiPost("/api/v1/client/verify", payload)
    If raw = "" Then
        QyVerify = False
        Exit Function
    End If
    res = Encode.JsonToTable(raw)
    If res["ok"] = True Then
        TracePrint "授权有效"
        QyVerify = True
    Else
        TracePrint "授权失效：" & res["code"] & " - " & res["message"]
        QyVerify = False
    End If
End Function

// ===== 使用示例：先激活，再在脚本主循环中每 5 分钟调用一次 QyVerify =====
Dim lastVerify = 0
If QyActivate() Then
    lastVerify = TickCount()
End If

// 把下面三行放到你的主循环里（每隔 5 分钟校验一次）：
// If TickCount() - lastVerify >= 300000 Then
//     lastVerify = TickCount()
//     QyVerify()
// End If`,

  lua: `-- Lua 对接示例：激活 -> 保存 token -> 定时校验
-- 依赖：luasocket、luasec、lua-cjson（若运行环境自带 HTTP/JSON 库，可替换 api 函数）
local http = require("socket.http")
local ltn12 = require("ltn12")
local cjson = require("cjson")

local BASE = "${base.value}"
local APP_ID = "default"
local CARD_KEY = "你的卡密"
local DEVICE_ID = "设备唯一标识" -- 同一设备必须固定不变
local token = ""

local function api(path, body)
  local payload = cjson.encode(body)
  local chunks = {}
  local ok, status = http.request({
    url = BASE .. path,
    method = "POST",
    headers = {
      ["Content-Type"] = "application/json",
      ["Content-Length"] = tostring(#payload)
    },
    source = ltn12.source.string(payload),
    sink = ltn12.sink.table(chunks)
  })
  if not ok then error("请求失败: " .. tostring(status)) end
  local data = cjson.decode(table.concat(chunks))
  if not data.ok then
    error("[" .. tostring(data.code) .. "] " .. tostring(data.message))
  end
  return data
end

local function activate()
  local data = api("/api/v1/client/activate", {
    app_id = APP_ID,
    key = CARD_KEY,
    device = DEVICE_ID,
    device_name = "Lua客户端"
  })
  token = data.token
  print("激活成功，到期时间戳:", data.expire_at)
end

local function verify()
  local data = api("/api/v1/client/verify", {
    app_id = APP_ID,
    key = CARD_KEY,
    device = DEVICE_ID,
    token = token
  })
  print("授权有效，套餐:", data.plan_name)
end

activate()
verify()`,

  yida: `.版本 2
.支持库 spec

' 易语言 + 精易模块对接示例：激活 -> 保存 token -> 校验
' 请把「卡密」「设备ID」替换成你的变量，设备ID 同一台机器必须固定不变
.局部变量 提交数据, 文本型
.局部变量 返回字节集, 字节集
.局部变量 返回文本, 文本型
.局部变量 json, 类_json
.局部变量 token, 文本型

' ===== 1. 激活 =====
提交数据 ＝ “{” ＋ #引号 ＋ “app_id” ＋ #引号 ＋ “:” ＋ #引号 ＋ “default” ＋ #引号 ＋ “,” ＋ #引号 ＋ “key” ＋ #引号 ＋ “:” ＋ #引号 ＋ 卡密 ＋ #引号 ＋ “,” ＋ #引号 ＋ “device” ＋ #引号 ＋ “:” ＋ #引号 ＋ 设备ID ＋ #引号 ＋ “,” ＋ #引号 ＋ “device_name” ＋ #引号 ＋ “:” ＋ #引号 ＋ “易语言客户端” ＋ #引号 ＋ “}”
返回字节集 ＝ 网页_访问_对象 (“${base.value}/api/v1/client/activate”, 1, 到字节集 (提交数据), , , “Content-Type: application/json”, , , , , , , , , , , )
返回文本 ＝ 编码_Utf8到Ansi (返回字节集)

.如果真 (json.解析 (返回文本))
    .如果 (json.取通用属性 (“ok”) ＝ “true”)
        token ＝ json.取通用属性 (“token”)
        调试输出 (“激活成功，token=” ＋ token)
    .否则
        调试输出 (“激活失败：” ＋ json.取通用属性 (“code”) ＋ “ ” ＋ json.取通用属性 (“message”))
    .如果结束
.如果真结束

' ===== 2. 校验（建议每 5 分钟调用一次）=====
提交数据 ＝ “{” ＋ #引号 ＋ “app_id” ＋ #引号 ＋ “:” ＋ #引号 ＋ “default” ＋ #引号 ＋ “,” ＋ #引号 ＋ “key” ＋ #引号 ＋ “:” ＋ #引号 ＋ 卡密 ＋ #引号 ＋ “,” ＋ #引号 ＋ “device” ＋ #引号 ＋ “:” ＋ #引号 ＋ 设备ID ＋ #引号 ＋ “,” ＋ #引号 ＋ “token” ＋ #引号 ＋ “:” ＋ #引号 ＋ token ＋ #引号 ＋ “}”
返回字节集 ＝ 网页_访问_对象 (“${base.value}/api/v1/client/verify”, 1, 到字节集 (提交数据), , , “Content-Type: application/json”, , , , , , , , , , , )
返回文本 ＝ 编码_Utf8到Ansi (返回字节集)
json.解析 (返回文本)
.如果真 (json.取通用属性 (“ok”) ＝ “true”)
    调试输出 (“授权有效”)
.如果真结束`
}))

const activeExample = computed(() => examples.value[lang.value] || '')

const errorCodes = [
  { code: 'invalid', desc: '卡密无效、token 不匹配或应用不匹配；需重新激活' },
  { code: 'bound', desc: '设备与已绑定设备不一致；需联系管理员解绑或重新激活' },
  { code: 'revoked', desc: '卡密已被停用' },
  { code: 'expired', desc: '卡密已过期' },
  { code: 'blocked', desc: '设备已被风控封禁' },
  { code: 'device_limit', desc: '绑定设备数已达上限（激活时返回）' },
  { code: 'concurrency_limit', desc: '同时在线设备数已达上限（校验/心跳时返回）' },
  { code: 'server_error', desc: '服务端异常，稍后重试' }
]

const faqs = [
  { q: 'device 设备标识怎么生成？', a: '用稳定且唯一的字符串即可（例如 Android ID、随机 UUID 首次生成后保存到配置文件）。同一台设备必须保持不变，否则会被判定为设备不匹配或占用多设备名额。' },
  { q: '多久校验一次比较合适？', a: '推荐每 5 分钟调用一次 verify；需要公告/维护提示时改用 heartbeat。服务端未强制周期，但频率过高会触发限流（默认每 IP 每分钟 180 次客户端请求、30 次激活请求，可在系统设置调整）。' },
  { q: '激活后 token 会变化吗？', a: '同一卡密、同一设备、同到期时间下 token 固定不变；续期或换绑后需要重新调用 activate 获取新 token。' },
  { q: '接口返回的是 HTTP 200，但 ok=false？', a: '业务失败统一返回 HTTP 200 + ok=false + code/message，请按 code 分支处理；只有参数格式错误（400）、限流（429）等才返回非 200。' },
  { q: '怎么接入远程控制/公告/更新？', a: '公告用 GET /api/v1/client/announcements，更新用 GET /api/v1/client/app/update，远程指令用 control/poll 与 control/ack；都使用同一套 key/device/token。' },
  { q: '为什么示例请求地址和我后台域名不同？', a: '文档中的根地址会根据当前后台域名自动生成，复制后直接使用即可；如果你在后台绑定了多个域名，请以客户端可访问的域名为准。' }
]
</script>

<template>
  <div class="docs-page">
    <div class="card docs-hero">
      <div class="docs-eyebrow">玄钥平台 · 开发者文档</div>
      <h2>客户端对接接口说明</h2>
      <p class="docs-lead">面向 Android / PC 客户端、自动化脚本（按键精灵、Lua、易语言、Python、Node.js）的卡密激活与授权校验接入指南。所有接口使用 HTTPS + JSON，UTF-8 编码，时间字段为 Unix 秒级时间戳。</p>
      <div class="docs-base">
        <span class="small muted">接口根地址</span>
        <code>{{ base }}</code>
        <button class="btn btn-ghost btn-xs" @click="copyText(base)"><Icon name="copy" :size="12" /> 复制</button>
      </div>
      <div class="docs-chips">
        <span class="doc-chip">JSON / UTF-8</span>
        <span class="doc-chip">卡密 + 设备 + Token</span>
        <span class="doc-chip">默认每 5 分钟校验</span>
        <span class="doc-chip">失败返回 ok=false</span>
        <span class="doc-chip">支持离线租约 Ed25519</span>
      </div>
    </div>

    <div class="card docs-quick">
      <button v-for="q in quickLinks" :key="q.id" class="btn btn-ghost btn-sm" @click="scrollTo(q.id)">{{ q.label }}</button>
    </div>

    <div id="flow" class="card">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>接入流程</div>
          <div class="card-sub">标准接入只需 4 步，全程只需一个卡密和一个稳定的设备 ID</div>
        </div>
      </div>
      <div class="flow-grid">
        <div class="flow-item">
          <div class="flow-no">1</div>
          <div class="flow-title">准备参数</div>
          <div class="flow-desc">从后台拿到 <code>app_id</code>（默认 default）和卡密 <code>key</code>；为每台设备生成固定不变的 <code>device</code> 标识并持久化。</div>
        </div>
        <div class="flow-item">
          <div class="flow-no">2</div>
          <div class="flow-title">调用激活</div>
          <div class="flow-desc">请求 <code>POST /api/v1/client/activate</code>，成功后保存返回的 <code>token</code> 和 <code>expire_at</code>；失败时展示 <code>message</code>。</div>
        </div>
        <div class="flow-item">
          <div class="flow-no">3</div>
          <div class="flow-title">定时校验</div>
          <div class="flow-desc">启动后及每 5 分钟调用 <code>POST /api/v1/client/verify</code>（或 heartbeat）；返回 <code>ok=false</code> 时提示重新激活或停止功能。</div>
        </div>
        <div class="flow-item">
          <div class="flow-no">4</div>
          <div class="flow-title">可选扩展</div>
          <div class="flow-desc">离线场景用 <code>lease</code> 获取签名租约；需要公告/更新/远程指令时再调用对应接口。</div>
        </div>
      </div>
      <div class="hint" style="margin-top:14px">
        提示：新接入请使用 <code>POST /api/v1/client/*</code> JSON 接口；旧版 <code>GET /activate</code>、<code>GET /verify</code> 仍保持兼容，但参数更少、功能较旧。
      </div>
    </div>

    <div id="api" class="docs-section-title">接口说明 <span class="small muted">共 {{ endpoints.length }} 个客户端接口</span></div>

    <div v-for="ep in endpoints" :key="ep.path" class="card doc-ep">
      <div class="doc-ep-head">
        <span class="method" :class="ep.method.toLowerCase()">{{ ep.method }}</span>
        <code class="doc-path">{{ ep.path }}</code>
        <span class="badge plain info">{{ ep.tag }}</span>
        <button class="btn btn-ghost btn-xs doc-copy" @click="copyText(ep.method + ' ' + base + ep.path)"><Icon name="copy" :size="12" /> 复制地址</button>
      </div>
      <div class="doc-ep-desc">{{ ep.desc }}</div>

      <div v-if="ep.params.length" class="doc-block">
        <div class="doc-label">请求参数</div>
        <div class="table-wrap doc-table-wrap">
          <table class="tbl doc-table">
            <thead><tr><th>参数</th><th>类型</th><th>必填</th><th>说明</th></tr></thead>
            <tbody>
              <tr v-for="p in ep.params" :key="p.name">
                <td><code>{{ p.name }}</code></td>
                <td class="small muted">{{ p.type }}</td>
                <td><span class="badge plain" :class="p.req === '是' ? 'bad' : (p.req === '否' ? 'muted' : 'warn')">{{ p.req }}</span></td>
                <td class="small">{{ p.desc }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="doc-block">
        <div class="doc-label">返回示例</div>
        <div class="doc-pre-wrap">
          <button class="btn btn-ghost btn-xs doc-pre-copy" @click="copyText(ep.response)"><Icon name="copy" :size="12" /> 复制</button>
          <pre class="code-block doc-pre">{{ ep.response }}</pre>
        </div>
      </div>

      <div v-if="ep.notes && ep.notes.length" class="doc-notes">
        <div v-for="(n, i) in ep.notes" :key="i">· {{ n }}</div>
      </div>
    </div>

    <div id="examples" class="card" style="margin-top:16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>多语言对接示例</div>
          <div class="card-sub">以下示例均为「激活 → 保存 token → 每 5 分钟校验」的完整可运行骨架</div>
        </div>
        <button class="btn btn-ghost btn-sm" @click="copyText(activeExample)"><Icon name="copy" :size="13" /> 复制当前示例</button>
      </div>
      <div class="seg docs-seg">
        <button v-for="l in langs" :key="l.id" :class="{ active: lang === l.id }" @click="lang = l.id">{{ l.label }}</button>
      </div>
      <div class="small muted docs-lang-hint">{{ activeLang.hint }}</div>
      <div class="doc-pre-wrap">
        <pre class="code-block doc-pre doc-code">{{ activeExample }}</pre>
      </div>
      <div class="hint" style="margin-top:12px">
        所有语言示例都使用同一套逻辑：先调用激活接口保存 <code>token</code>；之后用 <code>key + device + token</code> 校验。脚本语言请把 <code>device</code> 固定保存，不要每次运行随机生成。
      </div>
    </div>

    <div id="errors" class="card" style="margin-top:16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>错误码</div>
          <div class="card-sub">业务失败返回 HTTP 200 + ok=false，按 code 分支处理</div>
        </div>
      </div>
      <div class="table-wrap">
        <table class="tbl">
          <thead><tr><th>code</th><th>含义与客户端处理建议</th></tr></thead>
          <tbody>
            <tr v-for="e in errorCodes" :key="e.code">
              <td><code>{{ e.code }}</code></td>
              <td class="small">{{ e.desc }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="hint" style="margin-top:12px">
        另外：参数不是合法 JSON 会返回 <code>HTTP 400</code>；请求过于频繁会返回 <code>HTTP 429</code>（默认激活 30 次/分钟、客户端接口 180 次/分钟，按 IP 统计，可在后台「系统设置」调整），请适当降低轮询频率并做退避。
      </div>
    </div>

    <div id="faq" class="card" style="margin-top:16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>常见问题</div>
          <div class="card-sub">接入前先看这几条，可以少踩很多坑</div>
        </div>
      </div>
      <div class="faq-list">
        <details v-for="(f, i) in faqs" :key="i" class="faq-item">
          <summary>{{ f.q }}</summary>
          <div class="faq-answer">{{ f.a }}</div>
        </details>
      </div>
    </div>

    <div id="crypto" class="card" style="margin-top:16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>授权密文（可选）</div>
          <div class="card-sub">在「应用管理 → 编辑应用」开启 AES-256-GCM 后，激活/校验/心跳/租约接口会额外返回 license_enc</div>
        </div>
      </div>
      <div class="doc-ep-desc" style="margin-bottom:10px">
        原有明文字段（<code>ok</code>、<code>token</code>、<code>expire_at</code> 等）保持不变，旧客户端可直接忽略 <code>license_enc</code>；只有需要防抓包看到明文的客户端才需要解密它。
      </div>
      <div class="doc-pre-wrap">
        <pre class="code-block doc-pre">{
  "alg": "AES-256-GCM",
  "v": 1,
  "kid": "2930451d",
  "nonce": "Base64URL(12字节随机数)",
  "data": "Base64URL(密文 + 16字节认证标签)"
}</pre>
      </div>
      <div class="doc-notes">
        <div>· 密钥：后台「应用加密密钥」的 32 字节原始值；AAD 为应用标识 app_id；nonce 12 字节，data 为密文+Tag，均为 Base64URL 无填充。</div>
        <div>· 解密后为 JSON，包含 type（activate/verify/heartbeat/lease）、app_id、issued_at、key、device、expire_at 等字段。</div>
        <div>· kid 为当前密钥的标识，密钥轮换后旧密文立即失效；默认应用为「标准」模式，无需改动现有客户端。</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.docs-page { max-width: 1120px; }
.docs-hero { padding: 22px 22px 18px; }
.docs-eyebrow { font-size: 11.5px; font-weight: 700; letter-spacing: 1.2px; color: #2563eb; text-transform: uppercase; margin-bottom: 6px; }
.docs-hero h2 { font-family: var(--display); font-size: 22px; margin: 0 0 8px; color: var(--ink); letter-spacing: -.3px; }
.docs-lead { font-size: 13px; color: var(--dim); line-height: 1.75; margin: 0 0 14px; max-width: 860px; }
.docs-base { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; background: rgba(219, 234, 254, .45); border: 1px solid rgba(59, 130, 246, .2); border-radius: 12px; padding: 8px 10px; margin-bottom: 12px; }
.docs-base code { font-family: var(--mono); font-size: 13px; color: #1e3a8a; font-weight: 600; word-break: break-all; }
.docs-chips { display: flex; flex-wrap: wrap; gap: 7px; }
.doc-chip { font-size: 11.5px; font-weight: 600; color: #334155; background: rgba(255, 255, 255, .75); border: 1px solid rgba(12, 27, 51, .09); border-radius: 99px; padding: 3px 10px; }
.docs-quick { display: flex; flex-wrap: wrap; gap: 6px; padding: 9px 12px; margin-top: 14px; position: sticky; top: 8px; z-index: 5; background: rgba(255, 255, 255, .9); backdrop-filter: blur(12px); }
.docs-section-title { display: flex; align-items: baseline; gap: 10px; font-family: var(--display); font-size: 15px; font-weight: 800; color: var(--ink); margin: 20px 2px 10px; }
.flow-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; }
.flow-item { background: rgba(248, 250, 252, .85); border: 1px solid rgba(12, 27, 51, .08); border-radius: 13px; padding: 12px 12px 11px; }
.flow-no { width: 22px; height: 22px; border-radius: 50%; background: #0c1b33; color: #fff; font-size: 12px; font-weight: 700; display: flex; align-items: center; justify-content: center; margin-bottom: 8px; }
.flow-title { font-size: 13px; font-weight: 700; color: var(--ink); margin-bottom: 5px; }
.flow-desc { font-size: 12px; color: var(--dim); line-height: 1.65; }
.doc-ep { padding: 16px 16px 14px; }
.doc-ep-head { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; margin-bottom: 8px; }
.method { font-family: var(--mono); font-size: 11px; font-weight: 700; padding: 3px 8px; border-radius: 7px; letter-spacing: .4px; }
.method.post { background: rgba(16, 185, 129, .14); color: #047857; border: 1px solid rgba(16, 185, 129, .25); }
.method.get { background: rgba(59, 130, 246, .13); color: #1d4ed8; border: 1px solid rgba(59, 130, 246, .24); }
.doc-path { font-family: var(--mono); font-size: 12.5px; color: #0f172a; font-weight: 600; word-break: break-all; }
.doc-copy { margin-left: auto; }
.doc-ep-desc { font-size: 12.5px; color: #475569; line-height: 1.75; margin-bottom: 10px; }
.doc-block { margin-top: 10px; }
.doc-label { font-size: 12px; font-weight: 700; color: #334155; margin-bottom: 6px; }
.doc-table-wrap { box-shadow: none; border-radius: 12px; }
.doc-table { min-width: 0 !important; }
.doc-table th, .doc-table td { padding: 7px 10px; font-size: 12px; }
.doc-table code { font-family: var(--mono); font-size: 11.5px; color: #1e3a8a; background: rgba(219, 234, 254, .55); border-radius: 5px; padding: 1px 5px; white-space: nowrap; }
.doc-pre-wrap { position: relative; }
.doc-pre-copy { position: absolute; top: 8px; right: 8px; z-index: 1; background: rgba(255, 255, 255, .1); color: #bfdbfe; border-color: rgba(255, 255, 255, .16); }
.doc-pre-copy:hover { background: rgba(255, 255, 255, .18); color: #fff; }
.doc-pre { margin: 0; padding: 12px 13px; font-size: 12px; line-height: 1.65; }
.doc-pre-wrap .doc-pre { padding-top: 36px; }
.doc-code { max-height: 560px; overflow: auto; white-space: pre; }
.doc-notes { margin-top: 9px; font-size: 12px; color: #64748b; line-height: 1.75; }
.docs-seg { margin-top: 4px; }
.docs-lang-hint { margin: 9px 0 8px; }
.faq-list { display: flex; flex-direction: column; gap: 7px; }
.faq-item { background: rgba(248, 250, 252, .82); border: 1px solid rgba(12, 27, 51, .08); border-radius: 11px; padding: 9px 12px; }
.faq-item summary { cursor: pointer; font-size: 13px; font-weight: 600; color: var(--ink); }
.faq-answer { margin-top: 7px; font-size: 12.5px; color: var(--dim); line-height: 1.75; }
code { font-family: var(--mono); }
@media (max-width: 900px) {
  .flow-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .docs-quick { position: static; }
}
@media (max-width: 560px) {
  .flow-grid { grid-template-columns: 1fr; }
  .docs-hero { padding: 16px 14px; }
  .docs-hero h2 { font-size: 19px; }
  .doc-copy { margin-left: 0; }
}
</style>
