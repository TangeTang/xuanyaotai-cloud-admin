<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import { get, post } from '../api'
import { hasPerm } from '../store'
import { toast, confirmDialog } from '../ui'
import { fmtTS } from '../utils'

const canConfig = computed(() => hasPerm('config'))
const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const apps = ref([])
const appMap = computed(() => Object.fromEntries(apps.value.map((a) => [a.app_id, a.name])))
const alerts = ref([])
const stats = reactive({ open: 0, today: 0, auto_blocks: 0 })
const filters = reactive({ app_id: '', status: '' })
const hasUrl = ref(false)
const hasToken = ref(false)
const urlMasked = ref('')
const tokenMasked = ref('')
const hasScKey = ref(false)
const scKeyMasked = ref('')
const hasPpToken = ref(false)
const ppTokenMasked = ref('')
const hasWxToken = ref(false)
const wxTokenMasked = ref('')

const form = reactive({
  enabled: true,
  fail_threshold: 10, fail_window_min: 10,
  switch_threshold: 4, switch_window_min: 10,
  ip_threshold: 15, ip_window_min: 5,
  auto_block_min: 30,
  alert_channel: 'none',
  alert_url: '', clear_alert_url: false,
  alert_tg_token: '', clear_alert_tg_token: false,
  alert_tg_chat: '',
  alert_sc_key: '', clear_alert_sc_key: false,
  alert_pp_token: '', clear_alert_pp_token: false,
  alert_pp_topic: '',
  alert_wx_token: '', clear_alert_wx_token: false,
  alert_wx_uids: ''
})

const CHANNELS = [
  { value: 'none', label: '不推送（仅在后台记录）' },
  { value: 'wecom', label: '企业微信群机器人' },
  { value: 'serverchan', label: '微信 · Server酱（个人微信）' },
  { value: 'pushplus', label: '微信 · PushPlus 推送加（个人微信）' },
  { value: 'wxpusher', label: '微信 · WxPusher（个人微信）' },
  { value: 'dingtalk', label: '钉钉群机器人' },
  { value: 'feishu', label: '飞书群机器人' },
  { value: 'telegram', label: 'Telegram Bot' },
  { value: 'generic', label: '通用 Webhook（JSON）' }
]
const KIND_LABELS = {
  device_fail_burst: '设备高频失败',
  card_device_burst: '卡密多设备尝试',
  ip_burst: 'IP 高频尝试',
  admin_login_burst: '后台登录爆破'
}
const LEVEL_LABELS = { warning: '警告', danger: '严重', info: '提示' }

async function loadApps() {
  try {
    const d = await get('/apps')
    apps.value = d.items || []
  } catch (e) {}
}

