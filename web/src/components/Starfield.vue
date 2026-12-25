<template>
  <div class="cosmos" aria-hidden="true">
    <i class="blob blob-blue"></i>
    <i class="blob blob-peach"></i>
    <i class="blob blob-cobalt"></i>
    <i class="glass-rings"></i>
  </div>
</template>

<style scoped>
.cosmos {
  position: fixed;
  inset: 0;
  z-index: -1;
  overflow: hidden;
  pointer-events: none;
  background: linear-gradient(135deg, #eff7ff 0%, #f8fbff 42%, #fbfaf7 68%, #fff2e4 100%);
}
.blob {
  position: absolute;
  border-radius: 50%;
  will-change: transform;
  animation: blobFloat 22s ease-in-out infinite;
}
.blob-blue {
  width: 62vw;
  height: 62vw;
  left: -20vw;
  bottom: -28vw;
  background: radial-gradient(circle at 42% 40%, rgba(147, 197, 253, .62), rgba(96, 165, 250, .28) 44%, transparent 70%);
  filter: blur(46px);
}
.blob-peach {
  width: 48vw;
  height: 48vw;
  right: -12vw;
  top: -18vw;
  background: radial-gradient(circle, rgba(255, 205, 152, .62), rgba(255, 231, 208, .28) 48%, transparent 72%);
  filter: blur(52px);
  animation-delay: -7s;
}
.blob-cobalt {
  width: 36vw;
  height: 36vw;
  right: 4vw;
  bottom: -14vw;
  background: radial-gradient(circle, rgba(59, 130, 246, .24), transparent 68%);
  filter: blur(64px);
  animation-delay: -12s;
}
.glass-rings {
  position: absolute;
  right: -8vw;
  bottom: -22vw;
  width: 56vw;
  height: 56vw;
  border-radius: 50%;
  background: conic-gradient(from 210deg, rgba(37, 99, 235, .05), rgba(96, 165, 250, .34), rgba(255, 255, 255, .65), rgba(59, 130, 246, .2), rgba(191, 219, 254, .3), rgba(37, 99, 235, .06));
  mask: radial-gradient(circle, transparent 38%, #000 40%, #000 58%, transparent 60%, transparent 68%, #000 70%, #000 82%, transparent 84%, transparent 90%, #000 92%, #000 97%, transparent 99%);
  -webkit-mask: radial-gradient(circle, transparent 38%, #000 40%, #000 58%, transparent 60%, transparent 68%, #000 70%, #000 82%, transparent 84%, transparent 90%, #000 92%, #000 97%, transparent 99%);
  opacity: .55;
  filter: blur(.5px);
}
@keyframes blobFloat {
  0%, 100% { transform: translate(0, 0) scale(1); }
  25% { transform: translate(36px, -34px) scale(1.06); }
  50% { transform: translate(-24px, 24px) scale(.96); }
  75% { transform: translate(18px, 16px) scale(1.03); }
}
@media (prefers-reduced-motion: reduce) {
  .blob { animation: none; }
}
@media (max-width: 760px) {
  .glass-rings { opacity: .38; }
  .blob { filter: blur(38px); }
}
</style>
