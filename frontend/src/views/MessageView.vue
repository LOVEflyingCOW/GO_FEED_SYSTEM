<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, nextTick } from 'vue';
import { useRouter, useRoute } from 'vue-router';
import { useUserStore } from '@/stores/user';
import { messageAPI, accountAPI } from '@/api';
import type { VideoMessage } from '@/types';
import {
  ArrowLeft,
  Send,
  MoreVertical,
  User,
  Search,
  X,
  MessageCircle,
  AlertCircle,
} from '@lucide/vue';

const router = useRouter();
const route = useRoute();
const userStore = useUserStore();

interface Conversation {
  id: number;
  name: string;
  avatar?: string;
  last_message: string;
  unread: number;
  time: string;
  updated_at?: string;
}

// 消息条目既可能来自接口（带 created_at），也可能是本地刚发出的（带 time / isMe）
interface ChatMessage {
  id: number;
  sender_id: number;
  sender_name?: string;
  content: string;
  is_read?: boolean;
  created_at?: string;
  time?: string;
  isMe?: boolean;
}

type VideoMessageItem = VideoMessage & { time: string };

interface UserSearchResult {
  id: number;
  username: string;
  avatar_url?: string;
}

// SSE 推送的私信通知：content 是对方发送的文本
interface SseNotification {
  type: string;
  from_id: number;
  from?: string;
  content: string;
}

const conversations = ref<Conversation[]>([]);
// 会话列表接口是否加载失败：为 true 时显示错误提示和重试按钮，而不是让人误以为没有消息
const conversationsError = ref(false);
const messages = ref<ChatMessage[]>([]);
const currentConversation = ref<number | null>(null);
const showVideoMessages = ref(false);
const videoMessages = ref<VideoMessageItem[]>([]);
const videoUnread = ref(0);
const newMessage = ref('');
const showSearch = ref(false);
const searchQuery = ref('');
const searchResults = ref<UserSearchResult[]>([]);
const isLoading = ref(false);
const messagesContainer = ref<HTMLElement | null>(null);
const sseStatus = ref<'connecting' | 'connected' | 'reconnecting' | 'disconnected'>('disconnected');

const sseStatusText = computed(() => {
  switch (sseStatus.value) {
    case 'connecting':
      return '连接中';
    case 'connected':
      return '实时';
    case 'reconnecting':
      return '重连中';
    case 'disconnected':
      return '已断开';
    default:
      return '';
  }
});

const scrollToBottom = async (smooth = false) => {
  await nextTick();
  if (messagesContainer.value) {
    messagesContainer.value.scrollTo({
      top: messagesContainer.value.scrollHeight,
      behavior: smooth ? 'smooth' : 'auto',
    });
  }
};

const getCacheKey = () => {
  return `conversations_${userStore.accountId}`;
};

const loadConversations = async () => {
  try {
    console.log('Loading conversations...');

    // 先从本地缓存加载会话列表（按用户隔离）
    const cacheKey = getCacheKey();
    const cachedConversations = localStorage.getItem(cacheKey);
    if (cachedConversations) {
      try {
        const parsed = JSON.parse(cachedConversations);
        if (Array.isArray(parsed)) {
          // 从缓存加载后，重新计算时间显示
          conversations.value = parsed.map((conv: Conversation) => ({
            ...conv,
            time: conv.updated_at ? formatTime(conv.updated_at) : '刚刚',
          }));
          console.log('Loaded conversations from cache:', conversations.value.length, 'items');
        }
      } catch (e) {
        console.error('Failed to parse cached conversations:', e);
        conversations.value = [];
      }
    } else {
      conversations.value = [];
    }

    // 如果用户未登录，只显示缓存数据
    if (!userStore.isLoggedIn) {
      console.log('User not logged in, using cached conversations only');
      return;
    }

    // 然后从API获取最新数据
    const response = await messageAPI.getConversations();
    conversationsError.value = false;

    if (response && Array.isArray(response)) {
      // 服务端是唯一的事实来源：返回空列表就清空显示和缓存，不保留过期的本地数据
      const newConversations: Conversation[] = response.map((conv) => ({
        id: conv.user_id,
        name: conv.username,
        avatar: conv.avatar_url,
        last_message: conv.last_message,
        unread: conv.unread_count || 0,
        time: conv.updated_at ? formatTime(conv.updated_at) : '刚刚',
        updated_at: conv.updated_at,
      }));

      conversations.value = newConversations;
      console.log('Loaded conversations from API:', conversations.value.length, 'items');

      // 保存到本地缓存（按用户隔离）
      localStorage.setItem(cacheKey, JSON.stringify(newConversations));
    }
  } catch (err) {
    // 加载失败时保留缓存的数据可供查看，但要明确告诉用户列表可能不是最新的
    console.error('Failed to load conversations:', err);
    conversationsError.value = true;
  }
};

