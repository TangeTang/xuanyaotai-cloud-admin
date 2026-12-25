<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import Pagination from '../components/Pagination.vue'
import { get, post } from '../api'
import { hasPerm } from '../store'
import { toast, confirmDialog, copyText } from '../ui'
import { fmtTS, cardStatusMeta } from '../utils'

const canWrite = computed(() => hasPerm('card'))
const apps = ref([])
const items = ref([])
const total = ref(0)
const loading = ref(false)
const appMap = computed(() => Object.fromEntries(apps.value.map((a) => [a.app_id, a.name])))
const filters = reactive({ q: '', app_id: '', page: 1, page_size: 20 })

const blockOpen = ref(false)
const blockForm = reactive({ device: '', app_id: '', reason: '', minutes: 0 })
const blockBusy = ref(false)

async function load() {
  loading.value = true
  try {
    const d = await get('/devices', { ...filters })
    items.value = d.items || []
    total.value = d.total || 0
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
  } catch (e) {}
}
function applyFilters() {
  filters.page = 1
  load()
}
function resetFilters() {
  filters.q = ''
  filters.app_id = ''
  filters.page = 1
  load()
}
function changePage(p) {
  filters.page = p
  load()
}
async function unbind(d) {
  const ok = await confirmDialog({
    title: '解除设备绑定',
    message: `确定解除设备 ${d.device} 与卡密 ${d.card_key} 的绑定吗？解除后该设备需要重新激活。`,
    okText: '解除绑定', danger: true
  })
  if (!ok) return
  try {
    const r = await post('/devices/action', { action: 'unbind', device: d.device, app_id: d.app_id })
    toast(r.message || '已解除绑定')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}
function openBlock(d) {
  blockForm.device = d.device
  blockForm.app_id = d.app_id || 'default'
  blockForm.reason = ''
  blockForm.minutes = 0
  blockOpen.value = true
}
async function submitBlock() {
  blockBusy.value = true
  try {
    const r = await post('/devices/action', { action: 'block', device: blockForm.device, app_id: blockForm.app_id, reason: blockForm.reason, minutes: Number(blockForm.minutes) || 0 })
    toast(r.message || '设备已封禁')
    blockOpen.value = false
    load()
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    blockBusy.value = false
  }
}
async function unblock(d) {
  const ok = await confirmDialog({ title: '解除封禁', message: `确定解除设备 ${d.device} 的封禁吗？`, okText: '解除封禁' })
  if (!ok) return
  try {
    const r = await post('/devices/action', { action: 'unblock', device: d.device, app_id: d.app_id })
    toast(r.message || '设备已解封')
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
    <div class="card" style="padding:14px 16px;margin-bottom:16px">
      <div class="filters">
        <div class="search-wrap grow" style="min-width:220px">
          <Icon name="search" :size="15" />
          <input class="input search" v-model.trim="filters.q" placeholder="搜索设备标识 / 卡密 / IP / 设备名称" @keyup.enter="applyFilters" />
        </div>
        <select class="select" v-model="filters.app_id" @change="applyFilters">
          <option value="">全部应用</option>
          <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
        </select>
        <button class="btn btn-ghost btn-sm" @click="applyFilters"><Icon name="search" :size="14" /> 查询</button>
        <button class="btn btn-ghost btn-sm" @click="resetFilters">重置</button>
        <button class="btn btn-ghost btn-sm" style="margin-left:auto" @click="load"><Icon name="refresh" :size="14" /> 刷新</button>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr>
              <th>设备标识</th>
              <th>状态</th>
              <th>绑定卡密</th>
              <th class="hide-sm">套餐 / 到期</th>
              <th class="hide-sm">设备信息</th>
              <th>最近 IP</th>
              <th>最后活跃</th>
              <th v-if="canWrite" style="text-align:right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td :colspan="canWrite ? 8 : 7"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="d in items" :key="d.app_id + '|' + d.device">
                <td>
                  <div class="mono small">{{ d.device }}</div>
                  <div class="small dim">{{ d.name || (d.model ? d.model + ' · ' + d.os : appMap[d.app_id] || d.app_id) }}</div>
                </td>
                <td>
                  <div class="row" style="gap:5px">
                    <span class="badge" :class="d.blocked ? 'bad' : d.online ? 'ok' : 'muted'">{{ d.blocked ? '已封禁' : d.online ? '在线' : '离线' }}</span>
                    <span v-if="d.blocked && d.block_source === 'auto'" class="badge bad plain">风控自动</span>
                  </div>
                  <div class="small dim" style="margin-top:3px">校验 {{ d.verify_count }} 次</div>
                  <div v-if="d.blocked && d.block_expires_at" class="small dim">至 {{ fmtTS(d.block_expires_at) }}</div>
                </td>
                <td>
                  <template v-if="d.card_key">
                    <span class="key-pill copy" @click="copyText(d.card_key)">{{ d.card_key }}</span>
                    <div style="margin-top:4px"><span class="badge" :class="cardStatusMeta(d.status).cls">{{ cardStatusMeta(d.status).label }}</span></div>
                  </template>
                  <span v-else class="dim">未绑定</span>
                </td>
                <td class="hide-sm">
                  <div class="small">{{ d.plan_name || '-' }}</div>
                  <div class="small dim">{{ d.expire_at ? fmtTS(d.expire_at) : d.days === 0 && d.card_key ? '长期有效' : '-' }}</div>
                </td>
                <td class="hide-sm small muted">
                  <div>{{ d.model || '-' }} {{ d.os ? '· ' + d.os : '' }}</div>
                  <div v-if="d.version" class="dim">版本 {{ d.version }}</div>
                </td>
                <td class="mono small muted">{{ d.last_ip || '-' }}</td>
                <td class="small muted nowrap">{{ fmtTS(d.last_seen) }}</td>
                <td v-if="canWrite">
                  <div class="actions" style="justify-content:flex-end">
                    <button v-if="d.card_key" class="btn btn-ghost btn-xs" @click="unbind(d)">解绑</button>
                    <button v-if="d.blocked" class="btn btn-ghost btn-xs" @click="unblock(d)">解封</button>
                    <button v-else class="btn btn-danger btn-xs" @click="openBlock(d)">封禁</button>
                  </div>
                </td>
              </tr>
              <tr v-if="!items.length">
                <td :colspan="canWrite ? 8 : 7"><div class="empty"><Icon name="device" :size="30" /><div>暂无设备记录，客户端激活后会自动出现在这里</div></div></td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
      <Pagination :page="filters.page" :page-size="filters.page_size" :total="total" @update:page="changePage" />
    </div>

    <Modal v-model="blockOpen" title="封禁设备" width="460px">
      <div class="hint warn" style="margin-bottom:12px">封禁后该设备无法再激活或校验任何卡密，请谨慎操作。封禁以「应用 + 设备标识」为维度。</div>
      <div class="field mb-12">
        <label>设备标识</label>
        <input class="input mono" :value="blockForm.device" disabled />
      </div>
      <div class="field">
        <label>封禁原因</label>
        <input class="input" v-model="blockForm.reason" maxlength="200" placeholder="例如：异常刷接口 / 共享账号（选填）" />
      </div>
      <div class="field" style="margin-top:12px">
        <label>封禁时长（分钟）</label>
        <input class="input" type="number" min="0" v-model.number="blockForm.minutes" placeholder="0 表示永久封禁" />
        <span class="form-hint">填 0 为永久封禁；填 60 则 1 小时后自动解封</span>
      </div>
      <template #footer>
        <button class="btn btn-ghost" @click="blockOpen = false">取消</button>
        <button class="btn btn-danger" :disabled="blockBusy" @click="submitBlock">{{ blockBusy ? '处理中…' : '确认封禁' }}</button>
      </template>
    </Modal>
  </div>
</template>
