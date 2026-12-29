// 判断事件目标是不是正在输入的元素：输入框、文本域、下拉框或可编辑区域。
// 全局快捷键（空格、方向键）遇到它们必须让路，否则用户没法在输入框里打字。
export function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  const tag = target.tagName.toLowerCase();
  if (tag === 'input' || tag === 'textarea' || tag === 'select') {
    return true;
  }
  // isContentEditable 对尚未挂到文档的元素返回 false，所以同时看属性值
  const editable = target.getAttribute('contenteditable');
  return target.isContentEditable || (editable !== null && editable.toLowerCase() !== 'false');
}