const updateConversationsCache = () => {
  const cacheKey = getCacheKey();
  localStorage.setItem(cacheKey, JSON.stringify(conversations.value));
};

const formatTime = (timeStr: string) => {
  if (!timeStr) return '刚刚';

  // 尝试解析ISO格式时间，处理可能的时区问题
  const date = new Date(timeStr);

  // 检查是否解析成功（Invalid Date）
  if (isNaN(date.getTime())) {
    console.warn('Invalid date string:', timeStr);
    return '刚刚';
  }

  const now = new Date();
  const diff = now.getTime() - date.getTime();
  const minutes = Math.floor(diff / 60000);
  const hours = Math.floor(diff / 3600000);
  const days = Math.floor(diff / 86400000);

  console.log('formatTime debug:', {
    timeStr,
    date: date.toISOString(),
    now: now.toISOString(),
    diff,
    minutes,
    hours,
    days,
  });

  if (minutes < 1) return '刚刚';
  if (minutes < 60) return minutes + '分钟前';
  if (hours < 24) return hours + '小时前';
  if (days < 7) return days + '天前';
  if (days < 30) return Math.floor(days / 7) + '周前';

  // 超过30天显示日期
  return date.toLocaleDateString('zh-CN', { month: 'short', day: 'numeric' });
};

const initSSE = () => {
  if (!userStore.isLoggedIn) return;

  if (!localStorage.getItem('token')) return;

  // 重连退避：1s、2s、4s……最长 30s；连上一次后归零，避免服务端故障时被反复重试打爆
  let retryDelay = 1000;
  const maxRetryDelay = 30000;
  const scheduleReconnect = () => {
    if (!abortController) return; // 已经主动关闭
    sseStatus.value = 'disconnected';
    reconnectTimer = window.setTimeout(connectSSE, retryDelay);
    retryDelay = Math.min(retryDelay * 2, maxRetryDelay);
  };

  const connectSSE = async () => {
    // 每次重连都取最新的 token：期间可能已经刷新过
    const token = localStorage.getItem('token');
    if (!token) return;
    abortController = new AbortController();
    const signal = abortController.signal;
    sseStatus.value = hasConnectedOnce ? 'reconnecting' : 'connecting';

    try {
      const response = await fetch('/api/v1/sse', {
        method: 'GET',
        headers: {
          Authorization: `Bearer ${token}`,
          Accept: 'text/event-stream',
        },
        credentials: 'include',
        signal,
      });

      if (!response.ok) {
        // 401 说明登录态已失效，由拦截器负责跳转；其它状态码按退避重试
        if (response.status === 401) {
          sseStatus.value = 'disconnected';
          return;
        }
        console.warn('SSE connection failed:', response.status);
        scheduleReconnect();
        return;
      }

      const reader = response.body?.getReader();
      if (!reader) {
        console.warn('SSE response has no body');
        scheduleReconnect();
        return;
      }

      const decoder = new TextDecoder('utf-8');
      let buffer = '';

      sseStatus.value = 'connected';
      hasConnectedOnce = true;
      retryDelay = 1000;

      while (true) {
        const { done, value } = await reader.read();
        if (done) {
          // 服务端正常关掉了连接（如重启），按退避重连
          scheduleReconnect();
          break;
        }

        buffer += decoder.decode(value, { stream: true });
        const messages = buffer.split('\n\n');
        buffer = messages.pop() || '';

        for (const message of messages) {
          if (message.includes('data:')) {
            try {
              const lines = message.split('\n');
              let jsonStr = '';
              for (const line of lines) {
                if (line.startsWith('data:')) {
                  jsonStr = line.substring(5).trim();
                  break;
                }
              }
              if (jsonStr) {
                const data = JSON.parse(jsonStr);
                if (data.type === 'message') {
                  handleNewMessage(data);
                } else if (data.type === 'mention') {
                  loadVideoMessages();
                }
              }
            } catch (err) {
              console.error('Failed to parse SSE message:', err);
            }
          }
        }
      }
    } catch (err) {
      // 离开页面时主动 abort 也会走到这里，这不是故障，不记日志也不重连
      if (signal.aborted) return;
      console.warn('SSE connection error:', err);
      scheduleReconnect();
    }
  };

  connectSSE();
};

