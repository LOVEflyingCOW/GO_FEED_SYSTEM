<script setup lang="ts">
import { ref, onMounted, onUnmounted, watch } from 'vue';
import { RouterView, useRouter } from 'vue-router';
import { useUserStore } from '@/stores/user';
import ToastHost from '@/components/ToastHost.vue';

const router = useRouter();
const userStore = useUserStore();

interface MentionToast {
  id: number;
  from: string;
  content: string;
  video_id: number;
  comment_id: number;
}

const toasts = ref<MentionToast[]>([]);
let abortController: AbortController | null = null;
let toastId = 0;

const pushToast = (from: string, content: string, videoId: number, commentId: number) => {
  const id = ++toastId;
  toasts.value.unshift({ id, from, content, video_id: videoId, comment_id: commentId });
  setTimeout(() => dismissToast(id), 5000);
};

const dismissToast = (id: number) => {
  toasts.value = toasts.value.filter((t) => t.id !== id);
};

const openMention = (toast: MentionToast) => {
  dismissToast(toast.id);
  const query: Record<string, string | number> = { video_id: toast.video_id };
  if (toast.comment_id) {
    query.comment_id = toast.comment_id;
  }
  router.push({ path: '/', query });
};

const stopGlobalSSE = () => {
  if (abortController) {
    abortController.abort();
    abortController = null;
  }
};

const startGlobalSSE = () => {
  if (!userStore.isLoggedIn) return;
  const token = localStorage.getItem('token');
  if (!token) return;

  const connect = async () => {
    abortController = new AbortController();
    try {
      const response = await fetch('/api/v1/sse', {
        method: 'GET',
        headers: {
          Authorization: `Bearer ${token}`,
          Accept: 'text/event-stream',
        },
        credentials: 'include',
        signal: abortController.signal,
      });

      if (!response.ok) {
        setTimeout(connect, 3000);
        return;
      }

      const reader = response.body?.getReader();
      if (!reader) {
        setTimeout(connect, 3000);
        return;
      }

      const decoder = new TextDecoder('utf-8');
      let buffer = '';

      while (true) {
        const { done, value } = await reader.read();
        if (done) {
          setTimeout(connect, 3000);
          break;
        }

        buffer += decoder.decode(value, { stream: true });
        const chunks = buffer.split('\n\n');
        buffer = chunks.pop() || '';

        for (const chunk of chunks) {
          const lines = chunk.split('\n');
          for (const line of lines) {
            if (line.startsWith('data:')) {
              const jsonStr = line.substring(5).trim();
              if (!jsonStr) continue;
              try {
                const data = JSON.parse(jsonStr);
                if (data.type === 'mention') {
                  const content = data.content || {};
                  pushToast(
                    data.from || '有人',
                    typeof content.content === 'string' ? content.content : '',
                    Number(content.video_id) || 0,
                    Number(content.comment_id) || 0
                  );
                }
              } catch (err) {
                console.error('Failed to parse global SSE message:', err);
              }
            }
          }
        }
      }
    } catch {
      setTimeout(connect, 3000);
    }
  };

  connect();
};

watch(
  () => userStore.token,
  (newToken) => {
    stopGlobalSSE();
    if (newToken) {
      startGlobalSSE();
    }
  },
  { immediate: true }
);

onMounted(() => {
  if (userStore.isLoggedIn) {
    startGlobalSSE();
  }
});

onUnmounted(() => {
  stopGlobalSSE();
});
</script>

<template>
  <RouterView />

  <ToastHost />

  <div class="mention-toast-container">
    <div v-for="toast in toasts" :key="toast.id" class="mention-toast" @click="openMention(toast)">
      <div class="mention-toast-title">{{ toast.from }}@了你</div>
      <p class="mention-toast-content">{{ toast.content }}</p>
      <button class="mention-toast-close" @click.stop="dismissToast(toast.id)">✕</button>
    </div>
  </div>
</template>

<style>
.mention-toast-container {
  position: fixed;
  top: 16px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 9999;
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: min(92vw, 420px);
}

.mention-toast {
  position: relative;
  background: rgba(25, 25, 35, 0.96);
  border: 1px solid rgba(255, 45, 85, 0.4);
  border-radius: 14px;
  padding: 14px 42px 14px 16px;
  cursor: pointer;
  box-shadow: 0 8px 32px rgba(0, 0, 0, 0.5);
  animation: mention-slide-down 0.25s ease;
}

.mention-toast:hover {
  border-color: rgba(255, 45, 85, 0.7);
}

.mention-toast-title {
  color: #ff2d55;
  font-weight: 600;
  font-size: 14px;
  margin-bottom: 6px;
}

.mention-toast-content {
  margin: 0;
  color: #eee;
  font-size: 14px;
  line-height: 1.5;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.mention-toast-close {
  position: absolute;
  top: 10px;
  right: 10px;
  background: rgba(255, 255, 255, 0.1);
  border: none;
  color: #999;
  width: 24px;
  height: 24px;
  border-radius: 50%;
  cursor: pointer;
  font-size: 12px;
}

.mention-toast-close:hover {
  background: rgba(255, 255, 255, 0.2);
  color: #fff;
}

@keyframes mention-slide-down {
  from {
    opacity: 0;
    transform: translateY(-12px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}
</style>
