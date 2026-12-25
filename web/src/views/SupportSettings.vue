<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import { get, post } from '../api'
import { toast, copyText } from '../ui'

const loading = ref(true)
const busy = ref(false)
const testing = ref(false)
const testOk = ref(false)
const testMsg = ref('')
const meta = reactive({ keyMask: '', keySet: false, publicUrl: '', widgetUrl: '', embedSnippet: '' })
const apps = ref([])
const integApp = ref('default')

const publicLink = computed(() => {
  const base = meta.publicUrl || ''
  if (!base) return ''
  const appId = integApp.value || 'default'
  return `${base}?app_id=${encodeURIComponent(appId)}&card_key=用户卡密`
})
const widgetSnippet = computed(() => {
  const src = meta.widgetUrl || ''
  if (!src) return ''
  const appId = integApp.value || 'default'
  return '<' + 'script src="' + src + '" data-app-id="' + appId + '" data-card-key="用户卡密" defer></' + 'script>'
})

const form = reactive({
  ai_enabled: true,
  welcome_message: '',
  handoff_keywords: '',
  system_prompt: '',
  llm_base_url: 'https://api.deepseek.com',
  llm_model: 'deepseek-chat',
  llm_api_key: '',
  clear_api_key: false,
  llm_temperature: 0.3,
  top_k: 4,
  handoff_no_match: true,
  no_match_reply: '',
  human_wait_reply: ''
})

