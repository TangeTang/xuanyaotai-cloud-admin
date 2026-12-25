<script setup>
import { ref, reactive, computed, onMounted, onUnmounted, nextTick } from 'vue'
import Icon from '../components/Icon.vue'
import { get, post, upload } from '../api'
import { toast, confirmDialog } from '../ui'

const statusTabs = [
  { key: '', label: '全部', count: 'all' },
  { key: 'waiting', label: '待接入', count: 'waiting' },
  { key: 'human', label: '人工中', count: 'human' },
  { key: 'ai', label: 'AI 接待', count: 'ai' },
  { key: 'closed', label: '已结束', count: 'closed' }
]
const STATUS_LABEL = { ai: 'AI 接待', waiting: '待接入', human: '人工中', closed: '已结束' }
const STATUS_CLS = { ai: 'ok', waiting: 'warn', human: 'info', closed: 'muted' }

const filterStatus = ref('')
const keyword = ref('')
const items = ref([])
const counts = ref({})
const loading = ref(false)
const activeId = ref(0)
const detail = ref(null)
const messages = ref([])
const replyText = ref('')
const sending = ref(false)
const acting = ref(false)
const bodyRef = ref(null)
const staffOptions = ref([])
const fileInput = ref(null)
const sendingFile = ref(false)
const apps = ref([])
const appFilter = ref('')
const kbBusy = ref(false)

function appName(id) {
  if (!id || id === '*') return '通用'
  const a = apps.value.find((x) => x.app_id === id)
  return a ? a.name : id
}

let timer = null
let listBusy = false
let detailBusy = false
let lastMsgId = 0

function fmtClock(ts) {
  if (!ts) return ''
  const d = new Date(ts * 1000)
  const p = (n) => String(n).padStart(2, '0')
  const today = new Date()
  const sameDay = d.toDateString() === today.toDateString()
  return (sameDay ? '' : `${p(d.getMonth() + 1)}-${p(d.getDate())} `) + `${p(d.getHours())}:${p(d.getMinutes())}`
}

function statusLabel(s) {
  return STATUS_LABEL[s] || s
}

async function loadList(silent = false) {
  if (listBusy) return
  listBusy = true
  if (!silent) loading.value = true
  try {
    const d = await get('/support/conversations', {
      status: filterStatus.value,
      q: keyword.value.trim(),
      app_id: appFilter.value,
      page_size: 100
    })
    items.value = d.items || []
    counts.value = d.counts || {}
    window.dispatchEvent(new CustomEvent('qz-support-unread', { detail: { unread: Number(counts.value.unread || 0) } }))
  } catch (e) {
    if (!silent) toast(e.message, 'error')
  } finally {
    listBusy = false
    loading.value = false
  }
}

async function loadDetail(silent = false, forceScroll = false) {
  if (!activeId.value || detailBusy) return
  detailBusy = true
  try {
    const d = await get('/support/conversation', { id: activeId.value })
    if (!activeId.value || !d.conversation || d.conversation.id !== activeId.value) return
    const box = bodyRef.value
    const nearBottom = !box || box.scrollHeight - box.scrollTop - box.clientHeight < 120
    detail.value = d.conversation
    messages.value = d.messages || []
    const li = items.value.find((x) => x.id === activeId.value)
    if (li) {
      li.unread_admin = 0
      li.status = d.conversation.status
      li.assignee = d.conversation.assignee
      li.ai_pending = d.conversation.ai_pending
    }
    const lastId = messages.value.length ? messages.value[messages.value.length - 1].id : 0
    const changed = lastId !== lastMsgId
    lastMsgId = lastId
    if (changed || forceScroll) {
      nextTick(() => {
        if (!bodyRef.value) return
        if (forceScroll || nearBottom) bodyRef.value.scrollTop = bodyRef.value.scrollHeight
      })
    }
  } catch (e) {
    if (!silent) toast(e.message, 'error')
  } finally {
    detailBusy = false
  }
}

function selectConv(it) {
  if (activeId.value === it.id) return
  activeId.value = it.id
  detail.value = null
  messages.value = []
  lastMsgId = 0
  loadDetail(false, true).then(() => loadList(true))
}

