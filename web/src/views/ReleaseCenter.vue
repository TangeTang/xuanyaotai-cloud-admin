<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { get, post, upload } from '../api'
import { hasPerm } from '../store'
import { toast, confirmDialog, copyText } from '../ui'
import { fmtTS } from '../utils'

const canWrite = computed(() => hasPerm('ops'))
const tab = ref('files')
const loading = ref(false)
const apps = ref([])

const files = ref([])
const allFiles = ref([])
const releaseFiles = ref([])
const releases = ref([])
const hotfixes = ref([])
const downloadSpaces = ref([])
const hotCurrentTarget = ref('')
const hotfixPublicUrl = ref('')
const hotfixKeyReady = ref(true)
const hotShellVersions = ref({})
const hotfixAppTargets = ref({})
const hotfixPublicUrls = ref({})
const updateApi = ref('')
const updateApiExample = computed(() => updateApi.value ? `${updateApi.value}?app_id=${releaseApp.value || '应用ID'}&version_code=当前版本号&device=设备标识` : '')
const fileQ = ref('')
const fileCategory = ref('')
const releaseApp = ref('')
function hotfixesOf(appId) { return hotfixes.value.filter((h) => h.app_id === appId) }
function shellLabelOf(appId) {
  const info = hotShellVersions.value[appId]
  return info ? `v${info.version_name}（code ${info.version_code}）` : '尚未发布'
}
function activeVersionOf(appId) {
  const h = hotfixes.value.find((x) => x.app_id === appId && x.active)
  return h ? h.version : '未发布'
}
function appTargetOf(appId) { return hotfixAppTargets.value[appId] || '' }
function publicUrlOf(appId) { return hotfixPublicUrls.value[appId] || '' }

const CATEGORY = {
  apk: { label: '安装包', cls: 'purple' },
  docs: { label: '文档资料', cls: 'info' },
  video: { label: '视频教程', cls: 'info' },
  file: { label: '通用文件', cls: 'muted' }
}
const appName = (id) => apps.value.find((a) => a.app_id === id)?.name || id || '默认应用'

function fmtSize(n) {
  n = Number(n || 0)
  if (n < 1024) return n + ' B'
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB'
  return (n / 1024 / 1024).toFixed(2) + ' MB'
}
function shortSha(s) {
  if (!s) return '-'
  return s.slice(0, 10) + '…' + s.slice(-6)
}
function copy(v, label) {
  if (!v) return
  copyText(v)
}

async function loadAll() {
  loading.value = true
  try {
    const [fs, afs, rs, hs, as, dls] = await Promise.all([
      get('/files', { q: fileQ.value.trim(), category: fileCategory.value }),
      get('/files'),
      get('/releases', { app_id: releaseApp.value }),
      get('/hotfix'),
      get('/apps'),
      get('/downloads')
    ])
    files.value = fs.items || []
    allFiles.value = afs.items || []
    releaseFiles.value = afs.release_files || []
    releases.value = rs.items || []
    updateApi.value = rs.update_api || ''
    hotfixes.value = hs.items || []
    hotCurrentTarget.value = hs.current_target || ''
    hotfixPublicUrl.value = hs.public_url || ''
    hotfixKeyReady.value = hs.key_ready !== false
    hotShellVersions.value = hs.shell_versions || {}
    hotfixAppTargets.value = hs.app_targets || {}
    hotfixPublicUrls.value = hs.public_urls || {}
    apps.value = as.items || []
    downloadSpaces.value = dls.items || []
  } catch (e) {
    toast(e.message, 'error')
  } finally {
    loading.value = false
  }
}
async function loadFiles() {
  try {
    const [d, all] = await Promise.all([
      get('/files', { q: fileQ.value.trim(), category: fileCategory.value }),
      get('/files')
    ])
    files.value = d.items || []
    allFiles.value = all.items || []
    releaseFiles.value = all.release_files || []
  } catch (e) { toast(e.message, 'error') }
}
async function loadReleases() {
  try {
    const d = await get('/releases', { app_id: releaseApp.value })
    releases.value = d.items || []
    updateApi.value = d.update_api || ''
  } catch (e) { toast(e.message, 'error') }
}
async function loadDownloads() {
  try {
    const d = await get('/downloads')
    downloadSpaces.value = d.items || []
  } catch (e) { toast(e.message, 'error') }
}
async function loadHotfix() {
  try {
    const d = await get('/hotfix')
    hotfixes.value = d.items || []
    hotCurrentTarget.value = d.current_target || ''
    hotfixPublicUrl.value = d.public_url || ''
    hotfixKeyReady.value = d.key_ready !== false
    hotShellVersions.value = d.shell_versions || {}
    hotfixAppTargets.value = d.app_targets || {}
    hotfixPublicUrls.value = d.public_urls || {}
  } catch (e) { toast(e.message, 'error') }
}

/* ---------- file upload / edit ---------- */
const fileOpen = ref(false)
const fileBusy = ref(false)
const fileProgress = ref(null)
const fileErr = ref('')
const fileInput = ref(null)
const fileForm = reactive({ id: 0, name: '', display_name: '', category: 'file', description: '', enabled: true, allow_download: true, file: null })
function onFileCategoryChange() {
  if (fileForm.category === 'video' || fileForm.category === 'docs') fileForm.allow_download = false
}
function openFileUpload() {
  Object.assign(fileForm, { id: 0, name: '', display_name: '', category: 'file', description: '', enabled: true, allow_download: true, file: null })
  if (fileInput.value) fileInput.value.value = ''
  fileErr.value = ''
  fileOpen.value = true
}
async function openDirectUpload() {
  try {
    const r = await post('/files/upload-ticket', {})
    if (r && r.url) window.open(r.url, '_blank', 'noopener')
  } catch (e) { toast(e.message, 'error') }
}
function openFileEdit(f) {
  Object.assign(fileForm, {
    id: f.id, name: f.name, display_name: f.display_name || '', category: f.category,
    description: f.description || '', enabled: !!f.enabled, allow_download: f.allow_download !== false, file: null
  })
  fileErr.value = ''
  fileOpen.value = true
}
function pickFile(e) {
  const f = e.target.files && e.target.files[0]
  fileForm.file = f || null
  if (f && !fileForm.id && !fileForm.name.trim()) fileForm.name = f.name.replace(/\.[^.]+$/, '')
}
async function saveFile() {
  fileErr.value = ''
  if (!fileForm.name.trim()) { fileErr.value = '请填写文件名称'; return }
  fileBusy.value = true
  try {
    if (fileForm.id) {
      await post('/files/update', {
        id: fileForm.id, name: fileForm.name.trim(), display_name: fileForm.display_name.trim(), category: fileForm.category,
        description: fileForm.description, enabled: fileForm.enabled, allow_download: fileForm.allow_download
      })
      toast('文件信息已更新')
    } else {
      if (!fileForm.file) { fileErr.value = '请选择要上传的文件'; fileBusy.value = false; return }
      const fd = new FormData()
      fd.append('file', fileForm.file)
      fd.append('name', fileForm.name.trim())
      fd.append('display_name', fileForm.display_name.trim())
      fd.append('category', fileForm.category)
      fd.append('description', fileForm.description)
      fd.append('allow_download', fileForm.allow_download ? '1' : '0')
      fileProgress.value = { percent: 0, loaded: 0, total: fileForm.file.size || 0 }
      await upload('/files/upload', fd, (p) => { fileProgress.value = p })
      toast('文件已上传')
    }
    fileOpen.value = false
    loadFiles()
  } catch (e) {
    fileErr.value = e.message
  } finally {
    fileBusy.value = false
    fileProgress.value = null
  }
}
async function deleteFile(f) {
  const ok = await confirmDialog({ title: '删除文件', message: `确定删除「${f.name}」吗？下载链接将立即失效。`, okText: '删除', danger: true })
  if (!ok) return
  try {
    await post('/files/delete', { id: f.id })
    toast('文件已删除')
    loadFiles()
  } catch (e) { toast(e.message, 'error') }
}

