<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue';
import { errorMessage } from '@/composables/useToast';
import { useRoute, useRouter } from 'vue-router';
import { useUserStore } from '@/stores/user';
import { gameAPI } from '@/api';
import type { Game, LeaderboardEntry } from '@/types';
import { ArrowLeft, Trophy, RotateCcw, Play, RefreshCw } from '@lucide/vue';
import { isTypingTarget } from '@/utils/dom';

const route = useRoute();
const router = useRouter();
const userStore = useUserStore();

const gameId = Number(route.params.id);

const loading = ref(true);
const game = ref<Game | null>(null);
const toast = ref('');
let toastTimer: ReturnType<typeof setTimeout> | null = null;

const showToast = (msg: string) => {
  toast.value = msg;
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    toast.value = '';
  }, 2500);
};

const isBuiltin = computed(() => game.value?.play_url.startsWith('builtin:') ?? false);

const CELL = 20;
const COLS = 20;
const ROWS = 20;
const W = COLS * CELL;
const H = ROWS * CELL;

type Point = { x: number; y: number };

const canvasRef = ref<HTMLCanvasElement | null>(null);
const snake = ref<Point[]>([]);
const dir = ref<Point>({ x: 1, y: 0 });
const nextDir = ref<Point>({ x: 1, y: 0 });
const food = ref<Point>({ x: 10, y: 10 });
const score = ref(0);
const bestScore = ref(0);
const gameRunning = ref(false);
const gameOver = ref(false);
const submitted = ref(false);
const myRank = ref(0);

let loopTimer: ReturnType<typeof setInterval> | null = null;
let touchStart: Point | null = null;

const leaderboard = ref<LeaderboardEntry[]>([]);
const leaderboardLoading = ref(false);

const loadLeaderboard = async () => {
  leaderboardLoading.value = true;
  try {
    const res = await gameAPI.getLeaderboard(gameId, 20);
    leaderboard.value = res.leaderboard || [];
  } catch {
    leaderboard.value = [];
  } finally {
    leaderboardLoading.value = false;
  }
};

const refreshLeaderboard = () => {
  if (leaderboardLoading.value) return;
  loadLeaderboard();
};

const resetGame = () => {
  snake.value = [
    { x: 9, y: 10 },
    { x: 8, y: 10 },
    { x: 7, y: 10 },
  ];
  dir.value = { x: 1, y: 0 };
  nextDir.value = { x: 1, y: 0 };
  score.value = 0;
  gameOver.value = false;
  gameRunning.value = false;
  submitted.value = false;
  myRank.value = 0;
  spawnFood();
  draw();
};

const spawnFood = () => {
  let p: Point;
  do {
    p = { x: Math.floor(Math.random() * COLS), y: Math.floor(Math.random() * ROWS) };
  } while (snake.value.some((s) => s.x === p.x && s.y === p.y));
  food.value = p;
};

const draw = () => {
  const canvas = canvasRef.value;
  if (!canvas) return;
  const ctx = canvas.getContext('2d');
  if (!ctx) return;

  ctx.fillStyle = '#111318';
  ctx.fillRect(0, 0, canvas.width, canvas.height);

  ctx.fillStyle = 'rgba(255, 255, 255, 0.03)';
  for (let x = 0; x < COLS; x++) {
    for (let y = 0; y < ROWS; y++) {
      ctx.fillRect(x * CELL, y * CELL, CELL - 1, CELL - 1);
    }
  }

  ctx.fillStyle = '#ff2d55';
  ctx.fillRect(food.value.x * CELL + 2, food.value.y * CELL + 2, CELL - 4, CELL - 4);

  snake.value.forEach((s, i) => {
    ctx.fillStyle = i === 0 ? '#35c759' : '#2bb24c';
    ctx.fillRect(s.x * CELL + 1, s.y * CELL + 1, CELL - 2, CELL - 2);
  });
};

