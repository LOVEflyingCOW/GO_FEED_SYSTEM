export interface Account {
  id: number;
  username: string;
  avatar_url?: string;
  bio?: string;
}

export interface LoginResponse {
  token: string;
  refresh_token: string;
  account_id: number;
  username: string;
  role?: string;
}

export interface Video {
  id: number;
  account_id: number;
  username: string;
  title: string;
  video_path: string;
  cover_path: string;
  play_url: string;
  cover_url: string;
  duration: number;
  description?: string;
  tags: string;
  view_count: number;
  like_count: number;
  comment_count: number;
  created_at: string;
}

export interface FeedItem {
  video_id: number;
  account_id: number;
  username: string;
  avatar_url?: string;
  title: string;
  video_url: string;
  cover_url: string;
  duration: number;
  description?: string;
  tags: string;
  view_count: number;
  like_count: number;
  comment_count: number;
  created_at: string;
  is_liked?: boolean;
  is_following?: boolean;
}

export interface FeedResponse {
  items: FeedItem[];
  has_more: boolean;
  /** 旧的偏移量翻页：下一页的 offset */
  next: number;
  /** 键集翻页：下一页的游标，原样回传给 cursor。没有更多内容时为空 */
  next_cursor?: string;
}

export interface FollowListResponse {
  followers?: { id: number; username: string; avatar_url?: string }[];
  following?: { id: number; username: string; avatar_url?: string }[];
  total: number;
}

export interface Comment {
  id: number;
  account_id: number;
  username: string;
  avatar_url?: string;
  video_id: number;
  content: string;
  reply_to?: number;
  created_at: string;
}

export interface LikeResponse {
  video_id: number;
  like_count: number;
  is_liked: boolean;
}

export interface Profile {
  account_id: number;
  username: string;
  avatar_url?: string;
  bio?: string;
  video_count: number;
  like_count: number;
  follower_count: number;
  following_count: number;
  is_followed?: boolean;
}

export interface Message {
  id: number;
  sender_id: number;
  sender_name: string;
  content: string;
  is_read: boolean;
  created_at: string;
}

export interface Notification {
  type: string;
  from_id: number;
  from: string;
  content: unknown;
}

export interface VideoMessage {
  id: number;
  sender_id: number;
  sender_name: string;
  video_id: number;
  comment_id?: number;
  content: string;
  title?: string;
  cover_url?: string;
  is_read: boolean;
  created_at: string;
}

export interface Product {
  id: number;
  seller_id: number;
  title: string;
  description?: string;
  price: number;
  stock: number;
  status: string;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface ProductListResponse {
  products: Product[];
  total: number;
}

export interface OrderItem {
  id: number;
  order_id: number;
  product_id: number;
  title: string;
  price: number;
  quantity: number;
  created_at: string;
}

export interface Order {
  id: number;
  order_no: string;
  buyer_id: number;
  seller_id: number;
  status: string;
  total_amount: number;
  items: OrderItem[];
  created_at: string;
  updated_at: string;
}

export interface Game {
  id: number;
  account_id: number;
  username: string;
  avatar_url?: string;
  title: string;
  description?: string;
  icon_url?: string;
  play_url: string;
  play_count: number;
  created_at: string;
}

export interface GameListResponse {
  games: Game[];
  total: number;
}

export interface UploadGameResult {
  game_id: number;
  title: string;
  play_url: string;
  icon_url?: string;
}

export interface LeaderboardEntry {
  rank: number;
  account_id: number;
  username: string;
  avatar_url?: string;
  score: number;
}

export interface SubmitScoreResponse {
  score: number;
  rank: number;
}

export interface Report {
  id: number;
  reporter_id: number;
  target_type: string;
  target_id: number;
  reason: string;
  status: string;
  source: string;
  result?: string;
  handler_id?: number;
  created_at: string;
  updated_at: string;
}

export interface ModerationRecord {
  id: number;
  target_type: string;
  target_id: number;
  content: string;
  risk_score: number;
  risk_level: string;
  hit_words?: string;
  action: string;
  created_at: string;
}

export interface ReportListResponse {
  reports: Report[];
  total: number;
}

export interface ModerationRecordListResponse {
  records: ModerationRecord[];
  total: number;
}

export interface ModerationStats {
  pending_reports: number;
  machine_records: number;
  blocked_records: number;
  review_records: number;
}
