import { ref } from 'vue';

export type ToastType = 'success' | 'error' | 'info';

export interface Toast {
  id: number;
  message: string;
  type: ToastType;
}

// 提示队列放在模块级，所有组件共享同一个列表
const toasts = ref<Toast[]>([]);
let sequence = 0;

/** 轻量提示：push 一条消息，几秒后自动消失。替代浏览器原生 alert。 */
export function useToast() {
  const dismiss = (id: number) => {
    toasts.value = toasts.value.filter((toast) => toast.id !== id);
  };

  const push = (message: string, type: ToastType = 'info', duration = 3000) => {
    const id = ++sequence;
    toasts.value.push({ id, message, type });
    if (duration > 0) {
      setTimeout(() => dismiss(id), duration);
    }
    return id;
  };

  return { toasts, push, dismiss };
}

/** 把接口错误翻译成给用户看的文案：优先用后端返回的 error 字段。 */
export function errorMessage(err: unknown, fallback = '操作失败，请稍后再试'): string {
  if (typeof err === 'object' && err !== null && 'response' in err) {
    const response = (err as { response?: { data?: { error?: string } } }).response;
    if (response?.data?.error) return response.data.error;
  }
  if (err instanceof Error && err.message) return err.message;
  return fallback;
}
