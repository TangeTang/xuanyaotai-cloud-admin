<script setup>
import { ref, reactive, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import Pagination from '../components/Pagination.vue'
import { get, post, downloadCsv } from '../api'
import { hasPerm } from '../store'
import { toast, confirmDialog, copyText } from '../ui'
import { fmtTS, fmtExpire, cardStatusMeta, actionLabel, shortDevice } from '../utils'

const route = useRoute()
const router = useRouter()
const canWrite = computed(() => hasPerm('card'))

const apps = ref([])
const plans = ref([])
const items = ref([])
const total = ref(0)
const loading = ref(false)
const selected = ref([])

const filters = reactive({
  q: '',
  status: '',
  app_id: '',
  plan_id: '',
  batch_no: String(route.query.batch_no || ''),
  sort: 'created_desc',
  page: 1,
  page_size: 20
})

const appMap = computed(() => Object.fromEntries(apps.value.map((a) => [a.app_id, a.name])))
const STATUS_TABS = [
  { value: '', label: '全部' },
  { value: 'unused', label: '未激活' },
  { value: 'used', label: '已激活' },
  { value: 'expired', label: '已过期' },
  { value: 'revoked', label: '已停用' }
]

async function loadMeta() {
  try {
    const [a, p] = await Promise.all([get('/apps'), get('/plans')])
    apps.value = a.items || []
    plans.value = p.items || []
  } catch (e) {}
}

async function load() {
  loading.value = true
  try {
    const d = await get('/cards', { ...filters })
    items.value = d.items || []
    total.value = d.total || 0
    selected.value = selected.value.filter((k) => items.value.some((it) => it.key === k))
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}

function applyFilters() {
  filters.page = 1
  selected.value = []
  load()
}
function resetFilters() {
  filters.q = ''
  filters.status = ''
  filters.app_id = ''
  filters.plan_id = ''
  filters.batch_no = ''
  filters.sort = 'created_desc'
  filters.page = 1
  selected.value = []
  if (route.query.batch_no || route.query.new) router.replace('/cards')
  load()
}
function setStatus(s) {
  filters.status = s
  applyFilters()
}
function changePage(p) {
  filters.page = p
  selected.value = []
  load()
}

const allChecked = computed(() => items.value.length > 0 && items.value.every((it) => selected.value.includes(it.key)))
function toggleAll() {
  if (allChecked.value) selected.value = []
  else selected.value = items.value.map((it) => it.key)
}

async function doExport() {
  if (!items.value.length) {
    toast('当前筛选条件下没有可导出的卡密', 'info')
    return
  }
  try {
    await downloadCsv('/cards/export', { ...filters, page: '', page_size: '' }, 'cards.csv')
    toast('导出完成')
  } catch (e) {
    toast(e.message, 'error')
  }
}

// ---------- generate ----------
const genOpen = ref(false)
const gen = reactive({ app_id: 'default', plan_id: 0, days: 30, count: 10, note: '', batch_note: '', max_devices: 1, max_concurrent: 0 })
const genBusy = ref(false)
const genResult = ref(null)
const genErr = ref('')
const genPlans = computed(() => plans.value.filter((p) => p.app_id === gen.app_id))
const genPlan = computed(() => plans.value.find((p) => p.id === gen.plan_id))

function openGen() {
  genResult.value = null
  genErr.value = ''
  gen.count = 10
  gen.note = ''
  gen.batch_note = ''
  if (!apps.value.some((a) => a.app_id === gen.app_id)) gen.app_id = apps.value[0]?.app_id || 'default'
  genOpen.value = true
}
watch(
  () => gen.app_id,
  () => {
    const list = plans.value.filter((p) => p.app_id === gen.app_id)
    if (!list.some((p) => p.id === gen.plan_id)) {
      gen.plan_id = list[0]?.id || 0
      if (list[0]) {
        gen.days = list[0].days
        gen.max_devices = list[0].max_devices || 1
        gen.max_concurrent = list[0].max_concurrent || 0
      } else {
        gen.max_devices = 1
        gen.max_concurrent = 0
      }
    }
  }
)
watch(
  () => gen.plan_id,
  (v) => {
    const p = plans.value.find((x) => x.id === v)
    if (p) {
      gen.days = p.days
      gen.max_devices = p.max_devices || 1
      gen.max_concurrent = p.max_concurrent || 0
    }
  }
)
async function submitGen() {
  genErr.value = ''
  const count = Number(gen.count)
  if (!count || count < 1 || count > 1000) {
    genErr.value = '生成数量需在 1 - 1000 之间'
    return
  }
  genBusy.value = true
  try {
    const body = {
      app_id: gen.app_id,
      plan_id: gen.plan_id || 0,
      count,
      note: gen.note,
      batch_note: gen.batch_note,
      max_devices: Number(gen.max_devices) || 1,
      max_concurrent: Number(gen.max_concurrent) || 0
    }
    if (!gen.plan_id) body.days = Number(gen.days) || 0
    const d = await post('/cards/generate', body)
    genResult.value = d
    toast(`成功生成 ${d.count} 张卡密`)
    filters.page = 1
    load()
  } catch (e) {
    genErr.value = e.message
  } finally {
    genBusy.value = false
  }
}
function copyAllGenerated() {
  if (genResult.value) copyText(genResult.value.keys.map((k) => k.key).join('\n'))
}
function viewGeneratedBatch() {
  const b = genResult.value?.batch?.batch_no
  genOpen.value = false
  if (b) {
    filters.batch_no = b
    filters.page = 1
    router.replace({ path: '/cards', query: { batch_no: b } })
    load()
  }
}

// ---------- import ----------
const impOpen = ref(false)
const imp = reactive({ app_id: 'default', plan_id: 0, days: 30, note: '', keys_text: '' })
const impBusy = ref(false)
const impResult = ref(null)
const impErr = ref('')
const impPlans = computed(() => plans.value.filter((p) => p.app_id === imp.app_id))
function openImp() {
  impResult.value = null
  impErr.value = ''
  imp.keys_text = ''
  imp.note = ''
  if (!apps.value.some((a) => a.app_id === imp.app_id)) imp.app_id = apps.value[0]?.app_id || 'default'
  impOpen.value = true
}
watch(
  () => imp.app_id,
  () => {
    const list = plans.value.filter((p) => p.app_id === imp.app_id)
    if (!list.some((p) => p.id === imp.plan_id)) {
      imp.plan_id = list[0]?.id || 0
      if (list[0]) imp.days = list[0].days
    }
  }
)
watch(
  () => imp.plan_id,
  (v) => {
    const p = plans.value.find((x) => x.id === v)
    if (p) imp.days = p.days
  }
)
function readImportFile(ev) {
  const file = ev.target.files && ev.target.files[0]
  if (!file) return
  const reader = new FileReader()
  reader.onload = () => {
    imp.keys_text = String(reader.result || '')
    toast('已读取文件：' + file.name, 'info')
  }
  reader.readAsText(file)
  ev.target.value = ''
}
async function submitImp() {
  impErr.value = ''
  if (!imp.keys_text.trim()) {
    impErr.value = '请粘贴或上传卡密内容'
    return
  }
  impBusy.value = true
  try {
    const body = {
      app_id: imp.app_id,
      plan_id: imp.plan_id || 0,
      keys_text: imp.keys_text,
      note: imp.note
    }
    if (!imp.plan_id) body.days = Number(imp.days) || 0
    const d = await post('/cards/import', body)
    impResult.value = d
    toast(`导入完成：新增 ${d.added} 张`)
    filters.page = 1
    load()
  } catch (e) {
    impErr.value = e.message
  } finally {
    impBusy.value = false
  }
}

// ---------- detail drawer ----------
const detailOpen = ref(false)
const detailLoading = ref(false)
const detail = ref(null)
async function openDetail(card) {
  detailOpen.value = true
  detailLoading.value = true
  detail.value = null
  try {
    detail.value = await get('/cards/detail', { key: card.key })
  } catch (e) {
    toast(e.message, 'error')
    detailOpen.value = false
  } finally {
    detailLoading.value = false
  }
}
async function reloadDetail() {
  if (!detail.value) return
  const key = detail.value.card.key
  try {
    detail.value = await get('/cards/detail', { key })
  } catch (e) {}
}

const limitOpen = ref(false)
const limitForm = reactive({ key: '', max_devices: 1, max_concurrent: 0, busy: false, err: '' })
function openLimit(card) {
  limitForm.key = card.key
  limitForm.max_devices = card.max_devices || 1
  limitForm.max_concurrent = card.max_concurrent || 0
  limitForm.err = ''
  limitForm.busy = false
  limitOpen.value = true
}
async function submitLimit() {
  limitForm.err = ''
  if (Number(limitForm.max_devices) < 1) {
    limitForm.err = '设备上限至少为 1 台'
    return
  }
  limitForm.busy = true
  try {
    const d = await post('/cards/action', { action: 'set_devices', key: limitForm.key, max_devices: Number(limitForm.max_devices) || 1, max_concurrent: Number(limitForm.max_concurrent) || 0 })
    toast(d.message || '已调整')
    limitOpen.value = false
    load()
    reloadDetail()
  } catch (e) {
    limitForm.err = e.message
  } finally {
    limitForm.busy = false
  }
}
async function unbindDevice(dev) {
  const card = detail.value?.card
  if (!card) return
  const ok = await confirmDialog({ title: '解绑设备', message: `确定将设备 ${dev.device} 从卡密 ${card.key} 解绑吗？其余已绑定设备不受影响。`, okText: '解绑', danger: true })
  if (!ok) return
  try {
    const r = await post('/devices/action', { action: 'unbind', device: dev.device, app_id: card.app_id })
    toast(r.message || '已解绑')
    load()
    reloadDetail()
  } catch (e) {
    toast(e.message, 'error')
  }
}

// ---------- actions ----------
const renewOpen = ref(false)
const renew = reactive({ keys: [], single: false, keyLabel: '', days: 30, busy: false, err: '' })
function openRenew(keys, single, label) {
  renew.keys = keys
  renew.single = single
  renew.keyLabel = label
  renew.days = 30
  renew.err = ''
  renewOpen.value = true
}
async function submitRenew() {
  renew.err = ''
  const days = Number(renew.days)
  if (!days || days <= 0) {
    renew.err = '请输入大于 0 的天数'
    return
  }
  renew.busy = true
  try {
    let msg = ''
    if (renew.single) {
      const d = await post('/cards/action', { action: 'renew', key: renew.keys[0], days })
      msg = d.message || '续期成功'
    } else {
      const d = await post('/cards/action', { action: 'renew', keys: renew.keys, days })
      msg = `批量续期完成：成功 ${d.affected} / ${renew.keys.length}`
      selected.value = []
    }
    toast(msg)
    renewOpen.value = false
    load()
    reloadDetail()
  } catch (e) {
    renew.err = e.message
  } finally {
    renew.busy = false
  }
}

async function singleAction(card, action) {
  const labels = { revoke: '停用', enable: '启用', reset: '解除设备绑定', delete: '删除' }
  const needConfirm = ['revoke', 'reset', 'delete'].includes(action)
  if (needConfirm) {
    const messages = {
      revoke: `确定停用卡密 ${card.key} 吗？停用后客户端将立即无法通过校验。`,
      reset: `确定解除卡密 ${card.key} 的设备绑定吗？解绑后原设备将失效，需要重新激活。`,
      delete: `确定永久删除卡密 ${card.key} 吗？该操作不可恢复。`
    }
    const ok = await confirmDialog({ title: `确认${labels[action]}`, message: messages[action], okText: labels[action], danger: action !== 'enable' })
    if (!ok) return
  }
  try {
    const d = await post('/cards/action', { action, key: card.key })
    toast(d.message || '操作成功')
    load()
    reloadDetail()
  } catch (e) {
    toast(e.message, 'error')
  }
}

async function bulkAction(action) {
  if (!selected.value.length) return
  const labels = { revoke: '批量停用', enable: '批量启用', reset: '批量解绑', delete: '批量删除' }
  if (action === 'renew') {
    openRenew([...selected.value], false, `已选择 ${selected.value.length} 张卡密`)
    return
  }
  const ok = await confirmDialog({
    title: labels[action],
    message: `将对选中的 ${selected.value.length} 张卡密执行「${labels[action]}」操作，是否继续？`,
    okText: '确认执行',
    danger: ['revoke', 'reset', 'delete'].includes(action)
  })
  if (!ok) return
  try {
    const d = await post('/cards/action', { action, keys: selected.value })
    toast(`操作完成：成功 ${d.affected} / ${selected.value.length}`)
    selected.value = []
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}

onMounted(async () => {
  await loadMeta()
  await load()
  if (route.query.new === '1') {
    openGen()
    router.replace({ path: '/cards' })
  }
})
</script>

<template>
  <div>
    <div class="card" style="padding:14px 16px;margin-bottom:16px">
      <div class="row between" style="gap:12px">
        <div class="seg">
          <button v-for="s in STATUS_TABS" :key="s.value" :class="{ active: filters.status === s.value }" @click="setStatus(s.value)">{{ s.label }}</button>
        </div>
        <div class="row">
          <button v-if="canWrite" class="btn" @click="openGen"><Icon name="plus" :size="15" /> 生成卡密</button>
          <button v-if="canWrite" class="btn btn-soft" @click="openImp"><Icon name="upload" :size="15" /> 导入卡密</button>
          <button class="btn btn-ghost" @click="doExport"><Icon name="download" :size="15" /> 导出 CSV</button>
        </div>
      </div>
      <div class="filters" style="margin-top:12px">
        <div class="search-wrap grow" style="min-width:220px">
          <Icon name="search" :size="15" />
          <input class="input search" v-model.trim="filters.q" placeholder="搜索卡密 / 备注 / 批次 / 设备" @keyup.enter="applyFilters" />
        </div>
        <select class="select" v-model="filters.app_id" @change="applyFilters">
          <option value="">全部应用</option>
          <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
        </select>
        <select class="select" v-model="filters.sort" @change="applyFilters">
          <option value="created_desc">最新创建</option>
          <option value="created_asc">最早创建</option>
          <option value="expire_asc">即将到期</option>
          <option value="last_verify_desc">最近校验</option>
        </select>
        <button class="btn btn-ghost btn-sm" @click="applyFilters"><Icon name="search" :size="14" /> 查询</button>
        <button class="btn btn-ghost btn-sm" @click="resetFilters">重置</button>
        <span v-if="filters.batch_no" class="badge info">批次：{{ filters.batch_no }}</span>
      </div>
    </div>

    <div v-if="canWrite && selected.length" class="card" style="padding:11px 16px;margin-bottom:12px;display:flex;align-items:center;gap:10px;flex-wrap:wrap">
      <span class="small">已选中 <b class="c-cyan">{{ selected.length }}</b> 张卡密</span>
      <button class="btn btn-ghost btn-sm" @click="bulkAction('renew')"><Icon name="clock" :size="14" /> 批量续期</button>
      <button class="btn btn-ghost btn-sm" @click="bulkAction('enable')"><Icon name="check" :size="14" /> 批量启用</button>
      <button class="btn btn-ghost btn-sm" @click="bulkAction('reset')"><Icon name="refresh" :size="14" /> 批量解绑</button>
      <button class="btn btn-danger btn-sm" @click="bulkAction('revoke')"><Icon name="ban" :size="14" /> 批量停用</button>
      <button class="btn btn-danger btn-sm" @click="bulkAction('delete')"><Icon name="trash" :size="14" /> 批量删除</button>
      <button class="btn btn-ghost btn-sm" style="margin-left:auto" @click="selected = []">取消选择</button>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr>
              <th v-if="canWrite" style="width:34px"><input type="checkbox" :checked="allChecked" @change="toggleAll" style="accent-color:#3b82f6" /></th>
              <th>卡密</th>
              <th>状态</th>
              <th class="hide-sm">应用 / 套餐</th>
              <th>时长 / 有效期</th>
              <th>绑定设备</th>
              <th class="hide-sm">最后校验</th>
              <th style="text-align:right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td :colspan="canWrite ? 8 : 7"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="c in items" :key="c.key">
                <td v-if="canWrite"><input type="checkbox" :value="c.key" v-model="selected" style="accent-color:#3b82f6" /></td>
                <td>
                  <div class="row" style="gap:6px;flex-wrap:nowrap">
                    <span class="key-pill copy" title="点击复制" @click="copyText(c.key)">{{ c.key }}</span>
                  </div>
                  <div v-if="c.note" class="small dim" style="margin-top:3px">{{ c.note }}</div>
                </td>
                <td><span class="badge" :class="cardStatusMeta(c.status).cls">{{ cardStatusMeta(c.status).label }}</span></td>
                <td class="hide-sm">
                  <div>{{ appMap[c.app_id] || c.app_id }}</div>
                  <div class="small dim">{{ c.plan_name || '自定义' }}</div>
                </td>
                <td>
                  <span v-if="c.expire_at" class="small">{{ fmtTS(c.expire_at) }}</span>
                  <span v-else-if="c.days === 0" class="small c-cyan">长期有效</span>
                  <span v-else class="small muted">激活后 {{ c.days }} 天</span>
                  <div v-if="c.expire_at" class="small dim">{{ c.days === 0 ? '长期' : c.days + ' 天卡' }}</div>
                </td>
                <td>
                  <template v-if="c.bound_device">
                    <div class="mono small" :title="c.bound_device">{{ shortDevice(c.bound_device) }}</div>
                    <div v-if="c.device_name" class="small dim">{{ c.device_name }}</div>
                  </template>
                  <span v-else class="dim">-</span>
                </td>
                <td class="hide-sm">
                  <template v-if="c.last_verify_at">
                    <div class="small">{{ fmtTS(c.last_verify_at) }}</div>
                    <div class="small dim mono">{{ c.last_ip || '-' }}</div>
                  </template>
                  <span v-else class="dim">-</span>
                </td>
                <td>
                  <div class="actions" style="justify-content:flex-end">
                    <button class="btn btn-ghost btn-xs" @click="openDetail(c)">详情</button>
                    <template v-if="canWrite">
                      <button class="btn btn-ghost btn-xs" @click="openRenew([c.key], true, c.key)">续期</button>
                      <button v-if="c.status === 'revoked'" class="btn btn-ghost btn-xs" @click="singleAction(c, 'enable')">启用</button>
                      <button v-else class="btn btn-danger btn-xs" @click="singleAction(c, 'revoke')">停用</button>
                      <button v-if="c.bound_device" class="btn btn-ghost btn-xs" @click="singleAction(c, 'reset')">解绑</button>
                      <button class="btn btn-danger btn-xs" @click="singleAction(c, 'delete')"><Icon name="trash" :size="12" /></button>
                    </template>
                  </div>
                </td>
              </tr>
              <tr v-if="!items.length">
                <td :colspan="canWrite ? 8 : 7">
                  <div class="empty">
                    <Icon name="key" :size="30" />
                    <div>暂无符合条件的卡密</div>
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
      <Pagination :page="filters.page" :page-size="filters.page_size" :total="total" @update:page="changePage" />
    </div>

    <!-- 生成卡密 -->
    <Modal v-model="genOpen" :title="genResult ? '生成结果' : '批量生成卡密'" width="560px">
      <template v-if="!genResult">
        <div class="form-grid">
          <div class="field">
            <label>所属应用</label>
            <select class="select" v-model="gen.app_id">
              <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}（{{ a.app_id }}）</option>
            </select>
          </div>
          <div class="field">
            <label>套餐</label>
            <select class="select" v-model.number="gen.plan_id">
              <option :value="0">自定义时长</option>
              <option v-for="p in genPlans" :key="p.id" :value="p.id">{{ p.name }}（{{ p.days === 0 ? '长期有效' : p.days + ' 天' }}）</option>
            </select>
          </div>
          <div class="field">
            <label>有效时长（天）</label>
            <input class="input" type="number" min="0" v-model.number="gen.days" :disabled="!!gen.plan_id" />
            <span class="form-hint">0 表示激活后长期有效</span>
          </div>
          <div class="field">
            <label>设备上限（台）</label>
            <input class="input" type="number" min="1" max="100" v-model.number="gen.max_devices" />
            <span class="form-hint">单卡最多绑定设备数，默认取套餐设置</span>
          </div>
          <div class="field">
            <label>并发上限（台）</label>
            <input class="input" type="number" min="0" max="100" v-model.number="gen.max_concurrent" />
            <span class="form-hint">0 表示不额外限制并发</span>
          </div>
          <div class="field">
            <label>生成数量</label>
            <input class="input" type="number" min="1" max="1000" v-model.number="gen.count" />
            <span class="form-hint">单批次最多 1000 张</span>
          </div>
          <div class="field full">
            <label>卡密备注</label>
            <input class="input" v-model="gen.note" maxlength="120" placeholder="例如：淘宝渠道 / 代理 A（选填）" />
          </div>
          <div class="field full">
            <label>批次备注</label>
            <input class="input" v-model="gen.batch_note" maxlength="120" placeholder="留空则与卡密备注一致" />
          </div>
        </div>
        <div v-if="genErr" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ genErr }}</div>
      </template>
      <template v-else>
        <div class="key-result gen-result">
          <div class="small" style="color:#065f46;font-weight:600">成功生成 {{ genResult.count }} 张卡密</div>
          <template v-if="genResult.keys.length === 1">
            <div class="gen-key-main copy" title="点击复制卡密" @click="copyText(genResult.keys[0].key)">
              <span class="gen-key-text">{{ genResult.keys[0].key }}</span>
              <span class="gen-key-copy"><Icon name="copy" :size="13" /> 点击复制卡密</span>
            </div>
          </template>
          <template v-else>
            <div class="gen-keys">
              <div v-for="k in genResult.keys" :key="k.key" class="gen-key-row copy" title="点击复制卡密" @click="copyText(k.key)">
                <span class="gen-key-text">{{ k.key }}</span>
                <Icon name="copy" :size="14" />
              </div>
            </div>
            <div class="small muted" style="margin-top:2px">上方为卡密，点击任意一条即可复制</div>
          </template>
          <div class="gen-batch">
            批次号 <b>{{ genResult.batch.batch_no }}</b>
            <div style="margin-top:4px">{{ genResult.batch.plan_name }} · {{ genResult.batch.days === 0 ? '长期有效' : genResult.batch.days + ' 天' }} · 设备 {{ genResult.batch.max_devices || 1 }} 台 · {{ appMap[genResult.batch.app_id] || genResult.batch.app_id }}</div>
          </div>
        </div>
      </template>
      <template #footer>
        <template v-if="!genResult">
          <button class="btn btn-ghost" @click="genOpen = false">取消</button>
          <button class="btn" :disabled="genBusy" @click="submitGen">{{ genBusy ? '生成中…' : '立即生成' }}</button>
        </template>
        <template v-else>
          <button class="btn btn-ghost" @click="genResult = null">继续生成</button>
          <button class="btn btn-soft" @click="viewGeneratedBatch">查看批次</button>
          <button class="btn" @click="copyAllGenerated"><Icon name="copy" :size="14" /> {{ genResult.keys.length > 1 ? '复制全部卡密' : '复制卡密' }}</button>
        </template>
      </template>
    </Modal>

    <!-- 导入卡密 -->
    <Modal v-model="impOpen" title="导入卡密" width="580px">
      <template v-if="!impResult">
        <div class="form-grid">
          <div class="field">
            <label>所属应用</label>
            <select class="select" v-model="imp.app_id">
              <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}（{{ a.app_id }}）</option>
            </select>
          </div>
          <div class="field">
            <label>套餐</label>
            <select class="select" v-model.number="imp.plan_id">
              <option :value="0">自定义时长</option>
              <option v-for="p in impPlans" :key="p.id" :value="p.id">{{ p.name }}（{{ p.days === 0 ? '长期有效' : p.days + ' 天' }}）</option>
            </select>
          </div>
          <div class="field">
            <label>有效时长（天）</label>
            <input class="input" type="number" min="0" v-model.number="imp.days" :disabled="!!imp.plan_id" />
          </div>
          <div class="field">
            <label>备注</label>
            <input class="input" v-model="imp.note" maxlength="120" placeholder="导入来源说明（选填）" />
          </div>
          <div class="field full">
            <label>卡密列表</label>
            <textarea class="textarea" v-model="imp.keys_text" rows="7" placeholder="每行一个卡密，也支持逗号或空格分隔；支持自定义格式（例如 ABCD-EFGH-IJKL-MNOP）"></textarea>
            <div class="row" style="margin-top:4px">
              <label class="btn btn-ghost btn-sm" style="cursor:pointer">
                <Icon name="upload" :size="14" /> 从文件读取
                <input type="file" accept=".txt,.csv" style="display:none" @change="readImportFile" />
              </label>
              <span class="form-hint">自动去重，已存在的卡密会被跳过</span>
            </div>
          </div>
        </div>
        <div v-if="impErr" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ impErr }}</div>
      </template>
      <template v-else>
        <div class="key-result">
          <div class="small muted">导入完成</div>
          <div class="big">新增 {{ impResult.added }} 张</div>
          <div class="small muted">跳过重复 {{ impResult.skipped }} 条 · 无效格式 {{ impResult.invalid.length }} 条<span v-if="impResult.batch_no"> · 批次 {{ impResult.batch_no }}</span></div>
        </div>
        <div v-if="impResult.invalid.length" style="margin-top:12px">
          <div class="small muted" style="margin-bottom:6px">无效内容示例：</div>
          <div class="code-block" style="white-space:pre-wrap">{{ impResult.invalid.join('\n') }}</div>
        </div>
      </template>
      <template #footer>
        <template v-if="!impResult">
          <button class="btn btn-ghost" @click="impOpen = false">取消</button>
          <button class="btn" :disabled="impBusy" @click="submitImp">{{ impBusy ? '导入中…' : '开始导入' }}</button>
        </template>
        <template v-else>
          <button class="btn btn-ghost" @click="impResult = null">继续导入</button>
          <button class="btn" @click="impOpen = false">完成</button>
        </template>
      </template>
    </Modal>

    <!-- 续期 -->
    <Modal v-model="renewOpen" title="卡密续期" width="420px">
      <div class="hint" style="margin-bottom:12px">
        {{ renew.single ? '卡密：' + renew.keyLabel : renew.keyLabel }}
      </div>
      <div class="field">
        <label>增加天数</label>
        <input class="input" type="number" min="1" v-model.number="renew.days" />
      </div>
      <div class="row" style="margin-top:9px">
        <button v-for="d in [7, 30, 90, 365]" :key="d" class="btn btn-ghost btn-xs" @click="renew.days = d">+{{ d }} 天</button>
      </div>
      <div class="form-hint" style="margin-top:10px">未激活卡密将直接增加可用时长；已激活卡密将从当前到期时间（或当前时间）顺延，客户端重新激活后生效。</div>
      <div v-if="renew.err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ renew.err }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="renewOpen = false">取消</button>
        <button class="btn" :disabled="renew.busy" @click="submitRenew">{{ renew.busy ? '处理中…' : '确认续期' }}</button>
      </template>
    </Modal>

    <!-- 卡密详情抽屉 -->
    <Modal v-model="limitOpen" title="调整设备与并发上限" width="440px">
      <div class="hint" style="margin-bottom:12px">设备上限：这张卡密最多可绑定的设备总数；并发上限：同一时间允许同时在线的设备数，0 表示不额外限制。</div>
      <div class="field mb-12">
        <label>卡密</label>
        <input class="input mono" :value="limitForm.key" disabled />
      </div>
      <div class="field mb-12">
        <label>设备上限（台）</label>
        <input class="input" type="number" min="1" max="100" v-model.number="limitForm.max_devices" />
      </div>
      <div class="field">
        <label>并发上限（台，0 = 不限）</label>
        <input class="input" type="number" min="0" max="100" v-model.number="limitForm.max_concurrent" />
      </div>
      <div v-if="limitForm.err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ limitForm.err }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="limitOpen = false">取消</button>
        <button class="btn" :disabled="limitForm.busy" @click="submitLimit">{{ limitForm.busy ? '保存中…' : '保存' }}</button>
      </template>
    </Modal>

    <Teleport to="body">
      <Transition name="fade">
        <div v-if="detailOpen" class="drawer-mask" @click="detailOpen = false"></div>
      </Transition>
      <Transition name="slide">
        <div v-if="detailOpen" class="drawer">
          <div class="drawer-head">
            <div>
              <div class="modal-title">卡密详情</div>
              <div class="small dim">{{ detail?.card?.key || '加载中…' }}</div>
            </div>
            <button class="modal-close" @click="detailOpen = false"><Icon name="close" :size="19" /></button>
          </div>
          <div class="drawer-body">
            <div v-if="detailLoading" class="loading-row"><span class="spinner"></span> 加载中…</div>
            <template v-else-if="detail">
              <div class="row" style="margin-bottom:14px">
                <span class="badge" :class="cardStatusMeta(detail.card.status).cls">{{ cardStatusMeta(detail.card.status).label }}</span>
                <span class="badge plain info">{{ appMap[detail.card.app_id] || detail.card.app_id }}</span>
                <span class="badge plain purple">{{ detail.card.plan_name || '自定义' }}</span>
                <button class="btn btn-ghost btn-xs" style="margin-left:auto" @click="copyText(detail.card.key)"><Icon name="copy" :size="12" /> 复制卡密</button>
              </div>
              <div class="kv-grid">
                <div class="kv"><div class="kv-k">卡密</div><div class="kv-v mono c-cyan">{{ detail.card.key }}</div></div>
                <div class="kv"><div class="kv-k">有效期</div><div class="kv-v">{{ fmtExpire(detail.card) }}</div></div>
                <div class="kv"><div class="kv-k">创建时间</div><div class="kv-v">{{ fmtTS(detail.card.created_at) }}</div></div>
                <div class="kv"><div class="kv-k">激活时间</div><div class="kv-v">{{ fmtTS(detail.card.activated_at) }}</div></div>
                <div class="kv"><div class="kv-k">批次号</div><div class="kv-v mono">{{ detail.card.batch_no || '-' }}</div></div>
                <div class="kv"><div class="kv-k">备注</div><div class="kv-v">{{ detail.card.note || '-' }}</div></div>
                <div class="kv"><div class="kv-k">设备 / 并发上限</div><div class="kv-v">{{ detail.card.device_count || 0 }} / {{ detail.card.max_devices || 1 }} 台 · 并发 {{ detail.card.max_concurrent ? detail.card.max_concurrent + ' 台' : '不限' }}</div></div>
                <div class="kv"><div class="kv-k">最后校验</div><div class="kv-v">{{ fmtTS(detail.card.last_verify_at) }}<span v-if="detail.card.last_ip"> · {{ detail.card.last_ip }}</span></div></div>
              </div>
              <div class="divider"></div>
              <div class="card-head" style="margin-bottom:10px">
                <div class="card-title" style="font-size:13.5px"><span class="bar-accent"></span>绑定设备（{{ (detail.devices || []).length }} / {{ detail.card.max_devices || 1 }}）</div>
              </div>
              <div v-if="(detail.devices || []).length" style="display:flex;flex-direction:column;gap:10px">
                <div v-for="dev in detail.devices" :key="dev.device" style="border:1px solid var(--line);border-radius:10px;padding:10px 12px">
                  <div class="row" style="gap:6px;margin-bottom:6px">
                    <span class="mono small" style="word-break:break-all">{{ dev.device }}</span>
                    <span class="badge" :class="dev.blocked ? 'bad' : dev.online ? 'ok' : 'muted'">{{ dev.blocked ? '已封禁' : dev.online ? '在线' : '离线' }}</span>
                    <button v-if="canWrite" class="btn btn-ghost btn-xs" style="margin-left:auto" @click="unbindDevice(dev)">解绑</button>
                  </div>
                  <div class="kv-grid">
                    <div class="kv"><div class="kv-k">设备名称</div><div class="kv-v">{{ dev.name || '-' }}</div></div>
                    <div class="kv"><div class="kv-k">型号 / 系统</div><div class="kv-v">{{ dev.model || '-' }} · {{ dev.os || '-' }}</div></div>
                    <div class="kv"><div class="kv-k">版本</div><div class="kv-v">{{ dev.version || '-' }}</div></div>
                    <div class="kv"><div class="kv-k">绑定时间</div><div class="kv-v">{{ fmtTS(dev.bound_at) }}</div></div>
                    <div class="kv"><div class="kv-k">最近在线</div><div class="kv-v">{{ fmtTS(dev.last_seen) }}</div></div>
                    <div class="kv"><div class="kv-k">校验次数</div><div class="kv-v">{{ dev.verify_count }}</div></div>
                    <div class="kv"><div class="kv-k">最近 IP</div><div class="kv-v mono">{{ dev.last_ip || '-' }}</div></div>
                  </div>
                </div>
              </div>
              <div v-else class="empty" style="padding:18px">尚未绑定设备</div>
              <div class="divider"></div>
              <div class="card-head" style="margin-bottom:10px"><div class="card-title" style="font-size:13.5px"><span class="bar-accent"></span>操作记录</div></div>
              <div v-if="detail.logs.length" class="timeline">
                <div v-for="l in detail.logs" :key="l.id" class="tl-item">
                  <div class="tl-title">{{ actionLabel(l.action) }} <span class="muted">· {{ l.detail || '-' }}</span></div>
                  <div class="tl-time">{{ fmtTS(l.ts) }} <span v-if="l.ip">· {{ l.ip }}</span> <span v-if="l.actor">· {{ l.actor }}</span></div>
                </div>
              </div>
              <div v-else class="empty" style="padding:18px">暂无操作记录</div>
              <div v-if="canWrite" class="row" style="margin-top:16px">
                <button class="btn btn-soft btn-sm" @click="openRenew([detail.card.key], true, detail.card.key)">续期</button>
                <button class="btn btn-ghost btn-sm" @click="openLimit(detail.card)">调整上限</button>
                <button v-if="detail.card.status === 'revoked'" class="btn btn-ghost btn-sm" @click="singleAction(detail.card, 'enable')">启用</button>
                <button v-else class="btn btn-danger btn-sm" @click="singleAction(detail.card, 'revoke')">停用</button>
                <button v-if="detail.card.bound_device" class="btn btn-ghost btn-sm" @click="singleAction(detail.card, 'reset')">解除绑定</button>
              </div>
            </template>
          </div>
        </div>
      </Transition>
    </Teleport>
  </div>
</template>

<style scoped>
.slide-enter-active, .slide-leave-active { transition: transform .22s ease; }
.slide-enter-from, .slide-leave-to { transform: translateX(100%); }
</style>
