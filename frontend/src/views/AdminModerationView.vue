<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { errorMessage } from '@/composables/useToast';
import { useRouter } from 'vue-router';
import { useUserStore } from '@/stores/user';
import { moderationAPI } from '@/api';
import type { Report, ModerationRecord, ModerationStats } from '@/types';
import { ArrowLeft, ShieldCheck, Flag, ScanLine, BarChart3, RefreshCw } from '@lucide/vue';

const router = useRouter();
const userStore = useUserStore();

type Tab = 'reports' | 'records' | 'stats';
const activeTab = ref<Tab>('reports');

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

const formatTime = (timeStr: string) => {
  if (!timeStr) return '';
  const d = new Date(timeStr);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
};

// ---------- 举报审核 ----------
const reports = ref<Report[]>([]);
const reportStatusFilter = ref('');
const reportStatuses = [
  { key: '', label: '全部' },
  { key: 'pending', label: '待处理' },
  { key: 'processing', label: '处理中' },
  { key: 'resolved', label: '已处理' },
  { key: 'rejected', label: '已驳回' },
];

const reportStatusText: Record<string, string> = {
  pending: '待处理',
  processing: '处理中',
  resolved: '已处理',
  rejected: '已驳回',
};

const targetTypeText: Record<string, string> = {
  video: '视频',
  comment: '评论',
  user: '用户',
};

const loadReports = async () => {
  loading.value = true;
  try {
    const res = await moderationAPI.listReports(reportStatusFilter.value || undefined, 1, 100);
    reports.value = res.reports || [];
  } catch (err) {
    showToast(errorMessage(err, '加载举报列表失败'));
  } finally {
    loading.value = false;
  }
};

const reviewingId = ref(0);
const reviewResult = ref('');
const showReview = ref(false);

const openReview = (r: Report) => {
  reviewingId.value = r.id;
  reviewResult.value = '';
  showReview.value = true;
};

const submitReview = async (action: 'resolved' | 'rejected') => {
  if (!reviewingId.value) return;
  try {
    await moderationAPI.reviewReport(reviewingId.value, action, reviewResult.value);
    showToast(action === 'resolved' ? '已处理举报' : '已驳回举报');
    showReview.value = false;
    await Promise.all([loadReports(), loadStats()]);
  } catch (err) {
    showToast(errorMessage(err, '处理失败'));
  }
};

// ---------- 机器审核记录 ----------
const records = ref<ModerationRecord[]>([]);

const riskLevelText: Record<string, string> = {
  low: '低风险',
  medium: '中风险',
  high: '高风险',
};

const actionText: Record<string, string> = {
  pass: '通过',
  review: '需复核',
  block: '拦截',
};

const loadRecords = async () => {
  loading.value = true;
  try {
    const res = await moderationAPI.listRecords(1, 100);
    records.value = res.records || [];
  } catch (err) {
    showToast(errorMessage(err, '加载审核记录失败'));
  } finally {
    loading.value = false;
  }
};

// ---------- 概览 ----------
const stats = ref<ModerationStats>({
  pending_reports: 0,
  machine_records: 0,
  blocked_records: 0,
  review_records: 0,
});

const loadStats = async () => {
  try {
    stats.value = await moderationAPI.stats();
  } catch (err) {
    showToast(errorMessage(err, '加载统计失败'));
  }
};

const switchTab = (tab: Tab) => {
  activeTab.value = tab;
  if (tab === 'reports') loadReports();
  else if (tab === 'records') loadRecords();
  else loadStats();
};

onMounted(() => {
  if (!userStore.isLoggedIn) {
    router.push('/login');
    return;
  }
  if (!userStore.isAdmin) {
    router.push('/');
    return;
  }
  loadReports();
  loadStats();
});
</script>

