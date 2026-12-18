/**
 * Site theme — glassmorphism + custom background image (ported from new-api).
 *
 * The theme is applied purely on the frontend: it is persisted in
 * localStorage and mirrored onto <body> attributes/variables consumed by
 * `styles/site-theme.css`. An empty background image disables the theme and
 * restores the stock look.
 */

export type SiteTheme = {
  /** Wide-viewport background. Absolute http(s) URL, root-relative path or data:image URL. */
  backgroundImage: string
  /** Narrow/upright-viewport background. Empty falls back to the landscape image. */
  portraitImage: string
  /** CSS background-position keyword pair. */
  backgroundPosition: string
  /** Frosted card/popover/sidebar surfaces on top of the background image. */
  glassCards: boolean
  /** Opacity (0-100) of the glass panels. */
  cardOpacity: number
}

export const SITE_THEME_BACKGROUND_POSITIONS = [
  'left top',
  'center top',
  'right top',
  'left center',
  'center',
  'right center',
  'left bottom',
  'center bottom',
  'right bottom'
] as const

export type SiteThemeBackgroundPosition = (typeof SITE_THEME_BACKGROUND_POSITIONS)[number]

export const DEFAULT_BACKGROUND_POSITION: SiteThemeBackgroundPosition = 'left center'
export const DEFAULT_CARD_OPACITY = 50
/** Bundled background shipped with the frontend. */
export const DEFAULT_BACKGROUND_IMAGE = '/branding/site-bg.webp'

export const DEFAULT_SITE_THEME: SiteTheme = {
  backgroundImage: DEFAULT_BACKGROUND_IMAGE,
  portraitImage: '',
  backgroundPosition: DEFAULT_BACKGROUND_POSITION,
  glassCards: true,
  cardOpacity: DEFAULT_CARD_OPACITY
}

const STORAGE_KEY = 'sub2api_site_theme'

export const SITE_THEME_BACKGROUND_ATTRIBUTE = 'data-site-theme-background'
export const SITE_THEME_GLASS_ATTRIBUTE = 'data-site-theme-glass'
export const SITE_THEME_BACKGROUND_VARIABLE = '--site-theme-background-image'
export const SITE_THEME_PORTRAIT_VARIABLE = '--site-theme-background-image-portrait'
export const SITE_THEME_POSITION_VARIABLE = '--site-theme-background-position'
export const SITE_THEME_CARD_OPACITY_VARIABLE = '--site-theme-card-opacity'
export const SITE_THEME_CARD_ALPHA_VARIABLE = '--site-theme-card-alpha'

export function normalizeCardOpacity(value: unknown): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  if (!Number.isFinite(parsed) || parsed < 0) return DEFAULT_CARD_OPACITY
  return Math.min(100, Math.max(0, Math.round(parsed)))
}

export function normalizeBackgroundPosition(value: unknown): SiteThemeBackgroundPosition {
  if (typeof value !== 'string') return DEFAULT_BACKGROUND_POSITION
  const normalized = value.trim().toLowerCase().replace(/\s+/g, ' ')
  const match = SITE_THEME_BACKGROUND_POSITIONS.find((p) => p === normalized)
  return match ?? DEFAULT_BACKGROUND_POSITION
}

/**
 * Reject anything that cannot be placed safely inside a CSS `url("...")` token
 * or that would load a non-http resource. Allows root-relative paths, http(s)
 * URLs and `data:image/*` uploads.
 */
