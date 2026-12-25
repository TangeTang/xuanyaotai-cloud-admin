<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import Icon from '../components/Icon.vue'
import { get, downloadCsv } from '../api'
import { toast, copyText } from '../ui'
import { fmtTS } from '../utils'

const router = useRouter()
const items = ref([])
const apps = ref([])
const appFilter = ref('')
const loading = ref(false)

const appMap = computed(() => Object.fromEntries(apps.value.map((a) => [a.app_id, a.name])))

async function load() {
  loading.value = true
  try {
    const d = await get('/batches', { app_id: appFilter.value })
    items.value = d.items || []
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
function viewCards(b) {
  router.push({ path: '/cards', query: { batch_no: b.batch_no } })
}
async function exportBatch(b) {
  try {
    await downloadCsv('/cards/export', { batch_no: b.batch_no }, `batch_${b.batch_no}.csv`)
    toast('批次导出完成')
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
      <div class="row between">
        <div class="row">
          <select class="select" style="width:180px" v-model="appFilter" @change="load">
            <option value="">全部应用</option>
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
          </select>
          <span class="small dim">共 {{ items.length }} 个批次</span>
        </div>
        <button class="btn btn-ghost btn-sm" @click="load"><Icon name="refresh" :size="14" /> 刷新</button>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr>
              <th>批次号</th>
              <th class="hide-sm">应用</th>
              <th>套餐</th>
              <th>时长</th>
              <th>发放</th>
              <th>已激活</th>
              <th>已停用</th>
              <th class="hide-sm">已过期</th>
              <th class="hide-sm">创建人</th>
              <th>创建时间</th>
              <th style="text-align:right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td colspan="11"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="b in items" :key="b.batch_no">
                <td>
                  <span class="key-pill copy" style="color:#c4b5fd;background:rgba(167,139,250,.08);border-color:rgba(167,139,250,.2)" @click="copyText(b.batch_no)">{{ b.batch_no }}</span>
                  <div v-if="b.note" class="small dim" style="margin-top:3px">{{ b.note }}</div>
                </td>
                <td class="hide-sm">{{ appMap[b.app_id] || b.app_id }}</td>
                <td>{{ b.plan_name || '自定义' }}</td>
                <td class="small">{{ b.days === 0 ? '长期有效' : b.days + ' 天' }}</td>
                <td class="strong">{{ b.total }}</td>
                <td><span class="c-green strong">{{ b.used }}</span></td>
                <td><span :class="b.revoked ? 'c-red strong' : 'dim'">{{ b.revoked }}</span></td>
                <td class="hide-sm"><span :class="b.expired ? 'c-yellow strong' : 'dim'">{{ b.expired }}</span></td>
                <td class="hide-sm small muted">{{ b.created_by || '-' }}</td>
                <td class="small muted nowrap">{{ fmtTS(b.created_at) }}</td>
                <td>
                  <div class="actions" style="justify-content:flex-end">
                    <button class="btn btn-ghost btn-xs" @click="viewCards(b)">查看卡密</button>
                    <button class="btn btn-ghost btn-xs" @click="exportBatch(b)"><Icon name="download" :size="12" /> 导出</button>
                  </div>
                </td>
              </tr>
              <tr v-if="!items.length">
                <td colspan="11"><div class="empty"><Icon name="layers" :size="30" /><div>暂无批次记录，生成或导入卡密后会自动创建批次</div></div></td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