const handleNewMessage = (notification: SseNotification) => {
  const fromId = notification.from_id;
  const content = notification.content;
  const now = new Date();
  const nowStr = now.toISOString();

  // 更新消息列表（对重连重放做幂等去重）
  if (currentConversation.value === fromId) {
    const lastMsg = messages.value[messages.value.length - 1];
    const isDuplicate =
      lastMsg && !lastMsg.isMe && lastMsg.sender_id === fromId && lastMsg.content === content;

    if (!isDuplicate) {
      messages.value.push({
        id: Date.now(),
        sender_id: fromId,
        content: content,
        time: now.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' }),
        isMe: false,
      });

      // 如果正在当前聊天窗口，平滑滚动到底部
      scrollToBottom(true);
    }
  }

  // 更新会话列表（同样做幂等去重，避免重连导致未读数重复累加）
  const existingConv = conversations.value.find((c) => c.id === fromId);
  if (existingConv) {
    const isDuplicateConv = existingConv.last_message === content;
    existingConv.last_message = content;
    if (!isDuplicateConv) {
      existingConv.unread = (existingConv.unread || 0) + 1;
    }
    existingConv.time = formatTime(nowStr);
    existingConv.updated_at = nowStr;
  } else {
    // 如果是新会话，添加到列表
    conversations.value.unshift({
      id: fromId,
      name: notification.from || 'Unknown',
      avatar: '',
      last_message: content,
      unread: 1,
      time: formatTime(nowStr),
      updated_at: nowStr,
    });
  }

  // 更新缓存
  updateConversationsCache();
};

let abortController: AbortController | null = null;
let hasConnectedOnce = false;
// 等待重连的定时器，离开页面时要清掉
let reconnectTimer: number | null = null;

