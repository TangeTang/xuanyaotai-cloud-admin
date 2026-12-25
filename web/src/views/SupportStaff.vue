<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { get, post } from '../api'
import { auth, ROLE_LABELS } from '../store'
import { toast } from '../ui'
import { fmtTS } from '../utils'

const items = ref([])
const loading = ref(false)
const modalOpen = ref(false)
const busy = ref(false)
const err = ref('')
const savingId = ref(0)
const form = reactive({ id: 0, username: '', role: '', support_name: '', support_enabled: true, servable: true })

const stats = computed(() => {
  const servable = items.value.filter((i) => i.servable)
  return {
    total: servable.length,
    enabled: servable.filter((i) => i.support_enabled).length,
    active: items.value.reduce((s, i) => s + Number(i.active_count || 0), 0)
  }
})
const editingSelf = computed(() => form.id && auth.user && form.id === auth.user.id)

async function load() {
  loading.value = true
  try {
    const d = await get('/support/staff')
    items.value = d.items || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
function canManage(u) {
  if (!auth.user) return false
  if (auth.user.role === 'owner') return true
  if (u.role === 'owner' || u.role === 'admin') return auth.user.username === u.username
  return true
}
function openEdit(u) {
  if (!canManage(u)) {
    toast('仅所有者可管理管理员账号', 'error')
    return
  }
  Object.assign(form, {
    id: u.id, username: u.username, role: u.role, support_name: u.support_name || '',
    support_enabled: !!u.support_enabled, servable: u.servable
  })
  err.value = ''
  modalOpen.value = true
}
async function save() {
  err.value = ''
  const name = form.support_name.trim()
  if (name && (name.length < 2 || name.length > 16)) {
    err.value = '客服昵称需为 2~16 个字符'
    return
  }
  busy.value = true
  try {
    const d = await post('/support/staff/save', {
      id: form.id,
      support_name: name,
      support_enabled: form.servable ? form.support_enabled : false
    })
    toast(`已保存，客服昵称为「${d.support_name}」`)
    modalOpen.value = false
    load()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}
async function toggle(u) {
  if (!canManage(u)) {
    toast('仅所有者可管理管理员账号', 'error')
    return
  }
  savingId.value = u.id
  try {
    await post('/support/staff/save', {
      id: u.id,
      support_name: u.support_name || '',
      support_enabled: !u.support_enabled
    })
    toast(u.support_enabled ? `已关闭「${u.support_name}」的客服权限` : `已开启「${u.support_name}」的客服权限`)
    load()
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    savingId.value = 0
  }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="card" style="margin-bottom:16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>客服团队管理</div>
          <div class="card-sub">所有者/管理员可统一管理客服昵称与客服权限；关闭后该账号将无法进入客服工作台和接待会话，角色权限可在「团队成员」中调整</div>
        </div>
        <button class="btn btn-sm" :disabled="loading" @click="load"><Icon name="refresh" :size="14" /> 刷新</button>
      </div>
      <div class="grid cols-3" style="gap:10px">
        <div class="kv">
          <div class="kv-k">客服账号</div>
          <div class="strong" style="font-size:20px;margin-top:4px">{{ stats.total }}</div>
        </div>
        <div class="kv">
          <div class="kv-k">已启用客服权限</div>
          <div class="strong" style="font-size:20px;margin-top:4px">{{ stats.enabled }}</div>
        </div>
        <div class="kv">
          <div class="kv-k">当前接待中会话</div>
          <div class="strong" style="font-size:20px;margin-top:4px">{{ stats.active }}</div>
        </div>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr>
              <th>账号</th>
              <th>客服昵称</th>
              <th>角色</th>
              <th>客服权限</th>
              <th>接待中</th>
              <th class="hide-sm">累计会话</th>
              <th class="hide-sm">最近登录</th>
              <th style="text-align:right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td colspan="8"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="u in items" :key="u.id">
                <td>
                  <div class="row" style="gap:9px">
                    <div class="avatar" style="width:28px;height:28px;font-size:12px">{{ (u.support_name || u.username || '?').slice(0, 1).toUpperCase() }}</div>
                    <div>
                      <div class="strong">{{ u.username }} <span v-if="auth.user && u.id === auth.user.id" class="badge plain info" style="margin-left:4px">当前账号</span></div>
                      <div class="small muted">{{ ROLE_LABELS[u.role] || u.role }}</div>
                    </div>
                  </div>
                </td>
                <td>
                  <span v-if="u.support_name" class="badge plain purple">{{ u.support_name }}</span>
                  <span v-else class="muted small">—</span>
                </td>
                <td><span class="badge plain info">{{ ROLE_LABELS[u.role] || u.role }}</span></td>
                <td>
                  <span v-if="!u.servable" class="badge muted">不参与客服</span>
                  <span v-else class="badge" :class="u.support_enabled ? 'ok' : 'bad'">{{ u.support_enabled ? '已启用' : '已关闭' }}</span>
                </td>
                <td><span class="badge" :class="Number(u.active_count) > 0 ? 'warn' : 'muted'">{{ u.active_count || 0 }}</span></td>
                <td class="hide-sm small muted nowrap">{{ u.total_count || 0 }}</td>
                <td class="hide-sm small muted nowrap">{{ u.last_login_at ? fmtTS(u.last_login_at) : '从未登录' }}</td>
                <td>
                  <div class="actions" style="justify-content:flex-end">
                    <button class="btn btn-ghost btn-xs" @click="openEdit(u)"><Icon name="edit" :size="12" /> 设置</button>
                    <button
                      v-if="u.servable && !(auth.user && u.id === auth.user.id)"
                      class="btn btn-xs"
                      :class="u.support_enabled ? 'btn-danger' : 'btn-primary'"
                      :disabled="savingId === u.id"
                      @click="toggle(u)"
                    >
                      {{ u.support_enabled ? '关闭客服' : '启用客服' }}
                    </button>
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>

    <Modal v-model="modalOpen" title="客服设置" width="460px">
      <div class="form-grid">
        <div class="field full">
          <label>登录账号</label>
          <input class="input" :value="form.username" disabled />
          <span class="form-hint">登录账号仅用于后台登录；访客只会看到客服昵称</span>
        </div>
        <div class="field full">
          <label>客服昵称</label>
          <input class="input" v-model="form.support_name" maxlength="16" placeholder="留空保存则自动随机生成一个好听的昵称" />
          <span class="form-hint">2~16 个字符，修改后历史会话中的客服署名会同步更新</span>
        </div>
        <div v-if="form.servable" class="field full">
          <label class="row" style="justify-content:space-between">
            <span>允许该账号参与客服接待</span>
            <span class="switch">
              <input type="checkbox" v-model="form.support_enabled" :disabled="editingSelf" />
              <i></i>
            </span>
          </label>
          <span class="form-hint">{{ editingSelf ? '不能关闭自己的客服权限' : '关闭后该账号无法进入客服工作台、知识库与回复会话' }}</span>
        </div>
      </div>
      <div v-if="err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ err }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="modalOpen = false">取消</button>
        <button class="btn" :disabled="busy" @click="save">{{ busy ? '保存中…' : '保存设置' }}</button>
      </template>
    </Modal>
  </div>
</template>