<template>
  <div class="moderation-page">
    <header class="moderation-header">
      <button class="icon-btn" @click="router.back()">
        <ArrowLeft :size="22" />
      </button>
      <h1 class="moderation-title">内容审核</h1>
      <button class="icon-btn" @click="switchTab(activeTab)">
        <RefreshCw :size="20" />
      </button>
    </header>

    <nav class="moderation-tabs">
      <button
        v-for="tab in [
          { key: 'reports', label: '举报审核', icon: Flag },
          { key: 'records', label: '机器审核', icon: ScanLine },
          { key: 'stats', label: '概览', icon: BarChart3 },
        ] as const"
        :key="tab.key"
        class="moderation-tab"
        :class="{ active: activeTab === tab.key }"
        @click="switchTab(tab.key)"
      >
        <component :is="tab.icon" :size="16" />
        <span>{{ tab.label }}</span>
      </button>
    </nav>

    <main class="moderation-body">
      <!-- 举报审核 -->
      <section v-if="activeTab === 'reports'" class="tab-panel">
        <div class="filter-bar">
          <button
            v-for="s in reportStatuses"
            :key="s.key"
            class="filter-chip"
            :class="{ active: reportStatusFilter === s.key }"
            @click="
              reportStatusFilter = s.key;
              loadReports();
            "
          >
            {{ s.label }}
          </button>
        </div>

        <div v-if="loading && reports.length === 0" class="loading-state">
          <div class="spinner"></div>
          <p>加载中...</p>
        </div>
        <div v-else-if="reports.length === 0" class="empty-state">
          <p>暂无举报</p>
        </div>
        <div v-else class="report-list">
          <div v-for="r in reports" :key="r.id" class="report-card">
            <div class="report-head">
              <span class="report-id">#{{ r.id }}</span>
              <span class="report-source" :class="{ machine: r.source === 'machine' }">
                {{ r.source === 'machine' ? '机器' : '用户' }}
              </span>
              <span class="report-status" :class="r.status">{{
                reportStatusText[r.status] || r.status
              }}</span>
            </div>
            <div class="report-meta">
              <span class="report-type"
                >{{ targetTypeText[r.target_type] || r.target_type }} #{{ r.target_id }}</span
              >
              <span class="report-reporter">举报人 {{ r.reporter_id }}</span>
              <span class="report-time">{{ formatTime(r.created_at) }}</span>
            </div>
            <p class="report-reason">{{ r.reason }}</p>
            <div v-if="r.status === 'pending' || r.status === 'processing'" class="report-actions">
              <button class="mini-btn danger" @click="openReview(r)">处理</button>
            </div>
          </div>
        </div>
      </section>

      <!-- 机器审核记录 -->
      <section v-if="activeTab === 'records'" class="tab-panel">
        <div v-if="loading && records.length === 0" class="loading-state">
          <div class="spinner"></div>
          <p>加载中...</p>
        </div>
        <div v-else-if="records.length === 0" class="empty-state">
          <p>暂无机器审核记录</p>
        </div>
        <div v-else class="record-list">
          <div v-for="rec in records" :key="rec.id" class="record-card">
            <div class="record-head">
              <span class="record-type"
                >{{ targetTypeText[rec.target_type] || rec.target_type }} #{{ rec.target_id }}</span
              >
              <span class="record-action" :class="rec.action">{{
                actionText[rec.action] || rec.action
              }}</span>
            </div>
            <p class="record-content">{{ rec.content }}</p>
            <div class="record-foot">
              <span class="record-risk">风险分 {{ rec.risk_score }}</span>
              <span class="record-level" :class="rec.risk_level">{{
                riskLevelText[rec.risk_level] || rec.risk_level
              }}</span>
              <span v-if="rec.hit_words" class="record-hits">命中: {{ rec.hit_words }}</span>
              <span class="record-time">{{ formatTime(rec.created_at) }}</span>
            </div>
          </div>
        </div>
      </section>

      <!-- 概览 -->
      <section v-if="activeTab === 'stats'" class="tab-panel">
        <div class="stats-grid">
          <div class="stat-card" @click="activeTab = 'reports'">
            <div class="stat-value">{{ stats.pending_reports }}</div>
            <div class="stat-label">待处理举报</div>
          </div>
          <div class="stat-card">
            <div class="stat-value">{{ stats.machine_records }}</div>
            <div class="stat-label">机器审核记录</div>
          </div>
          <div class="stat-card">
            <div class="stat-value danger">{{ stats.blocked_records }}</div>
            <div class="stat-label">拦截记录</div>
          </div>
          <div class="stat-card">
            <div class="stat-value warn">{{ stats.review_records }}</div>
            <div class="stat-label">需复核记录</div>
          </div>
        </div>

        <div class="shield-tip">
          <ShieldCheck :size="20" />
          <span>机器审核命中敏感词后自动生成人工工单，形成审核闭环</span>
        </div>
      </section>
    </main>

    <!-- 处理弹窗 -->
    <div v-if="showReview" class="modal" @click.self="showReview = false">
      <div class="modal-card">
        <h3>处理举报 #{{ reviewingId }}</h3>
        <textarea
          v-model="reviewResult"
          placeholder="处理结果说明（可选）"
          class="form-textarea"
          rows="3"
        ></textarea>
        <div class="modal-actions">
          <button class="mini-btn" @click="showReview = false">取消</button>
          <button class="mini-btn danger" @click="submitReview('rejected')">驳回</button>
          <button class="mini-btn primary" @click="submitReview('resolved')">确认处理</button>
        </div>
      </div>
    </div>

    <div v-if="toast" class="toast">{{ toast }}</div>
  </div>
</template>

<style scoped>
.moderation-page {
  min-height: 100vh;
  background: #0f0f12;
  color: #eee;
  display: flex;
  flex-direction: column;
}

