<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, nextTick } from 'vue';
import { useRouter, useRoute } from 'vue-router';
import { useUserStore } from '@/stores/user';
import { feedAPI, likeAPI, commentAPI, socialAPI, videoAPI } from '@/api';
import { suggestCommentReply, reportProfileEvents } from '@/api/ai';
import type { ProfileAction, ProfileEventInput } from '@/api/ai';
import type { Comment, FeedItem } from '@/types';
import { isTypingTarget } from '@/utils/dom';
import {
  Heart,
  MessageCircle,
  Send,
  Home,
  Search,
  PlusCircle,
  MessageCircle as MsgIcon,
  User,
  Flame,
  Users,
  Hash,
  Pause,
  Play,
  Store,
  Gamepad2,
  ShieldCheck,
  Sparkles,
} from '@lucide/vue';

const router = useRouter();
const route = useRoute();
const userStore = useUserStore();

const windowHeight = ref(window.innerHeight);
const currentIndex = ref(0);
const allItems = ref<FeedItem[]>([]);
const isPlaying = ref(true);
const showPlayButton = ref(false);
const currentVideoId = ref(0);
const showEndTip = ref(false);
const hasMore = ref(true);

let touchStartY = 0;
let touchCurrentY = 0;
let isTouching = false;

const isLoading = ref(false);
const feedType = ref<'hot' | 'latest' | 'following'>('hot');
const showComments = ref(false);
const newComment = ref('');
const commentsVideoId = ref(0);
// 评论按页加载：第一页 20 条，往下滚动点“加载更多”追加
const comments = ref<Comment[]>([]);
const commentsPage = ref(1);
const commentsTotal = ref(0);
const isLoadingComments = ref(false);
const COMMENTS_PAGE_SIZE = 20;
// 下一页的键集游标（最新 / 关注流）。没有时退回按条数的偏移量翻页
let nextCursor = '';
const highlightCommentId = ref(0);
const aiReplyLoading = ref(0);

const newEventID = () => {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
};

// 画像上报失败不影响播放与互动，静默忽略即可
const reportEvents = (events: ProfileEventInput[]) => {
  if (!userStore.isLoggedIn || events.length === 0) return;
  reportProfileEvents(events).catch(() => {});
};

const reportAction = (videoId: number, action: ProfileAction, durationMS = 0) => {
  reportEvents([{ event_id: newEventID(), video_id: videoId, action, duration_ms: durationMS }]);
};

// 只有当前视频作者能看到评论的「AI 回复」入口
const isVideoOwner = computed(() => {
  if (!userStore.isLoggedIn) return false;
  const item = allItems.value.find((video) => video.video_id === commentsVideoId.value);
  return !!item && item.account_id === userStore.accountId;
});

const suggestReply = async (comment: Comment) => {
  if (aiReplyLoading.value || !isVideoOwner.value) return;
  aiReplyLoading.value = comment.id;
  try {
    const result = await suggestCommentReply(comment.id);
    // 只填入输入框，作者确认后再发送
    newComment.value = result.reply;
  } catch (err) {
    console.error('AI reply error:', err);
  } finally {
    aiReplyLoading.value = 0;
  }
};

const loadFeed = async (type: 'hot' | 'latest' | 'following', targetVideoId?: number) => {
  feedType.value = type;
  isLoading.value = true;
  hasMore.value = true;
  try {
    let response;
    switch (type) {
      case 'hot':
        response = await feedAPI.getHot(10);
        break;
      case 'latest':
        response = await feedAPI.getLatest(0, 10);
        break;
      case 'following':
        response = await feedAPI.getFollowing(0, 10);
        break;
    }
    nextCursor = response.next_cursor || '';
    allItems.value = normalizeItems(response.items);

    // 首页曝光事件用于短期兴趣聚合，一次加载最多上报 20 条
    if (type === 'hot') {
      reportEvents(
        allItems.value.slice(0, 20).map((item) => ({
          event_id: newEventID(),
          video_id: item.video_id,
          action: 'impression' as ProfileAction,
        }))
      );
    }

    showEndTip.value = false;

    if (allItems.value.length > 0) {
      // 如果有目标视频ID，找到并定位到该视频
      if (targetVideoId) {
        const targetIndex = allItems.value.findIndex((item) => item.video_id === targetVideoId);
        if (targetIndex !== -1) {
          currentIndex.value = targetIndex;
        } else {
          // 如果当前页没有找到，尝试加载更多
          await findVideoById(targetVideoId);
        }
      } else {
        currentIndex.value = 0;
      }
      currentVideoId.value = allItems.value[currentIndex.value].video_id;
      nextTick(() => playCurrentVideo());
    }
  } catch (err) {
    console.error('Failed to load feed:', err);
  } finally {
    isLoading.value = false;
  }
};

