<script setup lang="ts">
import { useToast } from '@/composables/useToast';

// 全局提示的渲染出口，在 App.vue 里挂载一次
const { toasts, dismiss } = useToast();
</script>

<template>
  <div class="toast-host" aria-live="polite">
    <TransitionGroup name="toast">
      <div
        v-for="toast in toasts"
        :key="toast.id"
        class="toast"
        :class="`toast-${toast.type}`"
        role="status"
        @click="dismiss(toast.id)"
      >
        {{ toast.message }}
      </div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.toast-host {
  position: fixed;
  left: 50%;
  bottom: 48px;
  transform: translateX(-50%);
  display: flex;
  flex-direction: column;
  gap: 8px;
  z-index: 9999;
  pointer-events: none;
}
.toast {
  pointer-events: auto;
  padding: 10px 18px;
  border-radius: 8px;
  font-size: 14px;
  color: #fff;
  background: rgba(30, 30, 30, 0.92);
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.25);
  max-width: 80vw;
}
.toast-success {
  background: rgba(22, 140, 80, 0.95);
}
.toast-error {
  background: rgba(200, 50, 50, 0.95);
}
.toast-enter-active,
.toast-leave-active {
  transition: all 0.25s ease;
}
.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateY(10px);
}
</style>