/* ---------- online text editing ---------- */
const textOpen = ref(false)
const textLoading = ref(false)
const textSaving = ref(false)
const textErr = ref('')
const textMaxBytes = 512 * 1024
const textForm = reactive({ id: 0, name: '', content: '', origSize: 0, origSha: '' })
const textBytes = computed(() => new TextEncoder().encode(textForm.content || '').length)
async function openTextEdit(f) {
  textErr.value = ''
  Object.assign(textForm, { id: f.id, name: f.name, content: '', origSize: f.size || 0, origSha: f.sha256 || '' })
  textOpen.value = true
  textLoading.value = true
  try {
    const d = await get('/files/content', { id: f.id })
    textForm.content = d.content || ''
    textForm.origSize = d.size || 0
  } catch (e) {
    textErr.value = e.message || '读取文本失败'
  } finally {
    textLoading.value = false
  }
}
async function saveTextEdit() {
  textErr.value = ''
  if (textBytes.value > textMaxBytes) { textErr.value = '文本超过 512 KB 限制'; return }
  textSaving.value = true
  try {
    const d = await post('/files/content/save', { id: textForm.id, content: textForm.content })
    toast(d.message || '文本已保存')
    textOpen.value = false
    loadFiles()
  } catch (e) {
    textErr.value = e.message || '保存失败'
  } finally {
    textSaving.value = false
  }
}

/* ---------- customer download spaces ---------- */
const spaceOpen = ref(false)
const spaceBusy = ref(false)
const spaceErr = ref('')
const spaceFileQ = ref('')
const spaceFileTab = ref('files')
const spaceForm = reactive({
  id: 0, slug: '', title: '', description: '', password: '', clear_password: false,
  enabled: true, has_password: false, max_downloads: 0, limit_window_minutes: 0, file_ids: [], file_sections: {}
})
function fmtWindow(min) {
  const m = Number(min) || 0
  if (!m) return ''
  if (m % 1440 === 0) return (m / 1440) + ' 天'
  if (m % 60 === 0) return (m / 60) + ' 小时'
  return m + ' 分钟'
}
const selectedSpaceCount = computed(() => spaceForm.file_ids.length)
const spaceSectionOptions = computed(() => {
  const names = []
  Object.values(spaceForm.file_sections || {}).forEach((v) => {
    const s = String(v || '').trim()
    if (s && !names.includes(s)) names.push(s)
  })
  return names
})
function setSpaceFileSection(fid, val) {
  spaceForm.file_sections = { ...(spaceForm.file_sections || {}), [String(fid)]: val }
}
function removeSpaceFileSection(fid) {
  const next = { ...(spaceForm.file_sections || {}) }
  delete next[String(fid)]
  spaceForm.file_sections = next
}
function onSpaceFileToggle(fid, checked) {
  if (!checked) {
    removeSpaceFileSection(fid)
    return
  }
  if (String(spaceForm.file_sections[String(fid)] || '').trim()) return
  const counts = {}
  Object.values(spaceForm.file_sections || {}).forEach((v) => {
    const s = String(v || '').trim()
    if (s) counts[s] = (counts[s] || 0) + 1
  })
  const top = Object.keys(counts).sort((a, b) => counts[b] - counts[a])[0]
  if (top) setSpaceFileSection(fid, top)
}
const filteredSpaceFiles = computed(() => {
  const q = spaceFileQ.value.trim().toLowerCase()
  if (!q) return allFiles.value
  return allFiles.value.filter((f) => `${f.name} ${f.display_name || ''} ${f.description || ''} ${f.original_name || ''}`.toLowerCase().includes(q))
})
const filteredSpaceReleaseFiles = computed(() => {
  const q = spaceFileQ.value.trim().toLowerCase()
  if (!q) return releaseFiles.value
  return releaseFiles.value.filter((f) => `${f.name} ${f.display_name || ''} ${f.app_name || ''} ${f.app_id || ''} ${f.version_name || ''} ${f.package_name || ''}`.toLowerCase().includes(q))
})
const activeSpaceFiles = computed(() => spaceFileTab.value === 'releases' ? filteredSpaceReleaseFiles.value : filteredSpaceFiles.value)
function spaceSelectedCount(list) {
  const selected = new Set(spaceForm.file_ids)
  return list.filter((f) => selected.has(f.id)).length
}
function randomSpaceSlug() {
  let s = ''
  do {
    s = String(Math.floor(1000 + Math.random() * 9000))
  } while (downloadSpaces.value.some((x) => x.slug === s))
  return s
}
function openSpaceCreate() {
  Object.assign(spaceForm, {
    id: 0, slug: randomSpaceSlug(), title: '', description: '', password: '',
    clear_password: false, enabled: true, has_password: false, max_downloads: 0, limit_window_minutes: 0, file_ids: [], file_sections: {}
  })
  spaceFileQ.value = ''
  spaceFileTab.value = 'files'
  spaceErr.value = ''
  spaceOpen.value = true
  refreshAllFiles()
}
function openSpaceEdit(s) {
  Object.assign(spaceForm, {
    id: s.id, slug: s.slug, title: s.title, description: s.description || '', password: '',
    clear_password: false, enabled: !!s.enabled, has_password: !!s.has_password,
    max_downloads: s.max_downloads || 0, limit_window_minutes: s.limit_window_minutes || 0,
    file_ids: [...(s.file_ids || [])], file_sections: { ...(s.file_sections || {}) }
  })
  spaceFileQ.value = ''
  spaceFileTab.value = 'files'
  spaceErr.value = ''
  spaceOpen.value = true
  refreshAllFiles()
}
async function refreshAllFiles() {
  try {
    const d = await get('/files')
    allFiles.value = d.items || []
    releaseFiles.value = d.release_files || []
  } catch (e) { /* 静默失败，保留现有列表 */ }
}
function selectAllSpaceFiles() {
  const set = new Set(spaceForm.file_ids)
  activeSpaceFiles.value.forEach((f) => set.add(f.id))
  spaceForm.file_ids = [...set]
}
function clearSpaceFiles() {
  spaceForm.file_ids = []
}
async function saveSpace() {
  spaceErr.value = ''
  const slug = spaceForm.slug.trim()
  if (!spaceForm.title.trim()) { spaceErr.value = '请填写下载空间标题'; return }
  if (!/^[0-9A-Za-z_-]{2,24}$/.test(slug)) { spaceErr.value = '访问码仅支持 2-24 位字母、数字、下划线或短横线'; return }
  if (spaceForm.clear_password && spaceForm.password.trim()) { spaceErr.value = '不能同时填写新密码和取消访问密码'; return }
  const md = Number(spaceForm.max_downloads) || 0
  const win = Number(spaceForm.limit_window_minutes) || 0
  if (md < 0 || win < 0) { spaceErr.value = '下载次数与时间窗口不能为负数'; return }
  if (md > 0 && win <= 0) { spaceErr.value = '启用下载次数限制时，请填写时间窗口（分钟，例如 1440 = 24 小时）'; return }
  spaceBusy.value = true
  try {
    const created = !spaceForm.id
    const d = await post('/downloads/save', {
      id: spaceForm.id, slug, title: spaceForm.title.trim(), description: spaceForm.description,
      password: spaceForm.password, clear_password: spaceForm.clear_password,
      enabled: spaceForm.enabled, max_downloads: md, limit_window_minutes: md > 0 ? win : 0,
      file_ids: spaceForm.file_ids, sections: spaceForm.file_sections
    })
    toast(created ? '下载空间已创建' : '下载空间已保存')
    spaceOpen.value = false
    await loadDownloads()
    if (created && d && d.public_url) copy(d.public_url, '下载页链接')
  } catch (e) {
    spaceErr.value = e.message
  } finally {
    spaceBusy.value = false
  }
}
async function deleteSpace(s) {
  const confirmed = await confirmDialog({
    title: '删除下载空间',
    message: `确定删除「${s.title}」吗？客户访问链接将立即失效，文件库中的原文件不会被删除。`,
    okText: '删除', danger: true
  })
  if (!confirmed) return
  try {
    await post('/downloads/delete', { id: s.id })
    toast('下载空间已删除')
    loadDownloads()
  } catch (e) { toast(e.message, 'error') }
}

