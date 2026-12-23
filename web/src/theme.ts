import { createTheme } from '@mui/material/styles'
import '@fontsource-variable/roboto'
import { RouterLink } from './components/ui/RouterLink'

declare module '@mui/material/styles' {
  /** Types `theme.vars`, the CSS variables that make both colour schemes work from one style sheet. */
  interface CssThemeVariables {
    enabled: true
  }
}

/** Where a browser remembers the chosen colour scheme. */
export const MODE_KEY = 'c8:theme'

/** Sets the colour scheme before anything is drawn. MUI only does so after the first paint, which flashes white in the dark. */
export function applyMode() {
  const mode = localStorage.getItem(MODE_KEY)
  const dark = mode === 'dark' || (mode !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
}

const MONO = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'

/** MUI is content with 3:1 for text on a filled colour; readable text of our size needs more (UI-032). */
const contrastThreshold = 4.5

/**
 * Material Design for a dense tool: small controls, 14px text, and a light and a dark scheme (D-165, D-167). Main colours are a step
 * away from the Material defaults where text in them would miss a contrast of 4.5:1 (UI-033).
 */
export const theme = createTheme({
  cssVariables: { colorSchemeSelector: 'data-theme' },
  colorSchemes: {
    light: {
      palette: {
        contrastThreshold,
        primary: { main: '#1565c0' },
        error: { main: '#c62828' },
        warning: { main: '#b45309' },
        info: { main: '#01579b' },
        success: { main: '#2e7d32' },
        background: { default: '#f5f5f5', paper: '#ffffff' },
      },
    },
    dark: {
      palette: {
        contrastThreshold,
        primary: { main: '#90caf9' },
        error: { main: '#f28b82' },
        warning: { main: '#ffb74d' },
        info: { main: '#4fc3f7' },
        success: { main: '#81c784' },
        background: { default: '#121212', paper: '#1e1e1e' },
      },
    },
  },
  focusVisible: { outlineWidth: 3 },
  typography: {
    fontFamily: '"Roboto Variable", Roboto, "Helvetica Neue", Arial, sans-serif',
    h1: { fontSize: '1.25rem', fontWeight: 500, lineHeight: 1.4 },
    h2: { fontSize: '1rem', fontWeight: 500, lineHeight: 1.5 },
    h3: { fontSize: '0.875rem', fontWeight: 500, lineHeight: 1.5 },
    body1: { fontSize: '0.875rem', lineHeight: 1.5 },
    button: { textTransform: 'none' },
  },
  components: {
    MuiCssBaseline: {
      styleOverrides: {
        html: { scrollPaddingTop: '3.5rem' },
        'code, pre, kbd': { fontFamily: MONO, fontSize: '0.8125rem' },
        '@media (prefers-reduced-motion: no-preference)': { '.flash': { animation: 'flash 1s' } },
        '@keyframes flash': { from: { backgroundColor: 'var(--mui-palette-warning-main)' } },
      },
    },
    MuiButtonBase: { defaultProps: { LinkComponent: RouterLink } },
    MuiLink: { defaultProps: { component: RouterLink } },
    MuiButton: { defaultProps: { size: 'small', variant: 'outlined' }, styleOverrides: { root: { whiteSpace: 'nowrap' } } },
    MuiIconButton: { defaultProps: { size: 'small' } },
    MuiChip: { defaultProps: { size: 'small' } },
    MuiTable: { defaultProps: { size: 'small', stickyHeader: true } },
    MuiTextField: { defaultProps: { size: 'small', fullWidth: true } },
    MuiSwitch: { defaultProps: { size: 'small' } },
    MuiCheckbox: { defaultProps: { size: 'small' } },
    MuiRadio: { defaultProps: { size: 'small' } },
    MuiTooltip: { defaultProps: { arrow: true, describeChild: true } },
    MuiDialog: { defaultProps: { fullWidth: true, maxWidth: 'sm' } },
    MuiAlert: { styleOverrides: { message: { minWidth: 0, flex: 1, overflowWrap: 'anywhere', '& a': { color: 'inherit' } } } },
    MuiAlertTitle: { styleOverrides: { root: { fontSize: 'inherit', fontWeight: 700, marginBottom: 0, marginTop: 0 } } },
  },
})
