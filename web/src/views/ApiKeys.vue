<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { get, post } from '../api'
import { hasPerm, ROLE_LABELS } from '../store'
import { toast, confirmDialog, copyText } from '../ui'
import { fmtTS } from '../utils'

const canWrite = computed(() => hasPerm('config'))
const items = ref([])
const loading = ref(false)

const modalOpen = ref(false)
const busy = ref(false)
const err = ref('')
const form = reactive({ name: '', role: 'operator' })
const createdKey = ref('')

async function load() {
  loading.value = true
  try {
    const d = await get('/apikeys')
    items.value = d.items || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
function openCreate() {
  form.name = ''
  form.role = 'operator'
  err.value = ''
  createdKey.value = ''
  modalOpen.value = true
}
async function submit() {
  err.value = ''
  if (!form.name.trim()) {
    err.value = '请填写密钥名称'
    return
  }
  busy.value = true
  try {
    const d = await post('/apikeys/create', { name: form.name.trim(), role: form.role })
    createdKey.value = d.key
    toast('API 密钥已创建')
    load()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}
async function revoke(k) {
  const ok = await confirmDialog({ title: '吊销密钥', message: `确定吊销「${k.name}」吗？吊销后使用该密钥的集成将立即失效。`, okText: '吊销', danger: true })
  if (!ok) return
  try {
    await post('/apikeys/revoke', { id: k.id })
    toast('密钥已吊销')
    load()
  } catch (e) {
    toast(e.message, 'error')
  }
}
async function remove(k) {
  const ok = await confirmDialog({ title: '删除密钥', message: `确定永久删除「${k.name}」的记录吗？`, okText: '删除', danger: true })
  if (!ok) return
  try {
    await post('/apikeys/delete', { id: k.id })
    toast('密钥已删除')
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
          <div class="card-title"><span class="bar-accent"></span>API 密钥</div>
          <div class="card-sub">用于脚本或服务端调用管理接口，请求时携带 <span class="code-tag">Authorization: Bearer qk_...</span> 或 <span class="code-tag">X-API-Key: qk_...</span></div>
        </div>
        <button v-if="canWrite" class="btn btn-sm" @click="openCreate"><Icon name="plus" :size="15" /> 创建密钥</button>
      </div>
      <div class="hint">
        密钥权限与角色对应：<b>admin</b> 可管理应用/套餐/Webhook 等配置，<b>operator</b> 可管理卡密与运营，<b>viewer</b> 仅可查询。密钥明文仅在创建时显示一次，请妥善保存；旧版管理令牌仍然兼容（角色等同所有者）。
      </div>
    </div>

    <div class="card" style="padding:14px 16px">
      <div class="table-wrap">
        <table class="tbl">
          <thead>
            <tr><th>名称</th><th>密钥前缀</th><th>角色</th><th class="hide-sm">创建人</th><th class="hide-sm">创建时间</th><th>最近使用</th><th>状态</th><th v-if="canWrite" style="text-align:right">操作</th></tr>
          </thead>
          <tbody>
            <tr v-if="loading"><td colspan="8"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
            <template v-else>
              <tr v-for="k in items" :key="k.id">
                <td class="strong">{{ k.name }}</td>
                <td><span class="key-pill">{{ k.key_prefix }}…</span></td>
                <td><span class="badge plain info">{{ ROLE_LABELS[k.role] || k.role }}</span></td>
                <td class="hide-sm small muted">{{ k.created_by || '-' }}</td>
                <td class="hide-sm small muted nowrap">{{ fmtTS(k.created_at) }}</td>
                <td class="small muted nowrap">{{ k.last_used_at ? fmtTS(k.last_used_at) : '从未使用' }}</td>
                <td><span class="badge" :class="k.revoked ? 'bad' : 'ok'">{{ k.revoked ? '已吊销' : '有效' }}</span></td>
                <td v-if="canWrite">
                  <div class="actions" style="justify-content:flex-end">
                    <button v-if="!k.revoked" class="btn btn-danger btn-xs" @click="revoke(k)">吊销</button>
                    <button class="btn btn-ghost btn-xs" @click="remove(k)"><Icon name="trash" :size="12" /></button>
                  </div>
                </td>
              </tr>
              <tr v-if="!items.length"><td colspan="8"><div class="empty"><Icon name="shield" :size="30" /><div>暂未创建 API 密钥</div></div></td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>

    <Modal v-model="modalOpen" title="创建 API 密钥" width="460px">
      <template v-if="!createdKey">
        <div class="field mb-12">
          <label>密钥名称 <span class="req">*</span></label>
          <input class="input" v-model="form.name" maxlength="40" placeholder="例如：发卡脚本 / 运营后台同步" />
        </div>
        <div class="field">
          <label>权限角色</label>
          <select class="select" v-model="form.role">
            <option value="operator">operator · 管理卡密、设备、公告与远程指令</option>
            <option value="admin">admin · 额外管理应用、套餐、Webhook 与密钥</option>
            <option value="viewer">viewer · 仅查询数据</option>
          </select>
        </div>
        <div v-if="err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ err }}</div>
      </template>
      <template v-else>
        <div class="hint warn" style="margin-bottom:12px">请立即复制并保存该密钥，关闭后将无法再次查看完整内容。</div>
        <div class="key-result">
          <div class="small muted">API 密钥（仅显示一次）</div>
          <div class="big">{{ createdKey }}</div>
          <button class="btn btn-soft btn-sm" @click="copyText(createdKey)"><Icon name="copy" :size="14" /> 复制密钥</button>
        </div>
      </template>
      <template #footer>
        <template v-if="!createdKey">
          <button class="btn btn-ghost" @click="modalOpen = false">取消</button>
          <button class="btn" :disabled="busy" @click="submit">{{ busy ? '创建中…' : '确认创建' }}</button>
        </template>
        <template v-else>
          <button class="btn" @click="modalOpen = false">我已保存</button>
        </template>
      </template>
    </Modal>
  </div>
</template>