/* ---------- app releases ---------- */
const relOpen = ref(false)
const relBusy = ref(false)
const relProgress = ref(null)
const relErr = ref('')
const relInput = ref(null)
const relForm = reactive({
  id: 0, app_id: 'default', package_name: 'com.hhsw.boot', version_name: '', version_code: 1,
  min_supported_code: 0, force_update: false, published: true, gray_percent: 100, gray_devices: '', changelog: '', file: null
})
function nextCode(appId) {
  const list = releases.value.filter((r) => r.app_id === appId)
  return list.length ? Math.max(...list.map((r) => Number(r.version_code) || 0)) + 1 : 1
}
function defaultPackageFor(appId) {
  const app = apps.value.find((a) => a.app_id === appId)
  if (app && app.package_name) return app.package_name
  const latest = releases.value.find((r) => r.app_id === appId && r.package_name)
  if (latest) return latest.package_name
  return appId === 'default' ? 'com.hhsw.boot' : ''
}
function onRelAppChange() {
  relForm.version_code = nextCode(relForm.app_id)
  relForm.package_name = defaultPackageFor(relForm.app_id)
}
function openReleaseUpload() {
  const appId = releaseApp.value || apps.value[0]?.app_id || 'default'
  Object.assign(relForm, {
    id: 0, app_id: appId, package_name: defaultPackageFor(appId), version_name: '', version_code: nextCode(appId),
    min_supported_code: 0, force_update: false, published: true, gray_percent: 100, gray_devices: '', changelog: '', file: null
  })
  if (relInput.value) relInput.value.value = ''
  relErr.value = ''
  relOpen.value = true
}
function openReleaseEdit(r) {
  Object.assign(relForm, {
    id: r.id, app_id: r.app_id, package_name: r.package_name || defaultPackageFor(r.app_id), version_name: r.version_name,
    version_code: r.version_code, min_supported_code: r.min_supported_code || 0, force_update: !!r.force_update,
    published: !!r.published, gray_percent: r.gray_percent === undefined || r.gray_percent === null ? 100 : r.gray_percent,
    gray_devices: r.gray_devices || '', changelog: r.changelog || '', file: null
  })
  relErr.value = ''
  relOpen.value = true
}
function pickApk(e) {
  const f = e.target.files && e.target.files[0]
  relForm.file = f || null
  if (f && !relForm.id && !relForm.version_name.trim()) {
    const m = f.name.match(/(\d+\.\d+(?:\.\d+)?)/)
    if (m) relForm.version_name = m[1]
  }
}
async function saveRelease() {
  relErr.value = ''
  if (!relForm.version_name.trim()) { relErr.value = '请填写版本名称'; return }
  if (!(Number(relForm.version_code) > 0)) { relErr.value = '版本代号需为正整数'; return }
  if (!relForm.id && !relForm.package_name.trim()) { relErr.value = '请填写应用包名（也可先在应用管理中配置）'; return }
  const gp = Number(relForm.gray_percent)
  if (isNaN(gp) || gp < 0 || gp > 100) { relErr.value = '灰度比例需在 0 - 100 之间'; return }
  relBusy.value = true
  try {
    if (relForm.id) {
      await post('/releases/save', {
        id: relForm.id, version_name: relForm.version_name.trim(), version_code: Number(relForm.version_code),
        changelog: relForm.changelog, force_update: relForm.force_update, min_supported_code: Number(relForm.min_supported_code) || 0,
        published: relForm.published, channel: 'stable', gray_percent: Math.round(gp), gray_devices: relForm.gray_devices || ''
      })
      toast('版本信息已更新')
    } else {
      if (!relForm.file) { relErr.value = '请选择 APK 安装包'; relBusy.value = false; return }
      const fd = new FormData()
      fd.append('file', relForm.file)
      fd.append('app_id', relForm.app_id)
      fd.append('package_name', relForm.package_name.trim())
      fd.append('version_name', relForm.version_name.trim())
      fd.append('version_code', String(relForm.version_code))
      fd.append('min_supported_code', String(Number(relForm.min_supported_code) || 0))
      fd.append('force_update', relForm.force_update ? '1' : '0')
      fd.append('published', relForm.published ? '1' : '0')
      fd.append('gray_percent', String(Math.round(gp)))
      fd.append('gray_devices', relForm.gray_devices || '')
      fd.append('changelog', relForm.changelog)
      fd.append('name', `${appName(relForm.app_id)}-${relForm.version_name.trim()}.apk`)
      relProgress.value = { percent: 0, loaded: 0, total: relForm.file.size || 0 }
      await upload('/releases/upload', fd, (p) => { relProgress.value = p })
      toast('应用版本已上传发布，安装包已保存到「应用更新」')
    }
    relOpen.value = false
    await Promise.all([loadReleases(), loadFiles()])
  } catch (e) {
    relErr.value = e.message
  } finally {
    relBusy.value = false
    relProgress.value = null
  }
}
async function deleteRelease(r) {
  const ok = await confirmDialog({ title: '删除版本', message: `确定删除 ${r.app_id} 的版本 ${r.version_name}（${r.version_code}）吗？`, okText: '删除', danger: true })
  if (!ok) return
  try {
    await post('/releases/delete', { id: r.id })
    toast('版本记录已删除')
    loadReleases()
  } catch (e) { toast(e.message, 'error') }
}
async function toggleRelease(r) {
  try {
    await post('/releases/save', {
      id: r.id, version_name: r.version_name, version_code: r.version_code, changelog: r.changelog,
      force_update: r.force_update, min_supported_code: r.min_supported_code, published: !r.published, channel: r.channel || 'stable'
    })
    toast(r.published ? '已下线该版本' : '版本已发布')
    loadReleases()
  } catch (e) { toast(e.message, 'error') }
}
async function rollbackRelease(r) {
  const ok = await confirmDialog({
    title: '回滚下架版本',
    message: `确定回滚 ${r.app_id} 的版本 ${r.version_name}（code ${r.version_code}）吗？下架后客户端将不再收到该版本推送，可重新发布恢复。`,
    okText: '回滚下架', danger: true
  })
  if (!ok) return
  try {
    const d = await post('/releases/rollback', { id: r.id })
    toast(d.message || '已回滚下架')
    loadReleases()
  } catch (e) { toast(e.message, 'error') }
}

/* ---------- hotfix ---------- */
const hotOpen = ref(false)
const hotBusy = ref(false)
const hotProgress = ref(null)
const hotErr = ref('')
const hotInput = ref(null)
const hotForm = reactive({ app_id: 'default', version: '', target_sha256: '', notes: '', publish: true, file: null })
function openHotUpload(appId) {
  const now = new Date()
  const p = (n) => String(n).padStart(2, '0')
  const stamp = `${now.getFullYear()}${p(now.getMonth() + 1)}${p(now.getDate())}-${p(now.getHours())}${p(now.getMinutes())}`
  const aid = appId || (apps.value[0] && apps.value[0].app_id) || 'default'
  Object.assign(hotForm, { app_id: aid, version: stamp, target_sha256: appTargetOf(aid), notes: '', publish: true, file: null })
  if (hotInput.value) hotInput.value.value = ''
  hotErr.value = ''
  hotOpen.value = true
}
async function onHotAppChange() {
  hotErr.value = ''
  try {
    const d = await get('/hotfix', { app_id: hotForm.app_id })
    hotForm.target_sha256 = d.current_target || ''
  } catch (e) { hotForm.target_sha256 = '' }
}
function pickHot(e) {
  hotForm.file = (e.target.files && e.target.files[0]) || null
}
async function saveHotfix() {
  hotErr.value = ''
  if (!/^[0-9A-Za-z._-]{1,40}$/.test(hotForm.version.trim())) { hotErr.value = '版本号仅支持字母、数字、点、下划线和短横线'; return }
  if (!hotForm.file) { hotErr.value = '请选择热更脚本文件'; return }
  if (hotForm.target_sha256 && !/^[0-9a-fA-F]{64}$/.test(hotForm.target_sha256.trim())) { hotErr.value = '目标脚本哈希需为 64 位十六进制'; return }
  hotBusy.value = true
  try {
    const fd = new FormData()
    fd.append('file', hotForm.file)
    fd.append('app_id', hotForm.app_id || 'default')
    fd.append('version', hotForm.version.trim())
    fd.append('target_sha256', hotForm.target_sha256.trim())
    fd.append('notes', hotForm.notes)
    fd.append('publish', hotForm.publish ? '1' : '0')
    hotProgress.value = { percent: 0, loaded: 0, total: hotForm.file.size || 0 }
    await upload('/hotfix/upload', fd, (p) => { hotProgress.value = p })
    toast(hotForm.publish ? '热更已签名并发布' : '热更版本已保存')
    hotOpen.value = false
    loadHotfix()
  } catch (e) {
    hotErr.value = e.message
  } finally {
    hotBusy.value = false
    hotProgress.value = null
  }
}
async function activateHotfix(h) {
  const ok = await confirmDialog({ title: '切换热更版本', message: `确定将线上热更切换到 ${h.version} 吗？客户端下次启动将自动拉取。`, okText: '切换' })
  if (!ok) return
  try {
    await post('/hotfix/activate', { id: h.id })
    toast('已切换线上热更版本')
    loadHotfix()
  } catch (e) { toast(e.message, 'error') }
}
async function deleteHotfix(h) {
  const ok = await confirmDialog({ title: '删除热更版本', message: `确定删除热更版本 ${h.version} 吗？`, okText: '删除', danger: true })
  if (!ok) return
  try {
    await post('/hotfix/delete', { id: h.id })
    toast('热更版本已删除')
    loadHotfix()
  } catch (e) { toast(e.message, 'error') }
}
async function importHotfix(appId) {
  try {
    await post('/hotfix/import_current', { app_id: appId || 'default' })
    toast(`已同步 ${appName(appId || 'default')} 当前线上热更`)
    loadHotfix()
  } catch (e) { toast(e.message, 'error') }
}

