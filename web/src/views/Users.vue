<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { get, post } from '../api'
import { auth, ROLE_LABELS } from '../store'
import { toast, confirmDialog } from '../ui'
import { fmtTS } from '../utils'

const items = ref([])
const loading = ref(false)
const modalOpen = ref(false)
const busy = ref(false)
const err = ref('')
const form = reactive({ id: 0, username: '', password: '', role: 'operator', disabled: false })

const roleDesc = {
  owner: '完全权限：成员管理、系统设置与全部运营能力',
  admin: '可管理应用、套餐、Webhook、API 密钥及所有运营操作',
  operator: '可管理卡密、设备、公告与远程指令，不可修改系统配置',
  viewer: '仅可查看数据与日志'
}
const editingSelf = computed(() => form.id && auth.user && form.id === auth.user.id)

async function load() {
  loading.value = true
  try {
    const d = await get('/users')
    items.value = d.items || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
function openCreate() {
  Object.assign(form, { id: 0, username: '', password: '', role: 'operator', disabled: false })
  err.value = ''
  modalOpen.value = true
}
function openEdit(u) {
  Object.assign(form, { id: u.id, username: u.username, password: '', role: u.role, disabled: u.disabled })
  err.value = ''
  modalOpen.value = true
}
async function save() {
  err.value = ''
  if (!form.id && !/^[a-zA-Z0-9_.-]{2,32}$/.test(form.username.trim())) {
    err.value = '用户名需为 2-32 位字母、数字、下划线或点'
    return
  }
  if (!form.id && form.password.length < 10) {
    err.value = '初始密码至少 10 位，且不能过于简单'
    return
  }
  if (form.password && form.password.length < 10) {
    err.value = '密码至少 10 位，且不能过于简单'
    return
  }
  busy.value = true
  try {
    await post('/users/save', {
      id: form.id || 0,
      username: form.username.trim(),
      password: form.password,
      role: form.role,
      disabled: form.disabled
    })
    toast(form.id ? '成员已更新' : '成员已创建')
    modalOpen.value = false
    load()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}
async function remove(u) {
  const ok = await confirmDialog({ title: '删除成员', message: `确定删除成员「${u.username}」吗？该成员将立即无法登录。`, okText: '删除', danger: true })
  if (!ok) return
  try {
    await post('/users/delete', { id: u.id })
    toast('成员已删除')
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
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>团队成员与角色</div>
          <div class="card-sub">按最小权限原则分配角色，所有敏感操作均记录审计日志</div>
        </div>
        <button class="btn btn-sm" @click="openCreate"><Icon name="plus" :size="15" /> 新增成员</button>
      </div>
      <div class="grid cols-4" style="gap:10px">
        <div v-for="(desc, role) in roleDesc" :key="role" class="kv">
          <div class="kv-k"><span class="badge plain info">{{ ROLE_LABELS[role] }}</span> <span class="mono">{{ role }}</span></div>
          <div class="small muted" style="margin-top:4px">{{ desc }}</div>
        </div>
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr><th>用户名</th><th>角色</th><th>两步验证</th><th>状态</th><th class="hide-sm">最近登录</th><th class="hide-sm">创建时间</th><th style="text-align:right">操作</th></tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td colspan="7"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="u in items" :key="u.id">
                <td>
                  <div class="row" style="gap:9px">
                    <div class="avatar" style="width:28px;height:28px;font-size:12px">{{ u.username.slice(0, 1).toUpperCase() }}</div>
                    <div>
                      <div class="strong">{{ u.username }} <span v-if="auth.user && u.id === auth.user.id" class="badge plain info" style="margin-left:4px">当前账号</span></div>
                    </div>
                  </div>
                </td>
                <td><span class="badge plain purple">{{ ROLE_LABELS[u.role] || u.role }}</span></td>
                <td><span class="badge" :class="u.totp_enabled ? 'ok' : 'muted'">{{ u.totp_enabled ? '已开启' : '未开启' }}</span></td>
                <td><span class="badge" :class="u.disabled ? 'bad' : 'ok'">{{ u.disabled ? '已停用' : '正常' }}</span></td>
                <td class="hide-sm small muted nowrap">{{ u.last_login_at ? fmtTS(u.last_login_at) : '从未登录' }}</td>
                <td class="hide-sm small muted nowrap">{{ fmtTS(u.created_at) }}</td>
                <td>
                  <div class="actions" style="justify-content:flex-end">
                    <button class="btn btn-ghost btn-xs" @click="openEdit(u)"><Icon name="edit" :size="12" /> 编辑</button>
                    <button v-if="!(auth.user && u.id === auth.user.id)" class="btn btn-danger btn-xs" @click="remove(u)"><Icon name="trash" :size="12" /></button>
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>

    <Modal v-model="modalOpen" :title="form.id ? '编辑成员' : '新增成员'" width="460px">
      <div class="form-grid">
        <div class="field">
          <label>用户名 <span class="req">*</span></label>
          <input class="input" v-model="form.username" :disabled="!!form.id" maxlength="32" placeholder="2-32 位字母/数字/下划线" />
        </div>
        <div class="field">
          <label>角色</label>
          <select class="select" v-model="form.role" :disabled="editingSelf">
            <option value="owner">所有者（owner）</option>
            <option value="admin">管理员（admin）</option>
            <option value="operator">操作员（operator）</option>
            <option value="viewer">只读（viewer）</option>
          </select>
        </div>
        <div class="field full">
          <label>{{ form.id ? '重置密码' : '初始密码' }} <span v-if="!form.id" class="req">*</span></label>
          <input class="input" type="password" v-model="form.password" autocomplete="new-password" :placeholder="form.id ? '留空表示不修改密码' : '至少 10 位'" />
          <span class="form-hint">修改密码后该成员的已有登录会话会被强制下线</span>
        </div>
        <div class="field full">
          <label class="row" style="justify-content:space-between">
            <span>停用账号</span>
            <span class="switch"><input type="checkbox" v-model="form.disabled" :disabled="editingSelf" /><i></i></span>
          </label>
        </div>
      </div>
      <div v-if="err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ err }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="modalOpen = false">取消</button>
        <button class="btn" :disabled="busy" @click="save">{{ busy ? '保存中…' : '保存成员' }}</button>
      </template>
    </Modal>
  </div>
</template>