// 关注、点赞状态由接口随每条视频一起返回（is_following / is_liked），这里只补默认值
const normalizeItems = (items: FeedItem[]): FeedItem[] =>
  items.map((item) => ({
    ...item,
    is_liked: item.is_liked || false,
    is_following: item.is_following || false,
  }));

const findVideoById = async (videoId: number) => {
  try {
    let cursor: string | number = 0;
    const maxAttempts = 5;
    for (let i = 0; i < maxAttempts; i++) {
      let response;
      switch (feedType.value) {
        case 'hot':
          response = await feedAPI.getHot(10);
          break;
        case 'latest':
          response = await feedAPI.getLatest(cursor, 10);
          break;
        case 'following':
          response = await feedAPI.getFollowing(cursor, 10);
          break;
      }
      cursor =
        response.next_cursor || (typeof cursor === 'number' ? cursor + 10 : allItems.value.length);

      const newItems = normalizeItems(response.items).filter(
        (item) => !allItems.value.some((existing) => existing.video_id === item.video_id)
      );

      allItems.value = [...allItems.value, ...newItems];

      const targetIndex = allItems.value.findIndex((item) => item.video_id === videoId);
      if (targetIndex !== -1) {
        currentIndex.value = targetIndex;
        return;
      }

      if (newItems.length === 0) break;
    }
  } catch (err) {
    console.error('Failed to find video:', err);
  }
};

const loadMore = async () => {
  if (isLoading.value || !hasMore.value) return;
  isLoading.value = true;
  try {
    let response;
    // 优先用服务端给的键集游标翻页：翻页期间有新视频插入也不会重复或漏掉
    const cursor = nextCursor || allItems.value.length;
    switch (feedType.value) {
      case 'hot':
        response = await feedAPI.getHot(10);
        break;
      case 'latest':
        response = await feedAPI.getLatest(cursor, 10);
        break;
      case 'following':
        response = await feedAPI.getFollowing(cursor, 10);
        break;
    }
    nextCursor = response.next_cursor || '';

    if (response.items && response.items.length > 0) {
      const currentIds = new Set(allItems.value.map((item) => item.video_id));
      const newItems = normalizeItems(response.items).filter(
        (item) => !currentIds.has(item.video_id)
      );

      if (newItems.length > 0) {
        allItems.value = [...allItems.value, ...newItems];
      }
    }
    if (!response.has_more || response.items.length === 0) {
      hasMore.value = false;
    }
  } catch (err) {
    console.error('Failed to load more:', err);
    hasMore.value = false;
  } finally {
    isLoading.value = false;
  }
};

const handleLike = async (videoId: number) => {
  if (!userStore.isLoggedIn) {
    router.push('/login');
    return;
  }
  try {
    const items = allItems.value.filter((i) => i.video_id === videoId);
    if (items.length === 0) return;

    const firstItem = items[0];
    if (firstItem.is_liked) {
      const response = await likeAPI.unlike(videoId);
      items.forEach((item) => {
        item.like_count = response.like_count;
        item.is_liked = false;
      });
    } else {
      const response = await likeAPI.like(videoId);
      items.forEach((item) => {
        item.like_count = response.like_count;
        item.is_liked = true;
      });
      reportAction(videoId, 'like');
    }
  } catch (err) {
    console.error('Like error:', err);
  }
};

const handleFollow = async (accountId: number) => {
  if (!userStore.isLoggedIn) {
    router.push('/login');
    return;
  }
  try {
    const items = allItems.value.filter((i) => i.account_id === accountId);
    if (items.length === 0) return;

    const firstItem = items[0];
    if (firstItem.is_following) {
      await socialAPI.unfollow(accountId);
      items.forEach((item) => {
        item.is_following = false;
      });
    } else {
      await socialAPI.follow(accountId);
      items.forEach((item) => {
        item.is_following = true;
      });
    }
  } catch (err) {
    console.error('Follow error:', err);
  }
};

const openComments = async (videoId: number) => {
  commentsVideoId.value = videoId;
  showComments.value = true;
  await loadComments(videoId);
};

const closeComments = () => {
  showComments.value = false;
  newComment.value = '';
  comments.value = [];
  commentsPage.value = 1;
  commentsTotal.value = 0;
};

