import { defineConfigWithVueTs, vueTsConfigs } from '@vue/eslint-config-typescript';
import pluginVue from 'eslint-plugin-vue';
import prettier from 'eslint-config-prettier';

// ESLint 9 平铺配置：Vue 3 + TypeScript，风格问题交给 Prettier，这里只管正确性
export default defineConfigWithVueTs(
  {
    name: 'app/files-to-lint',
    ignores: ['**/dist/**', '**/node_modules/**'],
  },
  pluginVue.configs['flat/recommended'],
  vueTsConfigs.recommended,
  {
    name: 'app/rules',
    rules: {
      // 未使用的变量按错误处理，编译前就能发现
      '@typescript-eslint/no-unused-vars': [
        'error',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_' },
      ],
      // 浏览器原生弹窗统一替换为 toast
      // 浏览器原生弹窗统一换成 toast；删除类操作前的 confirm 保留，用行内注释豁免
      'no-alert': 'error',
      'vue/multi-word-component-names': 'off',
    },
  },
  {
    name: 'app/prettier',
    rules: prettier.rules,
  }
);
