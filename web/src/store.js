import { reactive } from 'vue'

export const auth = reactive({
  token: localStorage.getItem('qz_token') || '',
  user: JSON.parse(localStorage.getItem('qz_user') || 'null')
})

export function setAuth(token, user) {
  auth.token = token || ''
  auth.user = user || null
  if (token) localStorage.setItem('qz_token', token)
  else localStorage.removeItem('qz_token')
  if (user) localStorage.setItem('qz_user', JSON.stringify(user))
  else localStorage.removeItem('qz_user')
}

export function updateUser(user) {
  auth.user = { ...(auth.user || {}), ...user }
  localStorage.setItem('qz_user', JSON.stringify(auth.user))
}

export function clearAuth() {
  setAuth('', null)
}

const PERMS = {
  viewer: ['read'],
  operator: ['read', 'card', 'ops'],
  admin: ['read', 'card', 'ops', 'config'],
  owner: ['read', 'card', 'ops', 'config', 'user', 'settings']
}

export function hasPerm(need) {
  const role = auth.user && auth.user.role
  if (!role) return false
  if (!need) return true
  return (PERMS[role] || []).includes(need)
}

export const ROLE_LABELS = { owner: '所有者', admin: '管理员', operator: '操作员', viewer: '只读' }