const hasMoreComments = computed(() => comments.value.length < commentsTotal.value);

const loadComments = async (videoId: number, limit = COMMENTS_PAGE_SIZE, page = 1) => {
  try {
    const response = await commentAPI.list(videoId, page, limit);
    comments.value = response.comments;
    commentsTotal.value = response.total;
    commentsPage.value = page;
  } catch (err) {
    console.error('Load comments error:', err);
  }
};

// 追加下一页评论；正在加载或已经到底时不重复请求
const loadMoreComments = async () => {
  if (isLoadingComments.value || !hasMoreComments.value) return;
  isLoadingComments.value = true;
  try {
    const response = await commentAPI.list(
      commentsVideoId.value,
      commentsPage.value + 1,
      COMMENTS_PAGE_SIZE
    );
    const existing = new Set(comments.value.map((comment) => comment.id));
    comments.value = [
      ...comments.value,
      ...response.comments.filter((comment) => !existing.has(comment.id)),
    ];
    commentsTotal.value = response.total;
    commentsPage.value += 1;
  } catch (err) {
    console.error('Load more comments error:', err);
  } finally {
    isLoadingComments.value = false;
  }
};

const openCommentsWithHighlight = async (videoId: number, commentId: number) => {
  highlightCommentId.value = commentId;
  commentsVideoId.value = videoId;
  showComments.value = true;
  await loadComments(videoId, 100, 1);
  await nextTick();
  const el = document.getElementById(`comment-${commentId}`);
  if (el) {
    el.scrollIntoView({ block: 'center', behavior: 'smooth' });
  }
};

const submitComment = async () => {
  if (!newComment.value.trim() || !userStore.isLoggedIn) return;
  try {
    await commentAPI.create(commentsVideoId.value, newComment.value);
    newComment.value = '';
    await loadComments(commentsVideoId.value);
    reportAction(commentsVideoId.value, 'comment');
    const item = allItems.value.find((i) => i.video_id === commentsVideoId.value);
    if (item) {
      item.comment_count++;
    }
  } catch (err) {
    console.error('Comment error:', err);
  }
};

const handleVideoPlay = async (videoId: number) => {
  try {
    const result = await videoAPI.reportView(videoId);
    // 服务端按观众去重：同一观众短时间内反复观看只计一次，counted 为 false 时本地也不加
    if (result?.counted) {
      const item = allItems.value.find((i) => i.video_id === videoId);
      if (item) {
        item.view_count++;
      }
    }
    reportAction(videoId, 'play');
  } catch (err) {
    console.error('Report view error:', err);
  }
};

const pauseAllVideos = () => {
  const videos = document.querySelectorAll('.video-player');
  videos.forEach((video) => {
    const v = video as HTMLVideoElement;
    v.pause();
  });
};

const playCurrentVideo = () => {
  if (currentVideoId.value > 0) {
    pauseAllVideos();

    const videos = document.querySelectorAll('.video-player');
    videos.forEach((video) => {
      const v = video as HTMLVideoElement;
      const dataId = v.getAttribute('data-video-id');
      if (dataId === String(currentVideoId.value)) {
        v.currentTime = 0;
        v.play().catch(() => {});
        showPlayButton.value = false;
        isPlaying.value = true;
        handleVideoPlay(currentVideoId.value);
      }
    });
  }
};

const toggleCurrentVideo = () => {
  if (currentVideoId.value > 0) {
    const videos = document.querySelectorAll('.video-player');
    for (const video of videos) {
      const v = video as HTMLVideoElement;
      const dataId = v.getAttribute('data-video-id');

      if (dataId === String(currentVideoId.value)) {
        if (v.paused) {
          v.play().catch(() => {});
          showPlayButton.value = false;
          isPlaying.value = true;
        } else {
          v.pause();
          showPlayButton.value = true;
          isPlaying.value = false;
        }
        break;
      }
    }
  }
};

const handleVideoClick = () => {
  toggleCurrentVideo();
};

const isNextVideo = (index: number) => index === currentIndex.value + 1;

const goToNext = () => {
  if (currentIndex.value < allItems.value.length - 1) {
    currentIndex.value++;
    currentVideoId.value = allItems.value[currentIndex.value].video_id;
    showEndTip.value = false;
    nextTick(() => playCurrentVideo());

    if (currentIndex.value >= allItems.value.length - 1 && hasMore.value) {
      tryLoadMore();
    }
  } else if (!hasMore.value) {
    showEndTip.value = true;
    setTimeout(() => {
      showEndTip.value = false;
    }, 2000);
  }
};