export function sanitizeBackgroundImage(value: unknown): string {
  if (typeof value !== 'string') return ''
  const trimmed = value.trim()
  if (trimmed === '') return ''
  if (/^data:image\/[a-z0-9.+-]+;base64,[a-z0-9+/=]+$/i.test(trimmed)) return trimmed
  if (/[\s"'()\\<>]/.test(trimmed)) return ''
  if (trimmed.startsWith('//')) return ''
  if (trimmed.startsWith('/')) return trimmed
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return ''
    return trimmed
  } catch {
    return ''
  }
}

export function readStoredSiteTheme(): SiteTheme {
  try {
    if (typeof window === 'undefined') return { ...DEFAULT_SITE_THEME }
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (!raw) return { ...DEFAULT_SITE_THEME }
    const parsed = JSON.parse(raw) as Record<string, unknown>
    return {
      backgroundImage: sanitizeBackgroundImage(parsed.backgroundImage ?? parsed.background_image),
      portraitImage: sanitizeBackgroundImage(parsed.portraitImage ?? parsed.portrait_image),
      backgroundPosition: normalizeBackgroundPosition(
        parsed.backgroundPosition ?? parsed.background_position
      ),
      glassCards:
        typeof parsed.glassCards === 'boolean'
          ? parsed.glassCards
          : parsed.glass_cards !== false,
      cardOpacity: normalizeCardOpacity(parsed.cardOpacity ?? parsed.card_opacity)
    }
  } catch {
    return { ...DEFAULT_SITE_THEME }
  }
}

export function writeStoredSiteTheme(theme: SiteTheme): void {
  try {
    if (typeof window === 'undefined') return
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(theme))
  } catch {
    /* Storage can be unavailable (private mode); the live theme still applies. */
  }
}

export function clearStoredSiteTheme(): void {
  try {
    if (typeof window === 'undefined') return
    window.localStorage.removeItem(STORAGE_KEY)
  } catch {
    /* ignore */
  }
}

/**
 * Mirror the theme onto <body>. Idempotent: it only adds/removes attributes
 * and CSS variables.
 */
export function applySiteTheme(theme: SiteTheme, doc?: Document): void {
  if (typeof document === 'undefined' && !doc) return
  const target = doc ?? document
  const body = target.body
  if (!body) return

  const wideImage = theme.backgroundImage || theme.portraitImage
  const narrowImage = theme.portraitImage || theme.backgroundImage

  if (wideImage) {
    body.setAttribute(SITE_THEME_BACKGROUND_ATTRIBUTE, 'true')
    body.style.setProperty(SITE_THEME_BACKGROUND_VARIABLE, `url("${wideImage}")`)
    body.style.setProperty(SITE_THEME_PORTRAIT_VARIABLE, `url("${narrowImage}")`)
    body.style.setProperty(
      SITE_THEME_POSITION_VARIABLE,
      normalizeBackgroundPosition(theme.backgroundPosition)
    )
    body.style.setProperty(
      SITE_THEME_CARD_OPACITY_VARIABLE,
      String(normalizeCardOpacity(theme.cardOpacity))
    )
    body.style.setProperty(
      SITE_THEME_CARD_ALPHA_VARIABLE,
      `${normalizeCardOpacity(theme.cardOpacity)}%`
    )
  } else {
    body.removeAttribute(SITE_THEME_BACKGROUND_ATTRIBUTE)
    body.style.removeProperty(SITE_THEME_BACKGROUND_VARIABLE)
    body.style.removeProperty(SITE_THEME_PORTRAIT_VARIABLE)
    body.style.removeProperty(SITE_THEME_POSITION_VARIABLE)
    body.style.removeProperty(SITE_THEME_CARD_OPACITY_VARIABLE)
    body.style.removeProperty(SITE_THEME_CARD_ALPHA_VARIABLE)
  }

  if (wideImage && theme.glassCards) {
    body.setAttribute(SITE_THEME_GLASS_ATTRIBUTE, 'true')
  } else {
    body.removeAttribute(SITE_THEME_GLASS_ATTRIBUTE)
  }
}

/** Apply the stored theme (falls back to the bundled default). */
export function applyStoredSiteTheme(doc?: Document): SiteTheme {
  const theme = readStoredSiteTheme()
  applySiteTheme(theme, doc)
  return theme
}
