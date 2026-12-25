<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { get, post, upload } from '../api'
import { toast, confirmDialog } from '../ui'
import { fmtTS } from '../utils'

const SOURCE = {
  manual: { label: '手动录入', cls: 'info' },
  announcement: { label: '公告同步', cls: 'purple' },
  url: { label: '网页抓取', cls: 'ok' },
  file: { label: '文档上传', cls: 'warn' },
  chat: { label: '聊天记录', cls: 'ok' }
}

const items = ref([])
const loading = ref(false)
const stats = reactive({ total: 0, chunks: 0 })
const keyword = ref('')
const source = ref('')
const appFilter = ref('')
const apps = ref([])

const appName = (id) => {
  if (!id || id === '*') return '通用（所有应用）'
  const a = apps.value.find((x) => x.app_id === id)
  return a ? a.name : id
}
const defaultApp = computed(() => {
  if (appFilter.value) return appFilter.value
  return apps.value[0]?.app_id || 'default'
})

async function loadApps() {
  try {
    const d = await get('/apps')
    apps.value = d.items || []
  } catch (e) {}
}

const modalOpen = ref(false)
const busy = ref(false)
const err = ref('')
const form = reactive({ id: 0, title: '', category: '常见问题', content: '', enabled: true, app_id: 'default' })

const urlOpen = ref(false)
const urlBusy = ref(false)
const urlErr = ref('')
const urlForm = reactive({ url: '', title: '', category: '网页资料', app_id: 'default' })

const uploading = ref(false)
const syncing = ref(false)
const reindexing = ref(false)
const fileInput = ref(null)