const closeSSE = () => {
  if (reconnectTimer) {
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  if (abortController) {
    abortController.abort();
    abortController = null;
  }
  sseStatus.value = 'disconnected';
};

const openChatWithUser = async (userId: number) => {
  try {
    const userData = await accountAPI.getAccount(userId);
    const userName = userData.username;

    const existingConv = conversations.value.find((c) => c.id === userId);
    if (existingConv) {
      selectConversation(userId);
    } else {
      conversations.value.unshift({
        id: userId,
        name: userName,
        avatar: userData.avatar_url || '',
        last_message: '',
        time: '刚刚',
        unread: 0,
      });
      updateConversationsCache();
      selectConversation(userId);
    }
  } catch (err) {
    console.error('Failed to get user info:', err);
  }
};

const loadMessages = async (otherId: number) => {
  try {
    const response = await messageAPI.getMessages(otherId);
    messages.value = response.messages;
    await scrollToBottom();
  } catch (err) {
    console.error('Failed to load messages:', err);
  }
};

const selectConversation = (id: number) => {
  currentConversation.value = id;

  // 清除未读计数
  const conv = conversations.value.find((c) => c.id === id);
  if (conv) {
    conv.unread = 0;
    updateConversationsCache();
  }

  loadMessages(id);
};

const loadVideoMessages = async () => {
  try {
    const response = await messageAPI.getVideoMessages(1, 50);
    videoMessages.value = response.messages.map((msg) => ({
      ...msg,
      time: msg.created_at ? formatTime(msg.created_at) : '刚刚',
    }));
    videoUnread.value = response.unread_count || 0;
  } catch (err) {
    console.error('Failed to load video messages:', err);
  }
};

const openVideoMessage = async (msg: VideoMessageItem) => {
  if (!msg.is_read) {
    try {
      await messageAPI.markVideoMessageAsRead(msg.id);
      msg.is_read = true;
      videoUnread.value = Math.max(0, videoUnread.value - 1);
    } catch (err) {
      console.error('Failed to mark video message as read:', err);
    }
  }

  const query: Record<string, string | number> = { video_id: msg.video_id };
  if (msg.comment_id) {
    query.comment_id = msg.comment_id;
  }
  router.push({ path: '/', query });
};

const backToConversations = () => {
  showVideoMessages.value = false;
  currentConversation.value = null;
};

const sendMessage = async () => {
  if (!newMessage.value.trim() || !currentConversation.value) return;

  try {
    const now = new Date();
    const nowStr = now.toISOString();

    await messageAPI.send(currentConversation.value, newMessage.value);
    messages.value.push({
      id: Date.now(),
      sender_id: userStore.accountId,
      content: newMessage.value,
      time: now.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' }),
      isMe: true,
    });

    // 发送消息后滚动到底部
    await scrollToBottom();

    // 更新会话列表中的最后一条消息
    const convIndex = conversations.value.findIndex((c) => c.id === currentConversation.value);
    if (convIndex !== -1) {
      conversations.value[convIndex].last_message = newMessage.value;
      conversations.value[convIndex].time = formatTime(nowStr);
      conversations.value[convIndex].updated_at = nowStr;
      // 将该会话移到列表顶部
      const conv = conversations.value.splice(convIndex, 1)[0];
      conversations.value.unshift(conv);

      // 更新缓存
      updateConversationsCache();
    }

    newMessage.value = '';
  } catch (err) {
    console.error('Send message error:', err);
  }
};

const searchHistory = ref<string[]>([]);

const loadSearchHistory = () => {
  const history = localStorage.getItem('search_history');
  if (history) {
    try {
      const parsed = JSON.parse(history);
      if (Array.isArray(parsed)) {
        // 加载时也进行去重
        searchHistory.value = deduplicateSearchHistory(parsed);
      } else {
        searchHistory.value = [];
      }
    } catch {
      searchHistory.value = [];
    }
  }
  console.log('Loaded search history:', searchHistory.value);
};

// 去重搜索历史（保持顺序，最新的在前）
const deduplicateSearchHistory = (history: string[]): string[] => {
  if (!history || history.length === 0) return [];

  const seen = new Map<string, string>(); // key: lowercase, value: original

  // 遍历历史记录，保留最新的（后面的会覆盖前面的）
  for (const item of history) {
    const trimmed = item.trim();
    const lower = trimmed.toLowerCase();
    seen.set(lower, trimmed); // 后面的会覆盖前面的，保持最新的
  }

  // 反转以保持最新的在前
  const result = Array.from(seen.values()).reverse();

  // 只保留前10条
  if (result.length > 10) {
    return result.slice(0, 10);
  }

  return result;
};

const saveSearchHistory = () => {
  // 保存前先去重
  searchHistory.value = deduplicateSearchHistory(searchHistory.value);
  localStorage.setItem('search_history', JSON.stringify(searchHistory.value));
  console.log('Saved search history:', searchHistory.value);
};

const addSearchHistory = (query: string) => {
  if (!query.trim()) return;

  const trimmedQuery = query.trim();
  console.log('addSearchHistory - query:', trimmedQuery, 'before:', [...searchHistory.value]);

  // 立即去重一次
  searchHistory.value = deduplicateSearchHistory(searchHistory.value);

  // 检查是否已经存在
  const exists = searchHistory.value.some(
    (item) => item.toLowerCase() === trimmedQuery.toLowerCase()
  );

  console.log('addSearchHistory - exists:', exists);

  // 如果已存在，先删除
  if (exists) {
    searchHistory.value = searchHistory.value.filter(
      (item) => item.toLowerCase() !== trimmedQuery.toLowerCase()
    );
    console.log('addSearchHistory - after filter:', [...searchHistory.value]);
  }

  // 添加到开头
  searchHistory.value.unshift(trimmedQuery);
  console.log('addSearchHistory - after unshift:', [...searchHistory.value]);

  // 只保留最近10条记录
  if (searchHistory.value.length > 10) {
    searchHistory.value = searchHistory.value.slice(0, 10);
  }

  // 保存到本地存储
  saveSearchHistory();
};

const clearSearchHistory = () => {
  searchHistory.value = [];
  saveSearchHistory();
};

let searchTimeout: number | null = null;

const searchUsers = async (addToHistory = true) => {
  if (!searchQuery.value.trim()) {
    searchResults.value = [];
    return;
  }

  // 只有非历史记录点击时才添加到搜索历史
  if (addToHistory) {
    addSearchHistory(searchQuery.value);
  }

  isLoading.value = true;
  try {
    const response = await accountAPI.searchUsers(searchQuery.value, 20);
    searchResults.value = response;
  } catch (err) {
    console.error('Search users error:', err);
  } finally {
    isLoading.value = false;
  }
};

const debouncedSearch = () => {
  if (searchTimeout) {
    clearTimeout(searchTimeout);
  }
  // 只在停止输入300ms后才执行搜索
  searchTimeout = window.setTimeout(() => {
    searchUsers(true);
  }, 300);
};

const handleSearchKeydown = (e: KeyboardEvent) => {
  if (e.key === 'Enter') {
    // 回车键立即搜索并添加到历史
    searchUsers(true);
  }
};

const startChat = (userId: number, userName: string) => {
  const existingConv = conversations.value.find((c) => c.id === userId);
  if (existingConv) {
    selectConversation(userId);
  } else {
    conversations.value.unshift({
      id: userId,
      name: userName,
      avatar: '',
      last_message: '',
      time: '刚刚',
      unread: 0,
    });
    updateConversationsCache();
    selectConversation(userId);
  }
  showSearch.value = false;
  searchQuery.value = '';
};

const clearSearch = () => {
  searchQuery.value = '';
  searchResults.value = [];
};

onMounted(() => {
  loadConversations().then(() => {
    const userId = route.query.user_id;
    if (userId) {
      const userIdNum = parseInt(userId as string);
      if (!isNaN(userIdNum) && userIdNum > 0) {
        openChatWithUser(userIdNum);
      }
    }
  });
  loadSearchHistory();
  initSSE();
});

onUnmounted(() => {
  closeSSE();
});
</script>

<template>
  <div class="message-page">
    <div v-if="showVideoMessages" class="conversation-list">
      <header class="message-header">
        <button class="back-btn" @click="backToConversations">
          <ArrowLeft :size="24" />
        </button>
        <h1 class="message-title">视频消息</h1>
        <span v-if="videoUnread > 0" class="video-unread-badge">{{ videoUnread }}</span>
      </header>

      <div class="conversations-container">
        <div
          v-for="msg in videoMessages"
          :key="msg.id"
          class="video-message-item"
          :class="{ unread: !msg.is_read }"
          @click="openVideoMessage(msg)"
        >
          <div class="video-msg-cover">
            <img v-if="msg.cover_url" :src="msg.cover_url" :alt="msg.title" />
            <div v-else class="video-msg-cover-placeholder">▶</div>
          </div>
          <div class="video-msg-info">
            <div class="video-msg-header">
              <span class="video-msg-sender">{{ msg.sender_name }} 评论了你</span>
              <span class="video-msg-time">{{ msg.time }}</span>
            </div>
            <p class="video-msg-content">{{ msg.content }}</p>
            <span v-if="msg.title" class="video-msg-title">{{ msg.title }}</span>
          </div>
          <div v-if="!msg.is_read" class="unread-dot"></div>
        </div>

        <div v-if="videoMessages.length === 0" class="empty-state">
          <MessageCircle :size="48" />
          <p>暂无视频消息</p>
        </div>
      </div>
    </div>

    <div v-else-if="!currentConversation" class="conversation-list">
      <header class="message-header">
        <button class="back-btn" @click="router.back()">
          <ArrowLeft :size="24" />
        </button>
        <h1 class="message-title">消息</h1>
        <button
          class="video-msg-btn"
          @click="
            showVideoMessages = true;
            loadVideoMessages();
          "
        >
          <MessageCircle :size="24" />
        </button>
        <button class="search-btn" @click="showSearch = !showSearch">
          <Search :size="24" />
        </button>
      </header>

      <div v-if="showSearch" class="search-box-container">
        <div class="search-box">
          <Search :size="20" />
          <input
            v-model="searchQuery"
            type="text"
            placeholder="搜索用户..."
            class="search-input"
            @input="debouncedSearch"
            @keydown="handleSearchKeydown"
          />
          <button v-if="searchQuery" class="clear-btn" @click="clearSearch">
            <X :size="18" />
          </button>
        </div>

        <div v-if="searchResults.length > 0" class="search-results">
          <div
            v-for="user in searchResults"
            :key="user.id"
            class="search-item"
            @click="startChat(user.id, user.username)"
          >
            <div class="user-avatar-container">
              <img
                v-if="user.avatar_url"
                :src="user.avatar_url"
                class="user-avatar-img"
                :alt="user.username"
              />
              <User v-else :size="24" />
            </div>
            <span class="user-name">{{ user.username }}</span>
          </div>
        </div>

        <div v-else-if="!searchQuery && searchHistory.length > 0" class="search-history">
          <div class="history-header">
            <span class="history-title">历史搜索</span>
            <button class="clear-history-btn" @click="clearSearchHistory">清除</button>
          </div>
          <div
            v-for="(item, index) in searchHistory"
            :key="index"
            class="history-item"
            @click="
              searchQuery = item;
              searchUsers(false);
            "
          >
            <Search :size="16" />
            <span>{{ item }}</span>
          </div>
        </div>
      </div>

      <div class="conversations-container">
        <div v-if="conversationsError" class="load-error" role="alert">
          <AlertCircle :size="18" />
          <span>会话列表加载失败，下面的内容可能不是最新的</span>
          <button class="retry-btn" @click="loadConversations">重试</button>
        </div>

        <div
          v-for="conv in conversations"
          :key="conv.id"
          class="conversation-item"
          @click="selectConversation(conv.id)"
        >
          <div class="conv-avatar">
            <img v-if="conv.avatar" :src="conv.avatar" class="conv-avatar-img" :alt="conv.name" />
            <User v-else :size="24" />
          </div>
          <div class="conv-info">
            <div class="conv-header">
              <span class="conv-name">{{ conv.name }}</span>
              <span class="conv-time">{{ conv.time }}</span>
            </div>
            <p class="conv-last-message">{{ conv.last_message || '开始聊天' }}</p>
          </div>
          <div v-if="conv.unread > 0" class="unread-badge">{{ conv.unread }}</div>
        </div>

        <div
          v-if="conversations.length === 0 && !showSearch && !conversationsError"
          class="empty-state"
        >
          <User :size="48" />
          <p>暂无消息</p>
          <button class="start-chat-btn" @click="showSearch = true">搜索用户开始聊天</button>
        </div>
      </div>
    </div>

    <div v-else class="chat-view">
      <header class="chat-header">
        <button class="back-btn" @click="currentConversation = null">
          <ArrowLeft :size="24" />
        </button>
        <div class="chat-title">
          <span class="chat-name">{{
            conversations.find((c) => c.id === currentConversation)?.name
          }}</span>
          <span class="sse-status" :class="sseStatus">{{ sseStatusText }}</span>
        </div>
        <button class="more-btn">
          <MoreVertical :size="24" />
        </button>
      </header>

      <div ref="messagesContainer" class="messages-container">
        <div
          v-for="msg in messages"
          :key="msg.id"
          class="message-item"
          :class="{ 'is-me': msg.sender_id === userStore.accountId }"
        >
          <div class="message-content">
            <p>{{ msg.content }}</p>
            <span class="message-time">{{
              msg.created_at ? formatTime(msg.created_at) : msg.time || '刚刚'
            }}</span>
          </div>
        </div>

        <div v-if="messages.length === 0" class="empty-chat">
          <p>开始与对方聊天吧</p>
        </div>
      </div>

      <div class="input-container">
        <input
          v-model="newMessage"
          type="text"
          placeholder="输入消息..."
          class="message-input"
          @keyup.enter="sendMessage"
        />
        <button class="send-btn" @click="sendMessage">
          <Send :size="20" />
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.message-page {
  min-height: 100vh;
  background: linear-gradient(180deg, #0f0f0f 0%, #1a1a2e 100%);
  color: #fff;
  font-family:
    -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif;
}

.conversation-list {
  height: 100vh;
  display: flex;
  flex-direction: column;
}

.message-header {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  height: 60px;
  background: rgba(15, 15, 15, 0.95);
  backdrop-filter: blur(10px);
  display: flex;
  align-items: center;
  padding: 0 16px;
  z-index: 100;
  border-bottom: 1px solid rgba(255, 255, 255, 0.05);
}

.back-btn,
.search-btn {
  background: rgba(255, 255, 255, 0.1);
  border: none;
  color: #fff;
  cursor: pointer;
  padding: 10px;
  border-radius: 12px;
  transition: all 0.2s ease;
}

.back-btn:hover,
.search-btn:hover,
.video-msg-btn:hover {
  background: rgba(255, 255, 255, 0.15);
  transform: scale(1.05);
}

.video-msg-btn {
  background: rgba(255, 255, 255, 0.1);
  border: none;
  color: #fff;
  cursor: pointer;
  padding: 10px;
  border-radius: 12px;
  transition: all 0.2s ease;
}

.video-unread-badge {
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  color: #fff;
  font-size: 12px;
  font-weight: 700;
  padding: 4px 10px;
  border-radius: 14px;
  box-shadow: 0 2px 8px rgba(255, 45, 85, 0.4);
}

.video-message-item {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  padding: 16px;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.04);
  border-radius: 16px;
  margin-bottom: 10px;
  cursor: pointer;
  transition: all 0.25s ease;
}

.video-message-item:hover {
  background: rgba(255, 255, 255, 0.08);
  border-color: rgba(255, 45, 85, 0.3);
  transform: translateY(-2px);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.3);
}