async function load() {
  loading.value = true
  try {
    const d = await get('/risk', { app_id: filters.app_id, status: filters.status, limit: 150 })
    alerts.value = d.alerts || []
    Object.assign(stats, d.stats || {})
    const s = d.settings || {}
    Object.assign(form, {
      enabled: !!s.enabled,
      fail_threshold: s.fail_threshold ?? 10,
      fail_window_min: s.fail_window_min ?? 10,
      switch_threshold: s.switch_threshold ?? 4,
      switch_window_min: s.switch_window_min ?? 10,
      ip_threshold: s.ip_threshold ?? 15,
      ip_window_min: s.ip_window_min ?? 5,
      auto_block_min: s.auto_block_min ?? 30,
      alert_channel: s.alert_channel || 'none',
      alert_url: '',
      clear_alert_url: false,
      alert_tg_token: '',
      clear_alert_tg_token: false,
      alert_tg_chat: s.alert_tg_chat || '',
      alert_sc_key: '',
      clear_alert_sc_key: false,
      alert_pp_token: '',
      clear_alert_pp_token: false,
      alert_pp_topic: s.alert_pp_topic || '',
      alert_wx_token: '',
      clear_alert_wx_token: false,
      alert_wx_uids: s.alert_wx_uids || ''
    })
    hasUrl.value = !!s.has_alert_url
    hasToken.value = !!s.has_alert_tg_token
    urlMasked.value = s.alert_url_masked || ''
    tokenMasked.value = s.alert_tg_token_masked || ''
    hasScKey.value = !!s.has_alert_sc_key
    scKeyMasked.value = s.alert_sc_key_masked || ''
    hasPpToken.value = !!s.has_alert_pp_token
    ppTokenMasked.value = s.alert_pp_token_masked || ''
    hasWxToken.value = !!s.has_alert_wx_token
    wxTokenMasked.value = s.alert_wx_token_masked || ''
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}

async function save() {
  if (!canConfig.value) return
  saving.value = true
  try {
    await post('/risk/settings/save', {
      enabled: form.enabled,
      fail_threshold: Number(form.fail_threshold) || 1,
      fail_window_min: Number(form.fail_window_min) || 1,
      switch_threshold: Number(form.switch_threshold) || 1,
      switch_window_min: Number(form.switch_window_min) || 1,
      ip_threshold: Number(form.ip_threshold) || 1,
      ip_window_min: Number(form.ip_window_min) || 1,
      auto_block_min: Number(form.auto_block_min) || 0,
      alert_channel: form.alert_channel,
      alert_url: form.alert_url.trim(),
      clear_alert_url: form.clear_alert_url,
      alert_tg_token: form.alert_tg_token.trim(),
      clear_alert_tg_token: form.clear_alert_tg_token,
      alert_tg_chat: form.alert_tg_chat.trim(),
      alert_sc_key: form.alert_sc_key.trim(),
      clear_alert_sc_key: form.clear_alert_sc_key,
      alert_pp_token: form.alert_pp_token.trim(),
      clear_alert_pp_token: form.clear_alert_pp_token,
      alert_pp_topic: form.alert_pp_topic.trim(),
      alert_wx_token: form.alert_wx_token.trim(),
      clear_alert_wx_token: form.clear_alert_wx_token,
      alert_wx_uids: form.alert_wx_uids.trim()
    })
    toast('风控配置已保存')
    await load()
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    saving.value = false
  }
}

async function testChannel() {
  if (!canConfig.value) return
  testing.value = true
  try {
    const d = await post('/risk/test', {})
    toast(d.message || '测试消息已发送')
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    testing.value = false
  }
}

async function alertAction(a, action) {
  try {
    if (action === 'handle' && !a) {
      const ok = await confirmDialog({ title: '全部处理', message: '确定将当前所有待处理告警标记为已处理吗？', okText: '全部处理' })
      if (!ok) return
      await post('/risk/alerts/action', { action: 'handle', all: true })
      toast('已全部标记为已处理')
    } else if (action === 'delete') {
      const ok = await confirmDialog({ title: '删除告警', message: '确定删除这条告警记录吗？', okText: '删除', danger: true })
      if (!ok) return
      await post('/risk/alerts/action', { action: 'delete', id: a.id })
      toast('告警已删除')
    } else {
      await post('/risk/alerts/action', { action, id: a.id })
      toast(action === 'handle' ? '已标记为已处理' : '已重新打开')
    }
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}

function channelHint() {
  const m = {
    wecom: '企业微信群机器人 Webhook 地址（qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...）',
    dingtalk: '钉钉自定义机器人 Webhook 地址（oapi.dingtalk.com/robot/send?access_token=...）',
    feishu: '飞书自定义机器人 Webhook 地址（open.feishu.cn/open-apis/bot/v2/hook/...）',
    generic: '通用 Webhook 地址，POST JSON：{ event: "risk.alert", data: {...} }',
    serverchan: 'Server酱 SendKey，在 sct.ftqq.com 微信扫码登录获取，消息推送到个人微信「方糖」服务号',
    pushplus: 'PushPlus Token，在 pushplus.plus 微信扫码登录获取，消息推送到个人微信「推送加」服务号',
    wxpusher: 'WxPusher appToken 与接收者 UID，在 wxpusher.zjiecode.com 创建应用并关注公众号获取'
  }
  return m[form.alert_channel] || ''
}

onMounted(async () => {
  await loadApps()
  await load()
})
</script>

<template>
  <div>
    <div class="row between" style="margin-bottom:16px;gap:12px;flex-wrap:wrap">
      <div class="small dim">自动识别异常设备 / 卡密 / IP，触发告警并可按规则自动临时封禁设备；告警记录保存在后台并可推送到群机器人。</div>
      <div class="row">
        <button class="btn btn-ghost btn-sm" @click="load"><Icon name="refresh" :size="14" /> 刷新</button>
      </div>
    </div>

    <div class="stat-grid" style="display:grid;grid-template-columns:repeat(4,1fr);gap:14px;margin-bottom:16px">
      <div class="card" style="padding:16px 18px">
        <div class="small dim">待处理告警</div>
        <div style="font-size:26px;font-weight:800;margin-top:4px;color:#dc2626">{{ stats.open }}</div>
      </div>
      <div class="card" style="padding:16px 18px">
        <div class="small dim">今日新增告警</div>
        <div style="font-size:26px;font-weight:800;margin-top:4px">{{ stats.today }}</div>
      </div>
      <div class="card" style="padding:16px 18px">
        <div class="small dim">自动封禁中的设备</div>
        <div style="font-size:26px;font-weight:800;margin-top:4px;color:#b45309">{{ stats.auto_blocks }}</div>
      </div>
      <div class="card" style="padding:16px 18px">
        <div class="small dim">自动风控状态</div>
        <div style="margin-top:8px">
          <span class="badge" :class="form.enabled ? 'ok' : 'muted'">{{ form.enabled ? '已开启' : '已关闭' }}</span>
          <span class="small dim" style="margin-left:6px">通道：{{ CHANNELS.find((c) => c.value === form.alert_channel)?.label || form.alert_channel }}</span>
        </div>
      </div>
    </div>

    <div style="display:grid;grid-template-columns:minmax(0,1.55fr) minmax(320px,1fr);gap:16px;align-items:start">
      <!-- alert list -->
      <div class="card" style="padding:14px 16px">
        <div class="row between" style="gap:10px;margin-bottom:12px;flex-wrap:wrap">
          <div class="row" style="gap:8px">
            <select class="select" style="width:auto;min-width:130px" v-model="filters.app_id" @change="load">
              <option value="">全部应用</option>
              <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
            </select>
            <select class="select" style="width:auto;min-width:110px" v-model="filters.status" @change="load">
              <option value="">全部状态</option>
              <option value="open">待处理</option>
              <option value="handled">已处理</option>
            </select>
          </div>
          <button v-if="canConfig && stats.open > 0" class="btn btn-ghost btn-sm" @click="alertAction(null, 'handle')"><Icon name="check" :size="14" /> 全部标记已处理</button>
        </div>
        <div class="table-wrap">
          <table class="tbl">
            <thead>
              <tr><th>时间</th><th>告警</th><th class="hide-sm">对象</th><th>状态</th><th style="text-align:right">操作</th></tr>
            </thead>
            <tbody>
              <tr v-if="loading"><td colspan="5"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
              <template v-else>
                <tr v-for="a in alerts" :key="a.id">
                  <td class="small muted nowrap">{{ fmtTS(a.created_at) }}</td>
                  <td style="max-width:340px">
                    <div class="row" style="gap:6px;flex-wrap:wrap">
                      <span class="badge" :class="a.status === 'open' ? 'bad' : 'muted'">{{ a.status === 'open' ? '待处理' : '已处理' }}</span>
                      <span class="badge plain purple">{{ KIND_LABELS[a.kind] || a.kind }}</span>
                      <span class="badge plain info">{{ appMap[a.app_id] || a.app_id }}</span>
                    </div>
                    <div class="strong" style="margin-top:4px;font-size:13px">{{ a.title }}</div>
                    <div class="small muted" style="margin-top:2px;white-space:pre-wrap">{{ a.detail }}</div>
                  </td>
                  <td class="small hide-sm" style="max-width:190px">
                    <div v-if="a.device" class="mono" style="word-break:break-all">{{ a.device }}</div>
                    <div v-if="a.card_key" class="mono dim" style="word-break:break-all">{{ a.card_key }}</div>
                    <div v-if="a.ip" class="dim">IP {{ a.ip }}</div>
                  </td>
                  <td class="small">
                    <span v-if="a.status === 'handled'" class="dim">已处理<span v-if="a.handled_by"><br />{{ a.handled_by }}</span></span>
                    <span v-else class="badge bad plain">待处理</span>
                  </td>
                  <td>
                    <div class="actions" style="justify-content:flex-end">
                      <button v-if="canConfig && a.status === 'open'" class="btn btn-ghost btn-xs" @click="alertAction(a, 'handle')">处理</button>
                      <button v-if="canConfig && a.status === 'handled'" class="btn btn-ghost btn-xs" @click="alertAction(a, 'reopen')">重开</button>
                      <button v-if="canConfig" class="btn btn-danger btn-xs" @click="alertAction(a, 'delete')"><Icon name="trash" :size="12" /></button>
                    </div>
                  </td>
                </tr>
                <tr v-if="!alerts.length"><td colspan="5"><div class="empty"><Icon name="shield" :size="30" /><div>暂无告警记录，系统运行平稳</div></div></td></tr>
              </template>
            </tbody>
          </table>
        </div>
      </div>

      <!-- settings -->
      <div class="card" style="padding:16px 18px">
        <div class="card-head" style="margin-bottom:12px"><div class="card-title" style="font-size:14px"><span class="bar-accent"></span>自动风控规则</div></div>
        <div class="field" style="margin-bottom:14px">
          <label class="row" style="justify-content:space-between">
            <span>启用自动风控与告警</span>
            <span class="switch"><input type="checkbox" v-model="form.enabled" :disabled="!canConfig" /><i></i></span>
          </label>
          <span class="form-hint">关闭后不再触发告警与自动封禁，已有记录保留</span>
        </div>

        <div class="form-grid">
          <div class="field">
            <label>设备失败阈值（次）</label>
            <input class="input" type="number" min="1" v-model.number="form.fail_threshold" :disabled="!canConfig" />
          </div>
          <div class="field">
            <label>失败统计窗口（分钟）</label>
            <input class="input" type="number" min="1" v-model.number="form.fail_window_min" :disabled="!canConfig" />
          </div>
          <div class="field">
            <label>单卡多设备阈值（台）</label>
            <input class="input" type="number" min="1" v-model.number="form.switch_threshold" :disabled="!canConfig" />
          </div>
          <div class="field">
            <label>多设备统计窗口（分钟）</label>
            <input class="input" type="number" min="1" v-model.number="form.switch_window_min" :disabled="!canConfig" />
          </div>
          <div class="field">
            <label>IP 多卡密阈值（张）</label>
            <input class="input" type="number" min="1" v-model.number="form.ip_threshold" :disabled="!canConfig" />
          </div>
          <div class="field">
            <label>IP 统计窗口（分钟）</label>
            <input class="input" type="number" min="1" v-model.number="form.ip_window_min" :disabled="!canConfig" />
          </div>
          <div class="field full">
            <label>触发后自动封禁设备（分钟，0 = 仅告警）</label>
            <input class="input" type="number" min="0" v-model.number="form.auto_block_min" :disabled="!canConfig" />
            <span class="form-hint">仅针对「设备高频失败」自动临时封禁，到期自动解封；手动封禁不受影响</span>
          </div>
        </div>

        <div class="divider" style="margin:14px 0"></div>
        <div class="card-head" style="margin-bottom:12px"><div class="card-title" style="font-size:14px"><span class="bar-accent"></span>告警通知通道</div></div>
        <div class="field" style="margin-bottom:12px">
          <label>推送通道</label>
          <select class="select" v-model="form.alert_channel" :disabled="!canConfig">
            <option v-for="c in CHANNELS" :key="c.value" :value="c.value">{{ c.label }}</option>
          </select>
        </div>
        <template v-if="['wecom', 'dingtalk', 'feishu', 'generic'].includes(form.alert_channel)">
          <div class="field" style="margin-bottom:8px">
            <label>Webhook 地址</label>
            <input class="input" v-model="form.alert_url" :disabled="!canConfig" :placeholder="hasUrl ? '已配置（留空保持不变）：' + urlMasked : (channelHint() || 'https://...')" />
            <label v-if="hasUrl" class="row" style="gap:6px;margin-top:6px;font-size:12px;color:var(--muted)">
              <input type="checkbox" v-model="form.clear_alert_url" :disabled="!canConfig" /> 清除已保存的地址
            </label>
            <span class="form-hint">{{ channelHint() }}</span>
          </div>
        </template>
        <template v-if="form.alert_channel === 'telegram'">
          <div class="field" style="margin-bottom:8px">
            <label>Bot Token</label>
            <input class="input" v-model="form.alert_tg_token" :disabled="!canConfig" :placeholder="hasToken ? '已配置（留空保持不变）：' + tokenMasked : '123456:ABC-DEF...'" />
            <label v-if="hasToken" class="row" style="gap:6px;margin-top:6px;font-size:12px;color:var(--muted)">
              <input type="checkbox" v-model="form.clear_alert_tg_token" :disabled="!canConfig" /> 清除已保存的 Token
            </label>
          </div>
          <div class="field" style="margin-bottom:8px">
            <label>Chat ID</label>
            <input class="input mono" v-model="form.alert_tg_chat" :disabled="!canConfig" placeholder="例如：-1001234567890 或 @channel" />
          </div>
        </template>
        <template v-if="form.alert_channel === 'serverchan'">
          <div class="field" style="margin-bottom:8px">
            <label>Server酱 SendKey</label>
            <input class="input mono" v-model="form.alert_sc_key" :disabled="!canConfig" :placeholder="hasScKey ? '已配置（留空保持不变）：' + scKeyMasked : 'SCT123456T...'" />
            <label v-if="hasScKey" class="row" style="gap:6px;margin-top:6px;font-size:12px;color:var(--muted)">
              <input type="checkbox" v-model="form.clear_alert_sc_key" :disabled="!canConfig" /> 清除已保存的 SendKey
            </label>
            <span class="form-hint">{{ channelHint() }}</span>
          </div>
        </template>
        <template v-if="form.alert_channel === 'pushplus'">
          <div class="field" style="margin-bottom:8px">
            <label>PushPlus Token</label>
            <input class="input mono" v-model="form.alert_pp_token" :disabled="!canConfig" :placeholder="hasPpToken ? '已配置（留空保持不变）：' + ppTokenMasked : '32 位 token'" />
            <label v-if="hasPpToken" class="row" style="gap:6px;margin-top:6px;font-size:12px;color:var(--muted)">
              <input type="checkbox" v-model="form.clear_alert_pp_token" :disabled="!canConfig" /> 清除已保存的 Token
            </label>
            <span class="form-hint">{{ channelHint() }}</span>
          </div>
          <div class="field" style="margin-bottom:8px">
            <label>群组编码 Topic（可选）</label>
            <input class="input mono" v-model="form.alert_pp_topic" :disabled="!canConfig" placeholder="留空为个人推送；填写后一对多推送到群组" />
          </div>
        </template>
        <template v-if="form.alert_channel === 'wxpusher'">
          <div class="field" style="margin-bottom:8px">
            <label>WxPusher appToken</label>
            <input class="input mono" v-model="form.alert_wx_token" :disabled="!canConfig" :placeholder="hasWxToken ? '已配置（留空保持不变）：' + wxTokenMasked : 'AT_xxxxxxxx...'" />
            <label v-if="hasWxToken" class="row" style="gap:6px;margin-top:6px;font-size:12px;color:var(--muted)">
              <input type="checkbox" v-model="form.clear_alert_wx_token" :disabled="!canConfig" /> 清除已保存的 appToken
            </label>
          </div>
          <div class="field" style="margin-bottom:8px">
            <label>接收者 UID（可多个，逗号或换行分隔）</label>
            <textarea class="input mono" v-model="form.alert_wx_uids" :disabled="!canConfig" rows="2" placeholder="UID_xxxxxxxx, UID_yyyyyyyy"></textarea>
            <span class="form-hint">{{ channelHint() }}</span>
          </div>
        </template>
        <div class="row" style="margin-top:14px;gap:8px;flex-wrap:wrap">
          <button v-if="canConfig" class="btn" :disabled="saving" @click="save">{{ saving ? '保存中…' : '保存风控配置' }}</button>
          <button v-if="canConfig" class="btn btn-ghost" :disabled="testing || form.alert_channel === 'none'" @click="testChannel">{{ testing ? '发送中…' : '发送测试消息' }}</button>
        </div>
        <div class="hint" style="margin-top:12px;font-size:12px;line-height:1.7">
          触发规则：同一设备在窗口内激活/校验失败达到阈值 → 告警（可选自动临时封禁）；同一卡密在窗口内尝试多台不同设备 → 告警；同一 IP 在窗口内尝试多张卡密 → 告警。相同对象在 2 个窗口内只提醒一次，避免刷屏。
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
@media (max-width: 1000px) {
  .stat-grid { grid-template-columns: repeat(2, 1fr) !important; }
  .row + div[style*="grid-template-columns"] { grid-template-columns: 1fr !important; }
}
</style>