const tryLoadMore = () => {
  if (!isLoading.value && currentIndex.value >= allItems.value.length - 1 && hasMore.value) {
    loadMore();
  }
};

const goToPrev = () => {
  if (currentIndex.value > 0) {
    currentIndex.value--;
    currentVideoId.value = allItems.value[currentIndex.value].video_id;
    showEndTip.value = false;
    nextTick(() => playCurrentVideo());
  }
};

const handleWheel = (e: WheelEvent) => {
  e.preventDefault();

  if (allItems.value.length === 0) return;

  if (e.deltaY > 0) {
    goToNext();
  } else if (e.deltaY < 0) {
    goToPrev();
  }
};

const handleTouchStart = (e: TouchEvent) => {
  touchStartY = e.touches[0].clientY;
  touchCurrentY = touchStartY;
  isTouching = true;
};

const handleTouchMove = (e: TouchEvent) => {
  if (!isTouching) return;
  touchCurrentY = e.touches[0].clientY;
};

const handleTouchEnd = () => {
  if (!isTouching) return;
  isTouching = false;

  if (allItems.value.length === 0) return;

  const diff = touchCurrentY - touchStartY;
  const threshold = windowHeight.value * 0.2;

  if (diff < -threshold) {
    if (currentIndex.value < allItems.value.length - 1) {
      goToNext();
    } else {
      showEndTip.value = true;
      setTimeout(() => {
        showEndTip.value = false;
      }, 2000);
    }
  } else if (diff > threshold) {
    goToPrev();
  }
};

const formatNumber = (num: number) => {
  if (num >= 10000) {
    return (num / 10000).toFixed(1) + 'w';
  }
  return num.toString();
};

const formatTime = (timeStr: string) => {
  if (!timeStr) return '刚刚';
  const date = new Date(timeStr);
  const now = new Date();
  const diff = now.getTime() - date.getTime();
  const minutes = Math.floor(diff / 60000);
  const hours = Math.floor(diff / 3600000);
  const days = Math.floor(diff / 86400000);
  if (minutes < 1) return '刚刚';
  if (minutes < 60) return minutes + '分钟前';
  if (hours < 24) return hours + '小时前';
  if (days < 7) return days + '天前';
  return date.toLocaleDateString('zh-CN');
};

const handleResize = () => {
  windowHeight.value = window.innerHeight;
};

const isCurrentVideo = (index: number) => {
  return index === currentIndex.value;
};

const WINDOW_RADIUS = 1;
const renderedItems = computed(() => {
  const total = allItems.value.length;
  if (total === 0) return [];

  const start = Math.max(0, currentIndex.value - WINDOW_RADIUS);
  const end = Math.min(total - 1, currentIndex.value + WINDOW_RADIUS);

  const result: Array<{ item: FeedItem; index: number }> = [];
  for (let i = start; i <= end; i++) {
    result.push({ item: allItems.value[i], index: i });
  }
  return result;
});

const handleVideoIdParam = () => {
  const videoId = route.query.video_id;
  const commentId = route.query.comment_id;
  if (videoId) {
    const videoIdNum = parseInt(videoId as string);
    if (!isNaN(videoIdNum) && videoIdNum > 0) {
      const commentIdNum = commentId ? parseInt(commentId as string) : 0;
      loadFeed('hot', videoIdNum).then(() => {
        if (!isNaN(commentIdNum) && commentIdNum > 0) {
          openCommentsWithHighlight(videoIdNum, commentIdNum);
        }
      });
      // 清除URL参数，避免重复处理
      router.replace({ query: {} });
      return true;
    }
  }
  return false;
};

onMounted(() => {
  // 检查URL参数中的video_id
  const handled = handleVideoIdParam();
  if (!handled) {
    loadFeed('hot');
  }

  window.addEventListener('resize', handleResize);

  const handleKeydown = (e: KeyboardEvent) => {
    // 焦点在输入框里时，空格和方向键是用来打字和移动光标的，不能当成快捷键
    if (isTypingTarget(e.target)) return;
    if (allItems.value.length === 0) return;

    if (e.key === 'ArrowDown') {
      goToNext();
    } else if (e.key === 'ArrowUp') {
      goToPrev();
    } else if (e.key === ' ') {
      e.preventDefault();
      toggleCurrentVideo();
    }
  };

  window.addEventListener('keydown', handleKeydown);

  onUnmounted(() => {
    window.removeEventListener('resize', handleResize);
    window.removeEventListener('keydown', handleKeydown);
  });
});
</script>

