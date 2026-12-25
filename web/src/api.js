import { auth, clearAuth } from './store'

const BASE = '/huhu_api/api/v1'

export class ApiError extends Error {
  constructor(message, code, data) {
    super(message)
    this.code = code || 'error'
    this.data = data
  }
}

function buildQuery(query) {
  if (!query) return ''
  const qs = new URLSearchParams()
  Object.entries(query).forEach(([k, v]) => {
    if (v !== undefined && v !== null && v !== '') qs.set(k, v)
  })
  const s = qs.toString()
  return s ? '?' + s : ''
}

export async function api(path, opts = {}) {
  const { method = 'GET', body, query } = opts
  const headers = {}
  if (auth.token) headers.Authorization = 'Bearer ' + auth.token
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  let res
  try {
    res = await fetch(BASE + path + buildQuery(query), {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined
    })
  } catch (e) {
    throw new ApiError('网络连接失败，请检查网络后重试', 'network')
  }
  let data = null
  try {
    data = await res.json()
  } catch (e) {
    data = null
  }
  if (res.status === 401 || (data && data.code === 'unauthorized')) {
    if (!path.startsWith('/auth/login')) {
      clearAuth()
      if (!location.hash.startsWith('#/login')) location.hash = '#/login'
    }
    throw new ApiError((data && data.message) || '登录已失效，请重新登录', (data && data.code) || 'unauthorized', data)
  }
  if (!res.ok || (data && data.ok === false)) {
    throw new ApiError((data && data.message) || '请求失败（' + res.status + '）', (data && data.code) || 'error', data)
  }
  return data
}

export const get = (path, query) => api(path, { query })
export const post = (path, body) => api(path, { method: 'POST', body: body || {} })

export function upload(path, formData, onProgress) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', BASE + path, true)
    if (auth.token) xhr.setRequestHeader('Authorization', 'Bearer ' + auth.token)
    xhr.upload.onprogress = (e) => {
      if (onProgress && e.lengthComputable && e.total > 0) {
        onProgress({ loaded: e.loaded, total: e.total, percent: Math.min(100, Math.round((e.loaded / e.total) * 100)) })
      }
    }
    xhr.onerror = () => reject(new ApiError('网络连接失败，请检查网络后重试', 'network'))
    xhr.onabort = () => reject(new ApiError('上传已取消', 'aborted'))
    xhr.onload = () => {
      let data = null
      try {
        data = JSON.parse(xhr.responseText)
      } catch (e) {
        data = null
      }
      const status = xhr.status
      if (status === 401 || (data && data.code === 'unauthorized')) {
        clearAuth()
        if (!location.hash.startsWith('#/login')) location.hash = '#/login'
        reject(new ApiError((data && data.message) || '登录已失效，请重新登录', 'unauthorized', data))
        return
      }
      if (status < 200 || status >= 300 || (data && data.ok === false)) {
        reject(new ApiError((data && data.message) || '上传失败（' + status + '）', (data && data.code) || 'error', data))
        return
      }
      resolve(data)
    }
    xhr.send(formData)
  })
}

export async function downloadCsv(path, query, fallbackName = 'export.csv') {
  const headers = {}
  if (auth.token) headers.Authorization = 'Bearer ' + auth.token
  const res = await fetch(BASE + path + buildQuery(query), { headers })
  if (!res.ok) {
    let msg = '导出失败'
    try {
      const j = await res.json()
      msg = j.message || msg
    } catch (e) {}
    throw new ApiError(msg, 'export_failed')
  }
  const blob = await res.blob()
  let filename = fallbackName
  const cd = res.headers.get('Content-Disposition') || ''
  const m = cd.match(/filename="?([^";]+)"?/)
  if (m) filename = m[1]
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 3000)
}
