<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { get, post } from '../api'
import { hasPerm } from '../store'
import { toast, confirmDialog, copyText } from '../ui'
import { fmtTS } from '../utils'

const canConfig = computed(() => hasPerm('config'))
const items = ref([])
const loading = ref(false)

const modalOpen = ref(false)
const busy = ref(false)
const err = ref('')
const form = reactive({
  id: 0, app_id: '', name: '', platform: 'Android', package_name: '', description: '', status: 1,
  version: '', min_version: '', download_url: '', notice: '',
  license_crypto: 'standard', license_key: ''
})

async function load() {
  loading.value = true
  try {
    const d = await get('/apps')
    items.value = d.items || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
function openCreate() {
  Object.assign(form, {
    id: 0, app_id: '', name: '', platform: 'Android', package_name: '', description: '', status: 1,
    version: '', min_version: '', download_url: '', notice: '',
    license_crypto: 'standard', license_key: ''
  })
  err.value = ''
  modalOpen.value = true
}
async function openEdit(a) {
  Object.assign(form, {
    id: a.id, app_id: a.app_id, name: a.name, platform: a.platform, package_name: a.package_name || '',
    description: a.description, status: a.status,
    version: a.version, min_version: a.min_version, download_url: a.download_url, notice: a.notice,
    license_crypto: a.license_crypto === 'aes256' ? 'aes256' : 'standard', license_key: ''
  })
  err.value = ''
  modalOpen.value = true
  try {
    const d = await get('/apps/crypto', { id: a.id })
    if (form.id === a.id) {
      form.license_crypto = d.license_crypto === 'aes256' ? 'aes256' : 'standard'
      form.license_key = d.license_key || ''
    }
  } catch (e) {}
}
function genKey() {
  const b = new Uint8Array(32)
  crypto.getRandomValues(b)
  form.license_key = Array.from(b).map((x) => x.toString(16).padStart(2, '0')).join('')
}
function copyKey() {
  if (!form.license_key) { toast('暂无密钥，请先点击随机生成', 'error'); return }
  copyText(form.license_key)
  toast('加密密钥已复制')
}
async function save() {
  err.value = ''
  if (!form.name.trim()) {
    err.value = '请填写应用名称'
    return
  }
  if (!form.id && !/^[a-z0-9][a-z0-9_-]{1,31}$/.test(form.app_id.trim())) {
    err.value = '应用标识需为 2-32 位小写字母、数字、下划线或中划线，且以字母或数字开头'
    return
  }
  if (form.package_name.trim() && !/^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$/.test(form.package_name.trim())) {
    err.value = '应用包名格式不正确，例如：com.example.app'
    return
  }
  if (form.license_crypto === 'aes256' && form.license_key.trim() && !/^[0-9a-fA-F]{64}$/.test(form.license_key.trim())) {
    err.value = '应用加密密钥需为 64 位十六进制（32 字节）'
    return
  }
  busy.value = true
  try {
    await post('/apps/save', { ...form, status: form.status ? 1 : 0 })
    toast(form.id ? '应用已更新' : '应用已创建')
    modalOpen.value = false
    load()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}
async function remove(a) {
  const ok = await confirmDialog({
    title: '删除应用',
    message: `确定删除应用「${a.name}」（${a.app_id}）吗？仅当应用下没有卡密时可以删除。`,
    okText: '删除', danger: true
  })
  if (!ok) return
  try {
    await post('/apps/delete', { id: a.id })
    toast('应用已删除')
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
      <div class="small dim">不同应用可使用独立套餐、公告、远程指令与设备风控，卡密以应用维度隔离管理</div>
      <div class="row">
        <button class="btn btn-ghost btn-sm" @click="load"><Icon name="refresh" :size="14" /> 刷新</button>
        <button v-if="canConfig" class="btn btn-sm" @click="openCreate"><Icon name="plus" :size="15" /> 新增应用</button>
      </div>
    </div>

    <div v-if="loading" class="card loading-row"><span class="spinner"></span> 加载中…</div>
    <div v-else class="grid cols-2">
      <div v-for="a in items" :key="a.id" class="card">
        <div class="row between" style="align-items:flex-start">
          <div class="row" style="align-items:center;gap:12px">
            <div class="stat-icon" style="width:40px;height:40px;border-radius:11px"><Icon name="apps" :size="19" /></div>
            <div>
              <div class="strong" style="font-size:15px">{{ a.name }}</div>
              <div class="row" style="gap:6px;margin-top:3px">
                <span class="code-tag">{{ a.app_id }}</span>
                <span class="badge plain muted">{{ a.platform || '通用' }}</span>
                <span v-if="a.package_name" class="badge plain muted">{{ a.package_name }}</span>
                <span v-if="a.license_crypto === 'aes256'" class="badge ok" title="授权接口返回 AES-256-GCM 加密密文">AES-256-GCM</span>
                <span class="badge" :class="a.status ? 'ok' : 'muted'">{{ a.status ? '运行中' : '已停用' }}</span>
              </div>
            </div>
          </div>
          <div v-if="canConfig" class="actions">
            <button class="btn btn-ghost btn-xs" @click="openEdit(a)"><Icon name="edit" :size="12" /> 编辑</button>
            <button v-if="a.app_id !== 'default'" class="btn btn-danger btn-xs" @click="remove(a)"><Icon name="trash" :size="12" /></button>
          </div>
        </div>
        <div class="small muted" style="margin-top:10px;min-height:20px">{{ a.description || '暂无描述' }}</div>
        <div class="divider" style="margin:12px 0"></div>
        <div class="row" style="gap:18px">
          <div><div class="small dim">卡密总数</div><div class="strong" style="font-size:18px">{{ a.card_total }}</div></div>
          <div><div class="small dim">活跃绑定</div><div class="strong c-green" style="font-size:18px">{{ a.active_cards }}</div></div>
          <div><div class="small dim">设备数</div><div class="strong c-cyan" style="font-size:18px">{{ a.devices }}</div></div>
          <div class="grow right">
            <div class="small dim">客户端版本</div>
            <div class="small">{{ a.version || '-' }} <span class="dim" v-if="a.min_version">/ 最低 {{ a.min_version }}</span></div>
          </div>
        </div>
        <div v-if="a.notice || a.download_url" class="hint" style="margin-top:12px;word-break:break-all">
          <span v-if="a.version">最新版本 {{ a.version }}</span>
          <span v-if="a.min_version"> · 最低要求 {{ a.min_version }}</span>
          <span v-if="a.download_url"> · 下载地址：{{ a.download_url }}</span>
          <div v-if="a.notice">升级说明：{{ a.notice }}</div>
        </div>
        <div class="small dim" style="margin-top:10px">最近更新：{{ fmtTS(a.updated_at) }}</div>
      </div>
      <div v-if="!items.length" class="card"><div class="empty"><Icon name="apps" :size="30" /><div>暂无应用</div></div></div>
    </div>

    <Modal v-model="modalOpen" :title="form.id ? '编辑应用' : '新增应用'" width="560px">
      <div class="form-grid">
        <div class="field">
          <label>应用名称 <span class="req">*</span></label>
          <input class="input" v-model="form.name" maxlength="60" placeholder="例如：智启服务" />
        </div>
        <div class="field">
          <label>应用标识 <span class="req">*</span></label>
          <input class="input mono" v-model="form.app_id" :disabled="!!form.id" maxlength="32" placeholder="例如：zhiqu" />
          <span class="form-hint">创建后不可修改，客户端调用时作为 app_id</span>
        </div>
        <div class="field">
          <label>应用包名</label>
          <input class="input mono" v-model="form.package_name" maxlength="120" placeholder="例如：com.example.app" />
          <span class="form-hint">用于该应用 APK 更新时校验包名，并在「应用更新」上传时自动填充；不同应用填写各自包名</span>
        </div>
        <div class="field">
          <label>平台</label>
          <select class="select" v-model="form.platform">
            <option value="Android">Android</option>
            <option value="iOS">iOS</option>
            <option value="Windows">Windows</option>
            <option value="macOS">macOS</option>
            <option value="Web">Web</option>
            <option value="通用">通用</option>
          </select>
        </div>
        <div class="field">
          <label>状态</label>
          <select class="select" v-model.number="form.status">
            <option :value="1">运行中</option>
            <option :value="0">已停用</option>
          </select>
        </div>
        <div class="field">
          <label>客户端最新版本</label>
          <input class="input" v-model="form.version" maxlength="30" placeholder="自动同步，可留空" />
        </div>
        <div class="field">
          <label>最低可用版本</label>
          <input class="input" v-model="form.min_version" maxlength="30" placeholder="例如：2.0.0" />
          <span class="form-hint">以上版本和下载地址由「文件与更新 → 应用更新」发布后自动同步</span>
        </div>
        <div class="field full">
          <label>下载地址</label>
          <input class="input" v-model="form.download_url" maxlength="300" placeholder="自动同步，可留空" />
        </div>
        <div class="field full">
          <label>应用描述</label>
          <input class="input" v-model="form.description" maxlength="300" placeholder="应用说明（选填）" />
        </div>
        <div class="field full">
          <label>卡密/授权加密方式</label>
          <select class="select" v-model="form.license_crypto">
            <option value="standard">标准（Ed25519 离线签名 + HMAC 令牌，兼容现有客户端）</option>
            <option value="aes256">AES-256-GCM 授权密文（增强，需客户端支持解密）</option>
          </select>
          <span class="form-hint">开启 AES-256-GCM 后，激活 / 校验 / 心跳 / 离线租约响应会保留原有字段，并额外返回 license_enc 加密授权密文，旧版客户端不受影响</span>
        </div>
        <template v-if="form.license_crypto === 'aes256'">
          <div class="field full">
            <label>应用加密密钥（64 位十六进制 / 32 字节）</label>
            <div class="row" style="gap:8px">
              <input class="input mono grow" v-model="form.license_key" maxlength="64" placeholder="留空自动生成" />
              <button type="button" class="btn btn-ghost btn-sm" @click="genKey">随机生成</button>
              <button type="button" class="btn btn-ghost btn-sm" @click="copyKey">复制</button>
            </div>
            <span class="form-hint">客户端解密规则：AES-256-GCM，nonce / data 为 Base64URL，data = 密文 + 16 字节认证标签，附加认证数据 AAD = 应用标识（app_id）；修改密钥后旧密钥立即失效</span>
          </div>
        </template>
        <div class="field full">
          <label>版本更新说明</label>
          <textarea class="textarea" v-model="form.notice" rows="2" maxlength="300" style="min-height:64px" placeholder="客户端心跳接口会下发该说明"></textarea>
        </div>
      </div>
      <div v-if="err" style="color:#fca5a5;font-size:12.5px;margin-top:10px">{{ err }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="modalOpen = false">取消</button>
        <button class="btn" :disabled="busy" @click="save">{{ busy ? '保存中…' : '保存应用' }}</button>
      </template>
    </Modal>
  </div>
</template>
