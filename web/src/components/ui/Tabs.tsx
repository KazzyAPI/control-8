import MuiTabs from '@mui/material/Tabs'
import Stack from '@mui/material/Stack'
import Tab from '@mui/material/Tab'
import { useId, type ReactNode } from 'react'

/** A tab and what it shows. The content is only built while its tab is open. */
export type TabItem<T extends string> = { key: T; text: string; content: () => ReactNode }

type TabsProps<T extends string> = { label: string; tabs: TabItem<T>[]; value: T; onChange: (key: T) => void }

/** Splits a page into parts of which one is open. */
export function Tabs<T extends string>({ label, tabs, value, onChange }: TabsProps<T>) {
  const id = useId()
  const open = tabs.find((tab) => tab.key === value) ?? tabs[0]
  return (
    <Stack spacing={1.5}>
      <MuiTabs aria-label={label} value={open.key} variant="scrollable" onChange={(_, key: T) => onChange(key)} sx={{ minHeight: 40, borderBottom: 1, borderColor: 'divider' }}>
        {tabs.map((tab) => (
          <Tab key={tab.key} value={tab.key} label={tab.text} id={`${id}${tab.key}`} aria-controls={`${id}panel`} sx={{ minHeight: 40, py: 1 }} />
        ))}
      </MuiTabs>
      <Stack role="tabpanel" id={`${id}panel`} aria-labelledby={`${id}${open.key}`} spacing={1.5}>
        {open.content()}
      </Stack>
    </Stack>
  )
}