const startLoop = () => {
  stopLoop();
  loopTimer = setInterval(tick, 130);
};

const stopLoop = () => {
  if (loopTimer) {
    clearInterval(loopTimer);
    loopTimer = null;
  }
};

const startGame = () => {
  resetGame();
  gameRunning.value = true;
  startLoop();
};

const endGame = () => {
  if (!gameRunning.value) return;
  gameRunning.value = false;
  gameOver.value = true;
  stopLoop();
  saveBest();
  submitScore();
};

const tick = () => {
  dir.value = nextDir.value;
  const head = snake.value[0];
  const nx = head.x + dir.value.x;
  const ny = head.y + dir.value.y;

  if (nx < 0 || ny < 0 || nx >= COLS || ny >= ROWS) {
    endGame();
    return;
  }
  if (snake.value.some((s) => s.x === nx && s.y === ny)) {
    endGame();
    return;
  }

  snake.value.unshift({ x: nx, y: ny });

  const ate = nx === food.value.x && ny === food.value.y;
  if (ate) {
    score.value += 10;
    spawnFood();
  } else {
    snake.value.pop();
  }
  draw();
};

const setDirection = (nd: Point) => {
  const cur = dir.value;
  if (nd.x === -cur.x && nd.y === -cur.y) return;
  nextDir.value = nd;
  if (!gameRunning.value && !gameOver.value) {
    startGame();
  }
};

const saveBest = () => {
  const prev = Number(localStorage.getItem('snake-best') || '0');
  if (score.value > prev) {
    localStorage.setItem('snake-best', String(score.value));
    bestScore.value = score.value;
  }
};

const submitScore = async () => {
  if (submitted.value) return;
  submitted.value = true;
  if (!userStore.isLoggedIn) {
    showToast('登录后即可参与排行榜');
    return;
  }
  try {
    const res = await gameAPI.submitScore(gameId, score.value);
    myRank.value = res.rank;
    showToast(res.rank > 0 ? `得分 ${score.value}，当前名次 #${res.rank}` : `得分 ${score.value}`);
    await loadLeaderboard();
  } catch (err) {
    showToast(errorMessage(err, '分数提交失败'));
  }
};

const handleKeydown = (e: KeyboardEvent) => {
  if (!isBuiltin.value) return;
  // 焦点在输入框里时，方向键和字母键是用来打字的，不能当成游戏操作
  if (isTypingTarget(e.target)) return;
  const k = e.key;
  let nd: Point | null = null;
  if (k === 'ArrowUp' || k === 'w' || k === 'W') nd = { x: 0, y: -1 };
  else if (k === 'ArrowDown' || k === 's' || k === 'S') nd = { x: 0, y: 1 };
  else if (k === 'ArrowLeft' || k === 'a' || k === 'A') nd = { x: -1, y: 0 };
  else if (k === 'ArrowRight' || k === 'd' || k === 'D') nd = { x: 1, y: 0 };

  if (nd) {
    e.preventDefault();
    setDirection(nd);
  }
};

const handleTouchStart = (e: TouchEvent) => {
  const t = e.touches[0];
  touchStart = { x: t.clientX, y: t.clientY };
};

const handleTouchEnd = (e: TouchEvent) => {
  if (!touchStart) return;
  const t = e.changedTouches[0];
  const dx = t.clientX - touchStart.x;
  const dy = t.clientY - touchStart.y;
  touchStart = null;

  if (Math.abs(dx) < 20 && Math.abs(dy) < 20) {
    if (!gameRunning.value && !gameOver.value) startGame();
    return;
  }

  let nd: Point | null = null;
  if (Math.abs(dx) > Math.abs(dy)) {
    nd = { x: dx > 0 ? 1 : -1, y: 0 };
  } else {
    nd = { x: 0, y: dy > 0 ? 1 : -1 };
  }
  if (nd) setDirection(nd);
};

