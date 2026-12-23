import Avatar from '@mui/material/Avatar'

/** Up to two letters for a person. */
export const initials = (name?: string | null) =>
  (name || '?')
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((word) => word[0].toUpperCase())
    .join('')

/** A person as a circle with initials. Their name is always written next to it. */
export function Initials({ name, small }: { name?: string | null; small?: boolean }) {
  const size = small ? 28 : 36
  return (
    <Avatar aria-hidden sx={{ width: size, height: size, fontSize: size * 0.4, bgcolor: '#455a64', color: '#ffffff' }}>
      {initials(name)}
    </Avatar>
  )
}
