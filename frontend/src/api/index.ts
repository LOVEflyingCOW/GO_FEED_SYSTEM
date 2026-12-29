import axios from 'axios';
import type { AxiosError, InternalAxiosRequestConfig } from 'axios';
import type {
  LoginResponse,
  FeedResponse,
  FollowListResponse,
  Comment,
  LikeResponse,
  Profile,
  Message,
  Video,
  VideoMessage,
  Product,
  ProductListResponse,
  Order,
  Game,
  GameListResponse,
  UploadGameResult,
  LeaderboardEntry,
  SubmitScoreResponse,
  Report,
  ReportListResponse,
  ModerationRecordListResponse,
  ModerationStats,
} from '@/types';

const api = axios.create({
  baseURL: '/api/v1',
  timeout: 10000,
});

// 登录状态在本地存储里的键
const SESSION_KEYS = ['token', 'refresh_token', 'account_id', 'username', 'role'];

// 这些接口本身就是用来获取登录态的，收到 401 时不能再去刷新 token
const AUTH_FREE_PATHS = ['/account/login', '/account/register', '/account/refresh'];

// 带标记的请求配置：_retried 表示这次请求已经是刷新 token 之后重试过的
type RetriableConfig = InternalAxiosRequestConfig & { _retried?: boolean };

// 同一时刻只发起一次刷新；期间的多个 401 都等这一次刷新完成
let refreshInFlight: Promise<string | null> | null = null;

function isAuthFree(url?: string) {
  return !!url && AUTH_FREE_PATHS.some((path) => url.includes(path));
}

// 清空本地登录状态
export function clearSession() {
  SESSION_KEYS.forEach((key) => localStorage.removeItem(key));
}

// 用 refresh token 换一对新 token 并写回本地存储。
// 没有 refresh token、或者刷新失败（refresh token 过期、已被撤销）时返回 null。
export async function refreshAccessToken(): Promise<string | null> {
  const current = localStorage.getItem('refresh_token');
  if (!current) return null;

  if (!refreshInFlight) {
    // 用 axios 直接请求，不经过 api 实例的拦截器，避免 401 时递归刷新
    refreshInFlight = axios
      .post<LoginResponse>(
        '/api/v1/account/refresh',
        { refresh_token: current },
        { timeout: 10000 }
      )
      .then(({ data }) => {
        localStorage.setItem('token', data.token);
        localStorage.setItem('refresh_token', data.refresh_token);
        return data.token as string | null;
      })
      .catch((): string | null => null)
      .finally(() => {
        refreshInFlight = null;
      });
  }
  return refreshInFlight;
}

api.interceptors.request.use((config) => {
  const token = localStorage.getItem('token');
  if (token) {
    config.headers.Authorization = `Bearer ${token}`;
  }
  return config;
});

api.interceptors.response.use(
  (response) => response.data,
  async (error: AxiosError) => {
    const config = error.config as RetriableConfig | undefined;
    const status = error.response?.status;

    // 访问 token 只有 15 分钟有效。过期后先用 refresh token 换一对新的，再重试一次原请求；
    // 刷新也失败（refresh token 过期或已被撤销）才退出登录。
    if (status === 401 && config && !config._retried && !isAuthFree(config.url)) {
      config._retried = true;
      const token = await refreshAccessToken();
      if (token) {
        config.headers.Authorization = `Bearer ${token}`;
        return api.request(config);
      }
    }

    if (status === 401) {
      clearSession();
      // 登录页自己展示登录接口的报错，不需要再跳转
      if (!isAuthFree(config?.url) && window.location.pathname !== '/login') {
        window.location.href = '/login';
      }
    }
    return Promise.reject(error);
  }
);

export const accountAPI = {
  register(username: string, password: string) {
    return api.post('/account/register', { username, password });
  },
  login(username: string, password: string): Promise<LoginResponse> {
    return api.post('/account/login', { username, password });
  },
  refresh(refreshToken: string) {
    return api.post('/account/refresh', { refresh_token: refreshToken });
  },
  logout() {
    return api.post('/account/logout');
  },
  getAccount(id: number): Promise<{ id: number; username: string; avatar_url?: string }> {
    return api.get(`/account/${id}`);
  },
  searchUsers(
    keyword: string,
    limit?: number
  ): Promise<{ id: number; username: string; avatar_url?: string }[]> {
    return api.get('/account/search', { params: { keyword, limit } });
  },

  rename(newUsername: string) {
    return api.put('/account/rename', { new_username: newUsername });
  },
  updateProfile(username?: string, bio?: string) {
    return api.put('/account/profile', { username, bio });
  },
  uploadAvatar(formData: FormData) {
    return api.post('/account/avatar', formData);
  },
  // 修改成功后服务端会撤销当前会话：所有 token 失效，需要重新登录
  changePassword(oldPassword: string, newPassword: string) {
    return api.put('/account/password', { old_password: oldPassword, new_password: newPassword });
  },
};

