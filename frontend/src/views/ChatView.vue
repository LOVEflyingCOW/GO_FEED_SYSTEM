<script setup lang="ts">
import { ref, nextTick, onBeforeUnmount } from 'vue';
import { useRouter } from 'vue-router';
import { streamAIChat } from '@/api/ai';
import { ArrowLeft, Send, Sparkles, Square, Video } from 'lucide-vue-next';

interface ChatCard {
  video_id: number;
  title: string;
  username: string;
  cover_url: string;
  duration: number;
  tags?: string;
  summary?: string;
}

interface ChatMessage {
  id: number;
  role: 'user' | 'assistant';
  text: string;
  cards?: ChatCard[];
  keywords?: string;
  streaming?: boolean;
  error?: string;
}

const router = useRouter();
const messages = ref<ChatMessage[]>([
  {
    id: 1,
    role: 'assistant',
    text: '你好，我是找视频助手。可以问我「有没有海边露营的视频」这类问题，我会先给出相关视频，再做总结。',
  },
]);
const input = ref('');
const listRef = ref<HTMLElement | null>(null);
const conversationId = ref('');
let messageId = 1;
let controller: AbortController | null = null;

const examples = ['周末去哪里露营', '适合新手的家常菜教程', '最近很火的滑雪视频'];

const scrollToBottom = async () => {
  await nextTick();
  if (listRef.value) {
    listRef.value.scrollTop = listRef.value.scrollHeight;
  }
};

const send = async (preset?: string) => {
  const question = (preset ?? input.value).trim();
  if (!question || controller) return;

  input.value = '';
  messages.value.push({ id: ++messageId, role: 'user', text: question });

  messages.value.push({ id: ++messageId, role: 'assistant', text: '', streaming: true });
  // 取数组里的响应式代理，直接改 push 前的原始对象不会触发更新
  const assistant = messages.value[messages.value.length - 1];
  scrollToBottom();

  controller = new AbortController();
  try {
    await streamAIChat(
      {
        conversation_id: conversationId.value || undefined,
        question,
      },
      (event, data) => {
        if (event === 'meta') {
          conversationId.value = data?.conversation_id || '';
        } else if (event === 'cards') {
          assistant.cards = data?.items || [];
          assistant.keywords = data?.keywords || '';
        } else if (event === 'delta') {
          assistant.text += data?.text || '';
        } else if (event === 'done') {
          assistant.streaming = false;
        } else if (event === 'error') {
          assistant.error = data?.message || 'AI 暂时不可用，请稍后重试';
          assistant.streaming = false;
        }
        scrollToBottom();
      },
      controller.signal,
    );
  } catch (err: any) {
    if (err?.name !== 'AbortError') {
      assistant.error = 'AI 暂时不可用，请稍后重试';
    }
  } finally {
    assistant.streaming = false;
    controller = null;
    scrollToBottom();
  }
};

const stop = () => {
  controller?.abort();
  controller = null;
  messages.value.forEach((item) => {
    if (item.streaming) item.streaming = false;
  });
};

const openVideo = (videoId: number) => {
  router.push({ path: '/', query: { video_id: String(videoId) } });
};

const formatDuration = (seconds: number) => {
  if (!seconds || seconds <= 0) return '';
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  return `${minutes}:${rest.toString().padStart(2, '0')}`;
};

onBeforeUnmount(() => controller?.abort());
</script>

<template>
  <div class="chat-page">
    <header class="chat-header">
      <button class="back-btn" @click="router.push('/')">
        <ArrowLeft :size="22" />
      </button>
      <div class="chat-title">
        <h1>AI 找视频</h1>
        <span>先看卡片，再看总结</span>
      </div>
      <Sparkles :size="20" class="title-icon" />
    </header>

    <main ref="listRef" class="chat-list">
      <div
        v-for="message in messages"
        :key="message.id"
        class="message"
        :class="message.role"
      >
        <div class="bubble">
          <p v-if="message.text" class="message-text">{{ message.text }}</p>
          <p v-else-if="message.streaming" class="typing">正在生成…</p>

          <div v-if="message.keywords" class="keyword-chip">
            检索词：{{ message.keywords }}
          </div>

          <div v-if="message.cards && message.cards.length > 0" class="card-list">
            <div
              v-for="card in message.cards"
              :key="card.video_id"
              class="video-card"
              @click="openVideo(card.video_id)"
            >
              <div class="card-cover">
                <img v-if="card.cover_url" :src="card.cover_url" :alt="card.title" />
                <Video v-else :size="22" />
                <span v-if="formatDuration(card.duration)" class="card-duration">
                  {{ formatDuration(card.duration) }}
                </span>
              </div>
              <div class="card-info">
                <h4>{{ card.title || '未命名视频' }}</h4>
                <p v-if="card.summary" class="card-summary">{{ card.summary }}</p>
                <div class="card-meta">
                  <span v-if="card.username">{{ card.username }}</span>
                  <span v-if="card.tags" class="card-tags">{{ card.tags }}</span>
                </div>
              </div>
            </div>
          </div>

          <p v-if="message.error" class="message-error">{{ message.error }}</p>
        </div>
      </div>
    </main>

    <footer class="chat-footer">
      <div v-if="messages.length === 1" class="examples">
        <button v-for="example in examples" :key="example" @click="send(example)">
          {{ example }}
        </button>
      </div>
      <div class="input-bar">
        <input
          v-model="input"
          type="text"
          placeholder="描述你想看的视频…"
          @keyup.enter="send()"
        />
        <button v-if="controller" class="stop-btn" @click="stop">
          <Square :size="16" />
        </button>
        <button v-else class="send-btn" :disabled="!input.trim()" @click="send()">
          <Send :size="18" />
        </button>
      </div>
    </footer>
  </div>