.video-message-item.unread {
  border-color: rgba(255, 45, 85, 0.25);
}

.video-msg-cover {
  width: 52px;
  height: 52px;
  border-radius: 12px;
  overflow: hidden;
  flex-shrink: 0;
  background: rgba(255, 255, 255, 0.06);
  display: flex;
  align-items: center;
  justify-content: center;
  color: #fff;
}

.video-msg-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.video-msg-cover-placeholder {
  font-size: 18px;
  color: #ff2d55;
}

.video-msg-info {
  flex: 1;
  min-width: 0;
}

.video-msg-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
}

.video-msg-sender {
  font-weight: 600;
  font-size: 15px;
  color: #fff;
}

.video-msg-time {
  color: #777;
  font-size: 12px;
}

.video-msg-content {
  margin: 0 0 6px 0;
  color: #ddd;
  font-size: 14px;
  line-height: 1.5;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.video-msg-title {
  color: #888;
  font-size: 12px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  display: block;
}

.unread-dot {
  width: 10px;
  height: 10px;
  border-radius: 50%;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  flex-shrink: 0;
  margin-top: 6px;
  box-shadow: 0 0 8px rgba(255, 45, 85, 0.6);
}

.message-title {
  flex: 1;
  text-align: center;
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  letter-spacing: 0.5px;
}

.search-box-container {
  position: fixed;
  top: 60px;
  left: 0;
  right: 0;
  background: linear-gradient(180deg, #0f0f0f 0%, #1a1a2e 100%);
  padding: 16px;
  z-index: 99;
}

.search-box {
  display: flex;
  align-items: center;
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 28px;
  padding: 12px 20px;
  transition: all 0.2s ease;
}

.search-box:focus-within {
  background: rgba(255, 255, 255, 0.12);
  border-color: rgba(255, 45, 85, 0.5);
  box-shadow: 0 0 20px rgba(255, 45, 85, 0.1);
}

.search-box svg {
  color: #666;
  margin-right: 14px;
  width: 20px;
  height: 20px;
}

.search-input {
  flex: 1;
  background: none;
  border: none;
  color: #fff;
  font-size: 16px;
  outline: none;
}

.search-input::placeholder {
  color: #666;
}

.clear-btn {
  background: rgba(255, 255, 255, 0.1);
  border: none;
  color: #999;
  cursor: pointer;
  padding: 6px;
  border-radius: 50%;
  transition: all 0.2s ease;
}

.clear-btn:hover {
  background: rgba(255, 255, 255, 0.2);
  color: #fff;
}

.search-results {
  margin-top: 16px;
  max-height: 320px;
  overflow-y: auto;
}

.search-results::-webkit-scrollbar {
  width: 4px;
}

.search-results::-webkit-scrollbar-track {
  background: rgba(255, 255, 255, 0.05);
}

.search-results::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.2);
  border-radius: 2px;
}

