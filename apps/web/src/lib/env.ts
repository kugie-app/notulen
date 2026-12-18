/** API origin. Set VITE_API_URL at build time; defaults to the local API. */
export const API_URL: string = (import.meta.env.VITE_API_URL as string | undefined)?.replace(/\/$/, '') || 'http://localhost:8080'

/**
 * Where "Hubungi kami" on the plan page points (a mailto: or WhatsApp link).
 * Pro is activated by hand from /admin, so this is the only upgrade path.
 * Empty hides the button.
 */
export const CONTACT_URL: string = (import.meta.env.VITE_CONTACT_URL as string | undefined) ?? ''