async function load() {
  loading.value = true
  try {
    const d = await get('/support/settings')
    Object.assign(form, {
      ai_enabled: !!d.ai_enabled,
      welcome_message: d.welcome_message || '',
      handoff_keywords: d.handoff_keywords || '',
      system_prompt: d.system_prompt || '',
      llm_base_url: d.llm_base_url || 'https://api.deepseek.com',
      llm_model: d.llm_model || 'deepseek-chat',
      llm_api_key: '',
      clear_api_key: false,
      llm_temperature: Number(d.llm_temperature ?? 0.3),
      top_k: Number(d.top_k || 4),
      handoff_no_match: !!d.handoff_no_match,
      no_match_reply: d.no_match_reply || '',
      human_wait_reply: d.human_wait_reply || ''
    })
    meta.keyMask = d.llm_api_key_mask || ''
    meta.keySet = !!d.llm_api_key_set
    meta.publicUrl = d.public_url || ''
    meta.widgetUrl = d.widget_url || ''
    meta.embedSnippet = d.embed_snippet || ''
    testMsg.value = ''
    try {
      const ad = await get('/apps')
      apps.value = ad.items || []
      if (apps.value.length && !apps.value.some((a) => a.app_id === integApp.value)) {
        integApp.value = apps.value[0].app_id
      }
    } catch (e) {}
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}

async function save() {
  if (busy.value) return
  if (!form.ai_enabled && !form.welcome_message.trim()) {
    // allow empty welcome, still fine
  }
  busy.value = true
  try {
    await post('/support/settings/save', {
      ai_enabled: form.ai_enabled,
      welcome_message: form.welcome_message,
      handoff_keywords: form.handoff_keywords,
      system_prompt: form.system_prompt,
      llm_base_url: form.llm_base_url,
      llm_model: form.llm_model,
      llm_api_key: form.clear_api_key ? '' : form.llm_api_key,
      clear_api_key: form.clear_api_key,
      llm_temperature: Number(form.llm_temperature),
      top_k: Number(form.top_k),
      handoff_no_match: form.handoff_no_match,
      no_match_reply: form.no_match_reply,
      human_wait_reply: form.human_wait_reply
    })
    toast('客服设置已保存')
    await load()
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    busy.value = false
  }
}

async function testLLM() {
  if (testing.value) return
  testing.value = true
  testMsg.value = ''
  try {
    const d = await post('/support/test_llm', {})
    testOk.value = true
    testMsg.value = `连接成功，模型回复：${d.reply}`
  } catch (e) {
    testOk.value = false
    testMsg.value = e.message
  } finally {
    testing.value = false
  }
}

onMounted(load)
</script>

<template>
  <div v-if="loading" class="card"><div class="loading-row"><span class="spinner"></span> 加载客服设置…</div></div>
  <div v-else>
    <div class="card" style="margin-bottom:16px;padding:14px 18px">
      <div class="row between cs-top-row" style="gap:10px">
        <div class="hint grow" style="margin:0">
          客服入口：<a :href="meta.publicUrl" target="_blank" rel="noopener">{{ meta.publicUrl }}</a> · 访客无需登录，AI 先依据知识库自动回复，可随时转人工接管。
        </div>
        <button class="btn" type="button" :disabled="busy" @click="save">
          <Icon name="check" :size="15" /> {{ busy ? '保存中…' : '保存全部设置' }}
        </button>
      </div>
    </div>

    <div class="grid cols-2">
      <div class="card">
        <div class="card-head">
          <div>
            <div class="card-title">AI 接待与转人工</div>
            <div class="card-sub">控制智能客服的欢迎语、转人工触发与兜底回复</div>
          </div>
        </div>
        <div class="form-grid">
          <div class="field full">
            <label class="row" style="justify-content:space-between">
              <span>启用 AI 自动回复</span>
              <span class="switch"><input type="checkbox" v-model="form.ai_enabled" /><i></i></span>
            </label>
            <span class="form-hint">关闭后新会话直接进入待接入队列，由人工客服回复</span>
          </div>
          <div class="field full">
            <label>欢迎语</label>
            <textarea class="textarea" v-model="form.welcome_message" rows="2" maxlength="1000" placeholder="访客打开会话时自动发送的第一条消息"></textarea>
          </div>
          <div class="field full">
            <label>转人工关键词</label>
            <input class="input" v-model="form.handoff_keywords" maxlength="1000" placeholder="转人工,人工客服,人工服务,真人客服" />
            <span class="form-hint">用逗号分隔，访客消息包含任意关键词时立即停止 AI 回复并转入人工等待队列</span>
          </div>
          <div class="field full">
            <label class="row" style="justify-content:space-between">
              <span>知识库未匹配时自动转人工</span>
              <span class="switch"><input type="checkbox" v-model="form.handoff_no_match" /><i></i></span>
            </label>
            <span class="form-hint">未检索到相关知识时发送下方兜底回复并转人工；关闭后仍会将问题交给大模型自由回答</span>
          </div>
          <div class="field full">
            <label>未匹配兜底回复</label>
            <textarea class="textarea" v-model="form.no_match_reply" rows="2" maxlength="1000"></textarea>
          </div>
          <div class="field full">
            <label>转人工等待提示</label>
            <textarea class="textarea" v-model="form.human_wait_reply" rows="2" maxlength="1000"></textarea>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <div>
            <div class="card-title">大模型配置</div>
            <div class="card-sub">默认 DeepSeek，也兼容任意 OpenAI 兼容的 Chat Completions 接口</div>
          </div>
        </div>
        <div class="form-grid">
          <div class="field">
            <label>接口地址 Base URL</label>
            <input class="input" v-model="form.llm_base_url" placeholder="https://api.deepseek.com" />
          </div>
          <div class="field">
            <label>模型名称</label>
            <input class="input" v-model="form.llm_model" placeholder="deepseek-chat" />
          </div>
          <div class="field full">
            <label>API Key</label>
            <input class="input" type="password" v-model="form.llm_api_key" autocomplete="new-password" :placeholder="meta.keySet ? `已配置（${meta.keyMask}），留空保持不变` : '请输入 API Key，例如 DeepSeek 控制台创建的 sk-...'" />
            <span class="form-hint">
              推荐在 <a href="https://platform.deepseek.com" target="_blank" rel="noopener">DeepSeek 开放平台</a> 创建 API Key；保存后 AI 自动回复立即生效
            </span>
            <label v-if="meta.keySet" class="row" style="gap:6px;margin-top:8px;font-size:12.5px;color:var(--muted)">
              <input type="checkbox" v-model="form.clear_api_key" /> 保存时清除已配置的 API Key
            </label>
          </div>
          <div class="field">
            <label>回答温度 temperature</label>
            <input class="input" type="number" min="0" max="1.5" step="0.1" v-model.number="form.llm_temperature" />
            <span class="form-hint">越低越稳定严谨，建议 0.2 ~ 0.5</span>
          </div>
          <div class="field">
            <label>知识库引用条数</label>
            <input class="input" type="number" min="1" max="8" step="1" v-model.number="form.top_k" />
            <span class="form-hint">每次提问检索最相关的 1~8 个知识分片</span>
          </div>
          <div class="field full">
            <label>系统提示词</label>
            <textarea class="textarea" v-model="form.system_prompt" rows="5" maxlength="6000"></textarea>
            <span class="form-hint">知识库内容会自动附加到提示词后，不需要在这里写具体业务资料</span>
          </div>
          <div class="field full">
            <div class="row" style="gap:8px;flex-wrap:wrap">
              <button class="btn btn-ghost btn-sm" type="button" :disabled="testing" @click="testLLM">
                <Icon name="zap" :size="14" /> {{ testing ? '测试中…' : '测试模型连接' }}
              </button>
              <span class="form-hint" style="margin:0">测试使用已保存的配置，修改后请先保存</span>
            </div>
            <div v-if="testMsg" class="test-result" :class="testOk ? 'ok' : 'bad'">{{ testMsg }}</div>
          </div>
        </div>
      </div>
    </div>

    <div class="card" style="margin-top:16px">
      <div class="card-head">
        <div>
          <div class="card-title">访客入口与嵌入挂件</div>
          <div class="card-sub">项目（应用）在对接时固定，访客无需选择；每个脚本只会检索对应应用的知识库</div>
        </div>
      </div>
      <div class="form-grid">
        <div class="field">
          <label>对接应用（项目）</label>
          <select class="select" v-model="integApp">
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}（{{ a.app_id }}）</option>
            <option v-if="!apps.length" value="default">默认应用（default）</option>
          </select>
          <span class="form-hint">生成下面的链接与嵌入代码会自动带上应用标识，访客端不显示选择</span>
        </div>
        <div class="field">
          <label>卡密标识说明</label>
          <div class="form-hint" style="margin:0">把示例里的「用户卡密」替换为当前页面用户的卡密（如脚本启动时传入）：填写后该用户聊天永久保留，显示名 = 随机前缀 + 卡密前2位 + 卡密后4位；不填则为随机名匿名聊天，记录 3 天后自动清理</div>
        </div>
        <div class="field full">
          <label>公开客服页面</label>
          <div class="row cs-url-row" style="gap:8px">
            <input class="input grow" :value="publicLink" readonly />
            <button class="btn btn-ghost btn-sm" type="button" @click="copyText(publicLink)"><Icon name="copy" :size="14" /> 复制链接</button>
            <a class="btn btn-ghost btn-sm" :href="publicLink" target="_blank" rel="noopener"><Icon name="globe" :size="14" /> 打开</a>
          </div>
        </div>
        <div class="field full">
          <label>网站挂件嵌入代码</label>
          <div class="code-block">{{ widgetSnippet }}</div>
          <div class="row" style="gap:8px;margin-top:8px">
            <button class="btn btn-ghost btn-sm" type="button" @click="copyText(widgetSnippet)"><Icon name="copy" :size="14" /> 复制嵌入代码</button>
            <span class="form-hint" style="margin:0">粘贴到网页 &lt;/body&gt; 前即可在右下角显示在线客服气泡；已默认绑定当前选择的项目</span>
          </div>
        </div>
        <div class="field full">
          <label>挂件脚本地址</label>
          <div class="code-block">{{ meta.widgetUrl }}</div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cs-url-row { flex-wrap: wrap; min-width: 0; }
.cs-url-row .input { flex: 1 1 220px; width: 100%; min-width: 0; }
@media (max-width: 760px) {
  .cs-top-row { flex-wrap: wrap; }
  .cs-top-row .btn { width: 100%; }
  .cs-url-row .input { flex: 1 1 100%; }
  .cs-url-row .btn { flex: 1 1 auto; justify-content: center; }
}
.test-result { margin-top: 10px; padding: 9px 12px; border-radius: 12px; font-size: 12.5px; line-height: 1.6; word-break: break-word; }
.test-result.ok { background: rgba(16, 185, 129, .1); border: 1px solid rgba(16, 185, 129, .26); color: #047857; }
.test-result.bad { background: rgba(239, 68, 68, .08); border: 1px solid rgba(239, 68, 68, .22); color: #b91c1c; }
</style>
