<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { errorMessage } from '@/composables/useToast';
import { useRouter } from 'vue-router';
import { useUserStore } from '@/stores/user';
import { gameAPI } from '@/api';
import type { Game } from '@/types';
import { ArrowLeft, Gamepad2, Plus, Search, Trash2, Play, RefreshCw } from '@lucide/vue';

const router = useRouter();
const userStore = useUserStore();

type Tab = 'all' | 'mine';
const activeTab = ref<Tab>('all');

const loading = ref(false);
const toast = ref('');
let toastTimer: ReturnType<typeof setTimeout> | null = null;

const showToast = (msg: string) => {
  toast.value = msg;
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    toast.value = '';
  }, 2500);
};

const games = ref<Game[]>([]);
const myGames = ref<Game[]>([]);
const keyword = ref('');

const isBuiltin = (g: Game) => g.play_url.startsWith('builtin:');

const formatCount = (n: number) => (n >= 10000 ? (n / 10000).toFixed(1) + '万' : String(n));

const loadGames = async () => {
  loading.value = true;
  try {
    const res = await gameAPI.listGames(1, 100, keyword.value.trim() || undefined);
    games.value = res.games || [];
  } catch (err) {
    showToast(errorMessage(err, '加载游戏失败'));
  } finally {
    loading.value = false;
  }
};

const loadMyGames = async () => {
  loading.value = true;
  try {
    const res = await gameAPI.listMyGames(1, 100);
    myGames.value = res.games || [];
  } catch (err) {
    showToast(errorMessage(err, '加载我的游戏失败'));
  } finally {
    loading.value = false;
  }
};

const goPlay = (g: Game) => {
  router.push(`/game/${g.id}/play`);
};

const removeGame = async (g: Game) => {
  // eslint-disable-next-line no-alert -- 删除前必须让用户确认
  if (!confirm(`确定删除「${g.title}」吗？`)) return;
  try {
    await gameAPI.deleteGame(g.id);
    showToast('已删除');
    await loadMyGames();
  } catch (err) {
    showToast(errorMessage(err, '删除失败'));
  }
};

const switchTab = (tab: Tab) => {
  activeTab.value = tab;
  if (tab === 'all') {
    loadGames();
  } else {
    if (!userStore.isLoggedIn) {
      router.push('/login');
      return;
    }
    loadMyGames();
  }
};

onMounted(() => {
  loadGames();
  if (userStore.isLoggedIn) loadMyGames();
});
</script>

<template>
  <div class="game-page">
    <header class="game-header">
      <button class="icon-btn" @click="router.back()">
        <ArrowLeft :size="22" />
      </button>
      <h1 class="game-title">游戏中心</h1>
      <button class="icon-btn" @click="activeTab === 'all' ? loadGames() : loadMyGames()">
        <RefreshCw :size="20" />
      </button>
    </header>

    <nav class="game-tabs">
      <button class="game-tab" :class="{ active: activeTab === 'all' }" @click="switchTab('all')">
        <Gamepad2 :size="16" />
        <span>全部游戏</span>
      </button>
      <button class="game-tab" :class="{ active: activeTab === 'mine' }" @click="switchTab('mine')">
        <Plus :size="16" />
        <span>我的游戏</span>
      </button>
    </nav>

    <main class="game-body">
      <section v-if="activeTab === 'all'" class="tab-panel">
        <div class="search-bar">
          <input
            v-model="keyword"
            type="text"
            placeholder="搜索游戏..."
            class="search-input"
            @keyup.enter="loadGames"
          />
          <button class="search-btn" @click="loadGames">
            <Search :size="16" />
          </button>
        </div>

        <div v-if="loading && games.length === 0" class="loading-state">
          <div class="spinner"></div>
          <p>加载中...</p>
        </div>
        <div v-else-if="games.length === 0" class="empty-state">
          <p>暂无游戏</p>
        </div>
        <div v-else class="game-list">
          <div v-for="g in games" :key="g.id" class="game-card">
            <div class="game-icon" :class="{ builtin: isBuiltin(g) }">
              <img v-if="g.icon_url" :src="g.icon_url" :alt="g.title" />
              <span v-else-if="isBuiltin(g)">🐍</span>
              <Gamepad2 v-else :size="22" />
            </div>
            <div class="game-main" @click="goPlay(g)">
              <div class="game-title-row">
                <span class="game-card-title">{{ g.title }}</span>
                <span v-if="isBuiltin(g)" class="builtin-badge">内置</span>
              </div>
              <p v-if="g.description" class="game-desc">{{ g.description }}</p>
              <div class="game-meta">
                <span class="game-author">{{ g.username }}</span>
                <span class="game-count">{{ formatCount(g.play_count) }} 人玩过</span>
              </div>
            </div>
            <button class="play-btn" @click="goPlay(g)">
              <Play :size="14" />
              <span>玩</span>
            </button>
          </div>
        </div>
      </section>

      <section v-else class="tab-panel">
        <button class="primary-btn create-btn" @click="router.push('/game/upload')">
          <Plus :size="18" />
          <span>上传小游戏</span>
        </button>

        <div v-if="loading && myGames.length === 0" class="loading-state">
          <div class="spinner"></div>
          <p>加载中...</p>
        </div>
        <div v-else-if="myGames.length === 0" class="empty-state">
          <p>还没有上传过游戏</p>
        </div>
        <div v-else class="game-list">
          <div v-for="g in myGames" :key="g.id" class="game-card">
            <div class="game-icon" :class="{ builtin: isBuiltin(g) }">
              <img v-if="g.icon_url" :src="g.icon_url" :alt="g.title" />
              <span v-else-if="isBuiltin(g)">🐍</span>
              <Gamepad2 v-else :size="22" />
            </div>
            <div class="game-main" @click="goPlay(g)">
              <div class="game-title-row">
                <span class="game-card-title">{{ g.title }}</span>
              </div>
              <p v-if="g.description" class="game-desc">{{ g.description }}</p>
              <div class="game-meta">
                <span class="game-count">{{ formatCount(g.play_count) }} 人玩过</span>
              </div>
            </div>
            <button class="mini-btn danger" @click="removeGame(g)">
              <Trash2 :size="15" />
            </button>
          </div>
        </div>
      </section>
    </main>

    <div v-if="toast" class="toast">{{ toast }}</div>
  </div>
