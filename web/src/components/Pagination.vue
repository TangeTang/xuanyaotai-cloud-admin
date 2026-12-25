<script setup>
import { computed } from 'vue'

const props = defineProps({
  page: { type: Number, default: 1 },
  pageSize: { type: Number, default: 20 },
  total: { type: Number, default: 0 }
})
const emit = defineEmits(['update:page'])

const pages = computed(() => Math.max(1, Math.ceil(props.total / props.pageSize)))
const list = computed(() => {
  const total = pages.value
  const cur = props.page
  if (total <= 7) return Array.from({ length: total }, (_, i) => i + 1)
  const arr = [1]
  let start = Math.max(2, cur - 1)
  let end = Math.min(total - 1, cur + 1)
  if (start > 2) arr.push('…')
  for (let i = start; i <= end; i++) arr.push(i)
  if (end < total - 1) arr.push('…')
  arr.push(total)
  return arr
})
function go(p) {
  if (p === '…' || p < 1 || p > pages.value || p === props.page) return
  emit('update:page', p)
}
</script>

<template>
  <div class="pager">
    <div>共 <span class="strong" style="color:#c9d7ec">{{ total }}</span> 条记录 · 第 {{ page }} / {{ pages }} 页</div>
    <div class="pages">
      <button :disabled="page <= 1" @click="go(page - 1)">上一页</button>
      <button v-for="(p, i) in list" :key="i" :class="{ active: p === page }" :disabled="p === '…'" @click="go(p)">{{ p }}</button>
      <button :disabled="page >= pages" @click="go(page + 1)">下一页</button>
    </div>
  </div>
</template>

<style scoped>
.fade-enter-active, .fade-leave-active { transition: opacity .15s; }
</style>
