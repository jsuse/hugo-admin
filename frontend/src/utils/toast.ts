let toastEl: HTMLDivElement | null = null;
let toastTimer: ReturnType<typeof setTimeout> | null = null;

export interface ToastOptions {
  /** 不自动消失(配合 updateToast 做进度提示) */
  persistent?: boolean;
}

function ensureEl(): HTMLDivElement {
  if (!toastEl || !document.body.contains(toastEl)) {
    toastEl = document.createElement('div');
    toastEl.className = 'app-toast';
    toastEl.setAttribute('role', 'status');
    document.body.appendChild(toastEl);
  }
  return toastEl;
}

function hide() {
  toastEl?.classList.remove('is-visible');
}

/** 底部居中深色胶囊提示(对齐重设计原型的 Toast)。 */
export function toast(message: string, options?: ToastOptions): void {
  const el = ensureEl();
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = null;
  el.textContent = message;
  el.classList.add('is-visible');
  if (!options?.persistent) {
    toastTimer = setTimeout(hide, 2200);
  }
}

/** 更新当前(常驻)Toast 的内容;无常驻 Toast 时新建一个。 */
export function updateToast(message: string, options?: ToastOptions): void {
  toast(message, options);
}