<template>
  <div
    class="feed-page"
    @touchstart="handleTouchStart"
    @touchmove="handleTouchMove"
    @touchend="handleTouchEnd"
  >
    <header class="feed-header">
      <div class="header-left">
        <button class="nav-btn" :class="{ active: feedType === 'hot' }" @click="loadFeed('hot')">
          <Flame :size="20" />
          <span>热门</span>
        </button>
        <button
          class="nav-btn"
          :class="{ active: feedType === 'latest' }"
          @click="loadFeed('latest')"
        >
          <Hash :size="20" />
          <span>最新</span>
        </button>
        <button
          v-if="userStore.isLoggedIn"
          class="nav-btn"
          :class="{ active: feedType === 'following' }"
          @click="loadFeed('following')"
        >
          <Users :size="20" />
          <span>关注</span>
        </button>
      </div>
      <div class="header-center">
        <h1 class="logo">🎵 抖音</h1>
      </div>
      <div class="header-right">
        <button class="icon-btn" title="AI 找视频" @click="router.push('/chat')">
          <Sparkles :size="24" />
        </button>
        <button class="icon-btn" @click="router.push('/search')">
          <Search :size="24" />
        </button>
      </div>
    </header>

    <div v-if="isLoading && allItems.length === 0" class="loading-state">
      <div class="spinner"></div>
      <p>加载中...</p>
    </div>

    <div v-else-if="allItems.length === 0 && !isLoading" class="empty-state">
      <p>暂无视频</p>
    </div>

    <div v-else class="feed-container" @wheel.prevent="handleWheel">
      <div class="video-stack">
        <div
          v-for="entry in renderedItems"
          :key="entry.item.video_id"
          class="video-card"
          :class="{
            active: isCurrentVideo(entry.index),
            above: entry.index < currentIndex,
            below: entry.index > currentIndex,
          }"
        >
          <div class="video-wrapper" @click="handleVideoClick">
            <!-- 只加载当前和下一条视频，其余只显示封面图 -->
            <video
              v-if="isCurrentVideo(entry.index)"
              :src="entry.item.video_url"
              class="video-player current-video"
              :data-video-id="entry.item.video_id"
              loop
              muted
              playsinline
              preload="auto"
              :poster="entry.item.cover_url"
            ></video>
            <video
              v-else-if="isNextVideo(entry.index)"
              :src="entry.item.video_url"
              class="video-player preload-video"
              :data-video-id="entry.item.video_id"
              muted
              playsinline
              preload="auto"
            ></video>
            <div
              v-else
              class="video-poster"
              :style="{ backgroundImage: `url(${entry.item.cover_url})` }"
            ></div>

            <div v-if="showPlayButton && isCurrentVideo(entry.index)" class="play-button-overlay">
              <button class="play-pause-btn" @click.stop="toggleCurrentVideo">
                <Play v-if="!isPlaying" :size="48" />
                <Pause v-else :size="48" />
              </button>
            </div>
          </div>

          <div class="video-sidebar">
            <button
              class="sidebar-btn avatar-btn"
              @click.stop="router.push(`/profile/${entry.item.account_id}`)"
            >
              <img
                v-if="entry.item.avatar_url"
                :src="entry.item.avatar_url"
                class="avatar"
                :alt="entry.item.username"
                loading="lazy"
              />
              <div v-else class="avatar-placeholder">{{ entry.item.username.charAt(0) }}</div>
            </button>
            <p class="username">{{ entry.item.username }}</p>
            <button
              class="sidebar-btn follow-btn"
              :class="{ following: entry.item.is_following }"
              @click.stop="handleFollow(entry.item.account_id)"
            >
              {{ entry.item.is_following ? '已关注' : '+ 关注' }}
            </button>

            <div class="actions">
              <button class="sidebar-btn action-btn" @click.stop="handleLike(entry.item.video_id)">
                <Heart :size="28" :class="{ liked: entry.item.is_liked }" />
                <span>{{ formatNumber(entry.item.like_count) }}</span>
              </button>

              <button
                class="sidebar-btn action-btn"
                @click.stop="openComments(entry.item.video_id)"
              >
                <MessageCircle :size="28" />
                <span>{{ formatNumber(entry.item.comment_count) }}</span>
              </button>
            </div>
          </div>

          <div class="video-footer">
            <div class="video-info">
              <h3 class="video-title">{{ entry.item.title }}</h3>
              <p class="video-description">{{ entry.item.description }}</p>
              <div class="video-tags">
                <span
                  v-for="tag in entry.item.tags.split(',').filter((t) => t.trim())"
                  :key="tag"
                  class="video-tag"
                  >#{{ tag }}</span
                >
              </div>
            </div>
            <div class="view-count">
              <span>{{ formatNumber(entry.item.view_count) }} 播放</span>
            </div>
          </div>
        </div>
      </div>

      <div v-if="isLoading && hasMore && currentIndex >= allItems.length - 1" class="loading-more">
        <div class="loading-spinner-small"></div>
        <span>加载更多...</span>
      </div>

      <div v-if="showEndTip" class="end-message">
        <span>没有更多视频了</span>
      </div>

      <div
        v-if="!isLoading && !showEndTip && currentIndex >= allItems.length - 1 && !hasMore"
        class="end-tip"
      >
        <span>已经到底啦~</span>
      </div>
    </div>

    <nav class="bottom-nav">
      <button class="nav-item active" @click="router.push('/')">
        <Home :size="24" />
        <span>首页</span>
      </button>
      <button class="nav-item" @click="router.push('/search')">
        <Search :size="24" />
        <span>搜索</span>
      </button>
      <button class="nav-item" @click="router.push('/mall')">
        <Store :size="24" />
        <span>商城</span>
      </button>
      <button class="nav-item" @click="router.push('/game')">
        <Gamepad2 :size="24" />
        <span>游戏</span>
      </button>
      <button class="nav-item upload-btn" @click="router.push('/upload')">
        <PlusCircle :size="24" />
      </button>
      <button class="nav-item" @click="router.push('/message')">
        <MsgIcon :size="24" />
        <span>消息</span>
      </button>
      <button
        class="nav-item"
        @click="
          userStore.isLoggedIn
            ? router.push(`/profile/${userStore.accountId}`)
            : router.push('/login')
        "
      >
        <User :size="24" />
        <span>我</span>
      </button>
      <button
        v-if="userStore.isAdmin"
        class="nav-item admin-btn"
        @click="router.push('/admin/moderation')"
      >
        <ShieldCheck :size="24" />
        <span>审核</span>
      </button>
    </nav>

    <div v-if="showComments" class="comments-modal" @click.self="closeComments">
      <div class="comments-container">
        <div class="comments-header">
          <h3>评论</h3>
          <button class="close-btn" @click="closeComments">✕</button>
        </div>
        <div class="comments-list">
          <div
            v-for="comment in comments"
            :id="`comment-${comment.id}`"
            :key="comment.id"
            class="comment-item"
            :class="{ 'highlight-comment': comment.id === highlightCommentId }"
          >
            <div class="comment-avatar">{{ comment.username?.charAt(0) || '?' }}</div>
            <div class="comment-content">
              <div class="comment-header">
                <span class="comment-username">{{ comment.username }}</span>
                <span class="comment-time">{{ formatTime(comment.created_at) }}</span>
                <button
                  v-if="isVideoOwner && comment.account_id !== userStore.accountId"
                  class="ai-reply-btn"
                  :disabled="aiReplyLoading === comment.id"
                  @click="suggestReply(comment)"
                >
                  <Sparkles :size="12" />
                  {{ aiReplyLoading === comment.id ? '生成中…' : 'AI 回复' }}
                </button>
              </div>
              <p>{{ comment.content }}</p>
            </div>
          </div>
          <div v-if="comments.length === 0" class="no-comments">
            <p>暂无评论，快来抢沙发吧~</p>
          </div>
          <button
            v-else-if="hasMoreComments"
            class="load-more-comments"
            :disabled="isLoadingComments"
            @click="loadMoreComments"
          >
            {{
              isLoadingComments ? '加载中…' : `加载更多评论（${comments.length}/${commentsTotal}）`
            }}
          </button>
        </div>
        <div class="comments-input">
          <input
            v-model="newComment"
            type="text"
            placeholder="说点什么..."
            class="comment-input"
            @keyup.enter="submitComment"
          />
          <button class="send-btn" @click="submitComment">
            <Send :size="20" />
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.feed-page {
  min-height: 100vh;
  background: #000;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.feed-header {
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

.header-left {
  display: flex;
  gap: 16px;
}

.nav-btn {
  display: flex;
  align-items: center;
  gap: 8px;
  background: none;
  border: none;
  color: #fff;
  font-size: 14px;
  cursor: pointer;
  padding: 8px 12px;
  border-radius: 20px;
  transition: background 0.3s;
}

.nav-btn:hover,
.nav-btn.active {
  background: rgba(255, 255, 255, 0.1);
}

.header-center .logo {
  font-size: 24px;
  font-weight: bold;
  margin: 0;
}

.icon-btn {
  background: none;
  border: none;
  color: #fff;
  cursor: pointer;
  padding: 8px;
  border-radius: 50%;
  transition: all 0.2s ease;
}

.icon-btn:hover {
  background: rgba(255, 255, 255, 0.1);
  transform: scale(1.1);
}

.feed-container {
  position: fixed;
  top: 56px;
  left: 0;
  right: 0;
  bottom: 60px;
  overflow: hidden;
}

.video-stack {
  width: 100%;
  height: 100%;
  position: relative;
}

.video-card {
  position: absolute;
  top: 0;
  left: 0;
  width: 100%;
  height: 100%;
  opacity: 0;
  visibility: hidden;
  transform: translateY(100%);
  transition: all 0.3s ease-out;
}

.video-card.active {
  opacity: 1;
  visibility: visible;
  transform: translateY(0);
}

.video-card.above {
  transform: translateY(-100%);
}

.video-card.below {
  transform: translateY(100%);
}

.video-wrapper {
  width: 100%;
  height: 100%;
  position: relative;
  cursor: pointer;
}

.video-player {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.video-poster {
  width: 100%;
  height: 100%;
  background-size: cover;
  background-position: center;
  background-color: #1a1a1a;
}

.play-button-overlay {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(0, 0, 0, 0.3);
  z-index: 10;
}

.play-pause-btn {
  width: 80px;
  height: 80px;
  border-radius: 50%;
  background: rgba(255, 255, 255, 0.2);
  border: 2px solid rgba(255, 255, 255, 0.5);
  color: #fff;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: all 0.3s;
}

.play-pause-btn:hover {
  background: rgba(255, 255, 255, 0.3);
  transform: scale(1.1);
}

.video-sidebar {
  position: absolute;
  right: 16px;
  bottom: 120px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 16px;
}

.sidebar-btn {
  background: none;
  border: none;
  color: #fff;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  transition: all 0.2s ease;
}

.sidebar-btn:hover {
  transform: scale(1.1);
  filter: brightness(1.2);
}

.avatar-btn {
  width: 50px;
  height: 50px;
  border-radius: 50%;
  overflow: hidden;
  border: 2px solid #ff2d55;
}

.avatar {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.avatar-placeholder {
  width: 100%;
  height: 100%;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 20px;
  font-weight: bold;
}

.username {
  font-size: 12px;
  margin: 0;
}

.follow-btn {
  background: #ff2d55;
  padding: 6px 12px;
  border-radius: 20px;
  font-size: 12px;
  font-weight: 600;
  transition: all 0.2s ease;
}

.follow-btn:hover {
  transform: scale(1.05);
  opacity: 0.9;
}

.follow-btn.following {
  background: rgba(255, 255, 255, 0.2);
}

.follow-btn.following:hover {
  background: rgba(255, 255, 255, 0.3);
}

.actions {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.action-btn {
  gap: 8px;
}

.action-btn span {
  font-size: 12px;
}

.action-btn .liked {
  color: #ff2d55;
}

.video-footer {
  position: absolute;
  bottom: 16px;
  left: 16px;
  right: 80px;
  color: #fff;
}

.video-footer .video-info {
  margin-bottom: 12px;
}

.video-title {
  font-size: 16px;
  font-weight: 600;
  margin: 0 0 6px 0;
  line-height: 1.4;
}

.video-description {
  font-size: 14px;
  font-weight: 400;
  color: rgba(255, 255, 255, 0.85);
  margin: 0 0 8px 0;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  line-height: 1.5;
}

.video-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.video-tag {
  font-size: 13px;
  color: #00d4ff;
  font-weight: 400;
}

.view-count {
  font-size: 12px;
  color: rgba(255, 255, 255, 0.7);
  font-weight: 500;
}

.loading-more {
  position: absolute;
  bottom: 20px;
  left: 50%;
  transform: translateX(-50%);
  display: flex;
  align-items: center;
  gap: 8px;
  color: rgba(255, 255, 255, 0.7);
  font-size: 14px;
}

.loading-spinner-small {
  width: 20px;
  height: 20px;
  border: 2px solid rgba(255, 255, 255, 0.3);
  border-top-color: #fff;
  border-radius: 50%;
  animation: spin 1s linear infinite;
}

.end-tip {
  position: absolute;
  bottom: 20px;
  left: 50%;
  transform: translateX(-50%);
  color: rgba(255, 255, 255, 0.5);
  font-size: 14px;
}

.end-message {
  position: fixed;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  background: rgba(0, 0, 0, 0.85);
  padding: 20px 40px;
  border-radius: 16px;
  color: #fff;
  font-size: 20px;
  font-weight: bold;
  z-index: 1000;
  animation: fadeIn 0.3s ease;
}

@keyframes fadeIn {
  from {
    opacity: 0;
    transform: translate(-50%, -50%) scale(0.9);
  }
  to {
    opacity: 1;
    transform: translate(-50%, -50%) scale(1);
  }
}

.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 100vh;
  color: rgba(255, 255, 255, 0.5);
}

.bottom-nav {
  position: fixed;
  bottom: 0;
  left: 0;
  right: 0;
  height: 60px;
  background: rgba(0, 0, 0, 0.95);
  display: flex;
  align-items: center;
  justify-content: space-around;
  padding: 0 16px;
  z-index: 100;
}

.nav-item {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  background: none;
  border: none;
  color: #999;
  cursor: pointer;
  font-size: 10px;
  padding: 6px 12px;
  border-radius: 20px;
  transition: all 0.2s ease;
}

.nav-item:hover {
  background: rgba(255, 255, 255, 0.08);
  color: #fff;
  transform: scale(1.05);
}

.nav-item.active {
  color: #ff2d55;
}

.nav-item.active:hover {
  color: #ff2d55;
}

.upload-btn {
  width: 44px;
  height: 44px;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-top: -20px;
  box-shadow: 0 4px 12px rgba(255, 45, 85, 0.4);
}

.loading-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 100vh;
}

.spinner {
  width: 48px;
  height: 48px;
  border: 4px solid rgba(255, 255, 255, 0.1);
  border-top-color: #ff2d55;
  border-radius: 50%;
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.comments-modal {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  background: rgba(0, 0, 0, 0.8);
  display: flex;
  align-items: flex-end;
  z-index: 200;
}

.comments-container {
  width: 100%;
  max-height: 70vh;
  background: #1a1a1a;
  border-radius: 24px 24px 0 0;
  display: flex;
  flex-direction: column;
}

.comments-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 16px 20px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.1);
}

.comments-header h3 {
  margin: 0;
}

.close-btn {
  background: none;
  border: none;
  color: #999;
  font-size: 20px;
  cursor: pointer;
}

.comments-list {
  flex: 1;
  overflow-y: auto;
  padding: 16px;
}

.comment-item {
  display: flex;
  gap: 12px;
  margin-bottom: 16px;
  transition: background 0.3s ease;
}

.comment-item.highlight-comment {
  background: rgba(255, 45, 85, 0.12);
  border-radius: 12px;
  padding: 8px;
  margin: 0 -8px 16px -8px;
}

.comment-avatar {
  width: 40px;
  height: 40px;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 14px;
}

.comment-content {
  flex: 1;
}

.comment-header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}

