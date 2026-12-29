import { defineStore } from 'pinia';
import { ref, computed } from 'vue';
import { accountAPI, clearSession, refreshAccessToken } from '@/api';
import type { LoginResponse, Profile } from '@/types';

export const useUserStore = defineStore('user', () => {
  const token = ref(localStorage.getItem('token') || '');
  const refreshToken = ref(localStorage.getItem('refresh_token') || '');
  const accountId = ref(parseInt(localStorage.getItem('account_id') || '0'));
  const usernameStore = ref(localStorage.getItem('username') || '');
  const roleStore = ref(localStorage.getItem('role') || '');
  const profile = ref<Profile | null>(null);

  // 登录状态用 computed：模板和路由守卫直接读属性，token 变化时自动更新
  const isLoggedIn = computed(() => !!token.value && accountId.value > 0);
  const isAdmin = computed(() => roleStore.value === 'admin');

  const login = async (username: string, password: string) => {
    const res: LoginResponse = await accountAPI.login(username, password);
    token.value = res.token;
    refreshToken.value = res.refresh_token;
    accountId.value = res.account_id;
    usernameStore.value = res.username;
    roleStore.value = res.role || '';
    localStorage.setItem('token', res.token);
    localStorage.setItem('refresh_token', res.refresh_token);
    localStorage.setItem('account_id', res.account_id.toString());
    localStorage.setItem('username', res.username);
    localStorage.setItem('role', res.role || '');
  };

  const logout = async () => {
    try {
      await accountAPI.logout();
    } catch {
    } finally {
      token.value = '';
      refreshToken.value = '';
      accountId.value = 0;
      usernameStore.value = '';
      roleStore.value = '';
      profile.value = null;
      clearSession();
    }
  };

  // 重新从本地存储读取登录状态。拦截器刷新 token 后只会写本地存储，store 里的值需要在这里同步。
  const syncFromStorage = () => {
    token.value = localStorage.getItem('token') || '';
    refreshToken.value = localStorage.getItem('refresh_token') || '';
    accountId.value = parseInt(localStorage.getItem('account_id') || '0', 10);
    usernameStore.value = localStorage.getItem('username') || '';
    roleStore.value = localStorage.getItem('role') || '';
  };

  const refresh = async () => {
    // 响应拦截器已经把响应解包成数据，这里直接拿 token 字段
    const newToken = await refreshAccessToken();
    if (!newToken) {
      throw new Error('refresh token is invalid or expired');
    }
    syncFromStorage();
  };

  const setProfile = (p: Profile) => {
    profile.value = p;
  };

  return {
    token,
    refreshToken,
    accountId,
    username: usernameStore,
    role: roleStore,
    profile,
    isLoggedIn,
    isAdmin,
    login,
    logout,
    refresh,
    setProfile,
  };
});
