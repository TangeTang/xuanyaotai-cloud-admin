<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import Icon from '../components/Icon.vue'
import { get } from '../api'
import { hasPerm } from '../store'
import { fmtTS, actionLabel, cardStatusMeta, pct } from '../utils'

const router = useRouter()
const loading = ref(true)
const data = ref(null)
const apps = ref([])
const appFilter = ref('')
const hoverIdx = ref(-1)

const STAT_META = [
  { key: 'total', label: '卡密总数', icon: 'card', cls: 'c-blue', sub: (s) => `今日新增 ${s.today_created}` },
  { key: 'unused', label: '未激活', icon: 'key', cls: 'c-cyan', sub: () => '可发放 / 可销售' },
  { key: 'used', label: '已激活', icon: 'zap', cls: 'c-green', sub: (s) => `今日激活 ${s.today_activated}` },
  { key: 'today_verified', label: '今日校验', icon: 'shield', cls: 'c-purple', sub: () => '在线验证请求次数' },
  { key: 'expiring_7d', label: '7 天内到期', icon: 'clock', cls: 'c-yellow', sub: () => '建议提醒续费' },
  { key: 'expired', label: '已过期', icon: 'ban', cls: 'c-yellow', sub: () => '可通过续期恢复' },
  { key: 'devices_online', label: '在线设备', icon: 'device', cls: 'c-green', sub: (s) => `设备总数 ${s.devices_total} · 封禁 ${s.devices_blocked}` },
  { key: 'revoked', label: '已停用', icon: 'lock', cls: 'c-red', sub: () => '禁用中的卡密' }
]

const stats = computed(() => data.value?.stats || {})
const trends = computed(() => data.value?.trends || [])
const planStats = computed(() => data.value?.plan_stats || [])
const appStats = computed(() => data.value?.app_stats || [])
const recent = computed(() => data.value?.recent_logs || [])

// ---------- trend chart geometry ----------
const W = 760
const H = 250
const PL = 34
const PR = 16
const PT = 18
const PB = 30
const SERIES = [
  { key: 'created', label: '新增卡密', color: '#94a3b8' },
  { key: 'activated', label: '激活数', color: '#2563eb' },
  { key: 'verified', label: '校验数', color: '#f59e0b' }
]
const chart = computed(() => {
  const rows = trends.value
  const n = rows.length || 1
  let max = 4
  rows.forEach((r) => SERIES.forEach((s) => { if (r[s.key] > max) max = r[s.key] }))
  max = Math.ceil(max / 4) * 4
  const x = (i) => PL + (i * (W - PL - PR)) / Math.max(1, n - 1)
  const y = (v) => PT + (1 - v / max) * (H - PT - PB)
  const grid = [0, 0.25, 0.5, 0.75, 1].map((f) => ({ y: y(max * f), v: Math.round(max * f) }))
  const lines = SERIES.map((s) => {
    const pts = rows.map((r, i) => [x(i), y(r[s.key])])
    const path = pts.map((p, i) => (i ? 'L' : 'M') + p[0].toFixed(1) + ' ' + p[1].toFixed(1)).join(' ')
    const area = path + ` L ${pts[pts.length - 1][0].toFixed(1)} ${y(0)} L ${pts[0][0].toFixed(1)} ${y(0)} Z`
    return { ...s, path, area, pts }
  })
  return { x, y, grid, lines, rows, max, colW: (W - PL - PR) / Math.max(1, n - 1) }
})
const hoverRow = computed(() => (hoverIdx.value >= 0 ? trends.value[hoverIdx.value] : null))

// ---------- donut ----------
const PALETTE = ['#2563eb', '#38bdf8', '#0c1b33', '#60a5fa', '#f59e0b', '#8b5cf6', '#14b8a6', '#94a3b8']
const donut = computed(() => {
  const items = planStats.value.map((p, i) => ({ ...p, color: PALETTE[i % PALETTE.length] }))
  const total = items.reduce((a, b) => a + b.total, 0) || 1
  const R = 52
  const C = 2 * Math.PI * R
  let acc = 0
  const segs = items.map((it) => {
    const len = (it.total / total) * C
    const seg = { ...it, dash: `${Math.max(0, len - 2)} ${C}`, offset: -acc }
    acc += len
    return seg
  })
  return { items, total: total === 1 && !planStats.value.length ? 0 : planStats.value.reduce((a, b) => a + b.total, 0), segs, R, C }
})
const maxApp = computed(() => Math.max(1, ...appStats.value.map((a) => a.total)))

function planUsedPct(p) {
  return pct(p.used, p.total)
}

