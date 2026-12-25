<script setup>
import Icon from './Icon.vue'

defineProps({
  modelValue: { type: Boolean, default: false },
  title: { type: String, default: '' },
  width: { type: String, default: '520px' }
})
const emit = defineEmits(['update:modelValue'])
function close() {
  emit('update:modelValue', false)
}
</script>

<template>
  <Teleport to="body">
    <Transition name="fade">
      <div v-if="modelValue" class="modal-mask" @mousedown.self="close">
        <div class="modal" :style="{ maxWidth: width }">
          <div class="modal-head">
            <div class="modal-title">{{ title }}</div>
            <button class="modal-close" type="button" @click="close"><Icon name="close" :size="18" /></button>
          </div>
          <div class="modal-body">
            <slot />
          </div>
          <div v-if="$slots.footer" class="modal-foot">
            <slot name="footer" />
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
