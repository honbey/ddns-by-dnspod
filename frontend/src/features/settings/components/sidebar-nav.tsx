import { type JSX } from 'react'
import { useLocation, useNavigate, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { buttonVariants } from '@/components/ui/button'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

type SidebarNavProps = React.HTMLAttributes<HTMLElement> & {
  items: {
    href: string
    title: string
    icon: JSX.Element
  }[]
}

export function SidebarNav({ className, items, ...props }: SidebarNavProps) {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  // Derived from the location rather than remembered from the last choice, so
  // the section follows a back button or a click in the desktop sidebar too.
  const val = pathname ?? '/me/profile'
  const current = items.find((item) => item.href === val)

  const handleSelect = (e: string) => {
    navigate({ to: e })
  }

  return (
    <>
      <div className='p-1 md:hidden'>
        <Select value={val} onValueChange={handleSelect}>
          <SelectTrigger
            aria-label={current ? `${t('nav.settings')}: ${current.title}` : t('nav.settings')}
            className='h-12 sm:w-48'
          >
            <SelectValue placeholder={t('nav.settings')} />
          </SelectTrigger>
          <SelectContent>
            {items.map((item) => (
              <SelectItem key={item.href} value={item.href}>
                <div className='flex gap-x-4 px-2 py-1'>
                  <span className='scale-125'>{item.icon}</span>
                  <span className='text-md'>{item.title}</span>
                </div>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {/* auto rather than always: the nav is a row below lg and a column above
          it, and with both axes mounted "always" would paint two permanent
          tracks. Each bar appears when its own axis overflows. */}
      <ScrollArea type='auto' className='hidden w-full min-w-40 bg-background px-1 py-2 md:block'>
        <nav
          className={cn('flex space-x-2 py-1 lg:flex-col lg:space-y-1 lg:space-x-0', className)}
          {...props}
          aria-label={t('nav.settings')}
        >
          {items.map((item) => (
            <Link
              key={item.href}
              to={item.href}
              aria-current={pathname === item.href ? 'page' : undefined}
              className={cn(
                buttonVariants({ variant: 'ghost' }),
                pathname === item.href
                  ? 'bg-muted hover:bg-accent'
                  : 'hover:bg-accent hover:underline',
                'justify-start whitespace-normal'
              )}
            >
              <span className='me-2'>{item.icon}</span>
              <span className='min-w-0 text-start'>{item.title}</span>
            </Link>
          ))}
        </nav>
      </ScrollArea>
    </>
  )
}
