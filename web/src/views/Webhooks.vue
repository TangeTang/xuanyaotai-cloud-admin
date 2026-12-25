<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { get, post } from '../api'
import { hasPerm } from '../store'
import { toast, confirmDialog, copyText } from '../ui'
import { fmtTS, WEBHOOK_EVENTS } from '../utils'

const canWrite = computed(() => hasPerm('config'))
const items = ref([])
const deliveries = ref([])
const loading = ref(false)
const loadingDel = ref(false)

const modalOpen = ref(false)
const busy = ref(false)
const err = ref('')
const form = reactive({ id: 0, name: '', url: '', events: ['*'], secret: '', enabled: true })

const eventLabel = (v) => (WEBHOOK_EVENTS.find((e) => e.value === v) || {}).label || v

async function load() {
  loading.value = true
  try {
    const d = await get('/webhooks')
    items.value = d.items || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
async function loadDeliveries() {
  loadingDel.value = true
  try {
    const d = await get('/webhooks/deliveries', { limit: 40 })
    deliveries.value = d.items || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loadingDel.value = false
  }
}
function openCreate() {
  Object.assign(form, { id: 0, name: '', url: '', events: ['*'], secret: '', enabled: true })
  err.value = ''
  modalOpen.value = true
}
function openEdit(w) {
  Object.assign(form, { id: w.id, name: w.name, url: w.url, events: [...(w.events || [])], secret: '', enabled: w.enabled })
  err.value = ''
  modalOpen.value = true
}
function toggleEvent(val) {
  if (val === '*') {
    form.events = form.events.includes('*') ? [] : ['*']
    return
  }
  let list = form.events.filter((e) => e !== '*')
  if (list.includes(val)) list = list.filter((e) => e !== val)
  else list.push(val)
  form.events = list
}
async function save() {
  err.value = ''
  if (!/^https?:\/\//.test(form.url.trim())) {
    err.value = '回调地址必须以 http:// 或 https:// 开头'
    return
  }
  if (!form.events.length) {
    err.value = '请至少选择一个订阅事件'
    return
  }
  busy.value = true
  try {
    const d = await post('/webhooks/save', {
      id: form.id || 0,
      name: form.name.trim() || 'Webhook',
      url: form.url.trim(),
      events: form.events,
      secret: form.secret.trim(),
      enabled: form.enabled
    })
    toast(form.id ? 'Webhook 已更新' : 'Webhook 已创建')
    modalOpen.value = false
    load()
    if (!form.id && d.secret) toast('签名密钥：' + d.secret, 'info')
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}
async function toggleEnabled(w) {
  try {
    await post('/webhooks/save', { id: w.id, name: w.name, url: w.url, events: w.events, enabled: !w.enabled })
    toast(w.enabled ? '已停用' : '已启用')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}
async function testHook(w) {
  try {
    const d = await post('/webhooks/test', { id: w.id })
    toast(d.message || '测试推送已入队', 'info')
    setTimeout(loadDeliveries, 1200)
  } catch (e) {
    toast(e.message, 'error')
  }
}
async function remove(w) {
  const ok = await confirmDialog({ title: '删除 Webhook', message: `确定删除「${w.name}」吗？后续事件将不再推送。`, okText: '删除', danger: true })
  if (!ok) return
  try {
    await post('/webhooks/delete', { id: w.id })
    toast('Webhook 已删除')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}
const DEL_STATUS = {
  pending: { label: '投递中/重试', cls: 'info' },
  delivered: { label: '已送达', cls: 'ok' },
  failed: { label: '投递失败', cls: 'bad' }
}
onMounted(() => {
  load()
  loadDeliveries()
})
</script>

<template>
  <div>
    <div class="card" style="margin-bottom:16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>Webhook 订阅</div>
          <div class="card-sub">授权事件发生时以 HTTP POST 推送 JSON，请求头携带 <span class="code-tag">X-Qizhi-Event</span>、<span class="code-tag">X-Qizhi-Signature: sha256=HMAC_SHA256(secret, body)</span></div>
        </div>
        <button v-if="canWrite" class="btn btn-sm" @click="openCreate"><Icon name="plus" :size="15" /> 新增 Webhook</button>
      </div>
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr><th>名称</th><th>回调地址</th><th>订阅事件</th><th>状态</th><th class="hide-sm">签名密钥</th><th v-if="canWrite" style="text-align:right">操作</th></tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td colspan="6"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="w in items" :key="w.id">
                <td class="strong nowrap">{{ w.name }}</td>
                <td class="mono small" style="max-width:280px;word-break:break-all">{{ w.url }}</td>
                <td>
                  <div class="row" style="gap:4px">
                    <span v-for="e in w.events" :key="e" class="badge plain info">{{ eventLabel(e) }}</span>
                  </div>
                </td>
                <td>
                  <label class="row" style="gap:6px;cursor:pointer">
                    <span class="switch"><input type="checkbox" :checked="w.enabled" :disabled="!canWrite" @change="toggleEnabled(w)" /><i></i></span>
                    <span class="small" :class="w.enabled ? 'c-green' : 'dim'">{{ w.enabled ? '启用' : '停用' }}</span>
                  </label>
                </td>
                <td class="hide-sm mono small muted">{{ w.secret_masked }}</td>
                <td v-if="canWrite">
                  <div class="actions" style="justify-content:flex-end">
                    <button class="btn btn-ghost btn-xs" @click="testHook(w)">测试</button>
                    <button class="btn btn-ghost btn-xs" @click="openEdit(w)"><Icon name="edit" :size="12" /> 编辑</button>
                    <button class="btn btn-danger btn-xs" @click="remove(w)"><Icon name="trash" :size="12" /></button>
                  </div>
                </td>
              </tr>
              <tr v-if="!items.length"><td colspan="6"><div class="empty"><Icon name="link" :size="30" /><div>暂未配置 Webhook</div></div></td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>最近投递记录</div>
          <div class="card-sub">失败会自动重试 5 次（15s / 30s / 45s / 60s 间隔）</div>
        </div>
        <button class="btn btn-ghost btn-sm" @click="loadDeliveries"><Icon name="refresh" :size="14" /> 刷新记录</button>
      </div>
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr><th>ID</th><th>Webhook</th><th>事件</th><th>状态</th><th>尝试</th><th>响应码</th><th class="hide-sm">错误信息</th><th>时间</th></tr>
          </thead>
          <tbody>
            <tr v-if="loadingDel"><td colspan="8"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="d in deliveries" :key="d.id">
                <td class="mono muted">#{{ d.id }}</td>
                <td>{{ d.webhook_name || '#' + d.webhook_id }}</td>
                <td><span class="code-tag">{{ d.event }}</span></td>
                <td><span class="badge" :class="DEL_STATUS[d.status]?.cls || 'muted'">{{ DEL_STATUS[d.status]?.label || d.status }}</span></td>
                <td>{{ d.attempts }}</td>
                <td class="mono">{{ d.last_code || '-' }}</td>
                <td class="hide-sm small muted" style="max-width:260px;word-break:break-all">{{ d.last_error || '-' }}</td>
                <td class="small muted nowrap">{{ fmtTS(d.created_at) }}</td>
              </tr>
              <tr v-if="!deliveries.length"><td colspan="8"><div class="empty">暂无投递记录</div></td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>

    <Modal v-model="modalOpen" :title="form.id ? '编辑 Webhook' : '新增 Webhook'" width="540px">
      <div class="form-grid">
        <div class="field">
          <label>名称</label>
          <input class="input" v-model="form.name" maxlength="60" placeholder="例如：订单系统回调" />
        </div>
        <div class="field">
          <label>状态</label>
          <select class="select" v-model="form.enabled">
            <option :value="true">启用</option>
            <option :value="false">停用</option>
          </select>
        </div>
        <div class="field full">
          <label>回调地址 <span class="req">*</span></label>
          <input class="input mono" v-model="form.url" maxlength="300" placeholder="https://example.com/webhook" />
        </div>
        <div class="field full">
          <label>订阅事件</label>
          <div class="row" style="gap:7px">
            <button v-for="e in WEBHOOK_EVENTS" :key="e.value" type="button" class="btn btn-xs" :class="form.events.includes(e.value) ? 'btn-soft' : 'btn-ghost'" @click="toggleEvent(e.value)">{{ e.label }}</button>
          </div>
          <span class="form-hint">选择「全部事件」将接收所有类型；未选中表示不接收</span>
        </div>
        <div class="field full">
          <label>签名密钥</label>
          <input class="input mono" v-model="form.secret" maxlength="64" :placeholder="form.id ? '留空则保持原密钥不变' : '留空则自动生成随机密钥'" />
        </div>
      </div>
      <div v-if="err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ err }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="modalOpen = false">取消</button>
        <button class="btn" :disabled="busy" @click="save">{{ busy ? '保存中…' : '保存 Webhook' }}</button>
      </template>
    </Modal>
  </div>
</template>
