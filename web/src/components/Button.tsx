import type { ButtonHTMLAttributes, ReactNode } from 'react'
import { Link } from 'react-router'
import styles from './Button.module.css'

type Props = {
  variant?: 'primary' | 'secondary' | 'danger'
  /** Renders a link that looks like a button, to a server URL like the login. */
  href?: string
  /** The same, to a page of this app. */
  to?: string
  children: ReactNode
} & ButtonHTMLAttributes<HTMLButtonElement>

export function Button({
  variant = 'primary',
  href,
  to,
  className,
  children,
  ...rest
}: Props) {
  const cls = [styles.button, styles[variant], className]
    .filter(Boolean)
    .join(' ')
  if (href !== undefined) {
    return (
      <a className={cls} href={href}>
        {children}
      </a>
    )
  }
  if (to !== undefined) {
    return (
      <Link className={cls} to={to}>
        {children}
      </Link>
    )
  }
  return (
    <button type="button" className={cls} {...rest}>
      {children}
    </button>
  )
}
