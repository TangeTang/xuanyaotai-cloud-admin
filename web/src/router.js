import { createRouter, createWebHashHistory } from 'vue-router'
import { auth, hasPerm } from './store'
import Login from './views/Login.vue'
import Dashboard from './views/Dashboard.vue'
import Analytics from './views/Analytics.vue'
import Cards from './views/Cards.vue'
import Batches from './views/Batches.vue'
import Plans from './views/Plans.vue'
import Apps from './views/Apps.vue'
import Devices from './views/Devices.vue'
import Risk from './views/Risk.vue'
import Logs from './views/Logs.vue'
import Announcements from './views/Announcements.vue'
import ReleaseCenter from './views/ReleaseCenter.vue'
import Commands from './views/Commands.vue'
import ApiKeys from './views/ApiKeys.vue'
import Webhooks from './views/Webhooks.vue'
import Docs from './views/Docs.vue'
import Users from './views/Users.vue'
import Settings from './views/Settings.vue'
import Support from './views/Support.vue'
import SupportKB from './views/SupportKB.vue'
import SupportSettings from './views/SupportSettings.vue'
import SupportStaff from './views/SupportStaff.vue'

const routes = [
  { path: '/login', name: 'login', component: Login, meta: { public: true, title: '登录' } },
  { path: '/', redirect: '/dashboard' },
  { path: '/dashboard', name: 'dashboard', component: Dashboard, meta: { title: '数据概览', sub: '授权运营与设备活跃实时总览', perm: 'read' } },
  { path: '/analytics', name: 'analytics', component: Analytics, meta: { title: '运营分析', sub: '分应用：激活漏斗、活跃、留存与版本分布', perm: 'read' } },
  { path: '/cards', name: 'cards', component: Cards, meta: { title: '卡密管理', sub: '生成、导入、查询、续期与批量操作', perm: 'read' } },
  { path: '/batches', name: 'batches', component: Batches, meta: { title: '批次记录', sub: '按批次追踪发放与核销情况', perm: 'read' } },
  { path: '/plans', name: 'plans', component: Plans, meta: { title: '套餐管理', sub: '配置授权时长与定价方案', perm: 'read' } },
  { path: '/apps', name: 'apps', component: Apps, meta: { title: '应用管理', sub: '多应用隔离与客户端版本配置', perm: 'read' } },
  { path: '/devices', name: 'devices', component: Devices, meta: { title: '设备管理', sub: '已绑定设备、在线状态与风控封禁', perm: 'read' } },
  { path: '/risk', name: 'risk', component: Risk, meta: { title: '风控中心', sub: '自动风控规则、告警记录与通知通道', perm: 'read' } },
  { path: '/logs', name: 'logs', component: Logs, meta: { title: '操作日志', sub: '激活、校验、管理与安全审计记录', perm: 'read' } },
  { path: '/announcements', name: 'announcements', component: Announcements, meta: { title: '公告管理', sub: '向客户端推送公告与维护通知', perm: 'read' } },
  { path: '/releases', name: 'releases', component: ReleaseCenter, meta: { title: '文件与更新', sub: '文件下载分发、应用更新、热更管理与客户下载页', perm: 'read' } },
  { path: '/support', name: 'support', component: Support, meta: { title: '客服工作台', sub: '在线会话、AI 接待与人工接管', perm: 'read' } },
  { path: '/support-kb', name: 'support-kb', component: SupportKB, meta: { title: '客服知识库', sub: '录入问答、抓取网页与同步公告', perm: 'ops' } },
  { path: '/support-staff', name: 'support-staff', component: SupportStaff, meta: { title: '客服团队', sub: '管理客服昵称、客服权限与会话负载', perm: 'config' } },
  { path: '/support-settings', name: 'support-settings', component: SupportSettings, meta: { title: '客服设置', sub: 'AI 回复、转人工规则与嵌入挂件', perm: 'config' } },
  { path: '/commands', name: 'commands', component: Commands, meta: { title: '远程控制', sub: '下发远程指令并追踪设备回执', perm: 'read' } },
  { path: '/apikeys', name: 'apikeys', component: ApiKeys, meta: { title: 'API 密钥', sub: '面向自动化脚本与服务端集成的访问密钥', perm: 'read' } },
  { path: '/webhooks', name: 'webhooks', component: Webhooks, meta: { title: 'Webhook', sub: '授权事件实时回调与投递追踪', perm: 'read' } },
  { path: '/docs', name: 'docs', component: Docs, meta: { title: '对接文档', sub: '客户端接入接口说明与多语言调用示例', perm: 'read' } },
  { path: '/users', name: 'users', component: Users, meta: { title: '团队成员', sub: '账号、角色与权限管理', perm: 'user' } },
  { path: '/settings', name: 'settings', component: Settings, meta: { title: '系统设置', sub: '安全策略、离线租约与支付渠道预留', perm: 'settings' } },
  { path: '/:pathMatch(.*)*', redirect: '/dashboard' }
]

const router = createRouter({
  history: createWebHashHistory(),
  routes
})

router.beforeEach((to) => {
  if (to.meta.public) {
    if (auth.token && to.path === '/login') return '/dashboard'
    return true
  }
  if (!auth.token) return '/login'
  if (to.meta.perm && !hasPerm(to.meta.perm)) return '/dashboard'
  return true
})

export default router
