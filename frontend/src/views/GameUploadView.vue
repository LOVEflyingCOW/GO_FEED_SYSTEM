<script setup lang="ts">
import { ref } from 'vue';
import { errorMessage } from '@/composables/useToast';
import { useRouter } from 'vue-router';
import { useUserStore } from '@/stores/user';
import { gameAPI } from '@/api';
import { ArrowLeft, Upload, Image, X, Check, Gamepad2 } from '@lucide/vue';

const router = useRouter();
const userStore = useUserStore();

const gameFile = ref<File | null>(null);
const iconFile = ref<File | null>(null);
const title = ref('');
const description = ref('');
const isUploading = ref(false);
const progress = ref(0);
const iconPreview = ref('');
const gameInput = ref<HTMLInputElement | null>(null);
const iconInput = ref<HTMLInputElement | null>(null);
const toast = ref('');
let toastTimer: ReturnType<typeof setTimeout> | null = null;

const showToast = (msg: string) => {
  toast.value = msg;
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    toast.value = '';
  }, 2500);
};

const handleGameUpload = (event: Event) => {
  const target = event.target as HTMLInputElement;
  const file = target.files?.[0];
  if (file) {
    gameFile.value = file;
  }
};

const handleIconUpload = (event: Event) => {
  const target = event.target as HTMLInputElement;
  const file = target.files?.[0];
  if (file) {
    if (iconPreview.value) URL.revokeObjectURL(iconPreview.value);
    iconFile.value = file;
    iconPreview.value = URL.createObjectURL(file);
  }
};

const removeGameFile = () => {
  gameFile.value = null;
  if (gameInput.value) gameInput.value.value = '';
};

const removeIcon = () => {
  if (iconPreview.value) URL.revokeObjectURL(iconPreview.value);
  iconFile.value = null;
  iconPreview.value = '';
  if (iconInput.value) iconInput.value.value = '';
};

const openGameInput = () => gameInput.value?.click();
const openIconInput = () => iconInput.value?.click();

const handleSubmit = async () => {
  if (!userStore.isLoggedIn) {
    router.push('/login');
    return;
  }
  if (!gameFile.value || !title.value.trim()) {
    showToast('请选择游戏文件并填写标题');
    return;
  }

  isUploading.value = true;
  progress.value = 0;
  try {
    const formData = new FormData();
    formData.append('game', gameFile.value);
    if (iconFile.value) formData.append('icon', iconFile.value);
    formData.append('title', title.value.trim());
    if (description.value.trim()) formData.append('description', description.value.trim());

    const interval = setInterval(() => {
      progress.value += Math.random() * 20;
      if (progress.value > 90) progress.value = 90;
    }, 300);

    await gameAPI.uploadGame(formData);
    clearInterval(interval);
    progress.value = 100;
    setTimeout(() => {
      router.push('/game');
    }, 800);
  } catch (err) {
    console.error('Upload game failed:', err);
    showToast(errorMessage(err, '上传失败，请重试'));
  } finally {
    isUploading.value = false;
  }
};
</script>

<template>
  <div class="upload-page">
    <header class="upload-header">
      <button class="back-btn" @click="router.back()">
        <ArrowLeft :size="24" />
      </button>
      <h1 class="upload-title">上传小游戏</h1>
      <button
        class="upload-btn"
        :disabled="!gameFile || !title.trim() || isUploading"
        @click="handleSubmit"
      >
        <Upload :size="18" />
        <span>发布</span>
      </button>
    </header>

    <div class="upload-content">
      <div class="upload-section">
        <h3>游戏文件</h3>
        <div v-if="!gameFile" class="upload-area" @click="openGameInput">
          <Gamepad2 :size="48" />
          <p>点击上传游戏包</p>
          <p class="hint">支持 zip 压缩包或单个 HTML 文件（≤20MB）</p>
          <input
            ref="gameInput"
            type="file"
            accept=".zip,.html,.htm"
            class="hidden-input"
            @change="handleGameUpload"
          />
        </div>
        <div v-else class="file-preview">
          <div class="file-info">
            <strong>{{ gameFile.name }}</strong>
            <span>{{ (gameFile.size / 1024 / 1024).toFixed(2) }} MB</span>
          </div>
          <button class="remove-btn" @click="removeGameFile">
            <X :size="20" />
          </button>
        </div>
      </div>

      <div class="upload-section">
        <h3>游戏图标（可选）</h3>
        <div v-if="!iconPreview" class="upload-area" @click="openIconInput">
          <Image :size="48" />
          <p>点击上传图标</p>
          <p class="hint">支持 JPG、PNG、WebP、GIF 格式</p>
          <input
            ref="iconInput"
            type="file"
            accept="image/*"
            class="hidden-input"
            @change="handleIconUpload"
          />
        </div>
        <div v-else class="preview-container">
          <img :src="iconPreview" class="preview-cover" alt="icon" />
          <button class="remove-btn" @click="removeIcon">
            <X :size="20" />
          </button>
        </div>
      </div>

      <div class="form-section">
        <div class="form-group">
          <label>标题</label>
          <input
            v-model="title"
            type="text"
            placeholder="给游戏起个名字..."
            class="form-input"
            maxlength="100"
          />
        </div>

        <div class="form-group">
          <label>简介</label>
          <textarea
            v-model="description"
            placeholder="介绍一下玩法..."
            class="form-textarea"
            maxlength="500"
          ></textarea>
        </div>
      </div>
    </div>

    <div v-if="isUploading" class="upload-modal">
      <div class="upload-progress">
        <div class="progress-bar">
          <div class="progress-fill" :style="{ width: progress + '%' }"></div>
        </div>
        <p>{{ Math.round(progress) }}%</p>
        <p v-if="progress === 100" class="success-text">
          <Check :size="24" />
          上传成功！
        </p>
      </div>
    </div>

    <div v-if="toast" class="toast">{{ toast }}</div>
  </div>
