import { nextTick, onBeforeUnmount, onMounted, ref, type Ref } from 'vue'

export interface FitLadderOptions {
  /** 最高降级级别，默认 4（即 data-level="0..4" 共 5 级）。 */
  maxLevel?: number
}

export interface FitLadderHandle {
  /** 当前级别（0 表示完整形态，maxLevel 为最紧凑形态）。 */
  level: Ref<number>
  /** 立即重新测量一次；内容异步变化后可手动调用。 */
  refit: () => void
}

/**
 * 响应式阶梯：按容器**实测宽度**逐级降级，不再依赖固定断点。
 *
 * 用法：
 * ```ts
 * const bar = ref<HTMLElement | null>(null)
 * useFitLadder(bar, { maxLevel: 4 })
 * ```
 * ```html
 * <div ref="bar" class="my-bar">…</div>
 * ```
 *
 * 约定：
 * - 组合式函数直接写元素的 `data-level="0..maxLevel"`，模板不要同时绑定 `:data-level`。
 * - CSS 用 `[data-level="N"]` 编写各级形态；高级别要覆盖或累积低级别的效果。
 * - `level < maxLevel` 时容器保持单行（`flex-wrap: nowrap`），通过收紧间距、文字变图标、
 *   隐藏次要内容收敛；`maxLevel` 是兜底级别，允许换行或隐藏次要区块，保证不产生横向溢出。
 * - 判定：从 level 0 起同步测量 `scrollWidth > clientWidth + 1`，溢出则递增级别再测，
 *   直到能容纳或到达 maxLevel；整轮测量在同一帧内同步完成，避免闪烁。
 * - 通过 `ResizeObserver`（容器尺寸）与 `MutationObserver`（子内容变化）自动重测，
 *   并在 `nextTick` 与字体就绪后各测量一次；自身 `data-level` 变化不会触发重测循环。
 */
export function useFitLadder(
  elRef: Ref<HTMLElement | null>,
  options: FitLadderOptions = {},
): FitLadderHandle {
  const maxLevel = Math.max(0, options.maxLevel ?? 4)
  const level = ref(0)
  let resizeObserver: ResizeObserver | null = null
  let mutationObserver: MutationObserver | null = null
  let fitting = false

  function fits(el: HTMLElement): boolean {
    if (el.scrollWidth > el.clientWidth + 1) return false
    const box = el.getBoundingClientRect()
    for (const child of Array.from(el.children)) {
      if (!(child instanceof HTMLElement)) continue
      const style = getComputedStyle(child)
      if (style.display === 'none') continue
      // 子分组自身被压缩导致内容溢出（overflow 可见时）同样视为不适用
      if (style.overflowX === 'visible' && child.scrollWidth > child.clientWidth + 1) return false
      const rect = child.getBoundingClientRect()
      if (rect.right > box.right + 1 || rect.left < box.left - 1) return false
    }
    return true
  }

  function observeMutations(el: HTMLElement): void {
    if (!mutationObserver) return
    mutationObserver.observe(el, {
      childList: true,
      subtree: true,
      characterData: true,
      attributes: true,
      // 不监听 data-level 自身，避免自身属性变化触发重测死循环
      attributeFilter: ['class', 'style', 'hidden'],
    })
  }

  function refit(): void {
    const el = elRef.value
    if (!el || fitting) return
    fitting = true
    // 测量期间断开 MutationObserver，避免逐级写 data-level 触发回调
    mutationObserver?.disconnect()
    try {
      let next = 0
      el.dataset.level = '0'
      while (next < maxLevel && !fits(el)) {
        next += 1
        el.dataset.level = String(next)
      }
      el.dataset.level = String(next)
      if (level.value !== next) level.value = next
    } finally {
      fitting = false
      if (elRef.value) observeMutations(elRef.value)
    }
  }

  onMounted(async () => {
    await nextTick()
    const el = elRef.value
    if (!el) return
    refit()

    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => refit())
      resizeObserver.observe(el)
    }
    if (typeof MutationObserver !== 'undefined') {
      mutationObserver = new MutationObserver(() => refit())
      observeMutations(el)
    }
    if (typeof document !== 'undefined' && document.fonts) {
      void document.fonts.ready.then(() => refit())
    }
  })

  onBeforeUnmount(() => {
    resizeObserver?.disconnect()
    mutationObserver?.disconnect()
    resizeObserver = null
    mutationObserver = null
  })

  return { level, refit }
}