.moderation-header {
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

.moderation-title {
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

.moderation-tabs {
  display: flex;
  gap: 8px;
  padding: 12px 16px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(15, 15, 18, 0.9);
  position: sticky;
  top: 56px;
  z-index: 9;
}

.moderation-tab {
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

.moderation-tab.active {
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  color: #fff;
}

.moderation-body {
  flex: 1;
  padding: 16px;
  padding-bottom: 80px;
}

.tab-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.filter-bar {
  display: flex;
  gap: 8px;
  overflow-x: auto;
  padding-bottom: 4px;
}

.filter-chip {
  white-space: nowrap;
  padding: 8px 14px;
  border: none;
  border-radius: 16px;
  background: rgba(255, 255, 255, 0.05);
  color: #bbb;
  cursor: pointer;
  font-size: 13px;
  transition: all 0.2s;
}

.filter-chip.active {
  background: #ff2d55;
  color: #fff;
}

.report-list,
.record-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.report-card,
.record-card {
  background: #1a1a20;
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 14px;
  padding: 14px;
}

.report-head,
.record-head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
}

.report-id {
  font-size: 13px;
  color: #888;
  font-family: monospace;
}

.report-source {
  font-size: 12px;
  padding: 3px 8px;
  border-radius: 10px;
  background: rgba(90, 200, 250, 0.15);
  color: #5ac8fa;
}

.report-source.machine {
  background: rgba(175, 82, 222, 0.15);
  color: #af52de;
}

.report-status {
  font-size: 12px;
  padding: 3px 8px;
  border-radius: 10px;
  margin-left: auto;
}

.report-status.pending {
  background: rgba(255, 159, 10, 0.15);
  color: #ff9f0a;
}
.report-status.processing {
  background: rgba(90, 200, 250, 0.15);
  color: #5ac8fa;
}
.report-status.resolved {
  background: rgba(53, 199, 89, 0.15);
  color: #35c759;
}
.report-status.rejected {
  background: rgba(255, 255, 255, 0.08);
  color: #aaa;
}

.report-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  font-size: 12px;
  color: #888;
  margin-bottom: 6px;
}

.report-type {
  color: #ccc;
  font-weight: 600;
}

.report-reason {
  margin: 0;
  font-size: 14px;
  color: #ddd;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-word;
}

.report-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 10px;
}

.record-action {
  font-size: 12px;
  padding: 3px 10px;
  border-radius: 10px;
  margin-left: auto;
}

.record-action.pass {
  background: rgba(53, 199, 89, 0.15);
  color: #35c759;
}
.record-action.review {
  background: rgba(255, 159, 10, 0.15);
  color: #ff9f0a;
}
.record-action.block {
  background: rgba(255, 69, 58, 0.15);
  color: #ff453a;
}

.record-content {
  margin: 0 0 10px;
  font-size: 14px;
  color: #ddd;
  line-height: 1.5;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.record-foot {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  font-size: 12px;
  color: #888;
}

.record-level.low {
  color: #35c759;
}
.record-level.medium {
  color: #ff9f0a;
}
.record-level.high {
  color: #ff453a;
}

.record-hits {
  color: #af52de;
}

.record-time {
  margin-left: auto;
}

.stats-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 12px;
}

.stat-card {
  background: #1a1a20;
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 14px;
  padding: 20px;
  text-align: center;
  cursor: pointer;
}

.stat-value {
  font-size: 28px;
  font-weight: 700;
  color: #fff;
  margin-bottom: 6px;
}

.stat-value.danger {
  color: #ff453a;
}
.stat-value.warn {
  color: #ff9f0a;
}

.stat-label {
  font-size: 13px;
  color: #888;
}

.shield-tip {
  display: flex;
  align-items: center;
  gap: 8px;
  background: rgba(90, 200, 250, 0.08);
  border: 1px solid rgba(90, 200, 250, 0.2);
  border-radius: 12px;
  padding: 14px;
  color: #5ac8fa;
  font-size: 13px;
  line-height: 1.5;
}

.mini-btn {
  background: rgba(255, 255, 255, 0.08);
  border: none;
  color: #eee;
  padding: 8px 14px;
  border-radius: 10px;
  font-size: 13px;
  cursor: pointer;
  transition: background 0.2s;
}

.mini-btn:hover {
  background: rgba(255, 255, 255, 0.14);
}

.mini-btn.primary {
  background: #ff2d55;
  color: #fff;
}

.mini-btn.danger {
  color: #ff8a8a;
}

.modal {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.6);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 100;
  padding: 24px;
}

.modal-card {
  width: 100%;
  max-width: 400px;
  background: #1a1a20;
  border-radius: 16px;
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.modal-card h3 {
  margin: 0;
  font-size: 18px;
}

.form-textarea {
  width: 100%;
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 10px;
  padding: 10px 12px;
  color: #eee;
  font-size: 14px;
  resize: vertical;
  box-sizing: border-box;
}

.modal-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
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
  .moderation-header,
  .moderation-tabs,
  .moderation-body {
    max-width: 720px;
    width: 100%;
    margin-left: auto;
    margin-right: auto;
  }
}
</style>
