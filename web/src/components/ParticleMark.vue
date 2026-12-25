<script setup>
import { ref, onMounted, onBeforeUnmount } from 'vue'

const props = defineProps({
  char: { type: String, default: '启' }
})

const canvas = ref(null)
let raf = 0
let ctx = null
let W = 0
let H = 0
let dpr = 1
let particles = []
let ambient = []
let reduced = false
let ro = null
let last = 0

function rand(a, b) {
  return a + Math.random() * (b - a)
}

function pickColor(x, y) {
  const t = (x / W) * 0.62 + (y / H) * 0.38
  const r = Math.random()
  if (r < 0.62 - t * 0.5) return 'white'
  if (r < 0.88 - t * 0.2) return 'cyan'
  return 'blue'
}

function build() {
  const cv = canvas.value
  if (!cv) return
  const rect = cv.getBoundingClientRect()
  if (rect.width < 10 || rect.height < 10) return
  dpr = Math.min(window.devicePixelRatio || 1, 2)
  W = rect.width
  H = rect.height
  cv.width = Math.round(W * dpr)
  cv.height = Math.round(H * dpr)
  ctx = cv.getContext('2d')
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0)

  const off = document.createElement('canvas')
  off.width = Math.ceil(W)
  off.height = Math.ceil(H)
  const octx = off.getContext('2d', { willReadFrequently: true })
  const fs = Math.min(W * 0.94, H * 0.94)
  octx.fillStyle = '#fff'
  octx.textAlign = 'center'
  octx.textBaseline = 'middle'
  octx.font = `900 ${fs}px "PingFang SC", "Microsoft YaHei", "Noto Sans SC", "SimHei", sans-serif`
  octx.fillText(props.char, W / 2, H / 2 + fs * 0.03)

  const img = octx.getImageData(0, 0, off.width, off.height).data
  const step = Math.max(3, Math.round(fs / 132))
  particles = []
  for (let y = 0; y < off.height; y += step) {
    for (let x = 0; x < off.width; x += step) {
      const a = img[(y * off.width + x) * 4 + 3]
      if (a > 110) {
        const jx = rand(-step * 0.34, step * 0.34)
        const jy = rand(-step * 0.34, step * 0.34)
        const px = x + jx
        const py = y + jy
        particles.push({
          tx: px,
          ty: py,
          x: px + rand(-16, 16),
          y: py + rand(-16, 16),
          ph: rand(0, Math.PI * 2),
          sp: rand(0.5, 1.6),
          amp: rand(0.35, 1.4),
          size: rand(0.42, 1.22),
          a: rand(0.5, 1),
          color: pickColor(px, py)
        })
      }
    }
  }

  ambient = []
  for (let i = 0; i < 64; i++) {
    ambient.push({
      x: rand(0, W),
      y: rand(0, H),
      vx: rand(-4, 4),
      vy: rand(-9, -2),
      r: rand(0.4, 1.3),
      ph: rand(0, Math.PI * 2),
      sp: rand(0.4, 1.4),
      a: rand(0.18, 0.6)
    })
  }
  if (reduced) draw(performance.now(), true)
}

function colorOf(c, alpha) {
  if (c === 'white') return `rgba(243, 240, 230, ${alpha.toFixed(3)})`
  if (c === 'cyan') return `rgba(255, 242, 0, ${alpha.toFixed(3)})`
  return `rgba(104, 231, 255, ${alpha.toFixed(3)})`
}

function draw(now, still) {
  if (!ctx) return
  ctx.clearRect(0, 0, W, H)
  ctx.globalCompositeOperation = 'lighter'
  const t = now * 0.001

  // ambient star dust around the mark
  for (const p of ambient) {
    if (!still) {
      p.x += p.vx * 0.016
      p.y += p.vy * 0.016
      if (p.y < -6) { p.y = H + 6; p.x = rand(0, W) }
      if (p.x < -6) p.x = W + 6
      if (p.x > W + 6) p.x = -6
    }
    const a = p.a * (still ? 0.8 : 0.5 + 0.5 * Math.sin(t * p.sp + p.ph))
    ctx.fillStyle = `rgba(255, 232, 130, ${Math.max(0, a).toFixed(3)})`
    ctx.beginPath()
    ctx.arc(p.x, p.y, p.r, 0, Math.PI * 2)
    ctx.fill()
  }

  // sweeping light band across the glyph
  const sweep = ((t * 0.14) % 1.7) - 0.35
  const sweepX = sweep * W
  const band = W * 0.2

  for (const p of particles) {
    if (!still) {
      p.x += (p.tx - p.x) * 0.035
      p.y += (p.ty - p.y) * 0.035
    }
    const ox = still ? 0 : Math.cos(t * p.sp + p.ph) * p.amp + Math.sin(t * 0.6 + p.ph) * 0.9
    const oy = still ? 0 : Math.sin(t * p.sp * 0.9 + p.ph * 1.4) * p.amp
    const x = p.x + ox
    const y = p.y + oy
    let tw = still ? 0.8 : 0.6 + 0.4 * Math.sin(t * 1.9 * p.sp + p.ph)
    let a = p.a * tw
    const d = Math.abs(x + y * 0.35 - sweepX)
    const boost = d < band ? (1 - d / band) * 0.85 : 0
    a = Math.min(1, a + boost)
    const col = boost > 0.42 ? 'white' : p.color
    ctx.fillStyle = colorOf(col, a)
    const r = p.size + boost * 0.7
    ctx.beginPath()
    ctx.arc(x, y, r, 0, Math.PI * 2)
    ctx.fill()
    if (boost > 0.55) {
      ctx.fillStyle = colorOf('cyan', boost * 0.16)
      ctx.beginPath()
      ctx.arc(x, y, r * 3.4, 0, Math.PI * 2)
      ctx.fill()
    }
  }
  ctx.globalCompositeOperation = 'source-over'
}

function loop(now) {
  draw(now, false)
  raf = requestAnimationFrame(loop)
}

onMounted(() => {
  reduced = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches
  build()
  if (typeof ResizeObserver !== 'undefined') {
    ro = new ResizeObserver(() => build())
    ro.observe(canvas.value)
  }
  if (!reduced) raf = requestAnimationFrame(loop)
})

onBeforeUnmount(() => {
  cancelAnimationFrame(raf)
  if (ro) ro.disconnect()
})
</script>

<template>
  <div class="pmark" aria-hidden="true">
    <canvas ref="canvas"></canvas>
  </div>
</template>

<style scoped>
.pmark {
  position: relative;
  width: 100%;
  height: 100%;
  display: block;
}
.pmark canvas {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  display: block;
}
</style>
