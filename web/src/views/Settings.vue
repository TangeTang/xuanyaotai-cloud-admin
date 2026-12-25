<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import { get, post } from '../api'
import { auth } from '../store'
import { toast, copyText } from '../ui'

const loading = ref(false)
const basic = reactive({ site_name: '', site_subtitle: '', support_contact: '' })
const sec = reactive({
  lease_ttl_hours: 72,
  rate_limit_client_per_min: 180,
  rate_limit_activate_per_min: 30,
  maintenance_mode: false,
  maintenance_message: ''
})
const info = reactive({ key_id: '', public_key: '', public_key_pem: '', legacy_admin_user: '', legacy_admin_token_masked: '' })
const payChannels = ref([])
const payNote = ref('')
const savingBasic = ref(false)
const savingSec = ref(false)

async function load() {
  loading.value = true
  try {
    const d = await get('/settings')
    const v = d.values || {}
    basic.site_name = v.site_name || ''
    basic.site_subtitle = v.site_subtitle || ''
    basic.support_contact = v.support_contact || ''
    sec.lease_ttl_hours = v.lease_ttl_hours || 72
    sec.rate_limit_client_per_min = v.rate_limit_client_per_min || 180
    sec.rate_limit_activate_per_min = v.rate_limit_activate_per_min || 30
    sec.maintenance_mode = !!v.maintenance_mode
    sec.maintenance_message = v.maintenance_message || ''
    info.key_id = v.key_id || ''
    info.public_key = v.public_key || ''
    info.public_key_pem = v.public_key_pem || ''
    info.legacy_admin_user = v.legacy_admin_user || 'admin'
    info.legacy_admin_token_masked = v.legacy_admin_token_masked || ''
    payChannels.value = d.payment_channels || []
    payNote.value = d.payment_note || ''
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
async function saveBasic() {
  savingBasic.value = true
  try {
    await post('/settings/save', {
      values: {
        site_name: basic.site_name,
        site_subtitle: basic.site_subtitle,
        support_contact: basic.support_contact
      }
    })
    toast('基础信息已保存')
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    savingBasic.value = false
  }
}
async function saveSecurity() {
  savingSec.value = true
  try {
    await post('/settings/save', {
      values: {
        lease_ttl_hours: Number(sec.lease_ttl_hours) || 72,
        rate_limit_client_per_min: Number(sec.rate_limit_client_per_min) || 180,
        rate_limit_activate_per_min: Number(sec.rate_limit_activate_per_min) || 30,
        maintenance_mode: !!sec.maintenance_mode,
        maintenance_message: sec.maintenance_message
      }
    })
    toast('安全策略已保存')
    load()
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    savingSec.value = false
  }
}
const payLogos = { alipay: '支', wechat: '微', usdt: 'U', manual: '人' }
const payFieldLabels = {
  app_id: 'AppID', private_key: '应用私钥', public_key: '平台公钥', notify_url: '异步通知地址',
  mch_id: '商户号', api_key: 'API 密钥', address: '收款地址', network: '网络', rate: '汇率', instructions: '收款说明'
}
function fieldsOf(cfg) {
  return Object.entries(cfg || {}).map(([k]) => payFieldLabels[k] || k)
}
onMounted(load)
</script>

<template>
  <div v-if="loading" class="card loading-row"><span class="spinner"></span> 加载中…</div>
  <div v-else>
    <div class="grid cols-2" style="margin-bottom:16px">
      <div class="card">
        <div class="card-head">
          <div>
            <div class="card-title"><span class="bar-accent"></span>基础信息</div>
            <div class="card-sub">站点名称与客服联系方式</div>
          </div>
        </div>
        <div class="field mb-12">
          <label>站点名称</label>
          <input class="input" v-model="basic.site_name" maxlength="60" placeholder="玄钥台" />
        </div>
        <div class="field mb-12">
          <label>站点副标题</label>
          <input class="input" v-model="basic.site_subtitle" maxlength="120" placeholder="云授权与安全中心" />
        </div>
        <div class="field">
          <label>客服联系方式</label>
          <input class="input" v-model="basic.support_contact" maxlength="120" placeholder="例如：QQ / Telegram / 邮箱" />
        </div>
        <div class="row" style="justify-content:flex-end;margin-top:14px">
          <button class="btn btn-sm" :disabled="savingBasic" @click="saveBasic">{{ savingBasic ? '保存中…' : '保存基础信息' }}</button>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <div>
            <div class="card-title"><span class="bar-accent"></span>安全与客户端策略</div>
            <div class="card-sub">离线租约时长、接口限流与维护模式</div>
          </div>
        </div>
        <div class="form-grid">
          <div class="field">
            <label>离线租约时长（小时）</label>
            <input class="input" type="number" min="1" max="720" v-model.number="sec.lease_ttl_hours" />
            <span class="form-hint">客户端离线可用的最长授权时间，1 - 720</span>
          </div>
          <div class="field">
            <label>在线接口限流（次/分钟/IP）</label>
            <input class="input" type="number" min="10" max="5000" v-model.number="sec.rate_limit_client_per_min" />
            <span class="form-hint">校验、心跳、租约、控制接口共用</span>
          </div>
          <div class="field">
            <label>激活接口限流（次/分钟/IP）</label>
            <input class="input" type="number" min="1" max="1000" v-model.number="sec.rate_limit_activate_per_min" />
          </div>
          <div class="field">
            <label class="row" style="justify-content:space-between;margin-top:4px">
              <span>维护模式</span>
              <span class="switch"><input type="checkbox" v-model="sec.maintenance_mode" /><i></i></span>
            </label>
            <span class="form-hint">开启后心跳接口会返回维护标记</span>
          </div>
          <div class="field full">
            <label>维护提示文案</label>
            <input class="input" v-model="sec.maintenance_message" maxlength="200" placeholder="系统维护中，请稍后重试" />
          </div>
        </div>
        <div class="row" style="justify-content:flex-end;margin-top:14px">
          <button class="btn btn-sm" :disabled="savingSec" @click="saveSecurity">{{ savingSec ? '保存中…' : '保存安全策略' }}</button>
        </div>
      </div>
    </div>

    <div class="card" style="margin-bottom:16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>离线租约公钥（Ed25519）</div>
          <div class="card-sub">客户端获取租约后，用该公钥校验签名，在断网环境下离线判断授权有效性</div>
        </div>
        <span class="badge plain purple">Key ID · {{ info.key_id }}</span>
      </div>
      <div class="grid cols-2" style="gap:12px">
        <div>
          <div class="row between" style="margin-bottom:6px">
            <span class="small muted">Raw Public Key（Base64）</span>
            <button class="btn btn-ghost btn-xs" @click="copyText(info.public_key)"><Icon name="copy" :size="12" /> 复制</button>
          </div>
          <div class="code-block" style="white-space:normal;word-break:break-all">{{ info.public_key }}</div>
        </div>
        <div>
          <div class="row between" style="margin-bottom:6px">
            <span class="small muted">Public Key（PEM）</span>
            <button class="btn btn-ghost btn-xs" @click="copyText(info.public_key_pem)"><Icon name="copy" :size="12" /> 复制</button>
          </div>
          <div class="code-block" style="max-height:112px;overflow:auto">{{ info.public_key_pem }}</div>
        </div>
      </div>
      <div class="hint" style="margin-top:12px">
        客户端调用 <span class="code-tag">POST /api/v1/client/lease</span> 获取租约，返回 <span class="code-tag">payload</span> 与 <span class="code-tag">signature</span>（Base64URL）。签名原文为解码后的 payload 字节，算法 Ed25519；payload 中包含 <span class="code-tag">device</span>、<span class="code-tag">key</span>、<span class="code-tag">lease_expires_at</span> 与 <span class="code-tag">card_expires_at</span>。公钥轮换后可在此处取得新公钥，Key ID 用于客户端识别。
      </div>
    </div>

    <div class="card" style="margin-bottom:16px">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>支付渠道<span class="badge plain muted" style="margin-left:4px">预留</span></div>
          <div class="card-sub">{{ payNote || '支付渠道为预留能力，当前未启用，配置留空。' }}</div>
        </div>
      </div>
      <div class="pay-item" v-for="ch in payChannels" :key="ch.code">
        <div class="pay-logo">{{ payLogos[ch.code] || '付' }}</div>
        <div class="grow">
          <div class="row" style="gap:8px">
            <span class="strong">{{ ch.name }}</span>
            <span class="code-tag">{{ ch.code }}</span>
            <span class="badge plain muted">暂未启用</span>
          </div>
          <div class="small dim" style="margin-top:4px">预留配置项：{{ fieldsOf(ch.config).join('、') }}（全部留空）</div>
        </div>
        <span class="switch" style="pointer-events:none;opacity:.55"><input type="checkbox" disabled /><i></i></span>
      </div>
      <div class="form-hint" style="margin-top:10px">支付渠道在下单、支付回调与自动发卡场景中启用；当前版本仅保留数据结构与界面占位，不产生任何支付行为。</div>
    </div>

    <div class="card">
      <div class="card-head">
        <div>
          <div class="card-title"><span class="bar-accent"></span>兼容与集成信息</div>
          <div class="card-sub">历史启动器、CLI 工具与管理令牌兼容说明</div>
        </div>
      </div>
      <div class="kv-grid">
        <div class="kv"><div class="kv-k">兼容管理员账号</div><div class="kv-v mono">{{ info.legacy_admin_user }}</div></div>
        <div class="kv"><div class="kv-k">旧版管理令牌（脱敏）</div><div class="kv-v mono">{{ info.legacy_admin_token_masked }}</div></div>
        <div class="kv"><div class="kv-k">启动器兼容接口</div><div class="kv-v mono small">GET /huhu_api/activate · GET /huhu_api/verify</div></div>
        <div class="kv"><div class="kv-k">当前登录账号</div><div class="kv-v">{{ auth.user?.username }} <span class="badge plain info" style="margin-left:4px">{{ auth.user?.role }}</span></div></div>
      </div>
      <div class="hint" style="margin-top:12px">
        历史卡密（8 位卡密与 16 位分组卡密）及其 HMAC 令牌校验公式已完整保留，模拟器启动器无需重新激活即可继续使用；CLI 工具 <span class="code-tag">card_key_admin.py</span> 走 <span class="code-tag">/huhu_api/admin/*</span> 旧接口，仍使用本地 <span class="code-tag">card_admin_token.txt</span> 中的令牌。
      </div>
    </div>
  </div>
</template>
