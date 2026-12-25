<script setup>
import { ref, reactive, computed, onMounted, onUnmounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Icon from './components/Icon.vue'
import Modal from './components/Modal.vue'
import Starfield from './components/Starfield.vue'
import BrandMark from './components/BrandMark.vue'
import { auth, clearAuth, updateUser, hasPerm, ROLE_LABELS } from './store'
import { ui, toast, closeConfirm } from './ui'
import { get, post } from './api'

const route = useRoute()
const router = useRouter()
const sidebarOpen = ref(false)
const menuOpen = ref(false)

const NAV = [
  { label: '运营总览', items: [
    { to: '/dashboard', icon: 'dashboard', text: '数据概览' },
    { to: '/analytics', icon: 'chart', text: '运营分析' }
  ] },
  {
    label: '授权管理',
    items: [
      { to: '/cards', icon: 'key', text: '卡密管理' },
      { to: '/batches', icon: 'layers', text: '批次记录' },
      { to: '/plans', icon: 'package', text: '套餐管理' },
      { to: '/apps', icon: 'apps', text: '应用管理' }
    ]
  },
  {
    label: '设备与审计',
    items: [
      { to: '/devices', icon: 'device', text: '设备管理' },
      { to: '/risk', icon: 'bell', text: '风控中心' },
      { to: '/logs', icon: 'logs', text: '操作日志' }
    ]
  },
  {
    label: '客户服务',
    items: [
      { to: '/support', icon: 'chat', text: '客服工作台', support: true },
      { to: '/support-kb', icon: 'book', text: '客服知识库', perm: 'ops', support: true },
      { to: '/support-staff', icon: 'users', text: '客服团队', perm: 'config' },
      { to: '/support-settings', icon: 'zap', text: '客服设置', perm: 'config' }
    ]
  },
  {
    label: '运营中心',
    items: [
      { to: '/announcements', icon: 'megaphone', text: '公告管理' },
      { to: '/releases', icon: 'download', text: '文件与更新' },
      { to: '/commands', icon: 'command', text: '远程控制' }
    ]
  },
  {
    label: '开放能力',
    items: [
      { to: '/docs', icon: 'book', text: '对接文档' },
      { to: '/apikeys', icon: 'shield', text: 'API 密钥', perm: 'config' },
      { to: '/webhooks', icon: 'link', text: 'Webhook 事件', perm: 'config' }
    ]
  },
  {
    label: '系统',
    items: [
      { to: '/users', icon: 'users', text: '团队成员', perm: 'user' },
      { to: '/settings', icon: 'settings', text: '系统设置', perm: 'settings' }
    ]
  }
]

const nav = computed(() =>
  NAV.map((g) => ({
    ...g,
    items: g.items.filter((it) => hasPerm(it.perm || 'read') && (!it.support || auth.user?.support_enabled !== false))
  })).filter((g) => g.items.length)
)
const roleLabel = computed(() => ROLE_LABELS[auth.user?.role] || auth.user?.role || '')
const displayName = computed(() => auth.user?.support_name || auth.user?.username || 'admin')
const initial = computed(() => (auth.user?.support_name || auth.user?.username || 'A').slice(0, 1).toUpperCase())
const isPublic = computed(() => !!(route.meta && route.meta.public))

watch(
  () => route.fullPath,
  () => {
    sidebarOpen.value = false
    menuOpen.value = false
  }
)

// ---------- sidebar support unread badge ----------
const supportUnread = ref(0)
let badgeTimer = null
async function loadSupportBadge() {
  if (!auth.token) {
    supportUnread.value = 0
    return
  }
  try {
    const d = await get('/support/conversations', { page_size: 1 })
    supportUnread.value = Number(d.counts?.unread || 0)
  } catch (e) {}
}
function onSupportUnread(ev) {
  const n = ev && ev.detail ? Number(ev.detail.unread) : NaN
  if (!Number.isNaN(n)) supportUnread.value = Math.max(0, n)
}
watch(
  () => auth.token,
  (t) => {
    if (t) loadSupportBadge()
    else supportUnread.value = 0
  }
)

onMounted(async () => {
  window.addEventListener('qz-support-unread', onSupportUnread)
  badgeTimer = setInterval(loadSupportBadge, 6000)
  if (!auth.token) return
  try {
    const d = await get('/auth/me')
    updateUser({ ...d.user })
  } catch (e) {}
  loadSupportBadge()
})
onUnmounted(() => {
  window.removeEventListener('qz-support-unread', onSupportUnread)
  if (badgeTimer) clearInterval(badgeTimer)
})

function logout() {
  post('/auth/logout').catch(() => {})
  clearAuth()
  router.push('/login')
  toast('已安全退出登录', 'info')
}

// ---------- password modal ----------
const pwOpen = ref(false)
const pwForm = reactive({ old_password: '', new_password: '', confirm: '' })
const pwBusy = ref(false)
const pwErr = ref('')
function openPw() {
  pwForm.old_password = ''
  pwForm.new_password = ''
  pwForm.confirm = ''
  pwErr.value = ''
  pwOpen.value = true
  menuOpen.value = false
}
async function submitPw() {
  pwErr.value = ''
  if (!pwForm.old_password || !pwForm.new_password) {
    pwErr.value = '请填写完整'
    return
  }
  if (pwForm.new_password.length < 10) {
    pwErr.value = '新密码至少 10 位，且不能过于简单'
    return
  }
  if (pwForm.new_password !== pwForm.confirm) {
    pwErr.value = '两次输入的新密码不一致'
    return
  }
  pwBusy.value = true
  try {
    await post('/auth/password', { old_password: pwForm.old_password, new_password: pwForm.new_password })
    toast('密码已修改，请重新登录')
    pwOpen.value = false
    clearAuth()
    router.push('/login')
  } catch (e) {
    pwErr.value = e.message
  } finally {
    pwBusy.value = false
  }
}

// ---------- 2FA modal ----------
const tfOpen = ref(false)
const tf = reactive({ step: 'setup', qr: '', secret: '', otpauth: '', code: '', password: '', busy: false, err: '' })
async function openTf() {
  menuOpen.value = false
  tf.err = ''
  tf.code = ''
  tf.password = ''
  tf.qr = ''
  tf.secret = ''
  tf.step = auth.user?.totp_enabled ? 'enabled' : 'setup'
  tfOpen.value = true
  if (tf.step === 'setup') await load2FASetup()
}
async function load2FASetup() {
  tf.busy = true
  tf.err = ''
  try {
    const d = await post('/auth/2fa/setup')
    tf.qr = d.qr
    tf.secret = d.secret
    tf.otpauth = d.otpauth
  } catch (e) {
    tf.err = e.message
  } finally {
    tf.busy = false
  }
}
async function enable2FA() {
  tf.err = ''
  if (!tf.code || tf.code.length !== 6) {
    tf.err = '请输入 6 位验证码'
    return
  }
  tf.busy = true
  try {
    await post('/auth/2fa/enable', { code: tf.code.trim() })
    updateUser({ totp_enabled: true })
    toast('两步验证已开启')
    tfOpen.value = false
  } catch (e) {
    tf.err = e.message
  } finally {
    tf.busy = false
  }
}
// ---------- support nickname modal ----------
const nickOpen = ref(false)
const nickForm = reactive({ name: '' })
const nickBusy = ref(false)
const nickErr = ref('')
function openNick() {
  nickForm.name = auth.user?.support_name || ''
  nickErr.value = ''
  menuOpen.value = false
  nickOpen.value = true
}
async function submitNick() {
  nickErr.value = ''
  const name = nickForm.name.trim()
  const len = [...name].length
  if (len < 2 || len > 16) {
    nickErr.value = '客服昵称需为 2~16 个字符'
    return
  }
  nickBusy.value = true
  try {
    const d = await post('/support/my-name', { name })
    updateUser({ support_name: d.support_name || name })
    toast('客服昵称已更新')
    nickOpen.value = false
  } catch (e) {
    nickErr.value = e.message
  } finally {
    nickBusy.value = false
  }
}

async function disable2FA() {
  tf.err = ''
  if (!tf.password) {
    tf.err = '请输入当前密码'
    return
  }
  tf.busy = true
  try {
    await post('/auth/2fa/disable', { password: tf.password })
    updateUser({ totp_enabled: false })
    toast('两步验证已关闭', 'info')
    tfOpen.value = false
  } catch (e) {
    tf.err = e.message
  } finally {
    tf.busy = false
  }
}
</script>

<template>
  <Starfield />
  <router-view v-if="isPublic" />
  <div v-else class="shell">
    <aside class="sidebar" :class="{ open: sidebarOpen }">
      <div class="sidebar-head">
        <div class="brand-logo"><BrandMark /></div>
        <div>
          <div class="brand-name">玄钥台</div>
          <div class="brand-sub">云授权与安全中心</div>
        </div>
        <button class="sidebar-close" type="button" aria-label="关闭菜单" @click="sidebarOpen = false">
          <Icon name="close" :size="18" />
        </button>
      </div>
      <nav class="nav">
        <div v-for="g in nav" :key="g.label" class="nav-group">
          <div class="nav-label">{{ g.label }}</div>
          <router-link v-for="it in g.items" :key="it.to" :to="it.to" class="nav-item" active-class="active">
            <Icon :name="it.icon" :size="17" />
            <span>{{ it.text }}</span>
            <span v-if="it.to === '/support' && supportUnread > 0" class="nav-unread" :title="`${supportUnread} 条未读消息`">
              {{ supportUnread > 99 ? '99+' : supportUnread }}
            </span>
          </router-link>
        </div>
      </nav>
      <div class="sidebar-foot">
        <span>Xuanyue Console v3.0</span>
        <span class="dot ok"></span>
      </div>
    </aside>
    <div v-if="sidebarOpen" class="sidebar-mask" @click="sidebarOpen = false"></div>

    <div class="main">
      <header class="topbar">
        <button class="btn btn-ghost btn-icon menu-btn" type="button" @click="sidebarOpen = true">
          <Icon name="menu" :size="18" />
        </button>
        <div class="topbar-titles">
          <div class="page-title">{{ route.meta.title || '玄钥台' }}</div>
          <div class="page-sub">{{ route.meta.sub || '' }}</div>
        </div>
        <div class="top-right">
          <div class="server-pill"><span class="dot ok"></span> 服务运行中</div>
          <div class="user-chip" @click="menuOpen = !menuOpen">
            <div class="avatar">{{ initial }}</div>
            <div class="user-meta">
              <div class="user-name">{{ displayName }}</div>
              <div class="user-role">{{ roleLabel }}</div>
            </div>
            <Icon name="chevron" :size="14" />
            <div v-if="menuOpen" class="dropdown" @click.stop>
              <button class="dropdown-item" type="button" @click="openNick"><Icon name="chat" :size="15" /> 客服昵称 <span class="badge plain" style="margin-left:auto;max-width:96px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">{{ auth.user?.support_name || '未设置' }}</span></button>
              <button class="dropdown-item" type="button" @click="openPw"><Icon name="lock" :size="15" /> 修改密码</button>
              <button class="dropdown-item" type="button" @click="openTf"><Icon name="shield" :size="15" /> 两步验证 <span v-if="auth.user?.totp_enabled" class="badge ok plain" style="margin-left:auto">已开启</span></button>
              <button class="dropdown-item danger" type="button" @click="logout"><Icon name="logout" :size="15" /> 退出登录</button>
            </div>
          </div>
        </div>
      </header>
      <main class="content">
        <router-view :key="route.fullPath" />
      </main>
    </div>
  </div>

  <!-- 客服昵称 -->
  <Modal v-model="nickOpen" title="客服昵称" width="420px">
    <div class="hint" style="margin-bottom:14px">该昵称会显示在访客客服窗口、人工接入提示和会话分配中，不会公开登录账号。</div>
    <div class="field">
      <label>对外显示的客服昵称</label>
      <input class="input" v-model="nickForm.name" maxlength="16" placeholder="例如：小满、星语" @keyup.enter="submitNick" />
      <span class="form-hint">2~16 个字符；首次使用会随机分配一个好听的昵称，可随时修改</span>
    </div>
    <div v-if="nickErr" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ nickErr }}</div>
    <template #footer>
      <button class="btn btn-ghost" @click="nickOpen = false">取消</button>
      <button class="btn" :disabled="nickBusy" @click="submitNick">{{ nickBusy ? '保存中…' : '保存昵称' }}</button>
    </template>
  </Modal>

  <!-- 修改密码 -->
  <Modal v-model="pwOpen" title="修改登录密码" width="420px">
    <div class="field mb-12">
      <label>当前密码</label>
      <input class="input" type="password" v-model="pwForm.old_password" autocomplete="current-password" placeholder="请输入当前密码" />
    </div>
    <div class="field mb-12">
      <label>新密码</label>
      <input class="input" type="password" v-model="pwForm.new_password" autocomplete="new-password" placeholder="至少 10 位" />
    </div>
    <div class="field">
      <label>确认新密码</label>
      <input class="input" type="password" v-model="pwForm.confirm" autocomplete="new-password" placeholder="再次输入新密码" @keyup.enter="submitPw" />
    </div>
    <div v-if="pwErr" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ pwErr }}</div>
    <template #footer>
      <button class="btn btn-ghost" @click="pwOpen = false">取消</button>
      <button class="btn" :disabled="pwBusy" @click="submitPw">{{ pwBusy ? '提交中…' : '确认修改' }}</button>
    </template>
  </Modal>

  <!-- 两步验证 -->
  <Modal v-model="tfOpen" :title="tf.step === 'enabled' ? '两步验证' : '开启两步验证'" width="430px">
    <template v-if="tf.step === 'enabled'">
      <div class="hint" style="margin-bottom:14px">当前账号已开启两步验证（TOTP）。关闭后登录仅需密码，安全性会降低。</div>
      <div class="field">
        <label>当前密码</label>
        <input class="input" type="password" v-model="tf.password" placeholder="输入密码以关闭两步验证" />
      </div>
    </template>
    <template v-else>
      <div v-if="tf.busy && !tf.qr" class="loading-row"><span class="spinner"></span></div>
      <template v-else>
        <div style="display:flex;gap:16px;align-items:center;flex-wrap:wrap">
          <img v-if="tf.qr" :src="tf.qr" alt="2FA QR" style="width:150px;height:150px;border-radius:12px;background:#fff;padding:6px" />
          <div class="grow" style="min-width:150px">
            <div class="small muted" style="margin-bottom:6px">使用 Google Authenticator / 1Password 等应用扫描二维码，或手动输入密钥：</div>
            <div class="code-block" style="white-space:normal;word-break:break-all">{{ tf.secret }}</div>
          </div>
        </div>
        <div class="field" style="margin-top:14px">
          <label>6 位验证码</label>
          <input class="input" v-model="tf.code" maxlength="6" placeholder="请输入验证器显示的 6 位数字" @keyup.enter="enable2FA" />
        </div>
      </template>
    </template>
    <div v-if="tf.err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ tf.err }}</div>
    <template #footer>
      <button class="btn btn-ghost" @click="tfOpen = false">取消</button>
      <button v-if="tf.step === 'enabled'" class="btn btn-danger" :disabled="tf.busy" @click="disable2FA">关闭两步验证</button>
      <button v-else class="btn" :disabled="tf.busy" @click="enable2FA">{{ tf.busy ? '验证中…' : '验证并开启' }}</button>
    </template>
  </Modal>

  <!-- 确认对话框 -->
  <Teleport to="body">
    <Transition name="fade">
      <div v-if="ui.confirm" class="modal-mask" @mousedown.self="closeConfirm(false)">
        <div class="modal" style="max-width:400px">
          <div class="modal-head">
            <div class="modal-title">{{ ui.confirm.title }}</div>
            <button class="modal-close" @click="closeConfirm(false)"><Icon name="close" :size="18" /></button>
          </div>
          <div class="modal-body" style="color:#b9c8de;font-size:13px;line-height:1.7;white-space:pre-line">{{ ui.confirm.message }}</div>
          <div class="modal-foot">
            <button class="btn btn-ghost" @click="closeConfirm(false)">取消</button>
            <button class="btn" :class="{ 'btn-danger': ui.confirm.danger }" @click="closeConfirm(true)">{{ ui.confirm.okText }}</button>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>

  <!-- Toast -->
  <div class="toast-stack">
    <div v-for="t in ui.toasts" :key="t.id" class="toast" :class="t.type">
      <Icon :name="t.type === 'error' ? 'alert' : t.type === 'info' ? 'info' : 'check'" :size="16" :style="{ color: t.type === 'error' ? '#fca5a5' : t.type === 'info' ? '#67e8f9' : '#6ee7b7', flexShrink: 0, marginTop: '1px' }" />
      <span>{{ t.message }}</span>
    </div>
  </div>
</template>

<style>
.fade-enter-active, .fade-leave-active { transition: opacity .18s ease; }
.fade-enter-from, .fade-leave-to { opacity: 0; }
.fade-enter-active .modal, .fade-leave-active .modal { transition: transform .18s ease; }
.fade-enter-from .modal, .fade-leave-to .modal { transform: translateY(10px) scale(.98); }
</style>