// cursor 是上一页返回的 next_cursor（键集游标）；没有时回传 next（旧的偏移量）
export const feedAPI = {
  getLatest(cursor?: string | number, limit?: number): Promise<FeedResponse> {
    return api.get('/feed', { params: { cursor, limit, type: 'latest' } });
  },
  getHot(limit?: number): Promise<FeedResponse> {
    return api.get('/feed/hot', { params: { limit } });
  },
  getFollowing(cursor?: string | number, limit?: number): Promise<FeedResponse> {
    return api.get('/feed/following', { params: { cursor, limit } });
  },
  getTag(tag: string, cursor?: number, limit?: number): Promise<FeedResponse> {
    return api.get(`/feed/tag/${tag}`, { params: { cursor, limit } });
  },
  search(keyword: string, limit?: number): Promise<FeedResponse> {
    return api.get('/feed/search', { params: { keyword, limit } });
  },
};

export const videoAPI = {
  getVideo(videoId: number) {
    return api.get(`/video/${videoId}`);
  },
  getUserVideos(
    accountId: number,
    page?: number,
    limit?: number
  ): Promise<{ videos: Video[]; total: number }> {
    return api.get(`/video/user/${accountId}`, { params: { page, limit } });
  },
  upload(formData: FormData) {
    return api.post('/video/upload', formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
    });
  },
  delete(videoId: number) {
    return api.delete(`/video/${videoId}`);
  },
  // counted 为 false 表示这次播放没有计入（同一观众短时间内重复观看只算一次）
  reportView(videoId: number): Promise<{ message: string; counted: boolean }> {
    return api.post(`/video/${videoId}/view`);
  },
};

export const likeAPI = {
  like(videoId: number): Promise<LikeResponse> {
    return api.post(`/like/${videoId}`);
  },
  unlike(videoId: number): Promise<LikeResponse> {
    return api.delete(`/like/${videoId}`);
  },
  getStatus(videoId: number): Promise<LikeResponse> {
    return api.get(`/like/${videoId}`);
  },
  getLikedVideos(cursor?: number, limit?: number): Promise<{ videos: Video[]; total: number }> {
    return api.get('/like/list', { params: { cursor, limit } });
  },
};

export const commentAPI = {
  create(videoId: number, content: string, replyTo?: number) {
    return api.post(`/comment/${videoId}`, { content, reply_to: replyTo });
  },
  list(
    videoId: number,
    page?: number,
    limit?: number
  ): Promise<{ comments: Comment[]; total: number }> {
    return api.get(`/comment/${videoId}/list`, { params: { page, limit } });
  },
  delete(commentId: number) {
    return api.delete(`/comment/${commentId}`);
  },
};

export const socialAPI = {
  follow(targetId: number) {
    return api.post(`/social/follow/${targetId}`);
  },
  unfollow(targetId: number) {
    return api.delete(`/social/unfollow/${targetId}`);
  },
  getProfile(accountId: number): Promise<Profile> {
    return api.get(`/social/profile/${accountId}`);
  },
  getFollowers(targetId: number, page?: number, limit?: number): Promise<FollowListResponse> {
    return api.get(`/social/followers/${targetId}`, { params: { page, limit } });
  },
  getFollowing(accountId: number, page?: number, limit?: number): Promise<FollowListResponse> {
    return api.get(`/social/following/${accountId}`, { params: { page, limit } });
  },
  searchFriends(
    keyword: string,
    limit?: number
  ): Promise<{ id: number; username: string; avatar_url?: string }[]> {
    return api.get('/social/friends/search', { params: { keyword, limit } });
  },
};

export const messageAPI = {
  send(receiverId: number, content: string) {
    return api.post('/message/send', { receiver_id: receiverId, content });
  },
  getConversations(): Promise<
    {
      user_id: number;
      username: string;
      avatar_url?: string;
      last_message: string;
      unread_count: number;
      updated_at: string;
    }[]
  > {
    return api.get('/message/conversations');
  },
  getMessages(
    otherId: number,
    page?: number,
    limit?: number
  ): Promise<{ messages: Message[]; total: number }> {
    return api.get(`/message/${otherId}`, { params: { page, limit } });
  },
  getVideoMessages(
    page?: number,
    limit?: number
  ): Promise<{ messages: VideoMessage[]; total: number; unread_count: number }> {
    return api.get('/message/video', { params: { page, limit } });
  },
  markVideoMessageAsRead(messageId: number): Promise<{ ok: boolean }> {
    return api.put(`/message/video/${messageId}/read`);
  },
};

