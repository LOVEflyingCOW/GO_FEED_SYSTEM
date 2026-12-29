import { beforeAll, beforeEach, describe, expect, it, vi, type MockInstance } from 'vitest';
import axios, { AxiosError, type AxiosInstance, type InternalAxiosRequestConfig } from 'axios';

// 每次请求实际带上的 Authorization 头，用来断言“过期 token → 新 token”的重试顺序
let sentAuth: string[] = [];
// 决定一次请求返回 200 还是 401
let handler: (config: InternalAxiosRequestConfig) => number = () => 200;

const refreshedTokens = {
  token: 'new-access-token',
  refresh_token: 'new-refresh-token',
  account_id: 7,
  username: 'alice',
  role: 'user',
};

let accountAPI: typeof import('@/api').accountAPI;
let post: MockInstance<typeof axios.post>;

beforeAll(async () => {
  // 拦截 axios.create 拿到 api 实例，把它的请求引到本地假实现上
  const realCreate = axios.create.bind(axios);
  vi.spyOn(axios, 'create').mockImplementation(((config) => {
    const instance: AxiosInstance = realCreate(config);
    instance.defaults.adapter = async (config) => {
      sentAuth.push(String(config.headers?.Authorization ?? ''));
      const status = handler(config);
      const response = {
        status,
        statusText: String(status),
        headers: {},
        config,
        data: status === 200 ? { ok: true } : { error: 'invalid token' },
      };
      if (status >= 400) {
        throw new AxiosError(
          `Request failed with status code ${status}`,
          status === 401 ? AxiosError.ERR_BAD_REQUEST : AxiosError.ERR_BAD_RESPONSE,
          config,
          {},
          response
        );
      }
      return response;
    };
    return instance;
  }) as typeof axios.create);

  ({ accountAPI } = await import('@/api'));
});

beforeEach(() => {
  localStorage.clear();
  sentAuth = [];
  handler = () => 200;
  window.location.pathname = '/';
  // 刷新 token 用的是 axios.post 而不是 api 实例，单独模拟。
  // 配置里开了 restoreMocks，所以每个用例前都要重新装上。
  post = vi.spyOn(axios, 'post');
});

function signIn(token = 'expired-access-token', refreshToken = 'refresh-token-1') {
  localStorage.setItem('token', token);
  localStorage.setItem('refresh_token', refreshToken);
  localStorage.setItem('account_id', '7');
}

describe('访问 token 过期时的处理', () => {
  it('先刷新 token，再用新 token 重试原请求，不退出登录', async () => {
    signIn();
    let refreshed = false;
    handler = () => (refreshed ? 200 : 401);
    post.mockImplementation(async () => {
      refreshed = true;
      return { data: refreshedTokens };
    });

    const res = await accountAPI.getAccount(7);

    expect(res).toEqual({ ok: true });
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0][0]).toBe('/api/v1/account/refresh');
    expect(post.mock.calls[0][1]).toEqual({ refresh_token: 'refresh-token-1' });
    expect(sentAuth).toEqual(['Bearer expired-access-token', 'Bearer new-access-token']);
    expect(localStorage.getItem('token')).toBe('new-access-token');
    expect(localStorage.getItem('refresh_token')).toBe('new-refresh-token');
    expect(window.location.pathname).toBe('/');
  });

  it('多个请求同时遇到 401 时只刷新一次，之后都重试成功', async () => {
    signIn();
    let refreshed = false;
    handler = () => (refreshed ? 200 : 401);
    post.mockImplementation(async () => {
      // 让刷新慢一点，保证两个请求的 401 都发生在刷新完成之前
      await new Promise((resolve) => setTimeout(resolve, 20));
      refreshed = true;
      return { data: refreshedTokens };
    });

    const [a, b, c] = await Promise.all([
      accountAPI.getAccount(7),
      accountAPI.getAccount(8),
      accountAPI.getAccount(9),
    ]);

    expect([a, b, c]).toEqual([{ ok: true }, { ok: true }, { ok: true }]);
    expect(post).toHaveBeenCalledTimes(1);
    expect(sentAuth.filter((value) => value === 'Bearer new-access-token')).toHaveLength(3);
  });

  it('刷新也失败：清空登录状态并跳转登录页', async () => {
    signIn();
    handler = () => 401;
    post.mockRejectedValue(new Error('refresh token revoked'));

    await expect(accountAPI.getAccount(7)).rejects.toThrow();

    expect(post).toHaveBeenCalledTimes(1);
    expect(localStorage.getItem('token')).toBeNull();
    expect(localStorage.getItem('refresh_token')).toBeNull();
    expect(localStorage.getItem('account_id')).toBeNull();
    expect(window.location.pathname).toBe('/login');
  });

  it('没有 refresh token：不发起刷新，直接退出登录', async () => {
    signIn('expired-access-token', '');
    handler = () => 401;

    await expect(accountAPI.getAccount(7)).rejects.toThrow();

    expect(post).not.toHaveBeenCalled();
    expect(localStorage.getItem('token')).toBeNull();
    expect(window.location.pathname).toBe('/login');
  });

  it('重试之后仍然是 401：不再重复刷新', async () => {
    signIn();
    handler = () => 401;
    post.mockResolvedValue({ data: refreshedTokens });

    await expect(accountAPI.getAccount(7)).rejects.toThrow();

    expect(post).toHaveBeenCalledTimes(1);
    expect(sentAuth).toEqual(['Bearer expired-access-token', 'Bearer new-access-token']);
    expect(window.location.pathname).toBe('/login');
  });

  it('登录接口本身返回 401：不刷新，也不跳转', async () => {
    handler = () => 401;

    await expect(accountAPI.login('alice', 'wrong-password')).rejects.toThrow();

    expect(post).not.toHaveBeenCalled();
    expect(window.location.pathname).toBe('/');
  });

  it('其他错误码不触发刷新', async () => {
    signIn();
    handler = () => 404;

    await expect(accountAPI.getAccount(7)).rejects.toThrow();

    expect(post).not.toHaveBeenCalled();
    expect(localStorage.getItem('token')).toBe('expired-access-token');
  });
});