function backToList() {
  activeId.value = 0
  detail.value = null
  messages.value = []
  lastMsgId = 0
  loadList(true)
}

function switchTab(key) {
  filterStatus.value = key
  loadList()
}

async function doAssign() {
  if (!activeId.value || acting.value) return
  acting.value = true
  try {
    await post('/support/assign', { id: activeId.value })
    toast('已接入会话')
    await loadDetail(true, true)
    await loadList(true)
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    acting.value = false
  }
}

async function doAction(action) {
  if (!activeId.value || acting.value) return
  if (action === 'close' || action === 'delete') {
    const ok = await confirmDialog({
      title: action === 'delete' ? '删除会话' : '结束会话',
      message: action === 'delete' ? '删除后会话与消息记录无法恢复，确定删除吗？' : '确定结束当前会话吗？',
      okText: action === 'delete' ? '删除' : '结束会话',
      danger: true
    })
    if (!ok) return
  }
  acting.value = true
  try {
    await post('/support/action', { id: activeId.value, action })
    if (action === 'delete') {
      toast('会话已删除')
      backToList()
    } else {
      toast(action === 'close' ? '会话已结束' : (action === 'ai' ? '已恢复 AI 自动接待' : '已转回人工等待队列'))
      await loadDetail(true, true)
      await loadList(true)
    }
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    acting.value = false
  }
}

async function sendReply() {
  const text = replyText.value.trim()
  if (!text || !activeId.value || sending.value) return
  sending.value = true
  try {
    await post('/support/reply', { id: activeId.value, content: text })
    replyText.value = ''
    await loadDetail(true, true)
    await loadList(true)
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    sending.value = false
  }
}

function onReplyKey(e) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    sendReply()
  }
}

function fmtSize(n) {
  n = Number(n || 0)
  if (n < 1024) return n + ' B'
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB'
  return (n / 1024 / 1024).toFixed(1) + ' MB'
}

async function loadStaffOptions() {
  try {
    const d = await get('/support/staff/options')
    staffOptions.value = d.items || []
  } catch (e) {}
}

async function doTransfer(e) {
  const assignee = e.target.value
  e.target.value = ''
  if (!assignee || !activeId.value || acting.value) return
  acting.value = true
  try {
    await post('/support/transfer', { id: activeId.value, assignee })
    toast(`已转派给客服 ${assignee}`)
    await loadDetail(true, true)
    await loadList(true)
  } catch (err) {
    toast(err.message, 'error')
  } finally {
    acting.value = false
  }
}

async function toKB() {
  if (!activeId.value || kbBusy.value) return
  kbBusy.value = true
  try {
    const d = await post('/support/conversation/to_kb', { id: activeId.value })
    toast(`已录入知识库「${d.title}」，所属应用：${appName(d.app_id)}`)
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    kbBusy.value = false
  }
}

async function loadApps() {
  try {
    const d = await get('/apps')
    apps.value = d.items || []
  } catch (e) {}
}

async function uploadReplyFiles(files) {
  const list = Array.from(files || []).filter(Boolean)
  if (!list.length || !activeId.value || sendingFile.value) return
  const valid = []
  for (const f of list) {
    if (f.size > 10 * 1024 * 1024) {
      toast(`文件「${f.name || '未命名'}」超过 10MB，已跳过`, 'error')
    } else if (f.size === 0) {
      toast('不能发送空文件', 'error')
    } else {
      valid.push(f)
    }
  }
  if (!valid.length) return
  sendingFile.value = true
  try {
    for (const file of valid) {
      const fd = new FormData()
      fd.append('id', String(activeId.value))
      fd.append('file', file)
      await upload('/support/reply_upload', fd)
    }
    toast(valid.length > 1 ? `已发送 ${valid.length} 个文件` : '文件已发送')
    await loadDetail(true, true)
    await loadList(true)
  } catch (err) {
    toast(err.message, 'error')
  } finally {
    sendingFile.value = false
  }
}

function sendFile(e) {
  const files = e.target.files ? Array.from(e.target.files) : []
  e.target.value = ''
  uploadReplyFiles(files)
}

