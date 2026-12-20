import type { Quality } from './client'

// Both cards show the original per-protocol inference, not a historical batch adjustment.
export function routeQualityText(quality?: Quality): string {
  return quality ? quality.Transit + ' → ' + (quality.Raw || quality.Line) : ''
}