.search-history {
  margin-top: 16px;
}

.history-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
  padding: 0 4px;
}

.history-title {
  color: #888;
  font-size: 14px;
  font-weight: 500;
}

.clear-history-btn {
  background: none;
  border: none;
  color: #888;
  font-size: 13px;
  cursor: pointer;
  padding: 4px 8px;
  border-radius: 8px;
  transition: all 0.2s ease;
}

.clear-history-btn:hover {
  color: #fff;
  background: rgba(255, 255, 255, 0.1);
}

.history-item {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  border-radius: 12px;
  cursor: pointer;
  color: #999;
  transition: all 0.2s ease;
}

.history-item:hover {
  background: rgba(255, 255, 255, 0.08);
  color: #fff;
  transform: translateX(4px);
}

.history-item svg {
  width: 18px;
  height: 18px;
  opacity: 0.6;
}

.search-item {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 14px 16px;
  cursor: pointer;
  border-radius: 12px;
  transition: all 0.2s ease;
}

.search-item:hover {
  background: rgba(255, 255, 255, 0.08);
  transform: translateX(4px);
}

.user-avatar-container {
  width: 44px;
  height: 44px;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  box-shadow: 0 4px 12px rgba(255, 45, 85, 0.3);
}

.user-avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.user-name {
  font-size: 16px;
  font-weight: 500;
}

