<script setup>
import { ref, reactive } from 'vue'
import { useRouter } from 'vue-router'
import Icon from '../components/Icon.vue'
import ParticleMark from '../components/ParticleMark.vue'
import BrandMark from '../components/BrandMark.vue'
import { setAuth } from '../store'
import { toast } from '../ui'
import { post } from '../api'

const router = useRouter()
const form = reactive({ username: localStorage.getItem('qz_last_user') || '', password: '', totp_code: '' })
const busy = ref(false)
const err = ref('')
const need2fa = ref(false)

async function submit() {
  err.value = ''
  if (!form.username.trim() || !form.password) {
    err.value = '请输入账号和密码'
    return
  }
  busy.value = true
  try {
    const d = await post('/auth/login', {
      username: form.username.trim(),
      password: form.password,
      totp_code: need2fa.value ? form.totp_code.trim() : ''
    })
    localStorage.setItem('qz_last_user', d.username)
    setAuth(d.token, d.user)
    toast('欢迎回来，' + d.username)
    router.push('/dashboard')
  } catch (e) {
    if (e.code === 'totp_required' || e.code === 'totp_invalid') need2fa.value = true
    err.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="login-page">
    <div class="login-orb a"></div>
    <div class="login-orb b"></div>
    <div class="login-grid-bg"></div>
    <div class="login-wrap">
      <div class="login-hero">
        <div class="login-mark"><ParticleMark char="玄" /></div>
        <div class="brand-logo"><BrandMark /></div>
        <h1>玄钥台</h1>
        <p>云授权与安全中心，面向多应用提供云端授权、卡密运营、文件分发与客户端更新全链路能力。</p>
        <div class="login-points">
          <div class="login-point">
            <div class="ic"><Icon name="key" :size="15" /></div>
            <div><b>多应用授权核心</b>卡密批次、套餐、设备绑定与在线校验统一管理</div>
          </div>
          <div class="login-point">
            <div class="ic"><Icon name="shield" :size="15" /></div>
            <div><b>Ed25519 离线租约</b>断网环境仍可验证授权，安全可控</div>
          </div>
          <div class="login-point">
            <div class="ic"><Icon name="command" :size="15" /></div>
            <div><b>运营与风控</b>公告下发、远程指令、设备封禁与完整审计</div>
          </div>
        </div>
      </div>
      <div class="login-form-side">
        <div class="login-mobile-brand">
          <div class="brand-logo"><BrandMark /></div>
          <div>
            <div class="brand-name">玄钥台</div>
            <div class="brand-sub">云授权与安全中心</div>
          </div>
        </div>
        <h2>欢迎登录</h2>
        <div class="sub">请输入管理员账号密码进入控制台</div>
        <div class="field">
          <label>管理员账号</label>
          <input class="input" v-model="form.username" autocomplete="username" placeholder="请输入账号" />
        </div>
        <div class="field">
          <label>登录密码</label>
          <input class="input" type="password" v-model="form.password" autocomplete="current-password" placeholder="请输入密码" @keyup.enter="submit" />
        </div>
        <div v-if="need2fa" class="field">
          <label>两步验证码</label>
          <input class="input" v-model="form.totp_code" maxlength="6" placeholder="请输入验证器中的 6 位数字" @keyup.enter="submit" />
        </div>
        <div class="login-err">{{ err }}</div>
        <button class="btn btn-block" :disabled="busy" @click="submit">
          <span v-if="busy" class="spinner" style="width:15px;height:15px"></span>
          {{ busy ? '登录中…' : '登录控制台' }}
        </button>
        <div class="login-foot"><Icon name="lock" :size="13" /> 安全连接 · 登录行为全程审计</div>
      </div>
    </div>
  </div>
</template>