export const searchAPI = {
  recordSearch(keyword: string) {
    return api.post('/search/record', { keyword });
  },
  getSearchHistory(): Promise<{ history: string[] }> {
    return api.get('/search/history');
  },
  clearSearchHistory() {
    return api.delete('/search/history');
  },
  getHotSearches(): Promise<{ hot_searches: { keyword: string; count: number }[] }> {
    return api.get('/search/hot');
  },
  suggest(keyword: string): Promise<{ suggestions: string[] }> {
    return api.get('/search/suggest', { params: { keyword } });
  },
};

export const gameAPI = {
  listGames(page?: number, limit?: number, keyword?: string): Promise<GameListResponse> {
    return api.get('/game/list', { params: { page, limit, keyword } });
  },
  getGame(gameId: number): Promise<Game> {
    return api.get(`/game/${gameId}`);
  },
  uploadGame(formData: FormData): Promise<UploadGameResult> {
    return api.post('/game/upload', formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
    });
  },
  listMyGames(page?: number, limit?: number): Promise<GameListResponse> {
    return api.get('/game/my/list', { params: { page, limit } });
  },
  reportPlay(gameId: number): Promise<{ message: string }> {
    return api.post(`/game/${gameId}/play`);
  },
  submitScore(gameId: number, score: number): Promise<SubmitScoreResponse> {
    return api.post(`/game/${gameId}/score`, { score });
  },
  getLeaderboard(gameId: number, limit?: number): Promise<{ leaderboard: LeaderboardEntry[] }> {
    return api.get(`/game/${gameId}/leaderboard`, { params: { limit } });
  },
  deleteGame(gameId: number): Promise<{ message: string }> {
    return api.delete(`/game/${gameId}`);
  },
};

export const mallAPI = {
  listProducts(page?: number, limit?: number, keyword?: string): Promise<ProductListResponse> {
    return api.get('/mall/products', { params: { page, limit, keyword } });
  },
  getProduct(productId: number): Promise<Product> {
    return api.get(`/mall/products/${productId}`);
  },
  createProduct(data: {
    title: string;
    description?: string;
    price: number;
    stock: number;
  }): Promise<Product> {
    return api.post('/mall/products', data);
  },
  updateProduct(
    productId: number,
    data: { title?: string; description?: string; price?: number; stock?: number; status?: string }
  ): Promise<Product> {
    return api.put(`/mall/products/${productId}`, data);
  },
  listMyProducts(page?: number, limit?: number): Promise<ProductListResponse> {
    return api.get('/mall/my/products', { params: { page, limit } });
  },
  createOrder(data: {
    product_id: number;
    quantity: number;
    idempotency_key: string;
  }): Promise<Order> {
    return api.post('/mall/orders', data);
  },
  payOrder(orderId: number): Promise<Order> {
    return api.post(`/mall/orders/${orderId}/pay`);
  },
  cancelOrder(orderId: number): Promise<Order> {
    return api.post(`/mall/orders/${orderId}/cancel`);
  },
  getOrder(orderId: number): Promise<Order> {
    return api.get(`/mall/orders/${orderId}`);
  },
  listMyOrders(page?: number, limit?: number): Promise<{ orders: Order[]; total: number }> {
    return api.get('/mall/my/orders', { params: { page, limit } });
  },
  listSalesOrders(page?: number, limit?: number): Promise<{ orders: Order[]; total: number }> {
    return api.get('/mall/sales/orders', { params: { page, limit } });
  },
};

export const moderationAPI = {
  submitReport(targetType: string, targetId: number, reason: string): Promise<Report> {
    return api.post('/moderation/reports', {
      target_type: targetType,
      target_id: targetId,
      reason,
    });
  },
  listReports(status?: string, page?: number, limit?: number): Promise<ReportListResponse> {
    return api.get('/moderation/admin/reports', { params: { status, page, limit } });
  },
  reviewReport(reportId: number, action: string, result?: string): Promise<Report> {
    return api.put(`/moderation/admin/reports/${reportId}/review`, { action, result });
  },
  listRecords(page?: number, limit?: number): Promise<ModerationRecordListResponse> {
    return api.get('/moderation/admin/records', { params: { page, limit } });
  },
  stats(): Promise<ModerationStats> {
    return api.get('/moderation/admin/stats');
  },
};