const handleCanvasClick = () => {
  if (!gameRunning.value && !gameOver.value) startGame();
};

const formatScore = (n: number) => String(Math.round(n));

onMounted(async () => {
  bestScore.value = Number(localStorage.getItem('snake-best') || '0');

  try {
    game.value = await gameAPI.getGame(gameId);
  } catch (err) {
    showToast(errorMessage(err, '游戏加载失败'));
    return;
  } finally {
    loading.value = false;
  }

  if (isBuiltin.value) {
    resetGame();
  }

  loadLeaderboard();
  gameAPI.reportPlay(gameId).catch(() => {});

  window.addEventListener('keydown', handleKeydown);
});

onUnmounted(() => {
  stopLoop();
  window.removeEventListener('keydown', handleKeydown);
  if (toastTimer) clearTimeout(toastTimer);
});
</script>

<template>
  <div class="play-page">
    <header class="play-header">
      <button class="icon-btn" @click="router.back()">
        <ArrowLeft :size="22" />
      </button>
      <h1 class="play-title">{{ game?.title || '小游戏' }}</h1>
      <button class="icon-btn" :disabled="leaderboardLoading" @click="refreshLeaderboard">
        <RefreshCw :size="20" />
      </button>
    </header>

    <main class="play-body">
      <div v-if="loading" class="loading-state">
        <div class="spinner"></div>
        <p>加载中...</p>
      </div>

      <div v-else-if="!game" class="empty-state">
        <p>游戏不存在</p>
      </div>

      <template v-else>
        <section v-if="isBuiltin" class="game-section">
          <div class="score-bar">
            <div class="score-item">
              <span class="score-label">得分</span>
              <span class="score-value">{{ score }}</span>
            </div>
            <div v-if="myRank > 0" class="score-item">
              <span class="score-label">名次</span>
              <span class="score-value">#{{ myRank }}</span>
            </div>
            <div class="score-item">
              <span class="score-label">最高</span>
              <span class="score-value">{{ bestScore }}</span>
            </div>
          </div>

          <div class="canvas-wrap" @touchmove.prevent>
            <canvas
              ref="canvasRef"
              :width="W"
              :height="H"
              @touchstart="handleTouchStart"
              @touchend="handleTouchEnd"
              @click="handleCanvasClick"
            ></canvas>

            <div v-if="!gameRunning && !gameOver" class="overlay">
              <button class="overlay-btn" @click="startGame">
                <Play :size="18" />
                <span>开始游戏</span>
              </button>
              <p class="overlay-hint">方向键 / WASD / 滑动屏幕</p>
            </div>

            <div v-else-if="gameOver" class="overlay">
              <p class="final-score">最终得分：{{ score }}</p>
              <button class="overlay-btn" @click="startGame">
                <RotateCcw :size="18" />
                <span>再来一局</span>
              </button>
            </div>
          </div>

          <p v-if="game?.description" class="game-desc">{{ game.description }}</p>
        </section>

        <section v-else class="game-section">
          <iframe
            class="game-iframe"
            :src="game.play_url"
            sandbox="allow-scripts allow-same-origin"
            allowfullscreen
          ></iframe>
        </section>

        <section class="leaderboard">
          <div class="lb-header">
            <Trophy :size="18" />
            <span>排行榜</span>
          </div>

          <div v-if="leaderboardLoading && leaderboard.length === 0" class="loading-state">
            <div class="spinner"></div>
          </div>
          <div v-else-if="leaderboard.length === 0" class="lb-empty">暂无上榜记录</div>
          <ul v-else class="lb-list">
            <li v-for="entry in leaderboard" :key="entry.rank" class="lb-item">
              <span class="lb-rank" :class="{ top: entry.rank <= 3 }">
                {{ entry.rank }}
              </span>
              <div class="lb-user">
                <img
                  v-if="entry.avatar_url"
                  :src="entry.avatar_url"
                  class="lb-avatar"
                  :alt="entry.username"
                />
                <span v-else class="lb-avatar placeholder">{{
                  entry.username ? entry.username[0] : '?'
                }}</span>
                <span class="lb-name">{{ entry.username || '玩家' + entry.account_id }}</span>
              </div>
              <span class="lb-score">{{ formatScore(entry.score) }}</span>
            </li>
          </ul>
        </section>
      </template>
    </main>

    <div v-if="toast" class="toast">{{ toast }}</div>
  </div>
