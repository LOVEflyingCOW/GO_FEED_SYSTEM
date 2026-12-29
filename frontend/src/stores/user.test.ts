import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';

// 接口层整体替换：store 测试只关心登录态怎么随接口结果变化。
// vi.mock 会被提升到文件顶部，它引用的 mock 必须用 vi.hoisted 创建
const { accountAPI, clearSession, refreshAccessToken } = vi.hoisted(() => ({
  accountAPI: {
    login: vi.fn(),
    logout: vi.fn(),
  },
  clearSession: vi.fn(() => {
    ['token', 'refresh_token', 'account_id', 'username', 'role'].forEach((key) =>
      localStorage.removeItem(key)
    );
  }),
  refreshAccessToken: vi.fn(),
}));

vi.mock('@/api', () => ({ accountAPI, clearSession, refreshAccessToken }));

import { useUserStore } from '@/stores/user';

const loginResponse = {
  token: 'access-1',
  refresh_token: 'refresh-1',
  account_id: 42,
  username: 'alice',
  role: 'admin',
};

describe('user store', () => {
  beforeEach(() => {
    localStorage.clear();
    accountAPI.login.mockReset();
    accountAPI.logout.mockReset();
    setActivePinia(createPinia());
  });

  it('未登录时 isLoggedIn / isAdmin 都是 false', () => {
    const store = useUserStore();
    expect(store.isLoggedIn).toBe(false);
    expect(store.isAdmin).toBe(false);
  });

  it('登录成功后把 token 和账号信息同时写进 store 与 localStorage', async () => {
    accountAPI.login.mockResolvedValue(loginResponse);
    const store = useUserStore();

    await store.login('alice', 'password123');

    expect(store.token).toBe('access-1');
    expect(store.accountId).toBe(42);
    expect(store.username).toBe('alice');
    expect(store.isLoggedIn).toBe(true);
    expect(store.isAdmin).toBe(true);
    expect(localStorage.getItem('token')).toBe('access-1');
    expect(localStorage.getItem('refresh_token')).toBe('refresh-1');
    expect(localStorage.getItem('account_id')).toBe('42');
  });

  it('登录态是 computed：token 清空后 isLoggedIn 自动变回 false', async () => {
    accountAPI.login.mockResolvedValue(loginResponse);
    const store = useUserStore();
    await store.login('alice', 'password123');
    expect(store.isLoggedIn).toBe(true);

    store.token = '';
    expect(store.isLoggedIn).toBe(false);
  });

  it('登出即使接口失败也会清空本地登录状态', async () => {
    accountAPI.login.mockResolvedValue(loginResponse);
    accountAPI.logout.mockRejectedValue(new Error('network'));
    const store = useUserStore();
    await store.login('alice', 'password123');

    await store.logout();

    expect(store.token).toBe('');
    expect(store.accountId).toBe(0);
    expect(store.isLoggedIn).toBe(false);
    expect(localStorage.getItem('token')).toBeNull();
  });

  it('refresh 成功后以 localStorage 为准恢复登录态', async () => {
    accountAPI.login.mockResolvedValue(loginResponse);
    const store = useUserStore();
    await store.login('alice', 'password123');
    store.token = '';
    store.accountId = 0;
    expect(store.isLoggedIn).toBe(false);

    refreshAccessToken.mockResolvedValue('access-1');
    await store.refresh();

    expect(store.token).toBe('access-1');
    expect(store.accountId).toBe(42);
    expect(store.isLoggedIn).toBe(true);
  });

  it('refresh 拿不到新 token 时抛错，由调用方决定退出登录', async () => {
    refreshAccessToken.mockResolvedValue(null);
    const store = useUserStore();
    await expect(store.refresh()).rejects.toThrow('refresh token is invalid or expired');
  });
});
