<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { get, post } from '../api'
import { hasPerm } from '../store'
import { toast, confirmDialog } from '../ui'
import { fmtTS } from '../utils'

const canWrite = computed(() => hasPerm('ops'))
const items = ref([])
const apps = ref([])
const loading = ref(false)
const appMap = computed(() => Object.fromEntries(apps.value.map((a) => [a.app_id, a.name])))

const LEVELS = { info: { label: '通知', cls: 'info' }, warning: { label: '提醒', cls: 'warn' }, important: { label: '重要', cls: 'bad' } }

const modalOpen = ref(false)
const busy = ref(false)
const err = ref('')
const form = reactive({
  id: 0, app_id: '*', title: '', content: '', level: 'info', pinned: false, published: true,
  starts_at: '', expires_at: ''
})

function toLocalInput(ts) {
  if (!ts) return ''
  const d = new Date(ts * 1000)
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}
function fromLocalInput(str) {
  if (!str) return 0
  const t = new Date(str).getTime()
  return isNaN(t) ? 0 : Math.floor(t / 1000)
}

async function load() {
  loading.value = true
  try {
    const [a, p] = await Promise.all([get('/announcements'), get('/apps')])
    items.value = a.items || []
    apps.value = p.items || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
function openCreate() {
  Object.assign(form, { id: 0, app_id: '*', title: '', content: '', level: 'info', pinned: false, published: true, starts_at: '', expires_at: '' })
  err.value = ''
  modalOpen.value = true
}
function openEdit(it) {
  Object.assign(form, {
    id: it.id, app_id: it.app_id, title: it.title, content: it.content, level: it.level, pinned: it.pinned,
    published: it.published, starts_at: toLocalInput(it.starts_at), expires_at: toLocalInput(it.expires_at)
  })
  err.value = ''
  modalOpen.value = true
}
async function save() {
  err.value = ''
  if (!form.title.trim()) {
    err.value = '请填写公告标题'
    return
  }
  busy.value = true
  try {
    await post('/announcements/save', {
      id: form.id || 0,
      app_id: form.app_id,
      title: form.title.trim(),
      content: form.content,
      level: form.level,
      pinned: form.pinned,
      published: form.published,
      starts_at: fromLocalInput(form.starts_at),
      expires_at: fromLocalInput(form.expires_at)
    })
    toast(form.id ? '公告已更新' : '公告已发布')
    modalOpen.value = false
    load()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}
async function remove(it) {
  const ok = await confirmDialog({ title: '删除公告', message: `确定删除公告「${it.title}」吗？`, okText: '删除', danger: true })
  if (!ok) return
  try {
    await post('/announcements/delete', { id: it.id })
    toast('公告已删除')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}
async function togglePublish(it) {
  try {
    await post('/announcements/save', {
      id: it.id, app_id: it.app_id, title: it.title, content: it.content, level: it.level,
      pinned: it.pinned, published: !it.published, starts_at: it.starts_at, expires_at: it.expires_at
    })
    toast(it.published ? '已下线为草稿' : '公告已发布')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="card" style="margin-bottom:16px">
      <div class="row between">
        <div class="hint grow" style="margin:0">
          已发布的公告会通过客户端心跳接口 <span class="code-tag">/api/v1/client/heartbeat</span> 与公告接口 <span class="code-tag">/api/v1/client/announcements</span> 下发给在线客户端。
        </div>
        <div class="row" style="margin-left:12px">
          <button class="btn btn-ghost btn-sm" @click="load"><Icon name="refresh" :size="14" /> 刷新</button>
          <button v-if="canWrite" class="btn btn-sm" @click="openCreate"><Icon name="plus" :size="15" /> 新建公告</button>
        </div>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr><th>标题</th><th>级别</th><th>应用</th><th>状态</th><th class="hide-sm">生效时间</th><th class="hide-sm">创建时间</th><th v-if="canWrite" style="text-align:right">操作</th></tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td colspan="7"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="it in items" :key="it.id">
                <td style="max-width:340px">
                  <div class="strong">
                    <span v-if="it.pinned" class="badge plain purple" style="margin-right:5px">置顶</span>{{ it.title }}
                  </div>
                  <div class="small dim" style="margin-top:3px;white-space:pre-wrap">{{ it.content ? (it.content.length > 90 ? it.content.slice(0, 90) + '…' : it.content) : '（无正文）' }}</div>
                </td>
                <td><span class="badge" :class="LEVELS[it.level]?.cls || 'info'">{{ LEVELS[it.level]?.label || it.level }}</span></td>
                <td><span class="badge plain muted">{{ it.app_id === '*' ? '全部应用' : (appMap[it.app_id] || it.app_id) }}</span></td>
                <td><span class="badge" :class="it.published ? 'ok' : 'muted'">{{ it.published ? '已发布' : '草稿' }}</span></td>
                <td class="hide-sm small muted">
                  <div v-if="it.starts_at || it.expires_at">
                    {{ it.starts_at ? fmtTS(it.starts_at) : '立即' }} ~ {{ it.expires_at ? fmtTS(it.expires_at) : '长期' }}
                  </div>
                  <span v-else>长期有效</span>
                </td>
                <td class="hide-sm small muted nowrap">{{ fmtTS(it.created_at) }}</td>
                <td v-if="canWrite">
                  <div class="actions" style="justify-content:flex-end">
                    <button class="btn btn-ghost btn-xs" @click="togglePublish(it)">{{ it.published ? '下线' : '发布' }}</button>
                    <button class="btn btn-ghost btn-xs" @click="openEdit(it)"><Icon name="edit" :size="12" /> 编辑</button>
                    <button class="btn btn-danger btn-xs" @click="remove(it)"><Icon name="trash" :size="12" /></button>
                  </div>
                </td>
              </tr>
              <tr v-if="!items.length"><td colspan="7"><div class="empty"><Icon name="megaphone" :size="30" /><div>暂无公告，点击右上角新建</div></div></td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>

    <Modal v-model="modalOpen" :title="form.id ? '编辑公告' : '新建公告'" width="560px">
      <div class="form-grid">
        <div class="field">
          <label>展示应用</label>
          <select class="select" v-model="form.app_id">
            <option value="*">全部应用</option>
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
          </select>
        </div>
        <div class="field">
          <label>级别</label>
          <select class="select" v-model="form.level">
            <option value="info">通知</option>
            <option value="warning">提醒</option>
            <option value="important">重要</option>
          </select>
        </div>
        <div class="field full">
          <label>公告标题 <span class="req">*</span></label>
          <input class="input" v-model="form.title" maxlength="80" placeholder="例如：系统升级维护通知" />
        </div>
        <div class="field full">
          <label>公告内容</label>
          <textarea class="textarea" v-model="form.content" rows="5" maxlength="2000" placeholder="支持多行文本"></textarea>
        </div>
        <div class="field">
          <label>生效时间</label>
          <input class="input" type="datetime-local" v-model="form.starts_at" />
          <span class="form-hint">留空表示立即生效</span>
        </div>
        <div class="field">
          <label>失效时间</label>
          <input class="input" type="datetime-local" v-model="form.expires_at" />
          <span class="form-hint">留空表示长期展示</span>
        </div>
        <div class="field">
          <label class="row" style="justify-content:space-between">
            <span>置顶展示</span>
            <span class="switch"><input type="checkbox" v-model="form.pinned" /><i></i></span>
          </label>
        </div>
        <div class="field">
          <label class="row" style="justify-content:space-between">
            <span>立即发布</span>
            <span class="switch"><input type="checkbox" v-model="form.published" /><i></i></span>
          </label>
        </div>
      </div>
      <div v-if="err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ err }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="modalOpen = false">取消</button>
        <button class="btn" :disabled="busy" @click="save">{{ busy ? '保存中…' : '保存公告' }}</button>
      </template>
    </Modal>
  </div>
</template>