onMounted(loadAll)
</script>

<template>
  <div>
    <div class="card" style="padding:14px 16px;margin-bottom:16px">
      <div class="row between" style="gap:12px;flex-wrap:wrap">
        <div class="seg-tabs">
          <button :class="{ on: tab === 'files' }" @click="tab = 'files'"><Icon name="download" :size="14" /> 文件下载 <span class="cnt">{{ files.length }}</span></button>
          <button :class="{ on: tab === 'releases' }" @click="tab = 'releases'"><Icon name="apps" :size="14" /> 应用更新 <span class="cnt">{{ releases.length }}</span></button>
          <button :class="{ on: tab === 'hotfix' }" @click="tab = 'hotfix'"><Icon name="zap" :size="14" /> 热更管理 <span class="cnt">{{ hotfixes.length }}</span></button>
          <button :class="{ on: tab === 'downloads' }" @click="tab = 'downloads'"><Icon name="link" :size="14" /> 客户下载 <span class="cnt">{{ downloadSpaces.length }}</span></button>
        </div>
        <div class="row" style="gap:8px">
          <button class="btn btn-ghost btn-sm" @click="loadAll"><Icon name="refresh" :size="14" /> 刷新</button>
          <button v-if="canWrite && tab === 'files'" class="btn btn-sm" @click="openDirectUpload"><Icon name="upload" :size="15" /> 上传文件（直传）</button>
          <button v-if="canWrite && tab === 'files'" class="btn btn-ghost btn-sm" @click="openFileUpload">旧版上传</button>
          <button v-if="canWrite && tab === 'releases'" class="btn btn-sm" @click="openReleaseUpload"><Icon name="upload" :size="15" /> 上传 APK 新版本</button>
          <button v-if="canWrite && tab === 'hotfix'" class="btn btn-sm" @click="openHotUpload()"><Icon name="zap" :size="15" /> 发布热更</button>
          <button v-if="canWrite && tab === 'downloads'" class="btn btn-sm" @click="openSpaceCreate"><Icon name="plus" :size="15" /> 新建下载页</button>
        </div>
      </div>
    </div>

    <!-- 文件下载 -->
    <template v-if="tab === 'files'">
      <div class="card" style="padding:14px 16px;margin-bottom:16px">
        <div class="filters">
          <div class="search-wrap grow" style="min-width:200px">
            <Icon name="search" :size="15" />
            <input class="input search" v-model.trim="fileQ" placeholder="搜索文件名、原始文件名或说明" @keyup.enter="loadFiles" />
          </div>
          <select class="select" v-model="fileCategory" @change="loadFiles">
            <option value="">全部分类</option>
            <option value="file">通用文件</option>
            <option value="docs">文档资料</option>
            <option value="video">视频教程</option>
            <option value="apk">安装包</option>
          </select>
          <button class="btn btn-ghost btn-sm" @click="loadFiles"><Icon name="search" :size="14" /> 查询</button>
        </div>
      </div>
      <div class="card" style="padding:14px 16px">
        <div class="table-wrap">
          <table class="tbl">
            <thead>
              <tr><th>文件</th><th>分类</th><th class="hide-sm">大小</th><th class="hide-sm">SHA256</th><th>下载</th><th>客户访问</th><th>状态</th><th class="hide-sm">上传时间</th><th style="text-align:right">操作</th></tr>
            </thead>
            <tbody>
              <tr v-if="loading"><td colspan="9"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
              <template v-else>
                <tr v-for="f in files" :key="f.id">
                  <td style="max-width:300px">
                    <div class="strong">{{ f.name }}</div>
                    <div class="small dim" style="word-break:break-all">{{ f.original_name }} · /public/files/{{ f.slug }}</div>
                    <div v-if="f.display_name" class="small" style="margin-top:2px;color:#1d4ed8;font-weight:600">客户显示：{{ f.display_name }}</div>
                    <div v-if="f.description" class="small muted" style="margin-top:2px">{{ f.description }}</div>
                  </td>
                  <td><span class="badge" :class="CATEGORY[f.category]?.cls || 'muted'">{{ CATEGORY[f.category]?.label || f.category }}</span></td>
                  <td class="hide-sm small nowrap">{{ fmtSize(f.size) }}</td>
                  <td class="hide-sm"><span class="code-tag" title="点击复制完整哈希" style="cursor:pointer" @click="copy(f.sha256)">{{ shortSha(f.sha256) }}</span></td>
                  <td class="small nowrap">{{ f.downloads }} 次</td>
                  <td><span class="badge" :class="f.allow_download !== false ? 'ok' : 'info'">{{ f.allow_download !== false ? '可下载' : '仅浏览' }}</span></td>
                  <td><span class="badge" :class="f.enabled ? 'ok' : 'muted'">{{ f.enabled ? '启用' : '已停用' }}</span></td>
                  <td class="hide-sm small muted nowrap">{{ fmtTS(f.created_at) }}</td>
                  <td>
                    <div class="actions" style="justify-content:flex-end">
                      <button v-if="f.allow_download !== false" class="btn btn-ghost btn-xs" @click="copy(f.url)"><Icon name="link" :size="12" /> 链接</button>
                      <a v-if="f.allow_download !== false" class="btn btn-ghost btn-xs" :href="f.url" target="_blank" rel="noreferrer"><Icon name="download" :size="12" /> 下载</a>
                      <span v-else class="small dim nowrap">仅在线浏览</span>
                      <button v-if="canWrite && f.editable" class="btn btn-soft btn-xs" @click="openTextEdit(f)"><Icon name="edit" :size="12" /> 编辑文本</button>
                      <button v-if="canWrite" class="btn btn-ghost btn-xs" @click="openFileEdit(f)"><Icon name="edit" :size="12" /> 属性</button>
                      <button v-if="canWrite" class="btn btn-danger btn-xs" @click="deleteFile(f)"><Icon name="trash" :size="12" /></button>
                    </div>
                  </td>
                </tr>
                <tr v-if="!files.length"><td colspan="9"><div class="empty"><Icon name="download" :size="30" /><div>暂无文件，点击右上角上传</div></div></td></tr>
              </template>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- 客户下载空间 -->
    <template v-if="tab === 'downloads'">
      <div class="card" style="padding:16px;margin-bottom:16px">
        <div class="strong" style="font-size:14px">客户下载页</div>
        <div class="small muted" style="margin-top:5px;line-height:1.7">
          面向终端客户的独立文件下载界面，可设置访问密码、挑选展示文件并随时更新内容；访问地址形如
          <span class="code-tag">https://q.vbitai.com/dl/6664</span>。与「文件下载」里用于客户端自动更新的公开链接相互独立，客户下载页不会显示平台品牌。
        </div>
      </div>
      <div class="card" style="padding:14px 16px">
        <div class="table-wrap">
          <table class="tbl">
            <thead>
              <tr><th>下载空间</th><th>访问地址</th><th>文件数</th><th>访问保护</th><th>状态</th><th class="hide-sm">更新时间</th><th style="text-align:right">操作</th></tr>
            </thead>
            <tbody>
              <tr v-if="loading"><td colspan="7"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
              <template v-else>
                <tr v-for="s in downloadSpaces" :key="s.id">
                  <td style="max-width:300px">
                    <div class="strong">{{ s.title }}</div>
                    <div v-if="s.max_downloads" style="margin-top:4px"><span class="badge plain info">每 {{ fmtWindow(s.limit_window_minutes) }} 限下载 {{ s.max_downloads }} 次</span></div>
                    <div v-if="s.description" class="small muted" style="margin-top:2px;white-space:pre-wrap">{{ s.description }}</div>
                  </td>
                  <td class="small"><span class="code-tag" style="cursor:pointer" title="点击复制完整链接" @click="copy(s.public_url)">/dl/{{ s.slug }}</span></td>
                  <td class="small">
                    <div class="nowrap">{{ s.file_count }} 个</div>
                    <div v-if="s.sections?.length" class="dim" style="margin-top:2px">{{ s.sections.join('、') }}</div>
                  </td>
                  <td><span class="badge" :class="s.has_password ? 'info' : 'muted'">{{ s.has_password ? '需访问密码' : '公开访问' }}</span></td>
                  <td><span class="badge" :class="s.enabled ? 'ok' : 'muted'">{{ s.enabled ? '启用中' : '已停用' }}</span></td>
                  <td class="hide-sm small muted nowrap">{{ fmtTS(s.updated_at) }}</td>
                  <td>
                    <div class="actions" style="justify-content:flex-end">
                      <button class="btn btn-ghost btn-xs" @click="copy(s.public_url)"><Icon name="link" :size="12" /> 链接</button>
                      <a class="btn btn-ghost btn-xs" :href="s.public_url" target="_blank" rel="noreferrer"><Icon name="globe" :size="12" /> 打开</a>
                      <button v-if="canWrite" class="btn btn-ghost btn-xs" @click="openSpaceEdit(s)"><Icon name="edit" :size="12" /> 编辑</button>
                      <button v-if="canWrite" class="btn btn-danger btn-xs" @click="deleteSpace(s)"><Icon name="trash" :size="12" /></button>
                    </div>
                  </td>
                </tr>
                <tr v-if="!downloadSpaces.length"><td colspan="7"><div class="empty"><Icon name="link" :size="30" /><div>还没有客户下载页，点击右上角「新建下载页」创建<br/>创建后可把形如 /dl/6664 的链接直接发给客户</div></div></td></tr>
              </template>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- 应用更新 -->
    <template v-if="tab === 'releases'">
      <div class="card" style="padding:14px 16px;margin-bottom:16px">
        <div class="row between" style="gap:12px;flex-wrap:wrap">
          <div class="row" style="gap:8px;align-items:center;flex-wrap:wrap">
            <span class="small muted">应用筛选</span>
            <select class="select" style="width:auto;min-width:150px" v-model="releaseApp" @change="loadReleases">
              <option value="">全部应用</option>
              <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}（{{ a.app_id }}）</option>
            </select>
            <span class="small dim">客户端检查接口：<span class="code-tag" style="cursor:pointer" @click="copy(updateApiExample)">{{ updateApiExample }}</span></span>
          </div>
          <button class="btn btn-ghost btn-sm" @click="copy(updateApi)"><Icon name="copy" :size="13" /> 复制更新接口</button>
        </div>
        <div class="small muted" style="margin-top:8px">此处版本号是壳子（APK 安装包）版本，用于客户端确认并更新安装包；热更脚本版本独立，请到「热更管理」按应用分别维护和确认。</div>
      </div>
      <div class="card" style="padding:14px 16px">
        <div class="table-wrap">
          <table class="tbl">
            <thead>
              <tr><th>壳子版本（APK）</th><th>应用 / 包名</th><th>安装包</th><th>强制更新</th><th>状态</th><th>下载</th><th class="hide-sm">发布时间</th><th style="text-align:right">操作</th></tr>
            </thead>
            <tbody>
              <tr v-if="loading"><td colspan="8"><div class="loading-row"><span class="spinner"></span> 加载中…</div></td></tr>
              <template v-else>
                <tr v-for="r in releases" :key="r.id">
                  <td>
                    <div class="strong">{{ r.version_name }} <span class="badge plain muted">code {{ r.version_code }}</span></div>
                    <div class="small muted" style="max-width:280px;white-space:pre-wrap;margin-top:3px">{{ r.changelog || '暂无更新说明' }}</div>
                  </td>
                  <td class="small">
                    <div>{{ appName(r.app_id) }}</div>
                    <div class="dim">{{ r.app_id }} · {{ r.package_name || '-' }}</div>
                  </td>
                  <td class="small">
                    <div>{{ fmtSize(r.file_size) }} · {{ r.file_name || '未关联文件' }}</div>
                    <div class="dim" style="cursor:pointer" title="点击复制安装包下载链接" @click="copy(r.download_url)">{{ shortSha(r.file_sha256) }}</div>
                  </td>
                  <td>
                    <span class="badge" :class="r.force_update ? 'bad' : 'muted'">{{ r.force_update ? '强制' : '可选' }}</span>
                    <div v-if="r.min_supported_code" class="small dim" style="margin-top:3px">最低 code {{ r.min_supported_code }}</div>
                  </td>
                  <td>
                    <span class="badge" :class="r.published ? 'ok' : 'muted'">{{ r.published ? '已发布' : '草稿' }}</span>
                    <div v-if="r.published" style="margin-top:4px">
                      <span class="badge plain" :class="(r.gray_percent ?? 100) >= 100 ? 'muted' : 'purple'">
                        {{ (r.gray_percent ?? 100) >= 100 ? '全量' : (r.gray_percent <= 0 ? '仅白名单' : '灰度 ' + r.gray_percent + '%') }}
                      </span>
                      <div v-if="r.gray_devices && r.gray_devices.trim()" class="small dim" style="margin-top:2px" :title="r.gray_devices">白名单 {{ r.gray_devices.split(/[\s,;，；]+/).filter(Boolean).length }} 台</div>
                    </div>
                  </td>
                  <td class="small nowrap">{{ r.downloads }} 次</td>
                  <td class="hide-sm small muted nowrap">{{ fmtTS(r.created_at) }}</td>
                  <td>
                    <div class="actions" style="justify-content:flex-end">
                      <button class="btn btn-ghost btn-xs" @click="copy(r.download_url)"><Icon name="link" :size="12" /> 链接</button>
                      <button v-if="canWrite" class="btn btn-ghost btn-xs" @click="toggleRelease(r)">{{ r.published ? '下线' : '发布' }}</button>
                      <button v-if="canWrite && r.published" class="btn btn-danger btn-xs" @click="rollbackRelease(r)">回滚</button>
                      <button v-if="canWrite" class="btn btn-ghost btn-xs" @click="openReleaseEdit(r)"><Icon name="edit" :size="12" /> 编辑</button>
                      <button v-if="canWrite" class="btn btn-danger btn-xs" @click="deleteRelease(r)"><Icon name="trash" :size="12" /></button>
                    </div>
                  </td>
                </tr>
                <tr v-if="!releases.length"><td colspan="8"><div class="empty"><Icon name="apps" :size="30" /><div>暂无应用版本，点击右上角上传 APK</div></div></td></tr>
              </template>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- 热更管理 -->
    <template v-if="tab === 'hotfix'">
      <div class="card" style="padding:14px 16px;margin-bottom:16px">
        <div class="row between" style="gap:12px;flex-wrap:wrap;align-items:center">
          <div class="small muted" style="line-height:1.7">
            <span class="strong" style="color:var(--ink);font-size:13px">热更按应用独立维护</span>
            　壳子版本号用于确认安装包 APK 更新（在「应用更新」维护）；热更版本号仅用于确认热更脚本文件，每个应用独立发布、切换与回滚，互不影响。
          </div>
          <span v-if="!hotfixKeyReady" class="badge bad">签名密钥未配置</span>
        </div>
      </div>

      <div v-if="loading" class="card" style="padding:16px"><div class="loading-row"><span class="spinner"></span> 加载中…</div></div>
      <div v-else-if="!apps.length" class="card" style="padding:16px"><div class="empty"><Icon name="zap" :size="30" /><div>暂无应用，请先在「应用管理」中创建应用</div></div></div>
      <div v-for="a in apps" :key="a.app_id" class="card" style="padding:16px;margin-bottom:16px">
        <div class="row between" style="gap:12px;flex-wrap:wrap;align-items:flex-start">
          <div style="flex:1;min-width:260px">
            <div class="row" style="gap:8px;align-items:center;flex-wrap:wrap;margin-bottom:8px">
              <span class="strong" style="font-size:14px">{{ a.name }}</span>
              <span class="badge muted">{{ a.app_id }}</span>
              <span class="badge info">壳子版本（APK）：{{ shellLabelOf(a.app_id) }}</span>
              <span class="badge ok">热更脚本版本：{{ activeVersionOf(a.app_id) }}</span>
            </div>
            <div class="small muted" style="line-height:1.7">
              热更分发地址：<span class="code-tag" style="cursor:pointer" @click="copy(publicUrlOf(a.app_id))">{{ publicUrlOf(a.app_id) }}</span>
            </div>
            <div class="small" style="margin-top:6px">
              当前目标脚本哈希：<span class="code-tag" style="cursor:pointer" @click="copy(appTargetOf(a.app_id))">{{ appTargetOf(a.app_id) || '尚未获取' }}</span>
            </div>
          </div>
          <div class="row" style="gap:8px">
            <button v-if="canWrite" class="btn btn-ghost btn-sm" @click="openHotUpload(a.app_id)"><Icon name="zap" :size="13" /> 发布热更</button>
            <button v-if="canWrite" class="btn btn-ghost btn-sm" @click="importHotfix(a.app_id)"><Icon name="refresh" :size="13" /> 同步线上版本</button>
          </div>
        </div>
        <div class="table-wrap" style="margin-top:12px">
          <table class="tbl">
            <thead>
              <tr><th>热更版本号</th><th>状态</th><th class="hide-sm">目标脚本哈希</th><th class="hide-sm">补丁哈希</th><th class="hide-sm">大小</th><th class="hide-sm">创建时间</th><th style="text-align:right">操作</th></tr>
            </thead>
            <tbody>
              <tr v-for="h in hotfixesOf(a.app_id)" :key="h.id">
                <td>
                  <div class="strong">{{ h.version }} <span v-if="h.active" class="badge ok" style="margin-left:4px">当前线上</span></div>
                  <div v-if="h.notes" class="small muted">{{ h.notes }}</div>
                  <div class="small dim" style="margin-top:2px">发布人：{{ h.created_by || '-' }}</div>
                </td>
                <td><span class="badge" :class="h.active ? 'ok' : 'muted'">{{ h.active ? '使用中' : '历史版本' }}</span></td>
                <td class="hide-sm"><span class="code-tag" style="cursor:pointer" @click="copy(h.target_sha256)">{{ shortSha(h.target_sha256) }}</span></td>
                <td class="hide-sm"><span class="code-tag" style="cursor:pointer" @click="copy(h.patch_sha256)">{{ shortSha(h.patch_sha256) }}</span></td>
                <td class="hide-sm small nowrap">{{ fmtSize(h.size) }}</td>
                <td class="hide-sm small muted nowrap">{{ fmtTS(h.created_at) }}</td>
                <td>
                  <div class="actions" style="justify-content:flex-end">
                    <button v-if="canWrite && !h.active" class="btn btn-ghost btn-xs" @click="activateHotfix(h)"><Icon name="zap" :size="12" /> 设为当前</button>
                    <button v-if="canWrite && !h.active" class="btn btn-danger btn-xs" @click="deleteHotfix(h)"><Icon name="trash" :size="12" /></button>
                  </div>
                </td>
              </tr>
              <tr v-if="!hotfixesOf(a.app_id).length"><td colspan="7"><div class="empty" style="padding:22px 12px"><Icon name="zap" :size="26" /><div>该应用暂无热更版本，可点击右上角「发布热更」或「同步线上版本」</div></div></td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- 文件上传/编辑弹窗 -->
    <Modal v-model="fileOpen" :title="fileForm.id ? '编辑文件信息' : '上传文件'" width="520px">
      <div class="form-grid">
        <div class="field full">
          <label>选择文件 <span v-if="!fileForm.id" class="req">*</span></label>
          <input ref="fileInput" type="file" class="input" :disabled="!!fileForm.id" :accept="fileForm.category === 'docs' ? '.txt,text/plain' : ''" @change="pickFile" />
          <span class="form-hint">支持任意类型文件，单个不超过 200MB；上传后自动生成公开下载链接</span>
        </div>
        <div class="field full">
          <label>文件名称 <span class="req">*</span></label>
          <input class="input" v-model="fileForm.name" maxlength="120" placeholder="例如：zhiqu-assistant-1.1.1.apk（文件库与实际下载文件名）" />
          <span class="form-hint">实际下载时保留该文件名与扩展名，避免安装或打开异常</span>
        </div>
        <div class="field full">
          <label>客户显示名称</label>
          <input class="input" v-model="fileForm.display_name" maxlength="120" placeholder="例如：智启服务助手 v1.1.1 安装包" />
          <span class="form-hint">选填，仅用于客户下载页展示，客户看到的是这个中文名称，不再显示拼音文件名</span>
        </div>
        <div class="field">
          <label>分类</label>
          <select class="select" v-model="fileForm.category" @change="onFileCategoryChange">
            <option value="file">通用文件</option>
            <option value="docs">文档资料</option>
            <option value="video">视频教程</option>
            <option value="apk">安装包</option>
          </select>
        </div>
        <div class="field">
          <label>客户访问方式</label>
          <select class="select" v-model="fileForm.allow_download">
            <option :value="true">允许下载</option>
            <option :value="false">仅在线浏览（禁止下载）</option>
          </select>
          <span class="form-hint">仅浏览的文件在客户下载页不显示下载按钮：视频可在线播放，文档资料（固定 .txt）可直接在线阅读；选择「视频教程」或「文档资料」会自动设为仅浏览</span>
        </div>
        <div class="field" v-if="fileForm.id">
          <label>启用状态</label>
          <select class="select" v-model="fileForm.enabled">
            <option :value="true">启用</option>
            <option :value="false">已停用</option>
          </select>
        </div>
        <div class="field full">
          <label>文件说明</label>
          <textarea class="textarea" v-model="fileForm.description" rows="2" maxlength="500" placeholder="选填，展示在列表中" style="min-height:60px"></textarea>
        </div>
      </div>
      <div v-if="fileBusy && fileProgress" class="up-progress">
        <div class="up-progress-head">
          <span>{{ fileProgress.percent >= 100 ? '上传完成，正在保存文件…' : '正在上传 ' + fmtSize(fileProgress.loaded) + ' / ' + fmtSize(fileProgress.total) }}</span>
          <span class="strong">{{ fileProgress.percent }}%</span>
        </div>
        <div class="up-progress-bar"><div class="up-progress-fill" :style="{ width: fileProgress.percent + '%' }"></div></div>
      </div>
      <div v-if="fileErr" style="color:#b91c1c;font-size:12.5px;margin-top:10px">{{ fileErr }}</div>
      <template #footer>
        <button class="btn btn-ghost" :disabled="fileBusy" @click="fileOpen = false">取消</button>
        <button class="btn" :disabled="fileBusy" @click="saveFile">{{ fileBusy ? (fileProgress ? (fileProgress.percent >= 100 ? '保存中…' : '上传中 ' + fileProgress.percent + '%') : '处理中…') : (fileForm.id ? '保存修改' : '开始上传') }}</button>
      </template>
    </Modal>

    <!-- 在线编辑文本弹窗 -->
    <Modal v-model="textOpen" :title="'在线编辑文本 · ' + (textForm.name || '')" width="780px">
      <div v-if="textLoading" class="loading-row" style="padding:34px 0"><span class="spinner"></span> 正在读取文本…</div>
      <template v-else>
        <div class="row between" style="margin-bottom:8px;gap:10px;flex-wrap:wrap">
          <span class="small dim">保存后立即覆盖原文件并重新计算大小与 SHA256，客户在线阅读 / 下载即时生效。</span>
          <span class="small mono dim">{{ textBytes }} / {{ textMaxBytes }} 字节</span>
        </div>
        <textarea v-model="textForm.content" class="input mono" spellcheck="false" placeholder="在此输入文本内容…"
          style="width:100%;min-height:380px;line-height:1.7;white-space:pre;overflow:auto;resize:vertical;padding:12px;font-size:13px"></textarea>
        <div class="form-hint" style="margin-top:8px">仅支持 UTF-8 文本，最大 512 KB；当前文件 {{ fmtSize(textForm.origSize) }} → 保存后 {{ fmtSize(textBytes) }}。</div>
      </template>
      <div v-if="textErr" style="color:#b91c1c;font-size:12.5px;margin-top:10px">{{ textErr }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="textOpen = false">取消</button>
        <button class="btn" :disabled="textSaving || textLoading || textBytes > textMaxBytes" @click="saveTextEdit">{{ textSaving ? '保存中…' : '保存文本' }}</button>
      </template>
    </Modal>

    <!-- 客户下载空间弹窗 -->
    <Modal v-model="spaceOpen" :title="spaceForm.id ? '编辑下载空间' : '新建下载空间'" width="640px">
      <div class="form-grid">
        <div class="field full">
          <label>空间标题 <span class="req">*</span></label>
          <input class="input" v-model="spaceForm.title" maxlength="120" placeholder="例如：软件安装包与使用说明" />
        </div>
        <div class="field">
          <label>访问码 <span class="req">*</span></label>
          <div class="space-slug-wrap">
            <span>/dl/</span>
            <input class="input mono" v-model="spaceForm.slug" maxlength="24" placeholder="6664" />
          </div>
          <span class="form-hint">支持 2-24 位字母、数字、下划线或短横线；客户访问地址：https://q.vbitai.com/dl/{{ spaceForm.slug || '访问码' }}</span>
        </div>
        <div class="field">
          <label>访问密码</label>
          <input class="input" v-model="spaceForm.password" maxlength="64" :placeholder="spaceForm.id && spaceForm.has_password ? '已设置，留空保持不变' : '选填，不填则公开访问'" />
          <label v-if="spaceForm.id && spaceForm.has_password" class="space-check-line">
            <input type="checkbox" v-model="spaceForm.clear_password" /> 取消访问密码，改为公开访问
          </label>
          <span class="form-hint">设置后客户打开下载页需先输入该密码</span>
        </div>
        <div class="field full">
          <label>空间说明</label>
          <textarea class="textarea" v-model="spaceForm.description" rows="2" maxlength="500" placeholder="展示在下载页顶部，例如：请下载与设备对应的最新版本安装包" style="min-height:60px"></textarea>
        </div>
        <div class="field">
          <label>访问状态</label>
          <select class="select" v-model="spaceForm.enabled">
            <option :value="true">启用</option>
            <option :value="false">停用（链接暂不可访问）</option>
          </select>
        </div>
        <div class="field">
          <label>下载次数上限</label>
          <input class="input" type="number" min="0" max="100000" v-model.number="spaceForm.max_downloads" placeholder="0 表示不限次数" />
          <span class="form-hint">0 表示不限制；按访客 IP 统计</span>
        </div>
        <div class="field">
          <label>时间窗口（分钟）</label>
          <input class="input" type="number" min="0" max="525600" v-model.number="spaceForm.limit_window_minutes" placeholder="例如 1440 = 24 小时" />
          <span class="form-hint">例如 5 次 / 1440 分钟（24 小时）；填 0 表示不启用限次</span>
        </div>
        <div class="field full">
          <div class="row between" style="margin-bottom:6px;align-items:center">
            <label style="margin:0">展示文件 <span class="dim" style="font-weight:500">已选 {{ selectedSpaceCount }} 个</span></label>
            <div class="row" style="gap:6px">
              <button type="button" class="btn btn-ghost btn-xs" @click="selectAllSpaceFiles">全选当前</button>
              <button type="button" class="btn btn-ghost btn-xs" @click="clearSpaceFiles">清空</button>
            </div>
          </div>
          <div class="row" style="gap:6px;margin-bottom:8px;align-items:center;flex-wrap:wrap">
            <button type="button" class="btn btn-xs" :class="spaceFileTab === 'files' ? '' : 'btn-ghost'" @click="spaceFileTab = 'files'">文件下载（已选 {{ spaceSelectedCount(allFiles) }} / {{ allFiles.length }}）</button>
            <button type="button" class="btn btn-xs" :class="spaceFileTab === 'releases' ? '' : 'btn-ghost'" @click="spaceFileTab = 'releases'">应用更新（已选 {{ spaceSelectedCount(releaseFiles) }} / {{ releaseFiles.length }}）</button>
          </div>
          <input class="input" v-model="spaceFileQ" :placeholder="spaceFileTab === 'releases' ? '搜索应用更新的安装包' : '搜索文件下载中的文件'" style="height:36px;margin-bottom:8px" />
          <div class="space-file-list">
            <div v-for="f in activeSpaceFiles" :key="spaceFileTab + '-' + f.id" class="space-file-item" :class="{ on: spaceForm.file_ids.includes(f.id) }">
              <label class="space-file-check">
                <input type="checkbox" :value="f.id" v-model="spaceForm.file_ids" @change="(e) => onSpaceFileToggle(f.id, e.target.checked)" />
                <div class="space-file-info">
                  <div class="strong" style="font-size:12.5px">{{ f.display_name || f.name }}</div>
                  <div class="small dim" v-if="spaceFileTab === 'releases'">
                    {{ f.app_name || f.app_id }} · v{{ f.version_name }}（code {{ f.version_code }}）· {{ fmtSize(f.size) }} · {{ f.published ? '已发布' : '草稿' }} · 可下载
                  </div>
                  <div class="small dim" v-else>
                    {{ CATEGORY[f.category]?.label || f.category }} · {{ fmtSize(f.size) }} · {{ f.enabled ? '启用' : '已停用' }} · {{ f.allow_download !== false ? '可下载' : '仅浏览' }}
                    <template v-if="f.display_name"> · 原文件名 {{ f.name }}</template>
                  </div>
                </div>
              </label>
              <input v-if="spaceForm.file_ids.includes(f.id)" class="input space-section-input" list="space-section-list" :value="spaceForm.file_sections[f.id] || ''" @input="setSpaceFileSection(f.id, $event.target.value)" maxlength="30" placeholder="分区，如：智启区" />
            </div>
            <div v-if="!activeSpaceFiles.length" class="small dim" style="padding:16px;text-align:center">
              {{ spaceFileTab === 'releases' ? '暂无应用更新的安装包，请先到「应用更新」上传 APK' : '文件库中没有匹配文件，请先到「文件下载」上传' }}
            </div>
          </div>
          <datalist id="space-section-list">
            <option v-for="s in spaceSectionOptions" :key="s" :value="s"></option>
          </datalist>
          <span class="form-hint">「文件下载」与「应用更新」是两套独立文件，可切换上方标签分别勾选；勾选后填写分区，同一分区填相同名称（如「智启区」），客户下载页按分区展示；文件下载的客户显示名称在「文件下载」编辑，应用更新安装包自动使用「应用名称 v版本号 安装包」</span>
        </div>
      </div>
      <div v-if="spaceErr" style="color:#b91c1c;font-size:12.5px;margin-top:10px">{{ spaceErr }}</div>
      <template #footer>
        <button class="btn btn-ghost" @click="spaceOpen = false">取消</button>
        <button class="btn" :disabled="spaceBusy" @click="saveSpace">{{ spaceBusy ? '保存中…' : (spaceForm.id ? '保存修改' : '创建下载页') }}</button>
      </template>
    </Modal>

    <!-- 应用版本上传/编辑弹窗 -->
    <Modal v-model="relOpen" :title="relForm.id ? '编辑壳子版本（APK）' : '上传 APK 新版本（壳子）'" width="580px">
      <div class="form-grid">
        <div class="field" v-if="!relForm.id">
          <label>所属应用</label>
          <select class="select" v-model="relForm.app_id" :disabled="!!releaseApp" @change="onRelAppChange">
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}（{{ a.app_id }}）</option>
          </select>
          <span class="form-hint">每个应用独立维护壳子版本和安装包</span>
        </div>
        <div class="field" v-if="!relForm.id">
          <label>包名</label>
          <input class="input mono" v-model="relForm.package_name" placeholder="例如：com.example.app" />
          <span class="form-hint">自动读取应用管理中配置的包名；客户端请求带 package 时用于匹配校验</span>
        </div>
        <div class="field">
          <label>壳子版本名称 <span class="req">*</span></label>
          <input class="input" v-model="relForm.version_name" maxlength="30" placeholder="例如：1.2.0" />
        </div>
        <div class="field">
          <label>壳子版本代号 versionCode <span class="req">*</span></label>
          <input class="input" type="number" min="1" v-model.number="relForm.version_code" />
          <span class="form-hint">必须大于客户端当前 versionCode 才会提示更新</span>
        </div>
        <div class="field full" v-if="!relForm.id">
          <label>APK 安装包 <span class="req">*</span></label>
          <input ref="relInput" type="file" accept=".apk,application/vnd.android.package-archive" class="input" @change="pickApk" />
          <span class="form-hint">仅支持 .apk，单个不超过 200MB；安装包独立保存在「应用更新」，不会出现在「文件下载」中；需要客户下载时，在「客户下载」的「应用更新」分组里勾选即可</span>
        </div>
        <div class="field">
          <label>最低支持版本代号</label>
          <input class="input" type="number" min="0" v-model.number="relForm.min_supported_code" />
          <span class="form-hint">低于该代号的客户端将强制更新，0 表示不限制</span>
        </div>
        <div class="field">
          <label>更新策略</label>
          <select class="select" v-model="relForm.force_update">
            <option :value="false">普通更新（可稍后）</option>
            <option :value="true">强制更新（必须升级）</option>
          </select>
        </div>
        <div class="field" v-if="!relForm.id">
          <label>发布状态</label>
          <select class="select" v-model="relForm.published">
            <option :value="true">立即发布</option>
            <option :value="false">保存为草稿</option>
          </select>
        </div>
        <div class="field">
          <label>灰度比例（%）</label>
          <input class="input" type="number" min="0" max="100" v-model.number="relForm.gray_percent" />
          <span class="form-hint">100 = 全量；1-99 = 按设备稳定分流；0 = 仅白名单设备可见</span>
        </div>
        <div class="field">
          <label>白名单设备（选填）</label>
          <input class="input mono" v-model="relForm.gray_devices" placeholder="设备标识，逗号或换行分隔" />
          <span class="form-hint">白名单设备始终可见此版本，适合内测；客户端检查更新需带 device 参数</span>
        </div>
        <div class="field full">
          <label>版本更新说明</label>
          <textarea class="textarea" v-model="relForm.changelog" rows="4" maxlength="2000" placeholder="展示在客户端更新弹窗中，支持多行文本"></textarea>
        </div>
      </div>
      <div v-if="relBusy && relProgress" class="up-progress">
        <div class="up-progress-head">
          <span>{{ relProgress.percent >= 100 ? '上传完成，正在发布版本…' : '正在上传 ' + fmtSize(relProgress.loaded) + ' / ' + fmtSize(relProgress.total) }}</span>
          <span class="strong">{{ relProgress.percent }}%</span>
        </div>
        <div class="up-progress-bar"><div class="up-progress-fill" :style="{ width: relProgress.percent + '%' }"></div></div>
      </div>
      <div v-if="relErr" style="color:#b91c1c;font-size:12.5px;margin-top:10px">{{ relErr }}</div>
      <template #footer>
        <button class="btn btn-ghost" :disabled="relBusy" @click="relOpen = false">取消</button>
        <button class="btn" :disabled="relBusy" @click="saveRelease">{{ relBusy ? (relProgress ? (relProgress.percent >= 100 ? '发布中…' : '上传中 ' + relProgress.percent + '%') : '处理中…') : (relForm.id ? '保存修改' : '上传并发布') }}</button>
      </template>
    </Modal>

    <!-- 热更发布弹窗 -->
    <Modal v-model="hotOpen" title="发布热更版本（脚本）" width="560px">
      <div class="form-grid">
        <div class="field">
          <label>所属应用 <span class="req">*</span></label>
          <select class="select" v-model="hotForm.app_id" @change="onHotAppChange">
            <option v-for="a in apps" :key="a.app_id" :value="a.app_id">{{ a.name }}（{{ a.app_id }}）</option>
          </select>
        </div>
        <div class="field">
          <label>热更版本号（脚本） <span class="req">*</span></label>
          <input class="input mono" v-model="hotForm.version" maxlength="40" placeholder="例如：20261220-01" />
          <span class="form-hint">仅用于确认热更脚本文件，与壳子 APK 版本号相互独立</span>
        </div>
        <div class="field full">
          <label>发布方式</label>
          <select class="select" v-model="hotForm.publish">
            <option :value="true">上传后立即设为该应用的线上热更版本</option>
            <option :value="false">仅归档，稍后手动切换</option>
          </select>
        </div>
        <div class="field full">
          <label>热更脚本文件 <span class="req">*</span></label>
          <input ref="hotInput" type="file" class="input" @change="pickHot" />
          <span class="form-hint">上传已适配的 script.lc，后台将按所属应用自动计算 sha256、生成签名清单并同步到该应用的分发目录</span>
        </div>
        <div class="field full">
          <label>目标脚本哈希 target_sha256</label>
          <input class="input mono" v-model="hotForm.target_sha256" maxlength="64" placeholder="留空则沿用当前线上目标脚本哈希" />
          <span class="form-hint">客户端当前原始脚本哈希，需与补丁匹配；默认已带入当前线上值</span>
        </div>
        <div class="field full">
          <label>备注</label>
          <input class="input" v-model="hotForm.notes" maxlength="300" placeholder="例如：关闭云控轮询与心跳上报" />
        </div>
      </div>
      <div v-if="hotBusy && hotProgress" class="up-progress">
        <div class="up-progress-head">
          <span>{{ hotProgress.percent >= 100 ? '上传完成，正在签名发布…' : '正在上传 ' + fmtSize(hotProgress.loaded) + ' / ' + fmtSize(hotProgress.total) }}</span>
          <span class="strong">{{ hotProgress.percent }}%</span>
        </div>
        <div class="up-progress-bar"><div class="up-progress-fill" :style="{ width: hotProgress.percent + '%' }"></div></div>
      </div>
      <div v-if="hotErr" style="color:#b91c1c;font-size:12.5px;margin-top:10px">{{ hotErr }}</div>
      <template #footer>
        <button class="btn btn-ghost" :disabled="hotBusy" @click="hotOpen = false">取消</button>
        <button class="btn" :disabled="hotBusy" @click="saveHotfix">{{ hotBusy ? (hotProgress ? (hotProgress.percent >= 100 ? '签名发布中…' : '上传中 ' + hotProgress.percent + '%') : '签名发布中…') : '签名并发布' }}</button>
      </template>
    </Modal>
  </div>
