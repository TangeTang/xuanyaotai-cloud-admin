<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import { get } from '../api'
import { toast } from '../ui'

const apps = ref([])
const loading = ref(false)
const data = ref(null)
const filters = reactive({ app_id: '', days: 30 })
const metric = ref('verifies')

const METRICS = [
  { key: 'verifies', label: '校验次数', color: '#2563eb' },
  { key: 'active_devices', label: '活跃设备', color: '#7c3aed' },
  { key: 'activated', label: '新激活', color: '#16a34a' },
  { key: 'created', label: '新增卡密', color: '#d97706' },
  { key: 'new_devices', label: '新增设备', color: '#0891b2' }
]
const currentMetric = computed(() => METRICS.find((m) => m.key === metric.value) || METRICS[0])

async function loadApps() {
  try {
    const d = await get('/apps')
    apps.value = d.items || []
  } catch (e) {}
}

async function load() {
  loading.value = true
  try {
    const d = await get('/analytics', { app_id: filters.app_id, days: filters.days })
    data.value = d
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}

const summary = computed(() => data.value?.summary || {})
const retention = computed(() => data.value?.retention || {})

const W = 760
const H = 214
const PL = 40
const PR = 14
const PT = 14
const PB = 28
const chart = computed(() => {
  const daily = data.value?.daily || []
  const vals = daily.map((d) => Number(d[metric.value] || 0))
  const n = vals.length || 1
  const rawMax = Math.max(...vals, 1)
  const rough = rawMax / 4
  const mag = Math.pow(10, Math.floor(Math.log10(Math.max(rough, 1))))
  let step = mag
  for (const m of [1, 2, 5, 10]) {
    if (mag * m >= rough) { step = mag * m; break }
  }
  const top = step * 4
  const xOf = (i) => PL + (n <= 1 ? 0 : (i * (W - PL - PR)) / (n - 1))
  const yOf = (v) => PT + (1 - v / top) * (H - PT - PB)
  const pts = vals.map((v, i) => [xOf(i), yOf(v)])
  const line = pts.map((p) => `${p[0].toFixed(1)},${p[1].toFixed(1)}`).join(' ')
  const area = pts.length
    ? `M${pts[0][0].toFixed(1)},${(H - PB).toFixed(1)} L` + pts.map((p) => `${p[0].toFixed(1)},${p[1].toFixed(1)}`).join(' L') + ` L${pts[pts.length - 1][0].toFixed(1)},${(H - PB).toFixed(1)} Z`
    : ''
  const yTicks = [0, 1, 2, 3, 4].map((k) => ({ v: k * step, y: yOf(k * step) }))
  const idxSet = new Set()
  const count = Math.min(6, n)
  for (let k = 0; k < count; k++) idxSet.add(Math.round((k * (n - 1)) / Math.max(count - 1, 1)))
  const xTicks = [...idxSet].map((i) => ({ x: xOf(i), label: daily[i]?.label || '' }))
  const maxIdx = vals.reduce((best, v, i) => (v > vals[best] ? i : best), 0)
  return { line, area, yTicks, xTicks, vals, maxIdx, maxVal: vals[maxIdx] || 0, top, daily }
})

const funnelSteps = computed(() => {
  const f = data.value?.funnel || []
  const max = Math.max(...f.map((x) => Number(x.value) || 0), 1)
  return f.map((x) => ({ ...x, pct: Math.round(((Number(x.value) || 0) * 100) / max) }))
})
const maxVersionTotal = computed(() => Math.max(...(data.value?.versions || []).map((v) => Number(v.total) || 0), 1))
const maxOsTotal = computed(() => Math.max(...(data.value?.os || []).map((v) => Number(v.total) || 0), 1))
const maxPlanTotal = computed(() => Math.max(...(data.value?.plans || []).map((v) => Number(v.total) || 0), 1))
const appName = computed(() => {
  if (!filters.app_id) return '全部应用'
  const a = apps.value.find((x) => x.app_id === filters.app_id)
  return a ? a.name : filters.app_id
})

function fmtRate(v) {
  return (Number(v) || 0).toFixed(1) + '%'
}

onMounted(async () => {
  await loadApps()
  await load()
})
</script>

<template>
  <div>
    <div class="row between" style="margin-bottom:16px;gap:12px;flex-wrap:wrap">
      <div class="row" style="gap:8px;flex-wrap:wrap">
        <select class="select" style="width:auto;min-width:150px" v-model="filters.app_id" @change="load">
          <option value="">全部应用</option>
          <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
        </select>
        <select class="select" style="width:auto;min-width:110px" v-model.number="filters.days" @change="load">
          <option :value="7">近 7 天</option>
          <option :value="14">近 14 天</option>
          <option :value="30">近 30 天</option>
          <option :value="90">近 90 天</option>
        </select>
        <span class="badge plain info">{{ appName }}</span>
      </div>
      <button class="btn btn-ghost btn-sm" @click="load"><Icon name="refresh" :size="14" /> 刷新</button>
    </div>

    <div v-if="!data && loading" class="card" style="padding:40px"><div class="loading-row"><span class="spinner"></span> 正在统计…</div></div>

    <template v-else-if="data">
      <!-- KPI -->
      <div class="kpi-grid">
        <div class="card kpi">
          <div class="small dim">新增卡密</div>
          <div class="kpi-num">{{ summary.new_cards }}</div>
          <div class="small dim">周期激活率 <b style="color:#16a34a">{{ fmtRate(summary.period_activation_rate) }}</b></div>
        </div>
        <div class="card kpi">
          <div class="small dim">完成激活</div>
          <div class="kpi-num" style="color:#16a34a">{{ summary.new_activated }}</div>
          <div class="small dim">累计已激活 {{ summary.cards_activated }} / {{ summary.cards_total }}（{{ fmtRate(summary.overall_activation_rate) }}）</div>
        </div>
        <div class="card kpi">
          <div class="small dim">已校验卡密</div>
          <div class="kpi-num">{{ summary.active_cards }}</div>
          <div class="small dim">周期校验 {{ summary.verifies }} 次</div>
        </div>
        <div class="card kpi">
          <div class="small dim">活跃设备</div>
          <div class="kpi-num" style="color:#7c3aed">{{ summary.active_devices }}</div>
          <div class="small dim">新增设备 {{ summary.new_devices }} · 在线 {{ summary.devices_online }}</div>
        </div>
      </div>
      <div class="mini-grid">
        <div class="card mini"><span class="dim">设备总数</span><b>{{ summary.devices_total }}</b></div>
        <div class="card mini"><span class="dim">当前在线</span><b>{{ summary.devices_online }}</b></div>
        <div class="card mini"><span class="dim">7 天内到期</span><b>{{ summary.cards_expiring_7d }}</b></div>
        <div class="card mini"><span class="dim">已停用卡密</span><b>{{ summary.cards_revoked }}</b></div>
        <div class="card mini"><span class="dim">周期告警</span><b :style="{ color: summary.alerts_open > 0 ? '#dc2626' : 'inherit' }">{{ summary.alerts_period }} <small class="dim">/ 待处理 {{ summary.alerts_open }}</small></b></div>
      </div>

      <!-- trend -->
      <div class="card" style="padding:16px 18px;margin-bottom:16px">
        <div class="row between" style="margin-bottom:10px;gap:10px;flex-wrap:wrap">
          <div class="card-title" style="font-size:14px"><span class="bar-accent"></span>{{ appName }} · 每日趋势</div>
          <div class="row" style="gap:6px;flex-wrap:wrap">
            <button v-for="m in METRICS" :key="m.key" class="btn btn-xs" :class="metric === m.key ? 'btn-soft' : 'btn-ghost'" @click="metric = m.key">{{ m.label }}</button>
          </div>
        </div>
        <div style="overflow-x:auto">
          <svg :viewBox="`0 0 ${W} ${H}`" style="width:100%;min-width:560px;height:auto;display:block" role="img" :aria-label="appName + currentMetric.label + '趋势'">
            <g v-for="t in chart.yTicks" :key="t.v">
              <line :x1="PL" :x2="W - PR" :y1="t.y" :y2="t.y" stroke="#e2e8f0" stroke-width="1" stroke-dasharray="3 4" />
              <text :x="PL - 8" :y="t.y + 3.5" text-anchor="end" font-size="10" fill="#94a3b8">{{ t.v }}</text>
            </g>
            <path v-if="chart.area" :d="chart.area" :fill="currentMetric.color" opacity="0.1" />
            <polyline v-if="chart.line" :points="chart.line" fill="none" :stroke="currentMetric.color" stroke-width="2.4" stroke-linejoin="round" stroke-linecap="round" />
            <template v-for="(t, i) in chart.xTicks" :key="i">
              <text :x="t.x" :y="H - 8" text-anchor="middle" font-size="10" fill="#94a3b8">{{ t.label }}</text>
            </template>
            <circle v-if="chart.vals.length" :cx="PL + (chart.maxIdx * (W - PL - PR)) / Math.max(chart.vals.length - 1, 1)" :cy="PT + (1 - chart.maxVal / chart.top) * (H - PT - PB)" r="3.6" :fill="currentMetric.color" stroke="#fff" stroke-width="1.5" />
          </svg>
        </div>
        <div class="small dim" style="margin-top:4px">峰值 {{ chart.maxVal }} {{ currentMetric.label }} · 数据按北京时间自然日统计</div>
      </div>

      <div class="grid-two">
        <!-- funnel -->
        <div class="card" style="padding:16px 18px">
          <div class="card-title" style="font-size:14px;margin-bottom:14px"><span class="bar-accent"></span>激活漏斗（{{ filters.days }} 天）</div>
          <div v-for="(s, i) in funnelSteps" :key="s.key" class="funnel-row">
            <div class="row between">
              <span><b>{{ i + 1 }}. {{ s.label }}</b></span>
              <span class="mono">{{ s.value }}</span>
            </div>
            <div class="funnel-track"><div class="funnel-fill" :style="{ width: Math.max(s.pct, 2) + '%', background: ['#0B1B3A', '#143A86', '#2E7BF6'][i] || '#5E6E8C' }"></div></div>
          </div>
          <div class="divider" style="margin:16px 0"></div>
          <div class="card-title" style="font-size:14px;margin-bottom:12px"><span class="bar-accent"></span>设备留存（近似）</div>
          <div style="display:grid;grid-template-columns:1fr 1fr;gap:12px">
            <div class="ret-card">
              <div class="small dim">次日留存 D1</div>
              <div class="ret-num">{{ fmtRate(retention.d1_rate) }}</div>
              <div class="small dim">{{ retention.d1_retained || 0 }} / {{ retention.d1_eligible || 0 }} 台设备</div>
            </div>
            <div class="ret-card">
              <div class="small dim">7 日留存 D7</div>
              <div class="ret-num">{{ fmtRate(retention.d7_rate) }}</div>
              <div class="small dim">{{ retention.d7_retained || 0 }} / {{ retention.d7_eligible || 0 }} 台设备</div>
            </div>
          </div>
          <div class="small dim" style="margin-top:10px">留存按设备首次出现时间与最近一次活跃时间估算，仅统计周期内首次出现的设备。</div>
        </div>

        <!-- versions -->
        <div class="card" style="padding:16px 18px">
          <div class="card-title" style="font-size:14px;margin-bottom:14px"><span class="bar-accent"></span>版本分布</div>
          <div v-if="(data.versions || []).length">
            <div v-for="v in data.versions" :key="v.version" style="margin-bottom:10px">
              <div class="row between small">
                <span class="mono">{{ v.version }}</span>
                <span class="dim">{{ v.total }} 台 · 在线 {{ v.online }}</span>
              </div>
              <div class="bar-track"><div class="bar-fill" :style="{ width: Math.max((v.total / maxVersionTotal) * 100, 2) + '%' }"></div></div>
            </div>
          </div>
          <div v-else class="empty" style="padding:16px">暂无设备数据</div>
          <div class="divider" style="margin:14px 0"></div>
          <div class="card-title" style="font-size:14px;margin-bottom:12px"><span class="bar-accent"></span>系统平台分布</div>
          <div v-if="(data.os || []).length">
            <div v-for="o in data.os" :key="o.os" style="margin-bottom:9px">
              <div class="row between small"><span>{{ o.os }}</span><span class="dim">{{ o.total }} 台 · 在线 {{ o.online }}</span></div>
              <div class="bar-track"><div class="bar-fill purple" :style="{ width: Math.max((o.total / maxOsTotal) * 100, 2) + '%' }"></div></div>
            </div>
          </div>
          <div v-else class="empty" style="padding:12px">暂无数据</div>
        </div>
      </div>

      <!-- plans -->
      <div class="card" style="padding:16px 18px;margin-top:16px">
        <div class="card-title" style="font-size:14px;margin-bottom:14px"><span class="bar-accent"></span>套餐使用分布（{{ appName }}）</div>
        <div v-if="(data.plans || []).length" class="plan-grid">
          <div v-for="p in data.plans" :key="p.plan" class="plan-item">
            <div class="row between small">
              <b>{{ p.plan }}</b>
              <span class="dim">已用 {{ p.used }} / 共 {{ p.total }}（{{ p.total ? Math.round((p.used * 100) / p.total) : 0 }}%）</span>
            </div>
            <div class="bar-track"><div class="bar-fill" :style="{ width: Math.max((p.total / maxPlanTotal) * 100, 2) + '%' }"></div></div>
          </div>
        </div>
        <div v-else class="empty" style="padding:16px">暂无套餐数据</div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.kpi-grid { display: grid; grid-template-columns: repeat(4, 1fr); gap: 14px; margin-bottom: 12px; }
.kpi { padding: 16px 18px; }
.kpi-num { font-size: 28px; font-weight: 800; letter-spacing: -.02em; margin: 4px 0 2px; }
.mini-grid { display: grid; grid-template-columns: repeat(5, 1fr); gap: 12px; margin-bottom: 16px; }
.mini { padding: 11px 14px; display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: 12.5px; }
.mini b { font-size: 16px; }
.grid-two { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; }
.funnel-row { margin-bottom: 13px; }
.funnel-track { height: 9px; border-radius: 99px; background: var(--mist, #f1f5f9); overflow: hidden; margin-top: 6px; }
.funnel-fill { height: 100%; border-radius: 99px; transition: width .4s ease; }
.ret-card { border: 1px solid var(--line); border-radius: 12px; padding: 12px 14px; background: #fafcff; }
.ret-num { font-size: 24px; font-weight: 800; margin: 2px 0; color: #143a86; }
.bar-track { height: 8px; border-radius: 99px; background: var(--mist, #f1f5f9); overflow: hidden; margin-top: 5px; }
.bar-fill { height: 100%; border-radius: 99px; background: linear-gradient(90deg, #143a86, #2e7bf6); }
.bar-fill.purple { background: linear-gradient(90deg, #6d28d9, #a78bfa); }
.plan-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 14px 26px; }
@media (max-width: 1000px) {
  .kpi-grid { grid-template-columns: repeat(2, 1fr); }
  .mini-grid { grid-template-columns: repeat(2, 1fr); }
  .grid-two, .plan-grid { grid-template-columns: 1fr; }
}
</style>
