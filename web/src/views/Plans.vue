<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { get, post } from '../api'
import { hasPerm } from '../store'
import { toast, confirmDialog } from '../ui'
import { fmtTS } from '../utils'

const canConfig = computed(() => hasPerm('config'))
const items = ref([])
const apps = ref([])
const loading = ref(false)
const appMap = computed(() => Object.fromEntries(apps.value.map((a) => [a.app_id, a.name])))

const modalOpen = ref(false)
const busy = ref(false)
const err = ref('')
const form = reactive({ id: 0, app_id: 'default', name: '', days: 30, price: 0, remark: '', status: 1, max_devices: 1, max_concurrent: 0 })

async function load() {
  loading.value = true
  try {
    const [p, a] = await Promise.all([get('/plans'), get('/apps')])
    items.value = p.items || []
    apps.value = a.items || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
function openCreate() {
  Object.assign(form, { id: 0, app_id: apps.value[0]?.app_id || 'default', name: '', days: 30, price: 0, remark: '', status: 1, max_devices: 1, max_concurrent: 0 })
  err.value = ''
  modalOpen.value = true
}
function openEdit(p) {
  Object.assign(form, { id: p.id, app_id: p.app_id, name: p.name, days: p.days, price: p.price, remark: p.remark, status: p.status, max_devices: p.max_devices || 1, max_concurrent: p.max_concurrent || 0 })
  err.value = ''
  modalOpen.value = true
}
async function save() {
  err.value = ''
  if (!form.name.trim()) {
    err.value = '请填写套餐名称'
    return
  }
  if (form.days === '' || form.days === null || Number(form.days) < 0) {
    err.value = '有效天数不能小于 0'
    return
  }
  if (Number(form.max_devices) < 1) {
    err.value = '设备上限至少为 1 台'
    return
  }
  if (Number(form.max_concurrent) < 0) {
    err.value = '并发上限不能小于 0'
    return
  }
  busy.value = true
  try {
    await post('/plans/save', {
      id: form.id || 0,
      app_id: form.app_id,
      name: form.name.trim(),
      days: Number(form.days) || 0,
      price: Number(form.price) || 0,
      remark: form.remark,
      status: form.status ? 1 : 0,
      max_devices: Number(form.max_devices) || 1,
      max_concurrent: Number(form.max_concurrent) || 0
    })
    toast(form.id ? '套餐已更新' : '套餐已创建')
    modalOpen.value = false
    load()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}
async function remove(p) {
  const ok = await confirmDialog({ title: '删除套餐', message: `确定删除套餐「${p.name}」吗？已生成的卡密不受影响。`, okText: '删除', danger: true })
  if (!ok) return
  try {
    await post('/plans/delete', { id: p.id })
    toast('套餐已删除')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="row between" style="margin-bottom:16px">
      <div class="small dim">套餐用于开卡时快速选择时长与定价，共 {{ items.length }} 个</div>
      <div class="row">
        <button class="btn btn-ghost btn-sm" @click="load"><Icon name="refresh" :size="14" /> 刷新</button>
        <button v-if="canConfig" class="btn btn-sm" @click="openCreate"><Icon name="plus" :size="15" /> 新增套餐</button>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr><th>套餐名称</th><th>应用</th><th>有效时长</th><th>设备 / 并发</th><th>价格</th><th class="hide-sm">备注</th><th>状态</th><th class="hide-sm">创建时间</th><th v-if="canConfig" style="text-align:right">操作</th></tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td colspan="9"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="p in items" :key="p.id">
                <td class="strong">{{ p.name }}</td>
                <td><span class="badge plain info">{{ appMap[p.app_id] || p.app_id }}</span></td>
                <td>
                  <span v-if="p.days === 0" class="badge purple plain">长期有效</span>
                  <span v-else>{{ p.days }} 天</span>
                </td>
                <td>
                  <span class="badge plain info">{{ p.max_devices || 1 }} 台设备</span>
                  <span class="badge plain" :class="p.max_concurrent ? 'purple' : 'muted'" style="margin-left:4px">并发 {{ p.max_concurrent ? p.max_concurrent + ' 台' : '不限' }}</span>
                </td>
                <td>{{ p.price > 0 ? '¥ ' + p.price : '未定价' }}</td>
                <td class="hide-sm small muted">{{ p.remark || '-' }}</td>
                <td><span class="badge" :class="p.status ? 'ok' : 'muted'">{{ p.status ? '启用' : '停用' }}</span></td>
                <td class="hide-sm small muted">{{ fmtTS(p.created_at) }}</td>
                <td v-if="canConfig">
                  <div class="actions" style="justify-content:flex-end">
                    <button class="btn btn-ghost btn-xs" @click="openEdit(p)"><Icon name="edit" :size="12" /> 编辑</button>
                    <button class="btn btn-danger btn-xs" @click="remove(p)"><Icon name="trash" :size="12" /></button>
                  </div>
                </td>
              </tr>
              <tr v-if="!items.length"><td colspan="9"><div class="empty"><Icon name="package" :size="30" /><div>暂无套餐</div></div></td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>

    <Modal v-model="modalOpen" :title="form.id ? '编辑套餐' : '新增套餐'" width="480px">
      <div class="form-grid">
        <div class="field">
          <label>所属应用</label>
          <select class="select" v-model="form.app_id">
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
          </select>
        </div>
        <div class="field">
          <label>套餐名称 <span class="req">*</span></label>
          <input class="input" v-model="form.name" maxlength="40" placeholder="例如：月卡" />
        </div>
        <div class="field">
          <label>有效时长（天）</label>
          <input class="input" type="number" min="0" v-model.number="form.days" />
          <span class="form-hint">0 表示长期有效</span>
        </div>
        <div class="field">
          <label>单卡设备上限（台）</label>
          <input class="input" type="number" min="1" max="100" v-model.number="form.max_devices" />
          <span class="form-hint">一张卡密最多可绑定的设备数，默认 1 台</span>
        </div>
        <div class="field">
          <label>同时在线并发上限（台）</label>
          <input class="input" type="number" min="0" max="100" v-model.number="form.max_concurrent" />
          <span class="form-hint">0 表示不额外限制并发，仅受设备上限约束</span>
        </div>
        <div class="field">
          <label>价格（元）</label>
          <input class="input" type="number" min="0" step="0.01" v-model.number="form.price" />
          <span class="form-hint">仅用于展示，支付渠道预留</span>
        </div>
        <div class="field full">
          <label>备注</label>
          <input class="input" v-model="form.remark" maxlength="120" placeholder="套餐说明（选填）" />
        </div>
        <div class="field full">
          <label class="row" style="justify-content:space-between">
            <span>启用状态</span>
            <span class="switch"><input type="checkbox" v-model="form.status" :true-value="1" :false-value="0" /><i></i></span>
          </label>
        </div>
      </div>
      <div v-if="err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ err }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="modalOpen = false">取消</button>
        <button class="btn" :disabled="busy" @click="save">{{ busy ? '保存中…' : '保存套餐' }}</button>
      </template>
    </Modal>
  </div>
</template>