</template>

<style scoped>
.chat-page {
  display: flex;
  flex-direction: column;
  min-height: 100vh;
  background: #0b0b10;
  color: #fff;
}

.chat-header {
  position: sticky;
  top: 0;
  z-index: 10;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 16px;
  background: rgba(11, 11, 16, 0.92);
  backdrop-filter: blur(12px);
  border-bottom: 1px solid rgba(255, 255, 255, 0.06);
}

.back-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border: none;
  border-radius: 50%;
  background: rgba(255, 255, 255, 0.08);
  color: #fff;
  cursor: pointer;
}

.chat-title {
  flex: 1;
}

.chat-title h1 {
  margin: 0;
  font-size: 17px;
}

.chat-title span {
  font-size: 12px;
  color: #8b8b99;
}

.title-icon {
  color: #ff2d55;
}

.chat-list {
  flex: 1;
  overflow-y: auto;
  padding: 18px 16px 160px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.message {
  display: flex;
}

.message.user {
  justify-content: flex-end;
}

.bubble {
  max-width: 86%;
  padding: 12px 14px;
  border-radius: 16px;
  background: rgba(255, 255, 255, 0.06);
  line-height: 1.6;
}

.message.user .bubble {
  background: linear-gradient(135deg, #ff0050, #ff2d55);
}

.message-text {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 14px;
}

.typing {
  margin: 0;
  color: #9a9aa8;
  font-size: 14px;
}

.keyword-chip {
  margin-top: 10px;
  display: inline-block;
  padding: 3px 10px;
  border-radius: 999px;
  background: rgba(255, 45, 85, 0.14);
  color: #ff7a95;
  font-size: 12px;
}

.card-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-top: 12px;
}

.video-card {
  display: flex;
  gap: 10px;
  padding: 8px;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.05);
  border: 1px solid rgba(255, 255, 255, 0.06);
  cursor: pointer;
  transition: border-color 0.2s ease, transform 0.2s ease;
}

.video-card:hover {
  border-color: rgba(255, 45, 85, 0.5);
  transform: translateY(-1px);
}

.card-cover {
  position: relative;
  width: 104px;
  height: 72px;
  flex-shrink: 0;
  border-radius: 8px;
  overflow: hidden;
  background: rgba(255, 255, 255, 0.08);
  display: flex;
  align-items: center;
  justify-content: center;
  color: #777;
}

.card-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.card-duration {
  position: absolute;
  right: 4px;
  bottom: 4px;
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(0, 0, 0, 0.75);
  font-size: 11px;
}

.card-info {
  min-width: 0;
  flex: 1;
}

.card-info h4 {
  margin: 0 0 4px;
  font-size: 14px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.card-summary {
  margin: 0 0 6px;
  color: #a5a5b3;
  font-size: 12px;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.card-meta {
  display: flex;
  gap: 8px;
  color: #7f7f8e;
  font-size: 11px;
}

.card-tags {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.message-error {
  margin: 10px 0 0;
  color: #ff6b81;
  font-size: 13px;
}

.chat-footer {
  position: fixed;
  left: 0;
  right: 0;
  bottom: 0;
  padding: 12px 16px calc(12px + env(safe-area-inset-bottom));
  background: linear-gradient(180deg, rgba(11, 11, 16, 0) 0%, #0b0b10 28%);
}

.examples {
  display: flex;
  gap: 8px;
  overflow-x: auto;
  padding-bottom: 10px;
}

.examples button {
  flex-shrink: 0;
  padding: 6px 12px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.12);
  background: rgba(255, 255, 255, 0.04);
  color: #cfcfdc;
  font-size: 12px;
  cursor: pointer;
}

.input-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.08);
}

.input-bar input {
  flex: 1;
  border: none;
  background: none;
  color: #fff;
  font-size: 15px;
  outline: none;
}

.input-bar input::placeholder {
  color: #7b7b89;
}

.send-btn,
.stop-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  border: none;
  border-radius: 50%;
  background: #ff2d55;
  color: #fff;
  cursor: pointer;
}

.send-btn:disabled {
  background: rgba(255, 45, 85, 0.35);
  cursor: not-allowed;
}

.stop-btn {
  background: rgba(255, 255, 255, 0.16);
}
</style>
