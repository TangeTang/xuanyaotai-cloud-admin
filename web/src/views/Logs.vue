<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Pagination from '../components/Pagination.vue'
import { get } from '../api'
import { toast } from '../ui'
import { fmtTS, actionLabel } from '../utils'

const apps = ref([])
const items = ref([])
const total = ref(0)
const actions = ref([])
const loading = ref(false)
const appMap = computed(() => Object.fromEntries(apps.value.map((a) => [a.app_id, a.name])))

const filters = reactive({
  action: '',
  q: '',
  app_id: '',
  fromDate: '',
  toDate: '',
  page: 1,
  page_size: 30
})

function toTs(dateStr, endOfDay) {
  if (!dateStr) return ''
  const d = new Date(dateStr + 'T' + (endOfDay ? '23:59:59' : '00:00:00'))
  if (isNaN(d.getTime())) return ''
  return Math.floor(d.getTime() / 1000)
}

function badgeClass(action) {
  if (action.includes('fail')) return 'bad'
  if (['activate', 'verify', 'lease'].includes(action)) return 'ok'
  if (['revoke', 'delete', 'device_block', 'command_create', 'apikey_revoke'].includes(action)) return 'warn'
  return 'info'
}

async function load() {
  loading.value = true
  try {
    const d = await get('/logs', {
      action: filters.action,
      q: filters.q,
      app_id: filters.app_id,
      from: toTs(filters.fromDate, false),
      to: toTs(filters.toDate, true),
      page: filters.page,
      page_size: filters.page_size
    })
    items.value = d.items || []
    total.value = d.total || 0
    actions.value = d.actions || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
function applyFilters() {
  filters.page = 1
  load()
}
function resetFilters() {
  filters.action = ''
  filters.q = ''
  filters.app_id = ''
  filters.fromDate = ''
  filters.toDate = ''
  filters.page = 1
  load()
}
function changePage(p) {
  filters.page = p
  load()
}
async function loadApps() {
  try {
    const d = await get('/apps')
    apps.value = d.items || []
  } catch (e) {}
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
        <div class="search-wrap grow" style="min-width:200px">
          <Icon name="search" :size="15" />
          <input class="input search" v-model.trim="filters.q" placeholder="搜索卡密 / 设备 / IP / 详情 / 操作者" @keyup.enter="applyFilters" />
        </div>
        <select class="select" v-model="filters.action" @change="applyFilters">
          <option value="">全部事件</option>
          <option v-for="a in actions" :key="a" :value="a">{{ actionLabel(a) }}（{{ a }}）</option>
        </select>
        <select class="select" v-model="filters.app_id" @change="applyFilters">
          <option value="">全部应用</option>
          <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
        </select>
        <input class="input" type="date" v-model="filters.fromDate" @change="applyFilters" title="开始日期" />
        <input class="input" type="date" v-model="filters.toDate" @change="applyFilters" title="结束日期" />
        <button class="btn btn-ghost btn-sm" @click="applyFilters"><Icon name="search" :size="14" /> 查询</button>
        <button class="btn btn-ghost btn-sm" @click="resetFilters">重置</button>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr>
              <th>时间</th>
              <th>事件</th>
              <th>卡密 / 设备</th>
              <th class="hide-sm">IP</th>
              <th>详情</th>
              <th class="hide-sm">操作者</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td colspan="6"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="l in items" :key="l.id">
                <td class="small muted nowrap mono">{{ fmtTS(l.ts, true) }}</td>
                <td class="nowrap">
                  <span class="badge" :class="badgeClass(l.action)">{{ actionLabel(l.action) }}</span>
                  <div class="dim mono" style="font-size:10.5px;margin-top:2px">{{ l.action }}</div>
                </td>
                <td>
                  <div v-if="l.card_key"><span class="key-pill">{{ l.card_key }}</span></div>
                  <div v-if="l.device" class="mono small dim" style="margin-top:3px">{{ l.device }}</div>
                  <span v-if="!l.card_key && !l.device" class="dim">-</span>
                </td>
                <td class="hide-sm mono small muted">{{ l.ip || '-' }}</td>
                <td class="small" style="max-width:340px;word-break:break-all">{{ l.detail || '-' }}</td>
                <td class="hide-sm small muted nowrap">{{ l.actor || '-' }}</td>
              </tr>
              <tr v-if="!items.length">
                <td colspan="6"><div class="empty"><Icon name="logs" :size="30" /><div>暂无日志记录</div></div></td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
      <Pagination :page="filters.page" :page-size="filters.page_size" :total="total" @update:page="changePage" />
    </div>
  </div>
</template>
