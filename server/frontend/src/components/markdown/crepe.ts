import { CrepeBuilder, type CrepeLocale } from '@milkdown/crepe/builder';
import { blockEdit } from '@milkdown/crepe/feature/block-edit';
import { cursor } from '@milkdown/crepe/feature/cursor';
import { linkTooltip } from '@milkdown/crepe/feature/link-tooltip';
import { listItem } from '@milkdown/crepe/feature/list-item';
import { placeholder } from '@milkdown/crepe/feature/placeholder';
import { table } from '@milkdown/crepe/feature/table';
import { toolbar } from '@milkdown/crepe/feature/toolbar';
import { editorViewCtx } from '@milkdown/kit/core';
import type { Ctx } from '@milkdown/kit/ctx';
import { blockServiceInstance } from '@milkdown/kit/plugin/block';
import { listenerConfigCtx } from '@milkdown/kit/plugin/listener';
import { uploadConfig } from '@milkdown/kit/plugin/upload';
import type { Node } from '@milkdown/kit/prose/model';
import { TextSelection } from '@milkdown/kit/prose/state';
import { commentMention, mentionQuery } from '@/lib/mentions';
import type { Locale } from '@/lib/i18n';
import '@milkdown/crepe/theme/common/prosemirror.css';
import '@milkdown/crepe/theme/common/reset.css';
import '@milkdown/crepe/theme/common/block-edit.css';
import '@milkdown/crepe/theme/common/cursor.css';
import '@milkdown/crepe/theme/common/link-tooltip.css';
import '@milkdown/crepe/theme/common/list-item.css';
import '@milkdown/crepe/theme/common/placeholder.css';
import '@milkdown/crepe/theme/common/toolbar.css';
import '@milkdown/crepe/theme/common/table.css';
import '@milkdown/crepe/theme/frame.css';
import './editor.css';

const zh: Partial<CrepeLocale> = {
  'common.confirm': '确认',
  'format.bold': '粗体', 'format.italic': '斜体', 'format.strikethrough': '删除线',
  'format.inlineCode': '行内代码', 'format.link': '链接',
  'block.paragraph': '段落', 'block.heading1': '一级标题', 'block.heading2': '二级标题',
  'block.heading3': '三级标题', 'block.heading4': '四级标题', 'block.heading5': '五级标题',
  'block.heading6': '六级标题', 'block.quote': '引用', 'block.divider': '分隔线',
  'block.table': '表格',
  'slashMenu.textGroup': '文本', 'slashMenu.listGroup': '列表',
  'slashMenu.advancedGroup': '高级', 'slashMenu.componentGroup': '组件',
  'slashMenu.text': '正文', 'slashMenu.bulletList': '无序列表', 'slashMenu.orderedList': '有序列表',
  'slashMenu.taskList': '任务列表', 'slashMenu.codeBlock': '代码块',
  'link.placeholder': '粘贴链接', 'link.copy': '复制链接', 'link.edit': '编辑链接', 'link.remove': '移除链接',
  'table.addRow': '添加行', 'table.addColumn': '添加列', 'table.deleteRow': '删除行',
  'table.deleteColumn': '删除列', 'table.alignLeft': '左对齐', 'table.alignCenter': '居中', 'table.alignRight': '右对齐',
};

export type MentionHandler = (range: ReturnType<typeof mentionQuery>, insert?: (id: string) => void) => void;

// Resolve @IDs from the visible text, independently of Markdown escaping and formatting.
function commentText(doc: Node) {
  let text = '';
  doc.descendants(node => {
    if (node.isBlock || (node.isLeaf && !node.isText)) text += '\n';
    if (node.type.spec.code) return false;
    if (node.isText) text += node.marks.some(mark => mark.type.spec.code) ? ' ' : node.text;
  });
  return text;
}

// Crepe dismisses its handle on keydown. Use its own block lookup at the
// caret so keyboard edits and pointer hovers target the same draggable node.
function followCaret(ctx: Ctx) {
  const view = ctx.get(editorViewCtx);
  const { selection } = view.state;
  if (!view.editable || !view.hasFocus() || !selection.empty || view.composing || view.dom.dataset.dragging === 'true') return;
  const { top, bottom } = view.coordsAtPos(selection.head);
  ctx.get(blockServiceInstance.key).mousemoveCallback(view, new MouseEvent('pointermove', { clientY: (top + bottom) / 2 }));
}

