import { describe, expect, it } from 'vitest';
import { isTypingTarget } from '@/utils/dom';

function element(tag: string, attrs: Record<string, string> = {}) {
  const el = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs)) {
    el.setAttribute(name, value);
  }
  return el;
}

describe('isTypingTarget', () => {
  it('输入框、文本域、下拉框是在输入的元素', () => {
    expect(isTypingTarget(element('input'))).toBe(true);
    expect(isTypingTarget(element('textarea'))).toBe(true);
    expect(isTypingTarget(element('select'))).toBe(true);
    expect(isTypingTarget(element('INPUT'))).toBe(true);
  });

  it('可编辑区域算输入', () => {
    expect(isTypingTarget(element('div', { contenteditable: 'true' }))).toBe(true);
    expect(isTypingTarget(element('p', { contenteditable: '' }))).toBe(true);
    expect(isTypingTarget(element('div', { contenteditable: 'false' }))).toBe(false);
  });

  it('按钮、普通容器、页面本身都不算输入', () => {
    expect(isTypingTarget(element('button'))).toBe(false);
    expect(isTypingTarget(element('video'))).toBe(false);
    expect(isTypingTarget(document.body)).toBe(false);
  });

  it('空目标和 body 以外的非元素目标返回 false', () => {
    expect(isTypingTarget(null)).toBe(false);
    expect(isTypingTarget(document)).toBe(false);
  });
});