function onReplyPaste(e) {
  const cd = e.clipboardData
  if (!cd) return
  let files = []
  if (cd.files && cd.files.length) {
    files = Array.from(cd.files)
  } else if (cd.items) {
    for (const it of Array.from(cd.items)) {
      if (it.kind === 'file') {
        const f = it.getAsFile()
        if (f) files.push(f)
      }
    }
  }
  if (files.length) {
    e.preventDefault()
    uploadReplyFiles(files)
  }
}

onMounted(async () => {
  await loadList()
  loadApps()
  loadStaffOptions()
  timer = setInterval(() => {
    loadList(true)
    if (activeId.value) loadDetail(true)
  }, 3000)
})
onUnmounted(() => {
  clearInterval(timer)
})
</script>

<template>
  <div class="cs-shell" :class="{ 'has-active': !!activeId }">
    <section class="cs-list card">
      <div class="cs-list-head">
        <div class="row between">
          <div>
            <div class="cs-title">在线会话</div>
            <div class="small dim" style="margin-top:3px">
              共 {{ counts.all || 0 }} 个会话 · 未读 {{ counts.unread || 0 }}
            </div>
          </div>
          <button class="btn btn-ghost btn-icon" type="button" title="刷新" @click="loadList()">
            <Icon name="refresh" :size="15" />
          </button>
        </div>
        <div class="cs-search">
          <select class="select input-sm cs-app-filter" v-model="appFilter" title="按应用筛选" @change="loadList()">
            <option value="">全部应用</option>
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}</option>
          </select>
          <input class="input input-sm" v-model="keyword" placeholder="搜索访客、IP 或消息…" @keyup.enter="loadList()" />
          <button class="btn btn-ghost btn-sm" type="button" @click="loadList()">搜索</button>
        </div>
        <div class="cs-tabs">
          <button
            v-for="t in statusTabs"
            :key="t.key"
            type="button"
            :class="{ active: filterStatus === t.key }"
            @click="switchTab(t.key)"
          >
            {{ t.label }}
            <span v-if="counts[t.count]">{{ counts[t.count] }}</span>
          </button>
        </div>
      </div>
      <div class="cs-items">
        <div v-if="loading" class="loading-row"><span class="spinner"></span> 加载中…</div>
        <template v-else>
          <button
            v-for="it in items"
            :key="it.id"
            type="button"
            class="cs-item"
            :class="{ active: it.id === activeId }"
            @click="selectConv(it)"
          >
            <div class="cs-ava">{{ (it.visitor_name || '访').slice(0, 1) }}</div>
            <div class="cs-item-main">
              <div class="cs-item-top">
                <span class="cs-item-name">{{ it.visitor_name || ('访客 #' + it.id) }}</span>
                <span class="small dim nowrap">{{ fmtClock(it.last_message_at) }}</span>
              </div>
              <div class="cs-item-msg">{{ it.last_message || '（暂无消息）' }}</div>
              <div class="cs-item-meta">
                <span class="badge" :class="STATUS_CLS[it.status] || 'muted'">{{ statusLabel(it.status) }}</span>
                <span v-if="it.app_id" class="badge plain purple">{{ it.app_name || appName(it.app_id) }}</span>
                <span v-if="it.has_card" class="badge plain ok" :title="`卡密 ${it.card_mask} · 聊天永久保留`">卡密</span>
                <span v-if="it.assignee" class="small dim">客服 {{ it.assignee }}</span>
                <span v-if="it.ai_pending" class="small" style="color:var(--cyan)">AI 思考中…</span>
                <span v-if="it.unread_admin" class="cs-unread">{{ it.unread_admin > 99 ? '99+' : it.unread_admin }}</span>
              </div>
            </div>
          </button>
          <div v-if="!items.length" class="empty" style="padding:36px 14px">
            <Icon name="chat" :size="28" />
            <div>暂无会话</div>
            <div class="small dim" style="margin-top:4px">打开客服页面发起咨询后会显示在这里</div>
          </div>
        </template>
      </div>
    </section>

    <section class="cs-chat card">
      <template v-if="detail">
        <div class="cs-chat-head">
          <button class="btn btn-ghost btn-icon cs-back" type="button" title="返回列表" @click="backToList">
            <Icon name="chevron" :size="17" style="transform:rotate(90deg)" />
          </button>
          <div class="cs-ava lg">{{ (detail.visitor_name || '访').slice(0, 1) }}</div>
          <div class="cs-chat-info">
            <div class="cs-chat-name">
              {{ detail.visitor_name || ('访客 #' + detail.id) }}
              <span class="badge" :class="STATUS_CLS[detail.status] || 'muted'">{{ statusLabel(detail.status) }}</span>
            </div>
            <div class="small dim cs-chat-sub">
              应用 {{ detail.app_name || appName(detail.app_id) }} · IP {{ detail.ip || '-' }} · 来源 {{ detail.source || 'web' }} · 创建 {{ fmtClock(detail.created_at) }}
              <template v-if="detail.has_card"> · 卡密 {{ detail.card_mask }}（永久保留）</template>
              <template v-else> · 匿名访客（3天清理）</template>
              <template v-if="detail.assignee"> · 客服 {{ detail.assignee }}</template>
            </div>
          </div>
          <div class="cs-chat-actions">
            <select
              v-if="staffOptions.length > 1 && detail.status !== 'closed'"
              class="select cs-transfer"
              :disabled="acting"
              title="转派给其他客服"
              @change="doTransfer"
            >
              <option value="" selected>转派给…</option>
              <option v-for="s in staffOptions" :key="s.id" :value="s.support_name">{{ s.support_name }}</option>
            </select>
            <button
              v-if="detail.status !== 'closed' && detail.status !== 'human'"
              class="btn btn-sm"
              type="button"
              :disabled="acting"
              @click="doAssign"
            >
              <Icon name="check" :size="13" /> 接入会话
            </button>
            <button
              v-if="detail.status !== 'ai'"
              class="btn btn-ghost btn-sm"
              type="button"
              :disabled="acting"
              @click="doAction('ai')"
            >
              恢复 AI
            </button>
            <button
              v-if="detail.status !== 'closed' && detail.status !== 'waiting'"
              class="btn btn-ghost btn-sm"
              type="button"
              :disabled="acting"
              @click="doAction('waiting')"
            >
              转等待
            </button>
            <button
              class="btn btn-ghost btn-sm"
              type="button"
              :disabled="kbBusy"
              title="将该会话聊天记录录入所属应用的知识库"
              @click="toKB"
            >
              <Icon name="book" :size="13" /> {{ kbBusy ? '录入中…' : '录入知识库' }}
            </button>
            <button
              v-if="detail.status !== 'closed'"
              class="btn btn-ghost btn-sm"
              type="button"
              :disabled="acting"
              @click="doAction('close')"
            >
              结束
            </button>
            <button
              class="btn btn-danger btn-icon"
              type="button"
              title="删除会话"
              :disabled="acting"
              @click="doAction('delete')"
            >
              <Icon name="trash" :size="14" />
            </button>
          </div>
        </div>
        <div ref="bodyRef" class="cs-body">
          <template v-for="m in messages" :key="m.id">
            <div v-if="m.sender === 'system'" class="cs-sys">{{ m.content }}</div>
            <div v-else class="cs-msg" :class="m.sender === 'agent' ? 'me' : 'them'">
              <div class="cs-msg-av" :class="m.sender">
                {{ m.sender === 'visitor' ? (detail.visitor_name || '访').slice(0, 1) : (m.sender === 'bot' ? 'AI' : '客') }}
              </div>
              <div class="cs-msg-col">
                <div class="cs-msg-meta">
                  <span>{{ m.sender === 'visitor' ? (detail.visitor_name || '访客') : (m.sender === 'bot' ? '智能客服' : ('人工客服 ' + (m.sender_name || ''))) }}</span>
                  <span>{{ fmtClock(m.created_at) }}</span>
                </div>
                <div v-if="m.msg_type === 'image' && m.file_url" class="cs-bubble cs-bubble-media" :class="m.sender">
                  <a :href="m.file_url" target="_blank" rel="noopener"><img class="cs-img" :src="m.file_url" :alt="m.file_name || '图片'" /></a>
                </div>
                <div v-else-if="m.msg_type === 'file' && m.file_url" class="cs-bubble cs-bubble-media" :class="m.sender">
                  <a class="cs-file" :href="m.file_url" target="_blank" rel="noopener">
                    <Icon name="file" :size="18" />
                    <span class="cs-file-main">
                      <span class="cs-file-name">{{ m.file_name || '文件' }}</span>
                      <span class="cs-file-size">{{ fmtSize(m.file_size) }} · 点击查看或下载</span>
                    </span>
                  </a>
                </div>
                <div v-else class="cs-bubble" :class="m.sender">{{ m.content }}</div>
              </div>
            </div>
          </template>
          <div v-if="detail.ai_pending" class="cs-msg them">
            <div class="cs-msg-av bot">AI</div>
            <div class="cs-msg-col">
              <div class="cs-msg-meta"><span>智能客服</span><span>正在思考…</span></div>
              <div class="cs-bubble bot"><span class="cs-typing"><i></i><i></i><i></i></span></div>
            </div>
          </div>
        </div>
        <div class="cs-composer">
          <template v-if="detail.status !== 'closed'">
            <textarea
              class="textarea cs-reply"
              v-model="replyText"
              rows="2"
              maxlength="4000"
              placeholder="输入回复内容，Enter 发送；可粘贴图片/文件"
              @keydown="onReplyKey"
              @paste="onReplyPaste"
            ></textarea>
            <input ref="fileInput" type="file" multiple style="display:none" @change="sendFile" />
            <button
              class="btn btn-ghost btn-sm cs-attach"
              type="button"
              title="发送图片或文件，支持直接粘贴（最大 10MB）"
              :disabled="sendingFile"
              @click="fileInput && fileInput.click()"
            >
              <Icon name="upload" :size="15" /> {{ sendingFile ? '发送中…' : '文件' }}
            </button>
            <button class="btn cs-send-btn" type="button" :disabled="sending || sendingFile || !replyText.trim()" @click="sendReply">
              <Icon name="send" :size="15" /> {{ sendingFile ? '发送文件中…' : (sending ? '发送中…' : '发送回复') }}
            </button>
          </template>
          <div v-else class="cs-closed-tip">
            会话已结束，可点击上方「恢复 AI」或「转等待」重新开启接待。
          </div>
        </div>
      </template>
      <div v-else class="cs-placeholder">
        <div class="cs-placeholder-icon"><Icon name="chat" :size="30" /></div>
        <div class="strong">选择左侧会话开始接待</div>
        <div class="small dim">访客消息会实时出现在这里，支持 AI 自动回复与人工接管</div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.cs-shell {
  display: grid;
  grid-template-columns: 330px minmax(0, 1fr);
  gap: 16px;
  height: calc(100vh - 176px);
  min-height: 540px;
}
.cs-list, .cs-chat {
  display: flex;
  flex-direction: column;
  padding: 0 !important;
  overflow: hidden;
  height: 100%;
  min-width: 0;
}
.cs-list-head {
  padding: 14px 14px 10px;
  border-bottom: 1px solid var(--line);
  display: flex;
  flex-direction: column;
  gap: 10px;
  flex-shrink: 0;
}
.cs-title { font-family: var(--display); font-size: 15px; font-weight: 800; }
.cs-search { display: flex; gap: 6px; }
.cs-search .input { flex: 1; min-width: 0; }
.cs-app-filter { width: 112px; flex-shrink: 0; padding: 0 8px; }
.cs-tabs {
  display: flex; flex-wrap: wrap; gap: 6px; min-width: 0; width: 100%; max-width: 100%;
  padding-bottom: 2px;
}
.cs-tabs button {
  flex: 0 0 auto; border: 1px solid rgba(12, 27, 51, .12); background: rgba(255, 255, 255, .72); color: var(--muted);
  border-radius: 99px; padding: 5px 11px; font-size: 12px; font-weight: 600; cursor: pointer; transition: all .14s;
  white-space: nowrap;
}
.cs-tabs button:hover { color: var(--ink); border-color: rgba(37, 99, 235, .32); background: #fff; }
.cs-tabs button.active {
  color: #fff; border-color: #0c1b33;
  background: #0c1b33; box-shadow: 0 4px 12px rgba(12, 27, 51, .18);
}
.cs-tabs button span { opacity: .8; margin-left: 2px; font-size: 11px; }
.cs-items { flex: 1; overflow-y: auto; padding: 8px; display: flex; flex-direction: column; gap: 6px; }
.cs-item {
  display: flex; gap: 10px; width: 100%; text-align: left; padding: 10px; border-radius: 14px;
  border: 1px solid transparent; background: transparent; color: var(--ink); cursor: pointer; transition: all .14s;
}
.cs-item:hover { background: rgba(37, 99, 235, .055); border-color: rgba(37, 99, 235, .16); }
.cs-item.active { background: rgba(219, 234, 254, .72); border-color: rgba(59, 130, 246, .32); }
.cs-ava {
  width: 36px; height: 36px; border-radius: 12px; flex-shrink: 0; display: flex; align-items: center; justify-content: center;
  font-family: var(--display); font-size: 14px; font-weight: 700; color: #fff; background: linear-gradient(145deg, #60a5fa, #2563eb);
  border: 1px solid rgba(255, 255, 255, .7); box-shadow: 0 6px 14px rgba(37, 99, 235, .22);
}
.cs-ava.lg { width: 40px; height: 40px; border-radius: 14px; font-size: 16px; }
.cs-item-main { flex: 1; min-width: 0; }
.cs-item-top { display: flex; justify-content: space-between; gap: 8px; align-items: center; }
.cs-item-name { font-size: 13.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.cs-item-msg { font-size: 12px; color: var(--muted); margin: 3px 0 6px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.cs-item-meta { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.cs-unread {
  margin-left: auto; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 99px; background: linear-gradient(135deg, #3b82f6, #2563eb); color: #fff;
  font-family: var(--display); font-size: 10.5px; line-height: 18px; text-align: center; font-weight: 700;
}
.cs-chat-head {
  display: flex; align-items: center; gap: 10px; padding: 12px 14px; border-bottom: 1px solid var(--line);
  flex-shrink: 0; flex-wrap: wrap; background: rgba(255, 255, 255, .5); position: relative;
}
.cs-back { display: none; }
.cs-chat-info { flex: 1; min-width: 140px; }
.cs-chat-name { font-size: 14.5px; font-weight: 700; display: flex; align-items: center; gap: 7px; flex-wrap: wrap; }
.cs-chat-sub { margin-top: 2px; word-break: break-all; }
.cs-chat-actions { display: flex; gap: 6px; flex-wrap: wrap; margin-left: auto; }
.cs-body {
  flex: 1; overflow-y: auto; padding: 16px 14px; display: flex; flex-direction: column; gap: 12px;
  background: #f5f9ff;
}
.cs-sys { align-self: center; text-align: center; font-size: 11.5px; color: var(--muted); background: rgba(255, 255, 255, .75); border: 1px solid rgba(12, 27, 51, .08); padding: 4px 12px; border-radius: 99px; }
.cs-msg { display: flex; gap: 8px; max-width: 86%; }
.cs-msg.them { align-self: flex-start; }
.cs-msg.me { align-self: flex-end; flex-direction: row-reverse; }
.cs-msg-av {
  width: 28px; height: 28px; border-radius: 10px; flex-shrink: 0; display: flex; align-items: center; justify-content: center;
  font-family: var(--display); font-size: 11px; font-weight: 700; color: #fff; margin-top: 2px; background: #64748b; border: 1px solid rgba(255, 255, 255, .7);
}
.cs-msg-av.visitor { background: linear-gradient(145deg, #60a5fa, #2563eb); color: #fff; }
.cs-msg-av.bot { background: linear-gradient(145deg, #a78bfa, #8b5cf6); color: #fff; }
.cs-msg-av.agent { background: linear-gradient(145deg, #34d399, #10b981); color: #fff; }
.cs-msg-col { min-width: 0; }
.cs-msg-meta { display: flex; gap: 7px; align-items: center; font-size: 11px; color: var(--dim); margin: 0 2px 4px; }
.cs-msg.me .cs-msg-meta { justify-content: flex-end; }
.cs-bubble {
  padding: 9px 13px; border-radius: 16px; font-size: 13.5px; line-height: 1.65; white-space: pre-wrap; word-break: break-word;
  background: #fff; border: 1px solid rgba(12, 27, 51, .08); border-top-left-radius: 4px; color: var(--ink);
  box-shadow: 0 4px 12px rgba(21, 55, 110, .04);
}
.cs-bubble.me {
  background: linear-gradient(135deg, #3b82f6, #2563eb); color: #fff; border-color: transparent;
  border-top-left-radius: 16px; border-top-right-radius: 4px; box-shadow: 0 8px 20px rgba(37, 99, 235, .22);
}
.cs-bubble.bot { border-color: rgba(12, 27, 51, .08); background: #fff; color: var(--ink); }
.cs-bubble.agent { background: rgba(16, 185, 129, .1); border-color: rgba(16, 185, 129, .22); color: #064e3b; }
.cs-typing { display: inline-flex; gap: 4px; align-items: center; padding: 2px 0; }
.cs-typing i { width: 5px; height: 5px; border-radius: 50%; background: #60a5fa; animation: csDot 1.1s infinite ease-in-out; }
.cs-typing i:nth-child(2) { animation-delay: .16s; }
.cs-typing i:nth-child(3) { animation-delay: .32s; }
@keyframes csDot { 0%, 80%, 100% { transform: scale(.6); opacity: .45; } 40% { transform: scale(1); opacity: 1; } }
.cs-bubble-media { padding: 6px; }
.cs-bubble-media.me { background: linear-gradient(135deg, #3b82f6, #2563eb); }
.cs-img { display: block; max-width: 220px; max-height: 220px; border-radius: 10px; object-fit: cover; border: 1px solid rgba(12, 27, 51, .08); }
.cs-file {
  display: flex; align-items: center; gap: 9px; padding: 7px 9px; color: inherit; text-decoration: none; min-width: 180px; max-width: 260px;
}
.cs-file-main { display: flex; flex-direction: column; min-width: 0; }
.cs-file-name { font-size: 12.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: inherit; }
.cs-file-size { font-size: 11px; color: var(--dim); margin-top: 2px; }
.cs-bubble.me .cs-file-size { color: rgba(255, 255, 255, .72); }
.cs-transfer { height: 32px; padding: 0 28px 0 10px; font-size: 12px; width: auto; max-width: 138px; background-position: right 8px center; }
.cs-attach { height: 42px; flex-shrink: 0; white-space: nowrap; }
.cs-composer {
  border-top: 1px solid var(--line); padding: 10px 12px; display: flex; gap: 8px; align-items: flex-end; flex-shrink: 0;
  background: rgba(255, 255, 255, .6);
}
.cs-reply { flex: 1; min-width: 0; resize: none; min-height: 46px; max-height: 140px; }
.cs-send-btn { height: 42px; flex-shrink: 0; }
.cs-closed-tip { width: 100%; text-align: center; font-size: 12.5px; color: var(--muted); padding: 8px 0; }
.cs-placeholder {
  flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 6px;
  color: var(--muted); padding: 30px; text-align: center;
}
.cs-placeholder-icon {
  width: 64px; height: 64px; border-radius: 18px; display: flex; align-items: center; justify-content: center;
  color: var(--pri-2); background: rgba(219, 234, 254, .65); border: 1px solid rgba(59, 130, 246, .2); margin-bottom: 6px;
}
@media (max-width: 900px) {
  .cs-shell { display: block; height: auto; min-height: 0; }
  .cs-list, .cs-chat { height: calc(100vh - 190px); min-height: 460px; }
  .cs-list { display: none; }
  .cs-shell:not(.has-active) .cs-list { display: flex; }
  .cs-chat { display: none; }
  .cs-shell.has-active .cs-chat { display: flex; }
  .cs-back { display: inline-flex; }
  .cs-chat-actions { width: 100%; margin-left: 0; padding-top: 2px; }
  .cs-msg { max-width: 94%; }
  .cs-composer { flex-direction: row; flex-wrap: wrap; align-items: stretch; }
  .cs-reply { flex: 1 1 100%; }
  .cs-attach { flex: 0 0 auto; }
  .cs-send-btn { flex: 1; width: auto; }
}
</style>
