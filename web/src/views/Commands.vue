<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Pagination from '../components/Pagination.vue'
import { get, post } from '../api'
import { hasPerm } from '../store'
import { toast, confirmDialog } from '../ui'
import { fmtTS, COMMAND_LABELS, COMMAND_STATUS } from '../utils'

const canWrite = computed(() => hasPerm('ops'))
const apps = ref([])
const items = ref([])
const total = ref(0)
const actionList = ref([])
const loading = ref(false)
const appMap = computed(() => Object.fromEntries(apps.value.map((a) => [a.app_id, a.name])))

const filters = reactive({ app_id: '', status: '', page: 1, page_size: 15 })
const form = reactive({ app_id: 'default', device: '', action: 'clear_auth', payload: '' })
const busy = ref(false)

async function load() {
  loading.value = true
  try {
    const d = await get('/commands', { ...filters })
    items.value = d.items || []
    total.value = d.total || 0
    actionList.value = d.actions || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
async function loadApps() {
  try {
    const d = await get('/apps')
    apps.value = d.items || []
    if (apps.value.length && !apps.value.some((a) => a.app_id === form.app_id)) form.app_id = apps.value[0].app_id
  } catch (e) {}
}
function applyFilters() {
  filters.page = 1
  load()
}
function changePage(p) {
  filters.page = p
  load()
}
function payloadText(p) {
  if (!p) return '-'
  if (typeof p === 'object') {
    if (typeof p.text === 'string' && Object.keys(p).length === 1) return p.text
    return JSON.stringify(p)
  }
  return String(p)
}
const ACTION_HINTS = {
  clear_auth: '清除客户端本地保存的授权信息，下次启动需重新激活',
  logout: '强制客户端退出当前授权状态',
  restart_app: '请求客户端重启应用进程',
  refresh_config: '让客户端立即刷新应用配置与公告',
  update_notice: '向客户端弹出通知，可通过 payload 传入 {"text":"内容"}',
  custom: '自定义指令，payload 为任意 JSON 或文本，由客户端自行处理'
}
async function createCmd() {
  if (!form.action) {
    toast('请选择指令类型', 'error')
    return
  }
  busy.value = true
  try {
    let payload = form.payload.trim()
    if (payload) {
      try {
        payload = JSON.parse(payload)
      } catch (e) {
        payload = { text: payload }
      }
    } else {
      payload = {}
    }
    const d = await post('/commands/create', {
      app_id: form.app_id,
      device: form.device.trim() || '*',
      action: form.action,
      payload
    })
    toast(d.message || '远程指令已下发')
    form.payload = ''
    load()
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    busy.value = false
  }
}
async function cancelCmd(c) {
  const ok = await confirmDialog({ title: '取消指令', message: `确定取消指令 #${c.id} 吗？尚未拉取的设备将不会再收到该指令。`, okText: '取消指令', danger: true })
  if (!ok) return
  try {
    await post('/commands/cancel', { id: c.id })
    toast('指令已取消')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}
onMounted(() => {
  loadApps()
  load()
})
</script>

<template>
  <div>
    <div v-if="canWrite" class="card" style="margin-bottom:16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>下发远程指令</div>
          <div class="card-sub">客户端通过 <span class="code-tag">POST /api/v1/client/control/poll</span> 拉取指令，并通过 <span class="code-tag">/ack</span> 回执执行结果</div>
        </div>
      </div>
      <div class="form-grid fg-4">
        <div class="field">
          <label>目标应用</label>
          <select class="select" v-model="form.app_id">
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
          </select>
        </div>
        <div class="field">
          <label>目标设备</label>
          <input class="input mono" v-model="form.device" placeholder="留空表示全部设备" />
        </div>
        <div class="field">
          <label>指令类型</label>
          <select class="select" v-model="form.action">
            <option v-for="a in (actionList.length ? actionList : Object.keys(COMMAND_LABELS))" :key="a" :value="a">{{ COMMAND_LABELS[a] || a }}</option>
          </select>
        </div>
        <div class="field">
          <label>指令参数</label>
          <input class="input" v-model="form.payload" placeholder='JSON 或文本，例如 {"text":"请更新"}' />
        </div>
      </div>
      <div class="row between" style="margin-top:12px">
        <span class="form-hint">{{ ACTION_HINTS[form.action] || '' }}</span>
        <button class="btn btn-sm" :disabled="busy" @click="createCmd"><Icon name="zap" :size="14" /> {{ busy ? '下发中…' : '下发指令' }}</button>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="row between" style="margin-bottom:12px">
        <div class="filters">
          <select class="select" v-model="filters.app_id" @change="applyFilters">
            <option value="">全部应用</option>
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
          </select>
          <select class="select" v-model="filters.status" @change="applyFilters">
            <option value="">全部状态</option>
            <option value="pending">待拉取</option>
            <option value="delivered">已送达</option>
            <option value="acked">已执行</option>
            <option value="failed">执行失败</option>
            <option value="cancelled">已取消</option>
          </select>
        </div>
        <button class="btn btn-ghost btn-sm" @click="load"><Icon name="refresh" :size="14" /> 刷新</button>
      </div>
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr><th>ID</th><th>应用</th><th>目标设备</th><th>指令</th><th class="hide-sm">参数</th><th>状态</th><th class="hide-sm">回执</th><th class="hide-sm">创建</th><th v-if="canWrite" style="text-align:right">操作</th></tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td :colspan="canWrite ? 9 : 8"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="c in items" :key="c.id">
                <td class="mono muted">#{{ c.id }}</td>
                <td>{{ appMap[c.app_id] || c.app_id }}</td>
                <td class="mono small">{{ c.device === '*' ? '全部设备' : c.device }}</td>
                <td>
                  <div>{{ COMMAND_LABELS[c.action] || c.action }}</div>
                  <div class="small dim mono">{{ c.action }}</div>
                </td>
                <td class="hide-sm small muted" style="max-width:220px;word-break:break-all">{{ payloadText(c.payload) }}</td>
                <td>
                  <span class="badge" :class="COMMAND_STATUS[c.status]?.cls || 'muted'">{{ COMMAND_STATUS[c.status]?.label || c.status }}</span>
                  <div v-if="c.result" class="small dim" style="margin-top:3px">{{ c.result }}</div>
                </td>
                <td class="hide-sm small muted">
                  <span v-if="c.device === '*'">{{ c.acks }} 台已回执 / {{ c.receipts }} 台已拉取</span>
                  <span v-else>{{ c.delivered_at ? '已送达' : '未送达' }}{{ c.acked_at ? ' · ' + fmtTS(c.acked_at) : '' }}</span>
                </td>
                <td class="hide-sm small muted nowrap">{{ fmtTS(c.created_at) }}<div class="dim">{{ c.created_by }}</div></td>
                <td v-if="canWrite">
                  <div class="actions" style="justify-content:flex-end">
                    <button v-if="['pending', 'active'].includes(c.status)" class="btn btn-danger btn-xs" @click="cancelCmd(c)">取消</button>
                    <span v-else class="dim">-</span>
                  </div>
                </td>
              </tr>
              <tr v-if="!items.length"><td :colspan="canWrite ? 9 : 8"><div class="empty"><Icon name="command" :size="30" /><div>暂无远程指令记录</div></div></td></tr>
            </template>
          </tbody>
        </table>
      </div>
      <Pagination :page="filters.page" :page-size="filters.page_size" :total="total" @update:page="changePage" />
    </div>
  </div>
</template>

<style scoped>
@media (max-width: 1080px) {
  .form-grid { grid-template-columns: repeat(2, minmax(0, 1fr)) !important; }
}
@media (max-width: 640px) {
  .form-grid { grid-template-columns: 1fr !important; }
}
</style>
