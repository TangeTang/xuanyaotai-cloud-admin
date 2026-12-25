import { reactive } from 'vue'

export const ui = reactive({
  toasts: [],
  confirm: null
})

let seq = 0

export function toast(message, type = 'success') {
  const id = ++seq
  ui.toasts.push({ id, message, type })
  setTimeout(() => {
    const i = ui.toasts.findIndex((t) => t.id === id)
    if (i >= 0) ui.toasts.splice(i, 1)
  }, 3000)
}

export function confirmDialog({ title = '确认操作', message = '', okText = '确认', danger = false }) {
  return new Promise((resolve) => {
    ui.confirm = { title, message, okText, danger, resolve }
  })
}

export function closeConfirm(result) {
  if (ui.confirm) {
    const cb = ui.confirm.resolve
    ui.confirm = null
    cb(!!result)
  }
}

export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text)
    toast('已复制到剪贴板')
    return true
  } catch (e) {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    try {
      document.execCommand('copy')
      toast('已复制到剪贴板')
      return true
    } catch (err) {
      toast('复制失败，请手动复制', 'error')
      return false
    } finally {
      ta.remove()
    }
  }
}