export function createEditor(root: HTMLElement, options: {
  value: string; label: string; hint?: string; compact: boolean; locale: Locale;
  onChange: (value: string, plainText?: string) => void; onMention?: MentionHandler;
}) {
  let value = options.value;
  const editor = new CrepeBuilder({
    root, defaultValue: value, preserveSource: true, tabIndent: false,
    ariaLabel: options.label, locale: options.locale === 'zh' ? zh : undefined,
  }).addFeature(cursor).addFeature(listItem).addFeature(linkTooltip)
    .addFeature(placeholder, { text: options.hint, mode: options.compact ? 'doc' : 'block' })
    .addFeature(toolbar);
  if (!options.compact) editor.addFeature(table);
  editor.addFeature(blockEdit, {
    blockHandle: { getOffset: () => 6 },
    handleDragIcon: `<svg viewBox="0 0 18 18">
      <title>${options.locale === 'zh' ? '拖动调整顺序' : 'Drag to reorder'}</title>
      <path d="M6 4h.01 M12 4h.01 M6 9h.01 M12 9h.01 M6 14h.01 M12 14h.01" stroke="currentColor" stroke-width="3" stroke-linecap="round" />
    </svg>`,
    // Keep the comment composer's Enter and @ shortcuts independent of the slash menu.
    ...(options.compact ? { textGroup: null, listGroup: null, advancedGroup: null } : {}),
  });
  editor.editor.config(ctx => {
    // A submit or mode switch can follow the last keystroke immediately.
    ctx.set(listenerConfigCtx, { debounce: 0 });
    // The default paste uploader produces temporary blob: URLs that cannot be saved.
    ctx.update(uploadConfig.key, config => ({ ...config, uploader: async () => [] }));
  });
  editor.on(listener => {
    // Committing the last IME candidate may leave the document unchanged.
    listener.mounted(ctx => {
      const { dom } = ctx.get(editorViewCtx);
      const resume = () => followCaret(ctx);
      dom.addEventListener('compositionend', resume);
      listener.destroy(() => dom.removeEventListener('compositionend', resume));
    });
    listener.focus(followCaret).stateUpdated((ctx, state, previous) => {
      if (state.doc !== previous.doc || !state.selection.eq(previous.selection)) followCaret(ctx);
    });
    listener.markdownUpdated((ctx, markdown) => {
      if (markdown === value) return;
      value = markdown;
      options.onChange(value, options.compact ? commentText(ctx.get(editorViewCtx).state.doc) : undefined);
    });
    if (options.onMention) listener.stateUpdated((ctx, { selection }, previous) => {
      if (selection.eq(previous.selection) && selection.$from.doc === previous.doc) return;
      const { $from, empty, from } = selection;
      const before = $from.parent.textBetween(0, $from.parentOffset, '', '\uFFFC');
      const range = empty && !$from.parent.type.spec.code && !$from.marks().some(m => m.type.spec.code)
        ? mentionQuery(before, before.length) : null;
      if (!range) return options.onMention?.(null);
      const view = ctx.get(editorViewCtx);
      options.onMention?.(range, id => {
        if (view.isDestroyed || !view.state.selection.eq(selection)) return;
        const start = from - (range.end - range.start);
        view.dispatch(view.state.tr.insertText(commentMention(before, range.start, id), start, from).scrollIntoView());
        view.focus();
      });
    });
  });
  return {
    create: editor.create,
    destroy: editor.destroy,
    canRestoreCaret(text: string) {
      const { doc } = editor.editor.ctx.get(editorViewCtx).state;
      return doc.childCount === 1 && doc.firstChild?.type.name === 'paragraph' && doc.textContent === text;
    },
    focusAt(offset: number) {
      const view = editor.editor.ctx.get(editorViewCtx);
      const { doc, tr } = view.state;
      view.dispatch(tr.setSelection(TextSelection.create(doc, offset + 1)));
      view.focus();
    },
    sync(markdown: string, disabled: boolean) {
      if (value !== markdown) {
        value = markdown;
        editor.setMarkdown(value, { addToHistory: false });
      }
      if (editor.readonly !== disabled) editor.setReadonly(disabled);
    },
  };
}
