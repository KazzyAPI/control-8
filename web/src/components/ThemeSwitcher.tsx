import IconButton from '@mui/material/IconButton'
import Menu from '@mui/material/Menu'
import MenuItem from '@mui/material/MenuItem'
import { useColorScheme } from '@mui/material/styles'
import { useState } from 'react'
import { Icon } from './ui'

const MODES = { system: 'System default', light: 'Light', dark: 'Dark' } as const
const NAMES = Object.keys(MODES) as (keyof typeof MODES)[]

/** Chooses the light or the dark scheme, or follows the computer. */
export function ThemeSwitcher() {
  const { mode = 'system', colorScheme, setMode } = useColorScheme()
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  return (
    <>
      <IconButton color="inherit" aria-label="Choose theme" aria-haspopup="menu" onClick={(event) => setAnchor(event.currentTarget)}>
        <Icon name={colorScheme === 'dark' ? 'dark' : 'light'} />
      </IconButton>
      <Menu open={!!anchor} anchorEl={anchor} onClose={() => setAnchor(null)}>
        {NAMES.map((name) => (
          <MenuItem
            key={name}
            role="menuitemradio"
            aria-checked={mode === name}
            selected={mode === name}
            onClick={() => {
              setMode(name)
              setAnchor(null)
            }}
          >
            {MODES[name]}
          </MenuItem>
        ))}
      </Menu>
    </>
  )
}
