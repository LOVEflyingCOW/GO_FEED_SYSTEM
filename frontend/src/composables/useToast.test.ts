import { beforeEach, describe, expect, it, vi } from 'vitest';
import { errorMessage, useToast } from '@/composables/useToast';

describe('useToast', () => {
  beforeEach(() => {
    const { toasts } = useToast();
    toasts.value = [];
    vi.useRealTimers();
  });

  it('push 后提示出现在队列里，到期自动消失', () => {
    vi.useFakeTimers();
    const { toasts, push } = useToast();

    push('已保存', 'success', 1000);
    expect(toasts.value).toHaveLength(1);
    expect(toasts.value[0]).toMatchObject({ message: '已保存', type: 'success' });

    vi.advanceTimersByTime(1000);
    expect(toasts.value).toHaveLength(0);
  });

  it('duration 为 0 时不会自动消失，需要手动 dismiss', () => {
    vi.useFakeTimers();
    const { toasts, push, dismiss } = useToast();

    const id = push('需要确认', 'error', 0);
    vi.advanceTimersByTime(60000);
    expect(toasts.value).toHaveLength(1);

    dismiss(id);
    expect(toasts.value).toHaveLength(0);
  });

  it('所有调用方共享同一个队列', () => {
    const a = useToast();
    const b = useToast();
    a.push('来自 A');
    expect(b.toasts.value).toHaveLength(1);
  });
});

describe('errorMessage', () => {
  it('优先用后端返回的 error 字段', () => {
    const err = { response: { data: { error: '用户名已存在' } } };
    expect(errorMessage(err, '失败')).toBe('用户名已存在');
  });

  it('没有响应体时用 Error 的 message，再不行用兜底文案', () => {
    expect(errorMessage(new Error('timeout'))).toBe('timeout');
    expect(errorMessage('boom', '操作失败')).toBe('操作失败');
    expect(errorMessage({}, '操作失败')).toBe('操作失败');
    expect(errorMessage(null, '操作失败')).toBe('操作失败');
  });
});