async function load() {
  loading.value = true
  try {
    const d = await get('/support/kb', { q: keyword.value.trim(), source: source.value, app: appFilter.value })
    items.value = d.items || []
    stats.total = d.total || items.value.length
    stats.chunks = d.chunks || 0
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  Object.assign(form, { id: 0, title: '', category: '常见问题', content: '', enabled: true, app_id: defaultApp.value })
  err.value = ''
  modalOpen.value = true
}
function openEdit(it) {
  Object.assign(form, {
    id: it.id, title: it.title, category: it.category || '常见问题', content: it.content || '', enabled: !!it.enabled,
    app_id: it.app_id || 'default'
  })
  err.value = ''
  modalOpen.value = true
}

async function save() {
  err.value = ''
  if (!form.title.trim()) {
    err.value = '请填写知识标题'
    return
  }
  if (!form.content.trim()) {
    err.value = '请填写知识内容'
    return
  }
  busy.value = true
  try {
    const d = await post('/support/kb/save', {
      id: form.id || 0,
      title: form.title.trim(),
      category: form.category.trim() || '常见问题',
      content: form.content,
      enabled: form.enabled,
      app_id: form.app_id || 'default'
    })
    toast(`已保存，生成 ${d.chunks} 个知识分片`)
    modalOpen.value = false
    load()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

async function remove(it) {
  const ok = await confirmDialog({
    title: '删除知识',
    message: `确定删除「${it.title}」吗？删除后 AI 将不再参考该内容。`,
    okText: '删除',
    danger: true
  })
  if (!ok) return
  try {
    await post('/support/kb/delete', { id: it.id })
    toast('知识已删除')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}

async function toggle(it) {
  try {
    await post('/support/kb/save', {
      id: it.id, title: it.title, category: it.category, content: it.content, enabled: !it.enabled, app_id: it.app_id || 'default'
    })
    toast(it.enabled ? '已停用，AI 不再参考该知识' : '已启用')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}

function openUrl() {
  Object.assign(urlForm, { url: '', title: '', category: '网页资料', app_id: defaultApp.value })
  urlErr.value = ''
  urlOpen.value = true
}
async function importUrl() {
  urlErr.value = ''
  if (!urlForm.url.trim()) {
    urlErr.value = '请输入网页链接'
    return
  }
  urlBusy.value = true
  try {
    const d = await post('/support/kb/import_url', {
      url: urlForm.url.trim(),
      title: urlForm.title.trim(),
      category: urlForm.category.trim() || '网页资料',
      app_id: urlForm.app_id || 'default'
    })
    toast(`已抓取「${d.title}」，生成 ${d.chunks} 个知识分片`)
    urlOpen.value = false
    load()
  } catch (e) {
    urlErr.value = e.message
  } finally {
    urlBusy.value = false
  }
}

function triggerUpload() {
  if (uploading.value) return
  fileInput.value?.click()
}
async function onFile(e) {
  const file = e.target.files && e.target.files[0]
  if (!file) return
  if (!/\.(txt|md|markdown|docx)$/i.test(file.name)) {
    toast('仅支持 .txt、.md、.docx 文件', 'error')
    e.target.value = ''
    return
  }
  if (file.size > 5 * 1024 * 1024) {
    toast('文件不能超过 5MB', 'error')
    e.target.value = ''
    return
  }
  uploading.value = true
  try {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('app_id', defaultApp.value)
    const d = await upload('/support/kb/upload', fd)
    toast(`已导入「${d.title}」，生成 ${d.chunks} 个知识分片`)
    load()
  } catch (err) {
    toast(err.message, 'error')
  } finally {
    uploading.value = false
    e.target.value = ''
  }
}

async function syncAnnouncements() {
  if (syncing.value) return
  syncing.value = true
  try {
    const d = await post('/support/kb/sync_announcements', {})
    toast(`已同步 ${d.synced} 条公告知识${d.removed ? `，移除 ${d.removed} 条已下线公告` : ''}`)
    load()
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    syncing.value = false
  }
}

async function reindex() {
  if (reindexing.value) return
  reindexing.value = true
  try {
    const d = await post('/support/kb/reindex', {})
    toast(`已重建 ${d.docs} 条知识，共 ${d.chunks} 个知识分片`)
    load()
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    reindexing.value = false
  }
}

const emptyText = computed(() => keyword.value || source.value || appFilter.value ? '没有匹配的知识条目' : '知识库为空，点击右上角新增或上传资料')

onMounted(() => {
  loadApps()
  load()
})
</script>

<template>
  <div>
    <div class="card" style="margin-bottom:16px">
      <div class="row between" style="gap:10px">
        <div class="hint grow" style="margin:0">
          不同应用拥有独立知识库：访客从哪个应用发起咨询，AI 只检索该应用的知识（通用知识对所有应用生效）。支持手动录入问答、上传 <span class="code-tag">txt / md / docx</span>、抓取网页正文、将会话聊天记录录入知识库，以及同步已发布公告（公告按所属应用归档）。
        </div>
        <div class="row" style="flex-wrap:wrap">
          <button class="btn btn-sm" type="button" @click="openCreate"><Icon name="plus" :size="15" /> 新增知识</button>
          <button class="btn btn-ghost btn-sm" type="button" :disabled="uploading" @click="triggerUpload">
            <Icon name="upload" :size="14" /> {{ uploading ? '上传中…' : '上传文档' }}
          </button>
          <button class="btn btn-ghost btn-sm" type="button" @click="openUrl"><Icon name="globe" :size="14" /> 抓取网页</button>
          <button class="btn btn-ghost btn-sm" type="button" :disabled="syncing" @click="syncAnnouncements">
            <Icon name="megaphone" :size="14" /> {{ syncing ? '同步中…' : '同步公告' }}
          </button>
          <button class="btn btn-ghost btn-sm" type="button" :disabled="reindexing" @click="reindex">
            <Icon name="refresh" :size="14" /> {{ reindexing ? '重建中…' : '重建索引' }}
          </button>
          <input ref="fileInput" type="file" accept=".txt,.md,.markdown,.docx" style="display:none" @change="onFile" />
        </div>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="row between" style="margin-bottom:12px;gap:10px">
        <div class="row grow" style="gap:8px">
          <input class="input input-sm" v-model="keyword" placeholder="搜索标题或内容…" style="max-width:280px;flex:1;min-width:0" @keyup.enter="load" />
          <select class="select input-sm" v-model="appFilter" style="max-width:170px" @change="load">
            <option value="">全部应用</option>
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
            <option value="*">通用（所有应用）</option>
          </select>
          <select class="select input-sm" v-model="source" style="max-width:140px" @change="load">
            <option value="">全部来源</option>
            <option value="manual">手动录入</option>
            <option value="announcement">公告同步</option>
            <option value="url">网页抓取</option>
            <option value="file">文档上传</option>
            <option value="chat">聊天记录</option>
          </select>
          <button class="btn btn-ghost btn-sm" type="button" @click="load"><Icon name="search" :size="14" /> 搜索</button>
        </div>
        <div class="small dim nowrap">共 {{ stats.total }} 条知识 · {{ stats.chunks }} 个分片</div>
      </div>

      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr>
              <th>知识标题与内容</th>
              <th class="hide-sm">应用</th>
              <th class="hide-sm">分类</th>
              <th>来源</th>
              <th>分片</th>
              <th>状态</th>
              <th class="hide-sm">更新时间</th>
              <th style="text-align:right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td colspan="8"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="it in items" :key="it.id">
                <td style="max-width:360px">
                  <div class="strong">{{ it.title }}</div>
                  <div class="small dim" style="margin-top:3px;white-space:pre-wrap">{{ it.content ? (it.content.length > 90 ? it.content.slice(0, 90) + '…' : it.content) : '（无正文）' }}</div>
                </td>
                <td class="hide-sm"><span class="badge plain purple">{{ appName(it.app_id) }}</span></td>
                <td class="hide-sm"><span class="badge plain muted">{{ it.category || '未分类' }}</span></td>
                <td>
                  <span class="badge" :class="SOURCE[it.source_type]?.cls || 'muted'">{{ SOURCE[it.source_type]?.label || it.source_type }}</span>
                  <div v-if="it.source_ref" class="small dim" style="margin-top:3px;max-width:150px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" :title="it.source_ref">{{ it.source_ref }}</div>
                </td>
                <td><span class="badge plain">{{ it.chunk_count }}</span></td>
                <td><span class="badge" :class="it.enabled ? 'ok' : 'muted'">{{ it.enabled ? '已启用' : '已停用' }}</span></td>
                <td class="hide-sm small muted nowrap">{{ fmtTS(it.updated_at) }}</td>
                <td>
                  <div class="actions" style="justify-content:flex-end">
                    <button class="btn btn-ghost btn-xs" type="button" @click="toggle(it)">{{ it.enabled ? '停用' : '启用' }}</button>
                    <button class="btn btn-ghost btn-xs" type="button" @click="openEdit(it)"><Icon name="edit" :size="12" /> 编辑</button>
                    <button class="btn btn-danger btn-xs" type="button" @click="remove(it)"><Icon name="trash" :size="12" /></button>
                  </div>
                </td>
              </tr>
              <tr v-if="!items.length">
                <td colspan="8"><div class="empty"><Icon name="book" :size="30" /><div>{{ emptyText }}</div></div></td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>

    <Modal v-model="modalOpen" :title="form.id ? '编辑知识' : '新增知识'" width="640px">
      <div class="form-grid">
        <div class="field">
          <label>标题 <span class="req">*</span></label>
          <input class="input" v-model="form.title" maxlength="160" placeholder="例如：授权码激活与绑定说明" />
        </div>
        <div class="field">
          <label>所属应用 <span class="req">*</span></label>
          <select class="select" v-model="form.app_id">
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}（{{ a.app_id }}）</option>
            <option value="*">通用（所有应用）</option>
          </select>
        </div>
        <div class="field">
          <label>分类</label>
          <input class="input" v-model="form.category" maxlength="40" placeholder="例如：常见问题 / 使用教程" />
        </div>
        <div class="field full">
          <label>知识内容 <span class="req">*</span></label>
          <textarea class="textarea" v-model="form.content" rows="11" maxlength="200000" placeholder="录入 FAQ、操作步骤、产品说明等。可以写问答对，也可以直接粘贴大段文本，保存时会自动切分知识分片。"></textarea>
          <span class="form-hint">AI 只会依据启用状态的知识内容回答，建议一个主题一条知识，表达清晰准确。</span>
        </div>
        <div class="field">
          <label class="row" style="justify-content:space-between">
            <span>启用该知识</span>
            <span class="switch"><input type="checkbox" v-model="form.enabled" /><i></i></span>
          </label>
        </div>
      </div>
      <div v-if="err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ err }}</div>
      <template #footer>
        <button class="btn btn-ghost" type="button" @click="modalOpen = false">取消</button>
        <button class="btn" type="button" :disabled="busy" @click="save">{{ busy ? '保存中…' : '保存并建立索引' }}</button>
      </template>
    </Modal>

    <Modal v-model="urlOpen" title="抓取网页入库" width="540px">
      <div class="form-grid">
        <div class="field full">
          <label>网页链接 <span class="req">*</span></label>
          <input class="input" v-model="urlForm.url" placeholder="https://example.com/help" />
          <span class="form-hint">会抓取网页正文并去除导航、脚本和样式；仅支持 UTF-8 页面，受目标站访问限制时可复制正文手动录入。</span>
        </div>
        <div class="field">
          <label>所属应用 <span class="req">*</span></label>
          <select class="select" v-model="urlForm.app_id">
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}（{{ a.app_id }}）</option>
            <option value="*">通用（所有应用）</option>
          </select>
        </div>
        <div class="field">
          <label>标题（可选）</label>
          <input class="input" v-model="urlForm.title" maxlength="120" placeholder="留空则使用网页标题" />
        </div>
        <div class="field">
          <label>分类</label>
          <input class="input" v-model="urlForm.category" maxlength="40" placeholder="网页资料" />
        </div>
      </div>
      <div v-if="urlErr" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ urlErr }}</div>
      <template #footer>
        <button class="btn btn-ghost" type="button" @click="urlOpen = false">取消</button>
        <button class="btn" type="button" :disabled="urlBusy" @click="importUrl">{{ urlBusy ? '抓取中…' : '抓取并入库' }}</button>
      </template>
    </Modal>
  </div>
</template>
