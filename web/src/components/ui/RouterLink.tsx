import { Link, type LinkProps } from 'react-router'

/** What every MUI component with an `href` renders: a link that changes the route instead of loading the page again. */
export function RouterLink({ href, ...props }: Omit<LinkProps, 'to'> & { href?: string }) {
  return <Link to={href ?? ''} {...props} />
}