.conversations-container {
  flex: 1;
  padding: 92px 16px 16px;
}

.conversation-item {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 16px;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid rgba(255, 255, 255, 0.04);
  border-radius: 16px;
  margin-bottom: 10px;
  cursor: pointer;
  transition: all 0.25s ease;
}

.conversation-item:hover {
  background: rgba(255, 255, 255, 0.08);
  border-color: rgba(255, 45, 85, 0.3);
  transform: translateY(-2px);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.3);
}

.conv-avatar {
  width: 52px;
  height: 52px;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  flex-shrink: 0;
  box-shadow: 0 4px 12px rgba(255, 45, 85, 0.3);
}

.conv-avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.conv-info {
  flex: 1;
  min-width: 0;
}

.conv-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
}

.conv-name {
  font-weight: 600;
  font-size: 16px;
  color: #fff;
}

.conv-time {
  color: #777;
  font-size: 12px;
  font-weight: 500;
  padding: 2px 8px;
  background: rgba(255, 255, 255, 0.05);
  border-radius: 10px;
}

.conv-last-message {
  margin: 0;
  color: #888;
  font-size: 14px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.unread-badge {
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  color: #fff;
  font-size: 12px;
  font-weight: 700;
  padding: 4px 10px;
  border-radius: 14px;
  min-width: 20px;
  text-align: center;
  box-shadow: 0 2px 8px rgba(255, 45, 85, 0.4);
}

.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 80px 20px;
}

.load-error {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 12px 16px;
  padding: 10px 12px;
  border-radius: 8px;
  background: rgba(255, 45, 85, 0.1);
  color: #ff6b81;
  font-size: 13px;
}

.load-error span {
  flex: 1;
}

.retry-btn {
  background: transparent;
  border: 1px solid #ff2d55;
  border-radius: 14px;
  color: #ff2d55;
  padding: 4px 12px;
  font-size: 13px;
  cursor: pointer;
}

