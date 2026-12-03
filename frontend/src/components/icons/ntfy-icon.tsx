import { type SVGProps } from 'react'

/**
 * ntfy: the official mark is a speech bubble holding a terminal prompt. It is
 * redrawn here on the same 24x24 grid as the lucide and project glyphs, with a
 * 2px currentColor stroke instead of the brand's filled green tile, so a table
 * row keeps one weight. The bubble stays close to square and the prompt sits
 * clear of the bottom edge, so the two do not merge at small sizes.
 */
export function NtfyIcon(props: SVGProps<SVGSVGElement>) {
  return (
    <svg
      xmlns='http://www.w3.org/2000/svg'
      viewBox='0 0 24 24'
      fill='none'
      stroke='currentColor'
      strokeWidth={2}
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden='true'
      {...props}
    >
      <path d='M4 3h16a1.5 1.5 0 0 1 1.5 1.5v11A1.5 1.5 0 0 1 20 17h-9L5.5 21v-4H4a1.5 1.5 0 0 1-1.5-1.5v-11A1.5 1.5 0 0 1 4 3Z' />
      <path d='m7.5 8.5 2.5 2.5-2.5 2.5' />
      <path d='M12.5 12.5h4' />
    </svg>
  )
}
