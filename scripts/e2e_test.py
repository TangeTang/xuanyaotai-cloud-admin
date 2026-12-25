"""End-to-end verification for Qizhi License API (run on VPS against 127.0.0.1:8791)."""
import base64, hashlib, hmac, json, struct, sys, threading, time, urllib.error, urllib.parse, urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer

BASE = sys.argv[1] if len(sys.argv) > 1 else 'http://43.128.145.195/huhu_api'
ADMIN_USER = 'admin'
ADMIN_PASS = sys.argv[2] if len(sys.argv) > 2 else open('/var/lib/huhu-card/admin_password.txt').read().splitlines()[1]
LEGACY_TOKEN = open('/var/lib/huhu-card/admin_token.txt').read().strip()
SECRET = open('/var/lib/huhu-card/secret.txt').read().strip().encode()
PASSED = 0


def check(name, cond, extra=''):
    global PASSED
    if cond:
        PASSED += 1
        print('  PASS', name)
    else:
        print('  FAIL', name, extra)
        raise SystemExit(1)


def call(path, data=None, token=None, method=None, headers=None, form=False):
    url = BASE + path
    hdrs = dict(headers or {})
    body = None
    if data is not None:
        if form:
            body = urllib.parse.urlencode(data).encode()
            hdrs['Content-Type'] = 'application/x-www-form-urlencoded'
        else:
            body = json.dumps(data).encode()
            hdrs['Content-Type'] = 'application/json'
    if token:
        hdrs['Authorization'] = 'Bearer ' + token
    req = urllib.request.Request(url, data=body, headers=hdrs, method=method or ('POST' if data is not None else 'GET'))
    try:
        with urllib.request.urlopen(req, timeout=15) as r:
            raw = r.read().decode('utf-8')
            try:
                return r.status, json.loads(raw)
            except Exception:
                return r.status, raw
    except urllib.error.HTTPError as e:
        raw = e.read().decode('utf-8')
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, raw


def totp(secret):
    key = base64.b32decode(secret + '=' * ((8 - len(secret) % 8) % 8))
    counter = int(time.time()) // 30
    mac = hmac.new(key, struct.pack('>Q', counter), hashlib.sha1).digest()
    off = mac[-1] & 0x0f
    code = (struct.unpack('>I', mac[off:off + 4])[0] & 0x7fffffff) % 1000000
    return '%06d' % code


print('== 1. auth ==')
st, d = call('/api/v1/auth/login', {'username': ADMIN_USER, 'password': ADMIN_PASS})
check('admin login', st == 200 and d.get('ok') and d.get('token'), d)
TOKEN = d['token']
check('role owner', d['user']['role'] == 'owner', d)
st, d = call('/api/v1/auth/me', token=TOKEN)
check('auth me', st == 200 and d['user']['username'] == 'admin' and d['user']['totp_enabled'] is False, d)

print('== 2. legacy compatibility ==')
# old FH7T token computed with preserved HMAC secret (ASCII bytes)
old_key = 'FH7TLE2TXCCV72GZ'
old_token = hmac.new(SECRET, ('%s|%s|%d' % (old_key, '00994b139c4e5c32', 1800243445)).encode(), hashlib.sha256).hexdigest()
st, d = call('/verify?key=FH7T-LE2T-XCCV-72GZ&device=00994b139c4e5c32&token=' + old_token)
check('legacy FH7T verify token', st == 200 and d.get('ok') and d.get('expire_at') == 1800243445, d)
st, d = call('/activate?key=oneupg0v&device=00994b139c4e5c32')
check('legacy oneupg0v activate same token', st == 200 and d.get('ok') and d.get('expire_at') == 1800244758 and d.get('token') == hmac.new(SECRET, ('oneupg0v|00994b139c4e5c32|%d' % 1800244758).encode(), hashlib.sha256).hexdigest(), d)
st, d = call('/admin/stats?token=' + LEGACY_TOKEN)
check('legacy admin token stats', st == 200 and d.get('ok') and d['stats']['total'] >= 2, str(d)[:200])
st, d = call('/admin/plans?token=' + LEGACY_TOKEN)
check('legacy admin plans', st == 200 and len(d.get('plans', [])) >= 4, str(d)[:200])