.retry-btn:hover {
  background: rgba(255, 45, 85, 0.15);
}

.empty-state svg {
  color: #333;
  margin-bottom: 20px;
  width: 64px;
  height: 64px;
}

.empty-state p {
  color: #666;
  margin: 0 0 20px 0;
  font-size: 15px;
}

.start-chat-btn {
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border: none;
  border-radius: 25px;
  color: #fff;
  padding: 12px 32px;
  font-size: 15px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.25s ease;
  box-shadow: 0 4px 16px rgba(255, 45, 85, 0.4);
}

.start-chat-btn:hover {
  transform: translateY(-2px);
  box-shadow: 0 6px 20px rgba(255, 45, 85, 0.5);
}

.chat-view {
  height: 100vh;
  display: flex;
  flex-direction: column;
}

.chat-header {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  height: 60px;
  background: rgba(15, 15, 15, 0.95);
  backdrop-filter: blur(10px);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 16px;
  z-index: 100;
  border-bottom: 1px solid rgba(255, 255, 255, 0.05);
}

.chat-title {
  flex: 1;
  text-align: center;
}

.chat-name {
  font-size: 18px;
  font-weight: 600;
}

.sse-status {
  display: inline-block;
  margin-left: 8px;
  padding: 2px 8px;
  border-radius: 10px;
  font-size: 11px;
  font-weight: 500;
  vertical-align: middle;
}

.sse-status.connected {
  color: #4ade80;
  background: rgba(74, 222, 128, 0.12);
}

.sse-status.connecting,
.sse-status.reconnecting {
  color: #fbbf24;
  background: rgba(251, 191, 36, 0.12);
}

.sse-status.disconnected {
  color: #f87171;
  background: rgba(248, 113, 113, 0.12);
}

.more-btn {
  background: rgba(255, 255, 255, 0.1);
  border: none;
  color: #fff;
  cursor: pointer;
  padding: 10px;
  border-radius: 12px;
  transition: all 0.2s ease;
}

.more-btn:hover {
  background: rgba(255, 255, 255, 0.15);
}

.messages-container {
  flex: 1;
  padding: 76px 16px 88px;
  overflow-y: auto;
}

.messages-container::-webkit-scrollbar {
  width: 4px;
}

.messages-container::-webkit-scrollbar-track {
  background: rgba(255, 255, 255, 0.03);
}

.messages-container::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.15);
  border-radius: 2px;
}

.message-item {
  display: flex;
  margin-bottom: 16px;
}

.message-item.is-me {
  justify-content: flex-end;
}

.message-content {
  max-width: 75%;
  padding: 14px 18px;
  background: rgba(255, 255, 255, 0.08);
  border-radius: 20px;
  transition: all 0.2s ease;
}

.message-item:not(.is-me) .message-content {
  border-bottom-left-radius: 6px;
}

.is-me .message-content {
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border-bottom-right-radius: 6px;
  box-shadow: 0 4px 12px rgba(255, 45, 85, 0.3);
}

.message-content p {
  margin: 0 0 6px 0;
  font-size: 15px;
  line-height: 1.5;
}

.message-time {
  font-size: 11px;
  color: #777;
  margin-left: 8px;
}

.is-me .message-time {
  color: rgba(255, 255, 255, 0.8);
}

.empty-chat {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 100%;
  color: #444;
}

.empty-chat svg {
  width: 80px;
  height: 80px;
  margin-bottom: 16px;
}

.empty-chat p {
  margin: 0;
  font-size: 15px;
}

.input-container {
  position: fixed;
  bottom: 0;
  left: 0;
  right: 0;
  display: flex;
  gap: 12px;
  padding: 12px 16px;
  background: rgba(15, 15, 15, 0.95);
  backdrop-filter: blur(10px);
  border-top: 1px solid rgba(255, 255, 255, 0.05);
}

.message-input {
  flex: 1;
  height: 44px;
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 22px;
  padding: 0 20px;
  color: #fff;
  font-size: 15px;
  outline: none;
  transition: all 0.2s ease;
}

.message-input:focus {
  background: rgba(255, 255, 255, 0.12);
  border-color: rgba(255, 45, 85, 0.5);
}

.message-input::placeholder {
  color: #666;
}

.send-btn {
  width: 44px;
  height: 44px;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border: none;
  border-radius: 50%;
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: all 0.25s ease;
  box-shadow: 0 4px 12px rgba(255, 45, 85, 0.4);
}

.send-btn:hover {
  transform: scale(1.05);
  box-shadow: 0 6px 16px rgba(255, 45, 85, 0.5);
}

.send-btn:active {
  transform: scale(0.95);
}
</style>