</template>

<style scoped>
.upload-page {
  min-height: 100vh;
  background: #000;
  color: #fff;
}

.upload-header {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  height: 56px;
  background: rgba(0, 0, 0, 0.9);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 16px;
  z-index: 100;
}

.back-btn {
  background: none;
  border: none;
  color: #fff;
  cursor: pointer;
  padding: 8px;
}

.upload-title {
  margin: 0;
  font-size: 18px;
}

.upload-btn {
  display: flex;
  align-items: center;
  gap: 8px;
  background: #ff2d55;
  border: none;
  border-radius: 20px;
  color: #fff;
  padding: 8px 16px;
  font-size: 14px;
  font-weight: bold;
  cursor: pointer;
}

.upload-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.upload-content {
  padding: 72px 16px 16px;
}

.upload-section {
  margin-bottom: 24px;
}

.upload-section h3 {
  color: #999;
  font-size: 14px;
  margin: 0 0 12px 0;
}

.upload-area {
  border: 2px dashed rgba(255, 255, 255, 0.2);
  border-radius: 12px;
  padding: 40px 20px;
  text-align: center;
  cursor: pointer;
  color: #999;
  transition: border-color 0.3s;
}

.upload-area:hover {
  border-color: #ff2d55;
}

.upload-area p {
  margin: 8px 0 0 0;
  color: #999;
  font-size: 14px;
}

.upload-area svg {
  color: #888;
}

.hint {
  font-size: 12px !important;
  color: #666 !important;
}

.hidden-input {
  display: none;
}

.file-preview {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  background: rgba(255, 255, 255, 0.08);
  border-radius: 12px;
  padding: 16px;
}

.file-info {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.file-info strong {
  font-size: 15px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.file-info span {
  font-size: 13px;
  color: #999;
}

.remove-btn {
  width: 32px;
  height: 32px;
  background: rgba(0, 0, 0, 0.6);
  border: none;
  border-radius: 50%;
  color: #fff;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.preview-container {
  position: relative;
  border-radius: 12px;
  overflow: hidden;
}

.preview-cover {
  width: 100%;
  max-height: 240px;
  object-fit: cover;
}

.form-section {
  margin-top: 16px;
}

.form-group {
  margin-bottom: 20px;
}

.form-group label {
  display: block;
  color: #999;
  font-size: 14px;
  margin-bottom: 8px;
}

.form-input {
  width: 100%;
  height: 44px;
  background: rgba(255, 255, 255, 0.1);
  border: 1px solid rgba(255, 255, 255, 0.2);
  border-radius: 8px;
  padding: 0 12px;
  color: #fff;
  font-size: 16px;
  outline: none;
}

.form-input:focus {
  border-color: #ff2d55;
}

.form-textarea {
  width: 100%;
  height: 100px;
  background: rgba(255, 255, 255, 0.1);
  border: 1px solid rgba(255, 255, 255, 0.2);
  border-radius: 8px;
  padding: 12px;
  color: #fff;
  font-size: 16px;
  outline: none;
  resize: none;
}

.form-textarea:focus {
  border-color: #ff2d55;
}

.upload-modal {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  background: rgba(0, 0, 0, 0.9);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 200;
}

.upload-progress {
  text-align: center;
  padding: 40px;
}

.progress-bar {
  width: 200px;
  height: 8px;
  background: rgba(255, 255, 255, 0.2);
  border-radius: 4px;
  overflow: hidden;
  margin: 0 auto 16px;
}

.progress-fill {
  height: 100%;
  background: linear-gradient(90deg, #ff0050, #ff2d55);
  transition: width 0.3s;
}

.upload-progress p {
  color: #fff;
  font-size: 18px;
  margin: 0;
}

.success-text {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: #00ff88 !important;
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
  z-index: 300;
}
</style>