</template>

<style scoped>
.seg-tabs { display: flex; gap: 6px; flex-wrap: wrap; background: rgba(234, 243, 255, .72); border: 1px solid rgba(12, 27, 51, .06); padding: 4px; border-radius: 999px; }
.seg-tabs button { display: inline-flex; align-items: center; gap: 6px; border: 0; background: transparent; color: var(--muted); font-size: 12.5px; font-weight: 600; padding: 7px 13px; border-radius: 999px; cursor: pointer; transition: .16s; }
.seg-tabs button:hover { color: var(--ink); background: rgba(255, 255, 255, .7); }
.seg-tabs button.on { background: #0c1b33; color: #fff; box-shadow: 0 4px 12px rgba(12, 27, 51, .18); }
.seg-tabs .cnt { font-size: 10.5px; opacity: .72; background: rgba(255, 255, 255, .18); padding: 1px 6px; border-radius: 999px; }
.seg-tabs button:not(.on) .cnt { background: rgba(12, 27, 51, .07); }
.space-slug-wrap { display: flex; align-items: center; height: 40px; padding: 0 12px; border: 1px solid var(--line); border-radius: 12px; background: #fff; transition: border-color .16s, box-shadow .16s; }
.space-slug-wrap:focus-within { border-color: #60a5fa; box-shadow: 0 0 0 4px rgba(37, 99, 235, .12); }
.space-slug-wrap > span { color: var(--dim); font-size: 12.5px; font-weight: 600; flex: none; }
.space-slug-wrap .input { border: 0; box-shadow: none !important; background: transparent; height: 36px; padding-left: 4px; }
.space-check-line { display: inline-flex; align-items: center; gap: 6px; margin-top: 8px; font-size: 12px; color: var(--muted); cursor: pointer; }
.space-check-line input { accent-color: #2563eb; }
.space-file-list { max-height: 232px; overflow-y: auto; border: 1px solid var(--line); border-radius: 14px; background: rgba(244, 248, 254, .68); padding: 6px; display: flex; flex-direction: column; gap: 3px; }
.space-file-item { display: flex; align-items: center; gap: 8px; padding: 8px 9px; border-radius: 10px; transition: background .14s; }
.space-file-item:hover { background: rgba(255, 255, 255, .85); }
.space-file-item.on { background: rgba(37, 99, 235, .09); }
.space-file-check { display: flex; align-items: flex-start; gap: 9px; flex: 1; min-width: 0; cursor: pointer; }
.space-file-check input { margin-top: 2px; accent-color: #2563eb; flex: none; }
.space-file-info { min-width: 0; }
.space-section-input { width: 118px; flex: none; height: 32px !important; font-size: 12px; padding: 0 9px; border-radius: 9px; }
@media (max-width: 520px) {
  .space-file-item { flex-wrap: wrap; }
  .space-section-input { width: 100%; margin-left: 23px; }
}
.space-file-info .strong { word-break: break-word; }
@media (max-width: 640px) {
  .seg-tabs { width: 100%; border-radius: 16px; }
  .seg-tabs button { flex: 1 1 40%; justify-content: center; padding: 8px 6px; }
}
.up-progress { margin-top: 12px; }
.up-progress-head { display: flex; justify-content: space-between; align-items: center; gap: 10px; font-size: 12.5px; color: var(--muted); margin-bottom: 6px; }
.up-progress-bar { height: 8px; border-radius: 999px; background: rgba(12, 27, 51, .08); overflow: hidden; }
.up-progress-fill { height: 100%; border-radius: 999px; background: linear-gradient(90deg, #2563eb, #38bdf8); transition: width .15s ease; }
</style>