print('== 3. overview & apps & plans ==')
st, d = call('/api/v1/overview', token=TOKEN)
check('overview', st == 200 and d['stats']['total'] >= 2 and len(d['trends']) == 14 and d['system']['key_id'], str(d)[:200])
st, d = call('/api/v1/apps/save', {'app_id': 'testapp', 'name': '测试应用', 'platform': 'Android', 'version': '1.0.0', 'min_version': '1.0.0'}, token=TOKEN)
check('create app', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/apps', token=TOKEN)
apps = {a['app_id']: a for a in d['items']}
check('app listed', 'testapp' in apps and apps['testapp']['name'] == '测试应用', d)
st, d = call('/api/v1/plans/save', {'app_id': 'testapp', 'name': '测试周卡', 'days': 7, 'price': 9.9, 'remark': 'e2e'}, token=TOKEN)
check('create plan', st == 200 and d.get('id'), d)
PLAN_ID = d['id']

print('== 4. generate / list / import / export ==')
st, d = call('/api/v1/cards/generate', {'app_id': 'testapp', 'plan_id': PLAN_ID, 'count': 3, 'note': 'e2e生成'}, token=TOKEN)
check('generate 3 cards', st == 200 and d['count'] == 3 and len(d['keys']) == 3 and d['batch']['batch_no'], d)
gen_keys = [k['key'] for k in d['keys']]
BATCH_NO = d['batch']['batch_no']
st, d = call('/api/v1/cards?batch_no=' + urllib.parse.quote(BATCH_NO), token=TOKEN)
check('list batch cards', st == 200 and d['total'] == 3 and all(x['status'] == 'unused' for x in d['items']), str(d)[:150])
st, d = call('/api/v1/cards/import', {'app_id': 'testapp', 'plan_id': PLAN_ID, 'note': 'e2e导入', 'keys_text': 'TEST-AAAA-BBBB-CCCC\nTEST-AAAA-BBBB-CCCC\nbad\nZZZZ1111ZZZZ'}, token=TOKEN)
check('import cards', st == 200 and d['added'] == 2 and d['skipped'] == 1 and d['invalid'] == ['bad'], d)
IMPORT_BATCH = d['batch_no']
st, raw = call('/api/v1/cards/export?batch_no=' + urllib.parse.quote(BATCH_NO), token=TOKEN)
check('export csv', st == 200 and '卡密' in raw and gen_keys[0] in raw, str(raw)[:120])

print('== 5. activate / verify / heartbeat / lease ==')
K1, K2, K3 = gen_keys
DEV = 'e2e-device-001'
st, d = call('/activate?key=' + K1 + '&device=' + DEV)
check('activate new card (legacy)', st == 200 and d.get('ok') and d.get('plan_name') == '测试周卡', d)
T1 = d['token']
EXP1 = d['expire_at']
check('7 day expiry', abs(EXP1 - (int(time.time()) + 7 * 86400)) < 120, EXP1)
st, d = call('/verify?key=' + K1 + '&device=' + DEV + '&token=' + T1)
check('legacy verify', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/client/verify', {'app_id': 'testapp', 'key': K1, 'device': DEV, 'token': T1})
check('v2 verify', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/client/heartbeat', {'app_id': 'testapp', 'key': K1, 'device': DEV, 'token': T1, 'version': '1.0.0', 'model': 'Pixel 8', 'os': 'Android 14', 'device_name': '测试设备'})
check('heartbeat', st == 200 and d.get('ok') and d['config']['version'] == '1.0.0', d)
st, d = call('/api/v1/client/lease', {'app_id': 'testapp', 'key': K1, 'device': DEV, 'token': T1})
check('lease issued', st == 200 and d.get('ok') and d.get('payload') and d.get('signature') and d.get('public_key'), d)
open('/tmp/e2e_lease.json', 'w').write(json.dumps(d))
st, d = call('/api/v1/client/public-key')
check('public key endpoint', st == 200 and d.get('algorithm') == 'Ed25519' and d.get('key_id'), d)
st, d = call('/activate?key=' + K1 + '&device=other-device')
check('bound to other device', st == 200 and d.get('ok') is False and d.get('code') == 'bound', d)

print('== 6. card actions ==')
st, d = call('/api/v1/cards/action', {'action': 'revoke', 'key': K1}, token=TOKEN)
check('revoke', st == 200 and d.get('ok'), d)
st, d = call('/verify?key=' + K1 + '&device=' + DEV + '&token=' + T1)
check('verify after revoke', d.get('ok') is False and d.get('code') == 'revoked', d)
st, d = call('/api/v1/cards/action', {'action': 'enable', 'key': K1}, token=TOKEN)
check('enable', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/cards/action', {'action': 'renew', 'key': K1, 'days': 3}, token=TOKEN)
check('renew +3d', st == 200 and d['expire_at'] == EXP1 + 3 * 86400, d)
NEW_EXP = d['expire_at']
st, d = call('/activate?key=' + K1 + '&device=' + DEV)
check('reactivate after renew returns new token', d.get('ok') and d.get('expire_at') == NEW_EXP, d)
T1 = d['token']
st, d = call('/api/v1/cards/action', {'action': 'reset', 'key': K1}, token=TOKEN)
check('reset device', st == 200 and d.get('ok'), d)
st, d = call('/verify?key=' + K1 + '&device=' + DEV + '&token=' + T1)
check('verify after reset fails', d.get('ok') is False and d.get('code') == 'bound', d)
st, d = call('/activate?key=' + K1 + '&device=' + DEV)
check('reactivate after reset', d.get('ok') and d.get('expire_at') == NEW_EXP, d)
T1 = d['token']

print('== 7. legacy admin gen/list/delete ==')
st, d = call('/admin/gen?token=' + LEGACY_TOKEN + '&count=1&plan_id=1&note=e2e-cli')
check('legacy gen', st == 200 and d.get('ok') and d['count'] == 1, d)
cli_key = d['keys'][0]['key']
st, d = call('/admin/list?token=' + LEGACY_TOKEN + '&q=' + urllib.parse.quote(cli_key))
check('legacy list', st == 200 and d.get('ok') and any(x['key'] == cli_key for x in d['keys']), str(d)[:200])
st, d = call('/admin/delete?token=' + LEGACY_TOKEN + '&key=' + cli_key)
check('legacy delete', st == 200 and d.get('ok'), d)

print('== 8. api keys ==')
st, d = call('/api/v1/apikeys/create', {'name': 'e2e-key', 'role': 'operator'}, token=TOKEN)
check('apikey create', st == 200 and d.get('key', '').startswith('qk_'), d)
API_KEY = d['key']
KEY_ID = d['id']
st, d = call('/api/v1/overview', headers={'X-API-Key': API_KEY})
check('apikey access', st == 200 and d.get('ok'), str(d)[:120])
st, d = call('/api/v1/plans/save', {'name': 'x', 'days': 1}, token=None, headers={'X-API-Key': API_KEY})
check('apikey operator cannot edit plans', st == 403, d)
st, d = call('/api/v1/apikeys/revoke', {'id': KEY_ID}, token=TOKEN)
check('apikey revoke', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/overview', headers={'X-API-Key': API_KEY})
check('revoked apikey rejected', st == 401, d)

print('== 9. announcements ==')
st, d = call('/api/v1/announcements/save', {'app_id': 'testapp', 'title': '系统升级通知', 'content': '今晚 23:00 升级', 'level': 'important', 'pinned': True, 'published': True}, token=TOKEN)
check('announcement save', st == 200 and d.get('id'), d)
ANN_ID = d['id']
st, d = call('/api/v1/client/announcements?app_id=testapp')
check('public announcements', st == 200 and any(x['title'] == '系统升级通知' for x in d['items']), d)
st, d = call('/api/v1/client/heartbeat', {'app_id': 'testapp', 'key': K1, 'device': DEV, 'token': T1})
check('heartbeat carries announcement', any(x['id'] == ANN_ID for x in d.get('announcements', [])), str(d)[:200])
st, d = call('/api/v1/announcements/delete', {'id': ANN_ID}, token=TOKEN)
check('announcement delete', st == 200 and d.get('ok'), d)

print('== 10. remote commands ==')
st, d = call('/api/v1/commands/create', {'app_id': 'testapp', 'device': DEV, 'action': 'update_notice', 'payload': {'text': 'hello device'}}, token=TOKEN)
check('command create', st == 200 and d.get('id'), d)
CMD_ID = d['id']
st, d = call('/api/v1/client/control/poll', {'app_id': 'testapp', 'key': K1, 'device': DEV, 'token': T1})
cmds = [c for c in d.get('commands', []) if c['id'] == CMD_ID]
check('command poll', st == 200 and cmds and cmds[0]['payload']['text'] == 'hello device', d)
st, d = call('/api/v1/client/control/ack', {'app_id': 'testapp', 'key': K1, 'device': DEV, 'token': T1, 'id': CMD_ID, 'status': 'ok', 'result': 'shown'})
check('command ack', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/commands?app_id=testapp', token=TOKEN)
row = [c for c in d['items'] if c['id'] == CMD_ID]
check('command acked state', row and row[0]['status'] == 'acked' and row[0]['acks'] == 1, str(row)[:200])

print('== 11. devices ==')
st, d = call('/api/v1/devices?app_id=testapp&q=' + DEV, token=TOKEN)
check('device listed', st == 200 and d['total'] >= 1 and any(x['device'] == DEV and x['card_key'] == K1 for x in d['items']), str(d)[:200])
st, d = call('/api/v1/devices/action', {'action': 'block', 'app_id': 'testapp', 'device': DEV, 'reason': 'e2e'}, token=TOKEN)
check('device block', st == 200 and d.get('ok'), d)
st, d = call('/activate?key=' + K1 + '&device=' + DEV)
check('blocked device rejected', d.get('ok') is False and d.get('code') == 'blocked', d)
st, d = call('/api/v1/devices/action', {'action': 'unblock', 'app_id': 'testapp', 'device': DEV}, token=TOKEN)
check('device unblock', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/devices/action', {'action': 'unbind', 'app_id': 'testapp', 'device': DEV}, token=TOKEN)
check('device unbind', st == 200 and d['affected'] >= 1, d)
st, d = call('/activate?key=' + K1 + '&device=' + DEV)
check('reactivate after device unbind', d.get('ok'), d)
T1 = d['token']

print('== 12. users & rbac ==')
st, d = call('/api/v1/users/save', {'username': 'viewer1', 'password': 'viewer123', 'role': 'viewer'}, token=TOKEN)
check('create viewer', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/users', token=TOKEN)
VIEWER = [u for u in d['items'] if u['username'] == 'viewer1'][0]
st, d = call('/api/v1/auth/login', {'username': 'viewer1', 'password': 'viewer123'})
check('viewer login', st == 200 and d.get('ok'), d)
VTOKEN = d['token']
st, d = call('/api/v1/overview', token=VTOKEN)
check('viewer read overview', st == 200 and d.get('ok'), str(d)[:120])
st, d = call('/api/v1/cards/generate', {'count': 1, 'days': 1}, token=VTOKEN)
check('viewer cannot generate', st == 403, d)
st, d = call('/api/v1/users/delete', {'id': VIEWER['id']}, token=TOKEN)
check('delete viewer', st == 200 and d.get('ok'), d)

print('== 13. settings ==')
st, d = call('/api/v1/settings', token=TOKEN)
check('settings get', st == 200 and len(d['payment_channels']) == 4 and all(not c['enabled'] for c in d['payment_channels']), str(d)[:200])
check('payment configs blank', all(all(v == '' for v in c['config'].values()) for c in d['payment_channels']), d['payment_channels'])
st, d = call('/api/v1/settings/save', {'values': {'lease_ttl_hours': 48, 'site_name': '智启授权中心'}}, token=TOKEN)
check('settings save', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/settings', token=TOKEN)
check('lease ttl updated', d['values']['lease_ttl_hours'] == 48, d['values'])
st, d = call('/api/v1/settings/save', {'values': {'lease_ttl_hours': 72}}, token=TOKEN)
check('lease ttl restored', st == 200, d)

print('== 14. 2FA ==')
st, d = call('/api/v1/auth/2fa/setup', {}, token=TOKEN)
check('2fa setup', st == 200 and d.get('secret') and d.get('qr', '').startswith('data:image/png;base64,'), str(d)[:150])
SEC2 = d['secret']
st, d = call('/api/v1/auth/2fa/enable', {'code': totp(SEC2)}, token=TOKEN)
check('2fa enable', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/auth/login', {'username': ADMIN_USER, 'password': ADMIN_PASS})
check('login requires totp', st == 401 and d.get('code') == 'totp_required', d)
st, d = call('/api/v1/auth/login', {'username': ADMIN_USER, 'password': ADMIN_PASS, 'totp_code': '000000'})
check('bad totp rejected', st == 401 and d.get('code') == 'totp_invalid', d)
st, d = call('/api/v1/auth/login', {'username': ADMIN_USER, 'password': ADMIN_PASS, 'totp_code': totp(SEC2)})
check('login with totp', st == 200 and d.get('ok'), d)
TOKEN = d['token']
st, d = call('/api/v1/auth/2fa/disable', {'password': ADMIN_PASS}, token=TOKEN)
check('2fa disable', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/auth/login', {'username': ADMIN_USER, 'password': ADMIN_PASS})
check('login without totp again', st == 200 and d.get('ok'), d)
TOKEN = d['token']

print('== 15. webhook delivery ==')
received = []


class HookHandler(BaseHTTPRequestHandler):
    def do_POST(self):
        n = int(self.headers.get('Content-Length', '0'))
        body = self.rfile.read(n)
        received.append({'body': body, 'sig': self.headers.get('X-Qizhi-Signature'), 'event': self.headers.get('X-Qizhi-Event')})
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b'ok')

    def log_message(self, *a):
        pass


srv = HTTPServer(('127.0.0.1', 18999), HookHandler)
threading.Thread(target=srv.serve_forever, daemon=True).start()
st, d = call('/api/v1/webhooks/save', {'name': 'e2e-hook', 'url': 'http://127.0.0.1:18999/hook', 'events': ['card.activated'], 'secret': 'whsec_e2e', 'enabled': True}, token=TOKEN)
check('webhook save', st == 200 and d.get('id'), d)
WH_ID = d['id']
# trigger card.activated by activating K2 on a new device
st, d = call('/api/v1/cards/action', {'action': 'reset', 'key': K2}, token=TOKEN)
st, d = call('/activate?key=' + K2 + '&device=e2e-device-002')
check('activate K2 triggers event', d.get('ok'), d)
for _ in range(20):
    if received:
        break
    time.sleep(0.4)
check('webhook delivered', len(received) == 1 and received[0]['event'] == 'card.activated', received)
expect_sig = 'sha256=' + hmac.new(b'whsec_e2e', received[0]['body'], hashlib.sha256).hexdigest()
check('webhook signature valid', received[0]['sig'] == expect_sig, received[0]['sig'])
body = json.loads(received[0]['body'])
check('webhook payload', body['event'] == 'card.activated' and body['data']['key'] == K2, body)
st, d = call('/api/v1/webhooks/deliveries?webhook_id=%d' % WH_ID, token=TOKEN)
check('webhook delivery recorded', st == 200 and d['items'] and d['items'][0]['status'] == 'delivered', str(d)[:200])
st, d = call('/api/v1/webhooks/test', {'id': WH_ID}, token=TOKEN)
check('webhook test queue', st == 200 and d.get('ok'), d)
time.sleep(2.5)
st, d = call('/api/v1/webhooks/delete', {'id': WH_ID}, token=TOKEN)
check('webhook delete', st == 200 and d.get('ok'), d)
srv.shutdown()

print('== 16. batch / bulk actions & cleanup ==')
st, d = call('/api/v1/cards/action', {'action': 'revoke', 'keys': [K2, K3]}, token=TOKEN)
check('bulk revoke', st == 200 and d['affected'] == 2, d)
st, d = call('/api/v1/cards/action', {'action': 'delete', 'keys': [K1, K2, K3]}, token=TOKEN)
check('bulk delete generated', st == 200 and d['affected'] == 3, d)
st, d = call('/api/v1/cards?batch_no=' + urllib.parse.quote(IMPORT_BATCH), token=TOKEN)
check('imported cards present', d['total'] == 2, str(d)[:150])
st, d = call('/api/v1/cards/action', {'action': 'delete', 'keys': [x['key'] for x in d['items']]}, token=TOKEN)
check('delete imported', st == 200 and d['affected'] == 2, d)
st, d = call('/api/v1/plans/delete', {'id': PLAN_ID}, token=TOKEN)
check('delete test plan', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/apps/delete', {'id': apps['testapp']['id']}, token=TOKEN)
check('delete test app', st == 200 and d.get('ok'), d)
st, d = call('/api/v1/logs?q=e2e&page_size=5', token=TOKEN)
check('logs query works', st == 200 and 'items' in d, str(d)[:120])

print('== 17. rate limit (activate) ==')
codes = []
for i in range(40):
    st, d = call('/activate?key=invalid' + str(i) + '&device=rl-test')
    codes.append(st)
check('activate rate limited', 429 in codes, codes[-5:])

print('\nALL PASSED: %d checks' % PASSED)