</template>

<style scoped>
.game-page {
  min-height: 100vh;
  background: #0f0f12;
  color: #eee;
  display: flex;
  flex-direction: column;
}

.game-header {
  position: sticky;
  top: 0;
  z-index: 10;
  height: 56px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 16px;
  background: rgba(15, 15, 18, 0.95);
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
}

.game-title {
  font-size: 18px;
  font-weight: 600;
  margin: 0;
}

.icon-btn {
  background: none;
  border: none;
  color: #eee;
  cursor: pointer;
  padding: 8px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: background 0.2s;
}

.icon-btn:hover {
  background: rgba(255, 255, 255, 0.08);
}

.game-tabs {
  display: flex;
  gap: 8px;
  padding: 12px 16px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(15, 15, 18, 0.9);
  position: sticky;
  top: 56px;
  z-index: 9;
}

.game-tab {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 10px 12px;
  border: none;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.04);
  color: #bbb;
  cursor: pointer;
  font-size: 14px;
  transition: all 0.2s;
}

.game-tab.active {
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  color: #fff;
}

.game-body {
  flex: 1;
  padding: 16px;
  padding-bottom: 80px;
}

.tab-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.search-bar {
  display: flex;
  gap: 8px;
}

.search-input {
  flex: 1;
  height: 40px;
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 12px;
  padding: 0 14px;
  color: #eee;
  font-size: 14px;
}

.search-btn {
  width: 40px;
  height: 40px;
  background: #ff2d55;
  border: none;
  border-radius: 12px;
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.game-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.game-card {
  background: #1a1a20;
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 14px;
  padding: 12px;
  display: flex;
  gap: 12px;
  align-items: center;
}

.game-icon {
  width: 52px;
  height: 52px;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.06);
  display: flex;
  align-items: center;
  justify-content: center;
  color: #999;
  overflow: hidden;
  flex-shrink: 0;
}

.game-icon.builtin {
  background: linear-gradient(135deg, rgba(53, 199, 89, 0.2), rgba(255, 45, 85, 0.2));
}

.game-icon img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.game-icon span {
  font-size: 26px;
}

.game-main {
  flex: 1;
  min-width: 0;
  cursor: pointer;
}

.game-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.game-card-title {
  font-size: 16px;
  font-weight: 600;
  color: #fff;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.builtin-badge {
  font-size: 11px;
  color: #35c759;
  background: rgba(53, 199, 89, 0.12);
  padding: 2px 8px;
  border-radius: 10px;
}

.game-desc {
  font-size: 13px;
  color: #999;
  margin: 4px 0 8px;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.game-meta {
  display: flex;
  align-items: center;
  gap: 10px;
}

.game-author {
  font-size: 12px;
  color: #888;
}

.game-count {
  font-size: 12px;
  color: #888;
}

.play-btn {
  display: flex;
  align-items: center;
  gap: 4px;
  background: #ff2d55;
  border: none;
  color: #fff;
  padding: 9px 16px;
  border-radius: 20px;
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
  flex-shrink: 0;
}

.mini-btn {
  background: rgba(255, 255, 255, 0.08);
  border: none;
  color: #eee;
  padding: 10px;
  border-radius: 10px;
  font-size: 13px;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.mini-btn.danger {
  color: #ff8a8a;
}

.mini-btn:hover {
  background: rgba(255, 255, 255, 0.14);
}

.create-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border: none;
  color: #fff;
  padding: 12px;
  border-radius: 14px;
  font-size: 15px;
  font-weight: 600;
  cursor: pointer;
}

.toast {
  position: fixed;
  bottom: 24px;
  left: 50%;
  transform: translateX(-50%);
  background: rgba(0, 0, 0, 0.85);
  color: #fff;
  padding: 10px 18px;
  border-radius: 20px;
  font-size: 14px;
  z-index: 200;
  animation: fadeIn 0.2s ease;
}

@keyframes fadeIn {
  from {
    opacity: 0;
    transform: translateX(-50%) translateY(8px);
  }
  to {
    opacity: 1;
    transform: translateX(-50%) translateY(0);
  }
}

.loading-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 48px 0;
  color: #888;
  gap: 12px;
}

.spinner {
  width: 32px;
  height: 32px;
  border: 3px solid rgba(255, 255, 255, 0.1);
  border-top-color: #ff2d55;
  border-radius: 50%;
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.empty-state {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 48px 0;
  color: #888;
}

@media (min-width: 768px) {
  .game-header,
  .game-tabs,
  .game-body {
    max-width: 720px;
    width: 100%;
    margin-left: auto;
    margin-right: auto;
  }
}
</style>