async function load() {
  loading.value = true
  try {
    data.value = await get('/overview', { app_id: appFilter.value })
  } catch (e) {
    loading.value = false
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

onMounted(() => {
  loadApps()
  load()
})
</script>

<template>
  <div>
    <div class="row between mb-12" style="margin-bottom:16px">
      <div class="row">
        <div class="seg">
          <button :class="{ active: appFilter === '' }" @click="appFilter = ''; load()">全部应用</button>
          <button v-for="a in apps" :key="a.app_id" :class="{ active: appFilter === a.app_id }" @click="appFilter = a.app_id; load()">{{ a.name }}</button>
        </div>
      </div>
      <div class="row">
        <button class="btn btn-ghost btn-sm" @click="load"><Icon name="refresh" :size="14" /> 刷新数据</button>
        <button class="btn btn-sm" @click="router.push({ path: '/cards', query: { new: '1' } })"><Icon name="plus" :size="15" /> 生成卡密</button>
      </div>
    </div>

    <div v-if="loading && !data" class="card loading-row"><span class="spinner"></span> 正在加载运营数据…</div>

    <template v-else>
      <div class="stats" style="margin-bottom:16px">
        <div v-for="m in STAT_META" :key="m.key" class="stat-card">
          <div class="stat-top">
            <div class="stat-label">{{ m.label }}</div>
            <div class="stat-icon"><Icon :name="m.icon" :size="17" /></div>
          </div>
          <div class="stat-value" :class="m.cls">{{ stats[m.key] ?? 0 }}</div>
          <div class="stat-sub">{{ m.sub(stats) }}</div>
        </div>
      </div>

      <div class="grid cols-2" style="grid-template-columns: 1.55fr 1fr; margin-bottom:16px" id="dash-row-1">
        <div class="card" style="position:relative">
          <div class="card-head">
            <div>
              <div class="card-title"><span class="bar-accent"></span>近 14 天授权趋势</div>
              <div class="card-sub">新增卡密、激活与在线校验的每日变化</div>
            </div>
            <div class="legend">
              <span v-for="s in SERIES" :key="s.key"><i :style="{ background: s.color }"></i>{{ s.label }}</span>
            </div>
          </div>
          <div class="chart-box" style="position:relative">
            <svg :viewBox="`0 0 ${W} ${H}`" @mouseleave="hoverIdx = -1">
              <defs>
                <linearGradient id="areaCyan" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0" stop-color="#3b82f6" stop-opacity=".26" />
                  <stop offset="1" stop-color="#93c5fd" stop-opacity="0" />
                </linearGradient>
              </defs>
              <g v-for="g in chart.grid" :key="g.y">
                <line :x1="PL" :x2="W - PR" :y1="g.y" :y2="g.y" stroke="rgba(12,27,51,.10)" stroke-width="1" stroke-dasharray="3 5" />
                <text :x="PL - 8" :y="g.y + 4" text-anchor="end" fill="#64748b" font-size="10">{{ g.v }}</text>
              </g>
              <path v-for="l in chart.lines" :key="'a' + l.key" :d="l.area" fill="url(#areaCyan)" v-show="l.key === 'activated'" />
              <path v-for="l in chart.lines" :key="l.key" :d="l.path" fill="none" :stroke="l.color" stroke-width="2.2" stroke-linejoin="round" stroke-linecap="round" />
              <g v-for="l in chart.lines" :key="'p' + l.key">
                <circle v-for="(p, i) in l.pts" :key="i" :cx="p[0]" :cy="p[1]" r="2.8" :fill="l.key === 'verified' ? '#ffffff' : l.color" :stroke="l.color" stroke-width="1.8" v-show="hoverIdx === i || l.key === 'activated'" />
              </g>
              <line v-if="hoverIdx >= 0" :x1="chart.x(hoverIdx)" :x2="chart.x(hoverIdx)" y1="12" :y2="H - PB" stroke="rgba(37,99,235,.42)" stroke-width="1" stroke-dasharray="3 4" />
              <text v-for="(r, i) in chart.rows" :key="'x' + i" :x="chart.x(i)" :y="H - 8" text-anchor="middle" fill="#64748b" font-size="10">{{ r.date }}</text>
              <rect v-for="(r, i) in chart.rows" :key="'h' + i" :x="chart.x(i) - chart.colW / 2" y="10" :width="chart.colW" :height="H - PT - PB + 6" fill="transparent" @mouseenter="hoverIdx = i" />
            </svg>
            <div v-if="hoverRow" class="chart-tip" :style="{ left: Math.min(88, Math.max(8, (chart.x(hoverIdx) / W) * 100)) + '%' }">
              <div class="strong" style="margin-bottom:4px">{{ hoverRow.date }}</div>
              <div v-for="s in SERIES" :key="s.key" class="row" style="gap:6px;font-size:11.5px">
                <i :style="{ width: '7px', height: '7px', borderRadius: '50%', background: s.color, display: 'inline-block' }"></i>
                <span class="muted">{{ s.label }}</span>
                <span class="strong" style="margin-left:auto">{{ hoverRow[s.key] }}</span>
              </div>
            </div>
          </div>
        </div>

        <div class="card">
          <div class="card-head">
            <div>
              <div class="card-title"><span class="bar-accent"></span>套餐发放分布</div>
              <div class="card-sub">按套餐统计卡密数量与激活情况</div>
            </div>
          </div>
          <div v-if="!planStats.length" class="empty">暂无卡密数据</div>
          <div v-else class="donut-wrap">
            <svg width="150" height="150" viewBox="0 0 150 150" style="flex-shrink:0">
              <circle cx="75" cy="75" :r="donut.R" fill="none" stroke="rgba(12,27,51,.08)" stroke-width="16" />
              <circle v-for="s in donut.segs" :key="s.plan_name" cx="75" cy="75" :r="donut.R" fill="none" :stroke="s.color" stroke-width="16"
                :stroke-dasharray="s.dash" :stroke-dashoffset="s.offset" transform="rotate(-90 75 75)" stroke-linecap="round" />
              <text x="75" y="72" text-anchor="middle" class="donut-center">{{ donut.total }}</text>
              <text x="75" y="90" text-anchor="middle" class="donut-sub">卡密总量</text>
            </svg>
            <div class="dist-list">
              <div v-for="s in donut.items" :key="s.plan_name" class="dist-item">
                <i :style="{ width: '9px', height: '9px', borderRadius: '3px', background: s.color, flexShrink: 0 }"></i>
                <span class="name">{{ s.plan_name }}</span>
                <span class="val">{{ s.total }} 张 · {{ planUsedPct(s) }}%</span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div class="grid cols-2" style="grid-template-columns: 1fr 1.55fr" id="dash-row-2">
        <div class="card">
          <div class="card-head">
            <div>
              <div class="card-title"><span class="bar-accent"></span>应用授权分布</div>
              <div class="card-sub">各应用的卡密发放与活跃绑定</div>
            </div>
          </div>
          <div v-if="!appStats.length" class="empty">暂无应用数据</div>
          <div v-for="a in appStats" :key="a.app_id" style="margin-bottom:13px">
            <div class="row between" style="font-size:12.5px">
              <span><span class="note-dot"></span>{{ a.name }} <span class="code-tag" style="margin-left:4px">{{ a.app_id }}</span></span>
              <span class="muted">{{ a.active }} 活跃 / {{ a.total }} 张</span>
            </div>
            <div class="mini-bar"><i :style="{ width: Math.max(4, (a.total / maxApp) * 100) + '%' }"></i></div>
          </div>
          <div class="divider"></div>
          <div class="row between">
            <div class="small muted">运行状态</div>
            <span class="badge" :class="data?.system?.maintenance ? 'warn' : 'ok'">{{ data?.system?.maintenance ? '维护模式' : '正常运行' }}</span>
          </div>
          <div class="row between" style="margin-top:8px">
            <div class="small muted">离线租约公钥 ID</div>
            <span class="mono small">{{ data?.system?.key_id || '-' }}</span>
          </div>
          <div class="row between" style="margin-top:8px">
            <div class="small muted">租约时长</div>
            <span class="small">{{ data?.system?.lease_ttl_hours || 72 }} 小时</span>
          </div>
        </div>

        <div class="card">
          <div class="card-head">
            <div>
              <div class="card-title"><span class="bar-accent"></span>最近动态</div>
              <div class="card-sub">最新的激活、校验与管理操作</div>
            </div>
            <button class="btn btn-ghost btn-sm" @click="router.push('/logs')">查看全部 <Icon name="chevron" :size="13" style="transform:rotate(-90deg)" /></button>
          </div>
          <div class="table-wrap">
            <table class="tbl">
              <thead>
                <tr><th>时间</th><th>事件</th><th>卡密</th><th class="hide-sm">设备 / IP</th><th>详情</th></tr>
              </thead>
              <tbody>
                <tr v-for="l in recent" :key="l.id">
                  <td class="muted nowrap mono small">{{ fmtTS(l.ts) }}</td>
                  <td class="nowrap"><span class="badge" :class="l.action.includes('fail') ? 'bad' : (l.action === 'activate' || l.action === 'verify') ? 'ok' : 'info'">{{ actionLabel(l.action) }}</span></td>
                  <td class="nowrap"><span v-if="l.card_key" class="key-pill">{{ l.card_key }}</span><span v-else class="dim">-</span></td>
                  <td class="hide-sm nowrap mono small muted">{{ l.device || '-' }}<span v-if="l.ip"> · {{ l.ip }}</span></td>
                  <td class="small muted">{{ l.detail || '-' }}</td>
                </tr>
                <tr v-if="!recent.length"><td colspan="5"><div class="empty">暂无动态记录</div></td></tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.chart-tip {
  position: absolute; top: 12px; transform: translateX(-50%);
  min-width: 142px; padding: 9px 11px; border-radius: 14px;
  background: rgba(255, 255, 255, .96); border: 1px solid rgba(12, 27, 51, .1); color: var(--ink);
  box-shadow: 0 18px 42px rgba(21, 55, 110, .16); pointer-events: none; font-size: 12px;
  backdrop-filter: blur(18px);
}
.chart-tip .muted { color: var(--muted); }
.chart-tip .strong { color: var(--ink); }
@media (max-width: 1080px) {
  #dash-row-1, #dash-row-2 { grid-template-columns: minmax(0, 1fr) !important; }
  #dash-row-1 > *, #dash-row-2 > * { min-width: 0; width: 100%; max-width: 100%; }
}
</style>
