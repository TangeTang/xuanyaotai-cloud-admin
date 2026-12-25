export function fmtTS(ts, withSec = false) {
  if (!ts) return '-'
  const d = new Date(Number(ts) * 1000)
  const p = (n) => String(n).padStart(2, '0')
  const s = `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
  return withSec ? `${s}:${p(d.getSeconds())}` : s
}

export function fmtDate(ts) {
  if (!ts) return '-'
  const d = new Date(Number(ts) * 1000)
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

export function fmtExpire(card) {
  if (!card) return '-'
  if (card.expire_at) return fmtTS(card.expire_at)
  if (card.days === 0) return '长期有效'
  return `激活后 ${card.days} 天`
}

export const CARD_STATUS = {
  unused: { label: '未激活', cls: 'info' },
  used: { label: '已激活', cls: 'ok' },
  expired: { label: '已过期', cls: 'warn' },
  revoked: { label: '已停用', cls: 'bad' },
  unbound: { label: '未绑定', cls: 'muted' }
}

export function cardStatusMeta(status) {
  return CARD_STATUS[status] || { label: status || '-', cls: 'muted' }
}

export const ACTION_LABELS = {
  login: '管理员登录',
  login_fail: '登录失败',
  activate: '卡密激活',
  activate_fail: '激活失败',
  verify: '在线校验',
  verify_fail: '校验失败',
  lease: '离线租约',
  gen: '生成卡密',
  import: '导入卡密',
  revoke: '停用卡密',
  enable: '启用卡密',
  reset: '解绑设备',
  renew: '卡密续期',
  delete: '删除卡密',
  export: '导出卡密',
  migrate: '数据迁移',
  plan_save: '保存套餐',
  plan_delete: '删除套餐',
  password_change: '修改密码',
  app_save: '保存应用',
  app_delete: '删除应用',
  device_block: '封禁设备',
  device_unblock: '解封设备',
  device_unblocked: '解封设备',
  announcement_save: '保存公告',
  announcement_delete: '删除公告',
  command_create: '创建远程指令',
  command_cancel: '取消远程指令',
  command_ack: '设备回执',
  apikey_create: '创建 API 密钥',
  apikey_revoke: '吊销 API 密钥',
  apikey_delete: '删除 API 密钥',
  webhook_save: '保存 Webhook',
  webhook_delete: '删除 Webhook',
  webhook_test: '测试 Webhook',
  settings_save: '更新设置',
  user_save: '保存成员',
  user_delete: '删除成员',
  '2fa_enable': '开启两步验证',
  '2fa_disable': '关闭两步验证'
}

export function actionLabel(a) {
  return ACTION_LABELS[a] || a || '-'
}

export const COMMAND_LABELS = {
  clear_auth: '清除本地授权',
  logout: '强制退出登录',
  restart_app: '重启应用',
  refresh_config: '刷新应用配置',
  update_notice: '弹出通知',
  custom: '自定义指令'
}

export const COMMAND_STATUS = {
  pending: { label: '待拉取', cls: 'info' },
  delivered: { label: '已送达', cls: 'purple' },
  active: { label: '广播中', cls: 'info' },
  acked: { label: '已执行', cls: 'ok' },
  failed: { label: '执行失败', cls: 'bad' },
  cancelled: { label: '已取消', cls: 'muted' }
}

export const WEBHOOK_EVENTS = [
  { value: '*', label: '全部事件' },
  { value: 'card.activated', label: '卡密激活' },
  { value: 'card.renewed', label: '卡密续期' },
  { value: 'card.revoked', label: '卡密停用' },
  { value: 'card.enabled', label: '卡密启用' },
  { value: 'card.deleted', label: '卡密删除' },
  { value: 'card.reset', label: '设备解绑' },
  { value: 'card.device_bound', label: '新设备绑定' },
  { value: 'card.device_unbound', label: '单台设备解绑' },
  { value: 'risk.alert', label: '风控告警' },
  { value: 'batch.generated', label: '批次生成' },
  { value: 'card.imported', label: '卡密导入' },
  { value: 'device.blocked', label: '设备封禁' },
  { value: 'device.unblocked', label: '设备解封' },
  { value: 'command.created', label: '远程指令' }
]

export function pct(part, total) {
  if (!total) return 0
  return Math.round((part / total) * 1000) / 10
}

export function shortDevice(d) {
  if (!d) return '-'
  return d.length > 18 ? d.slice(0, 8) + '…' + d.slice(-6) : d
}
