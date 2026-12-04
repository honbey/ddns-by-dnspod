import { useTranslation } from 'react-i18next'
import { X } from 'lucide-react'
import { Toaster as Sonner, ToasterProps } from 'sonner'
import { useTheme } from '@/context/theme-provider'

export function Toaster({ ...props }: ToasterProps) {
  // The preference can be "system", which would make sonner run its own
  // matchMedia alongside the provider's. Passing the resolved value keeps one
  // source of truth, including when the OS changes or another tab switches.
  const { resolvedTheme } = useTheme()
  const { t } = useTranslation()

  return (
    <Sonner
      theme={resolvedTheme}
      className='toaster group [&_div[data-content]]:w-full'
      style={
        {
          '--normal-bg': 'var(--popover)',
          '--normal-text': 'var(--popover-foreground)',
          '--normal-border': 'var(--border)',
          // Sonner puts the close button on the leading edge (top-left in LTR),
          // which for a bottom-right toast sits far from the screen edge. Pin it
          // to the trailing edge instead, where close affordances are expected.
          '--toast-close-button-start': 'auto',
          '--toast-close-button-end': '0',
          '--toast-close-button-transform': 'translate(35%, -35%)',
        } as React.CSSProperties
      }
      closeButton
      // Match sonner's built-in X (12px, 1.5 stroke) so the project's icon set
      // stays consistent without changing the close affordance's visual weight.
      icons={{ close: <X size={12} strokeWidth={1.5} /> }}
      toastOptions={{ closeButtonAriaLabel: t('common.close') }}
      {...props}
    />
  )
}