.comment-username {
  font-weight: bold;
  font-size: 14px;
}

.comment-time {
  font-size: 12px;
  color: #666;
}

.ai-reply-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: auto;
  padding: 3px 8px;
  border: 1px solid rgba(255, 45, 85, 0.35);
  border-radius: 999px;
  background: rgba(255, 45, 85, 0.12);
  color: #ff7a95;
  font-size: 11px;
  cursor: pointer;
}

.ai-reply-btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.comments-input {
  display: flex;
  gap: 12px;
  padding: 16px 20px;
  border-top: 1px solid rgba(255, 255, 255, 0.1);
}

.comment-input {
  flex: 1;
  height: 40px;
  background: rgba(255, 255, 255, 0.1);
  border: none;
  border-radius: 20px;
  padding: 0 16px;
  color: #fff;
  font-size: 14px;
}

.send-btn {
  width: 40px;
  height: 40px;
  background: #ff2d55;
  border: none;
  border-radius: 50%;
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

@media (min-width: 768px) {
  .feed-container {
    width: 480px;
    left: 50%;
    transform: translateX(-50%);
  }
}
.preload-video {
  position: absolute;
  width: 1px;
  height: 1px;
  opacity: 0;
  pointer-events: none;
}
.load-more-comments {
  display: block;
  width: 100%;
  padding: 10px;
  margin: 4px 0 8px;
  border: none;
  background: transparent;
  color: #fe2c55;
  font-size: 13px;
  cursor: pointer;
}
.load-more-comments:disabled {
  opacity: 0.5;
  cursor: default;
}
</style>