</template>

<style scoped>
.play-page {
  min-height: 100vh;
  background: #0f0f12;
  color: #eee;
  display: flex;
  flex-direction: column;
}

.play-header {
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

.play-title {
  font-size: 18px;
  font-weight: 600;
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 60%;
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

.icon-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.08);
}

.icon-btn:disabled {
  opacity: 0.4;
  cursor: default;
}

.play-body {
  flex: 1;
  padding: 16px;
  padding-bottom: 40px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.game-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.score-bar {
  display: flex;
  gap: 12px;
}

.score-item {
  flex: 1;
  background: #1a1a20;
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 12px;
  padding: 10px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
}

.score-label {
  font-size: 12px;
  color: #888;
}

.score-value {
  font-size: 22px;
  font-weight: 700;
  color: #fff;
}

.canvas-wrap {
  position: relative;
  width: 100%;
  max-width: 400px;
  margin: 0 auto;
  border-radius: 14px;
  overflow: hidden;
  border: 1px solid rgba(255, 255, 255, 0.08);
  background: #111318;
  touch-action: none;
}

.canvas-wrap canvas {
  display: block;
  width: 100%;
  height: auto;
  aspect-ratio: 1 / 1;
}

.overlay {
  position: absolute;
  inset: 0;
  background: rgba(0, 0, 0, 0.68);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 14px;
}

.overlay-btn {
  display: flex;
  align-items: center;
  gap: 8px;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border: none;
  color: #fff;
  padding: 12px 24px;
  border-radius: 24px;
  font-size: 16px;
  font-weight: 600;
  cursor: pointer;
}

.overlay-hint {
  font-size: 13px;
  color: #aaa;
  margin: 0;
}

.final-score {
  font-size: 22px;
  font-weight: 700;
  color: #fff;
  margin: 0;
}

.game-desc {
  font-size: 14px;
  color: #999;
  margin: 0;
}

.game-iframe {
  width: 100%;
  max-width: 720px;
  margin: 0 auto;
  aspect-ratio: 16 / 9;
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 14px;
  background: #111318;
}

.leaderboard {
  background: #1a1a20;
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 14px;
  padding: 14px;
}

.lb-header {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 15px;
  font-weight: 600;
  color: #ffd166;
  margin-bottom: 12px;
}

.lb-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
}

.lb-item {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 0;
  border-bottom: 1px solid rgba(255, 255, 255, 0.05);
}

.lb-item:last-child {
  border-bottom: none;
}

.lb-rank {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  background: rgba(255, 255, 255, 0.06);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  font-weight: 600;
  color: #bbb;
  flex-shrink: 0;
}

.lb-rank.top {
  background: rgba(255, 209, 102, 0.15);
  color: #ffd166;
}

.lb-user {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
}

.lb-avatar {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  object-fit: cover;
  flex-shrink: 0;
}

.lb-avatar.placeholder {
  background: rgba(255, 255, 255, 0.1);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  color: #fff;
}

.lb-name {
  font-size: 14px;
  color: #eee;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lb-score {
  font-size: 16px;
  font-weight: 700;
  color: #35c759;
  flex-shrink: 0;
}

.lb-empty {
  text-align: center;
  color: #888;
  font-size: 14px;
  padding: 16px 0;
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
  .play-header,
  .play-body {
    max-width: 720px;
    width: 100%;
    margin-left: auto;
    margin-right: auto;
  }
}
</style>
