import axios from 'axios'
import type { LoginResponse, FeedResponse, Comment, LikeResponse, Profile, Message, Video, VideoMessage, Product, ProductListResponse, Order, Game, GameListResponse, UploadGameResult, LeaderboardEntry, SubmitScoreResponse, Report, ReportListResponse, ModerationRecordListResponse, ModerationStats } from '@/types'

const api = axios.create({
  baseURL: '/api/v1',
  timeout: 10000
})

api.interceptors.request.use((config) => {
  const token = localStorage.getItem('token')
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

api.interceptors.response.use(
  (response) => response.data,
  (error) => {
    if (error.response?.status === 401) {
      localStorage.removeItem('token')
      localStorage.removeItem('account_id')
      window.location.href = '/login'
    }
    return Promise.reject(error)
  }
)

export const accountAPI = {
  register(username: string, password: string) {
    return api.post('/account/register', { username, password })
  },
  login(username: string, password: string): Promise<LoginResponse> {
    return api.post('/account/login', { username, password })
  },
  refresh(refreshToken: string) {
    return api.post('/account/refresh', { refresh_token: refreshToken })
  },
  logout() {
    return api.post('/account/logout')
  },
  getAccount(id: number): Promise<{ id: number; username: string; avatar_url?: string }> {
    return api.get(`/account/${id}`)
  },
  searchUsers(keyword: string, limit?: number): Promise<{ id: number; username: string; avatar_url?: string }[]> {
    return api.get('/account/search', { params: { keyword, limit } })
  },
  
  rename(newUsername: string) {
    return api.put('/account/rename', { new_username: newUsername })
  },
  updateProfile(username?: string, bio?: string) {
    return api.put('/account/profile', { username, bio })
  },
  uploadAvatar(formData: FormData) {
    return api.post('/account/avatar', formData)
  }
}

export const feedAPI = {
  getLatest(cursor?: number, limit?: number): Promise<FeedResponse> {
    return api.get('/feed', { params: { cursor, limit, type: 'latest' } })
  },
  getHot(limit?: number): Promise<FeedResponse> {
    return api.get('/feed/hot', { params: { limit } })
  },
  getFollowing(cursor?: number, limit?: number): Promise<FeedResponse> {
    return api.get('/feed/following', { params: { cursor, limit } })
  },
  getTag(tag: string, cursor?: number, limit?: number): Promise<FeedResponse> {
    return api.get(`/feed/tag/${tag}`, { params: { cursor, limit } })
  },
  search(keyword: string, limit?: number): Promise<FeedResponse> {
    return api.get('/feed/search', { params: { keyword, limit } })
  }
}

export const videoAPI = {
  getVideo(videoId: number) {
    return api.get(`/video/${videoId}`)
  },
  getUserVideos(accountId: number, page?: number, limit?: number): Promise<{ videos: Video[]; total: number }> {
    return api.get(`/video/user/${accountId}`, { params: { page, limit } })
  },
  upload(formData: FormData) {
    return api.post('/video/upload', formData, {
      headers: { 'Content-Type': 'multipart/form-data' }
    })
  },
  delete(videoId: number) {
    return api.delete(`/video/${videoId}`)
  },
  reportView(videoId: number) {
    return api.post(`/video/${videoId}/view`)
  }
}

export const likeAPI = {
  like(videoId: number): Promise<LikeResponse> {
    return api.post(`/like/${videoId}`)
  },
  unlike(videoId: number): Promise<LikeResponse> {
    return api.delete(`/like/${videoId}`)
  },
  getStatus(videoId: number): Promise<LikeResponse> {
    return api.get(`/like/${videoId}`)
  },
  getLikedVideos(cursor?: number, limit?: number): Promise<{ videos: Video[]; total: number }> {
    return api.get('/like/list', { params: { cursor, limit } })
  }
}

export const commentAPI = {
  create(videoId: number, content: string, replyTo?: number) {
    return api.post(`/comment/${videoId}`, { content, reply_to: replyTo })
  },
  list(videoId: number, page?: number, limit?: number): Promise<{ comments: Comment[]; total: number }> {
    return api.get(`/comment/${videoId}/list`, { params: { page, limit } })
  },
  delete(commentId: number) {
    return api.delete(`/comment/${commentId}`)
  }
}

export const socialAPI = {
  follow(targetId: number) {
    return api.post(`/social/follow/${targetId}`)
  },
  unfollow(targetId: number) {
    return api.delete(`/social/unfollow/${targetId}`)
  },
  getProfile(accountId: number): Promise<Profile> {
    return api.get(`/social/profile/${accountId}`)
  },
  getFollowers(targetId: number, page?: number, limit?: number) {
    return api.get(`/social/followers/${targetId}`, { params: { page, limit } })
  },
  getFollowing(accountId: number, page?: number, limit?: number) {
    return api.get(`/social/following/${accountId}`, { params: { page, limit } })
  },
  searchFriends(keyword: string, limit?: number): Promise<{ id: number; username: string; avatar_url?: string }[]> {
    return api.get('/social/friends/search', { params: { keyword, limit } })
  }
}

export const messageAPI = {
  send(receiverId: number, content: string) {
    return api.post('/message/send', { receiver_id: receiverId, content })
  },
  getConversations(): Promise<{ user_id: number; username: string; avatar_url?: string; last_message: string; unread_count: number; updated_at: string }[]> {
    return api.get('/message/conversations')
  },
  getMessages(otherId: number, page?: number, limit?: number): Promise<{ messages: Message[]; total: number }> {
    return api.get(`/message/${otherId}`, { params: { page, limit } })
  },
  getVideoMessages(page?: number, limit?: number): Promise<{ messages: VideoMessage[]; total: number; unread_count: number }> {
    return api.get('/message/video', { params: { page, limit } })
  },
  markVideoMessageAsRead(messageId: number): Promise<{ ok: boolean }> {
    return api.put(`/message/video/${messageId}/read`)
  }
}

export const searchAPI = {
  recordSearch(keyword: string) {
    return api.post('/search/record', { keyword })
  },
  getSearchHistory(): Promise<{ history: string[] }> {
    return api.get('/search/history')
  },
  clearSearchHistory() {
    return api.delete('/search/history')
  },
  getHotSearches(): Promise<{ hot_searches: { keyword: string; count: number }[] }> {
    return api.get('/search/hot')
  },
  suggest(keyword: string): Promise<{ suggestions: string[] }> {
    return api.get('/search/suggest', { params: { keyword } })
  }
}

export const gameAPI = {
  listGames(page?: number, limit?: number, keyword?: string): Promise<GameListResponse> {
    return api.get('/game/list', { params: { page, limit, keyword } })
  },
  getGame(gameId: number): Promise<Game> {
    return api.get(`/game/${gameId}`)
  },
  uploadGame(formData: FormData): Promise<UploadGameResult> {
    return api.post('/game/upload', formData, {
      headers: { 'Content-Type': 'multipart/form-data' }
    })
  },
  listMyGames(page?: number, limit?: number): Promise<GameListResponse> {
    return api.get('/game/my/list', { params: { page, limit } })
  },
  reportPlay(gameId: number): Promise<{ message: string }> {
    return api.post(`/game/${gameId}/play`)
  },
  submitScore(gameId: number, score: number): Promise<SubmitScoreResponse> {
    return api.post(`/game/${gameId}/score`, { score })
  },
  getLeaderboard(gameId: number, limit?: number): Promise<{ leaderboard: LeaderboardEntry[] }> {
    return api.get(`/game/${gameId}/leaderboard`, { params: { limit } })
  },
  deleteGame(gameId: number): Promise<{ message: string }> {
    return api.delete(`/game/${gameId}`)
  }
}

export const mallAPI = {
  listProducts(page?: number, limit?: number, keyword?: string): Promise<ProductListResponse> {
    return api.get('/mall/products', { params: { page, limit, keyword } })
  },
  getProduct(productId: number): Promise<Product> {
    return api.get(`/mall/products/${productId}`)
  },
  createProduct(data: { title: string; description?: string; price: number; stock: number }): Promise<Product> {
    return api.post('/mall/products', data)
  },
  updateProduct(productId: number, data: { title?: string; description?: string; price?: number; stock?: number; status?: string }): Promise<Product> {
    return api.put(`/mall/products/${productId}`, data)
  },
  listMyProducts(page?: number, limit?: number): Promise<ProductListResponse> {
    return api.get('/mall/my/products', { params: { page, limit } })
  },
  createOrder(data: { product_id: number; quantity: number; idempotency_key: string }): Promise<Order> {
    return api.post('/mall/orders', data)
  },
  payOrder(orderId: number): Promise<Order> {
    return api.post(`/mall/orders/${orderId}/pay`)
  },
  cancelOrder(orderId: number): Promise<Order> {
    return api.post(`/mall/orders/${orderId}/cancel`)
  },
  getOrder(orderId: number): Promise<Order> {
    return api.get(`/mall/orders/${orderId}`)
  },
  listMyOrders(page?: number, limit?: number): Promise<{ orders: Order[]; total: number }> {
    return api.get('/mall/my/orders', { params: { page, limit } })
  },
  listSalesOrders(page?: number, limit?: number): Promise<{ orders: Order[]; total: number }> {
    return api.get('/mall/sales/orders', { params: { page, limit } })
  }
}

export const moderationAPI = {
  submitReport(targetType: string, targetId: number, reason: string): Promise<Report> {
    return api.post('/moderation/reports', { target_type: targetType, target_id: targetId, reason })
  },
  listReports(status?: string, page?: number, limit?: number): Promise<ReportListResponse> {
    return api.get('/moderation/admin/reports', { params: { status, page, limit } })
  },
  reviewReport(reportId: number, action: string, result?: string): Promise<Report> {
    return api.put(`/moderation/admin/reports/${reportId}/review`, { action, result })
  },
  listRecords(page?: number, limit?: number): Promise<ModerationRecordListResponse> {
    return api.get('/moderation/admin/records', { params: { page, limit } })
  },
  stats(): Promise<ModerationStats> {
    return api.get('/moderation/admin/stats')
  }
}