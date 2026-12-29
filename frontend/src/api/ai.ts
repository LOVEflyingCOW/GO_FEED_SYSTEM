/** 流式接口每条事件携带的数据；不同事件只用其中一部分字段 */
export interface AIStreamData {
  conversation_id?: string | number;
  items?: unknown[];
  keywords?: string;
  text?: string;
  message?: string;
}

export interface AIChatPayload {
  conversation_id?: string;
  question: string;
}

/**
 * 对话式检索的 SSE 客户端。
 * 浏览器 EventSource 不能带 POST JSON 与 Authorization，所以用 fetch + ReadableStream。
 */
export async function streamAIChat(
  payload: AIChatPayload,
  onEvent: (event: string, data: AIStreamData) => void,
  signal: AbortSignal
) {
  const token = localStorage.getItem('token');
  const response = await fetch('/api/v1/ai/chat/stream', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify(payload),
    signal,
  });
  if (!response.ok || !response.body) {
    throw new Error(`AI stream failed: ${response.status}`);
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';

  const consume = (block: string) => {
    let event = 'message';
    const dataLines: string[] = [];
    for (const line of block.split('\n')) {
      if (line.startsWith('event:')) event = line.slice(6).trim();
      if (line.startsWith('data:')) dataLines.push(line.slice(5).trimStart());
    }
    if (dataLines.length) {
      onEvent(event, JSON.parse(dataLines.join('\n')));
    }
  };

  while (true) {
    const { done, value } = await reader.read();
    buffer += decoder.decode(value || new Uint8Array(), { stream: !done });
    buffer = buffer.replace(/\r\n/g, '\n');
    let separator = buffer.indexOf('\n\n');
    while (separator >= 0) {
      consume(buffer.slice(0, separator));
      buffer = buffer.slice(separator + 2);
      separator = buffer.indexOf('\n\n');
    }
    if (done) {
      if (buffer.trim()) consume(buffer);
      break;
    }
  }
}

export interface DraftSuggestion {
  title: string;
  description: string;
  tags: string[];
}

export interface DraftResponse {
  video_id?: number;
  status?: string;
  draft: DraftSuggestion;
  provider: string;
  model: string;
  prompt_version: string;
  requires_user_confirmation: boolean;
}

export interface CommentReplyResponse {
  comment_id: number;
  reply: string;
  tone: string;
  provider: string;
  model: string;
  prompt_version: string;
  requires_user_confirmation: boolean;
}

async function postJSON<T>(path: string, payload?: unknown): Promise<T> {
  const token = localStorage.getItem('token');
  const response = await fetch(path, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify(payload || {}),
  });
  if (!response.ok) {
    throw new Error((await response.text()) || `request failed: ${response.status}`);
  }
  return response.json() as Promise<T>;
}

/** 上传前的文案建议，只返回草稿，不修改表单。 */
export function generateDraft(input: { title?: string; description?: string; tags?: string }) {
  return postJSON<DraftResponse>('/api/v1/ai/draft', input);
}

/** 评论回复建议，仅视频作者可用；结果需作者确认后手动发布。 */
export function suggestCommentReply(commentId: number) {
  return postJSON<CommentReplyResponse>(`/api/v1/ai/comments/${commentId}/reply`);
}

export type ProfileAction = 'impression' | 'play' | 'complete' | 'like' | 'comment' | 'dislike';

export interface ProfileEventInput {
  event_id: string;
  video_id: number;
  action: ProfileAction;
  duration_ms?: number;
  created_at?: string;
}

export interface ProfileRecordResult {
  accepted: number;
  inserted: number;
  duplicates: number;
}

/** 上报兴趣画像行为事件；event_id 用于服务端幂等去重。 */
export function reportProfileEvents(events: ProfileEventInput[]) {
  return postJSON<ProfileRecordResult>('/api/v1/ai/profile/events', { events });
}

/** 清空当前账号的行为事件与画像。 */
export async function clearProfile() {
  const token = localStorage.getItem('token');
  const response = await fetch('/api/v1/ai/profile', {
    method: 'DELETE',
    headers: {
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
  });
  if (!response.ok) {
    throw new Error((await response.text()) || `request failed: ${response.status}`);
  }
  return response.json() as Promise<{ cleared: boolean }>;
}
