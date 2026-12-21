import { ref } from 'vue'

export type Theme = 'dark' | 'light'
export type MotionPref = 'full' | 'reduced'

const THEME_KEY = 'asp.theme'
const MOTION_KEY = 'asp.motion'
const THEME_COLORS: Record<Theme, string> = {
  dark: '#0b0d11',
  light: '#f4f6f8',
}

function readStored(key: string): string | null {
  try {
    return window.localStorage.getItem(key)
  } catch {
    return null
  }
}

function writeStored(key: string, value: string): void {
  try {
    window.localStorage.setItem(key, value)
  } catch {
    // 本地存储不可用时仅在当前会话生效
  }
}

function prefersReducedMotion(): boolean {
  try {
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches
  } catch {
    return false
  }
}

function applyTheme(next: Theme): void {
  if (typeof document === 'undefined') return
  document.documentElement.dataset.theme = next
  const meta = document.querySelector('meta[name="theme-color"]')
  if (meta) meta.setAttribute('content', THEME_COLORS[next])
}

function applyMotion(next: MotionPref): void {
  if (typeof document === 'undefined') return
  document.documentElement.dataset.motion = next
}

export const theme = ref<Theme>('dark')
export const motion = ref<MotionPref>('full')

export function setTheme(next: Theme): void {
  theme.value = next
  writeStored(THEME_KEY, next)
  applyTheme(next)
}

export function setMotion(next: MotionPref): void {
  motion.value = next
  writeStored(MOTION_KEY, next)
  applyMotion(next)
}

export function initTheme(): void {
  const storedTheme = readStored(THEME_KEY)
  const initialTheme: Theme = storedTheme === 'light' || storedTheme === 'dark' ? storedTheme : 'dark'
  theme.value = initialTheme
  applyTheme(initialTheme)

  const storedMotion = readStored(MOTION_KEY)
  const initialMotion: MotionPref =
    storedMotion === 'full' || storedMotion === 'reduced'
      ? storedMotion
      : prefersReducedMotion()
        ? 'reduced'
        : 'full'
  motion.value = initialMotion
  applyMotion(initialMotion)
}
