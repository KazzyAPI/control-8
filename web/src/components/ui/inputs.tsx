import Checkbox from '@mui/material/Checkbox'
import FormControl from '@mui/material/FormControl'
import FormControlLabel from '@mui/material/FormControlLabel'
import FormHelperText from '@mui/material/FormHelperText'
import FormLabel from '@mui/material/FormLabel'
import Radio from '@mui/material/Radio'
import RadioGroup from '@mui/material/RadioGroup'
import Switch from '@mui/material/Switch'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { useId, type ReactNode, type Ref } from 'react'
import { Row } from './Page'

type FieldProps<T> = { label: string; hint?: ReactNode; value: T; onChange: (value: T) => void }

type TextProps = FieldProps<string> & {
  /** Shown instead of the hint, in red. */
  error?: string | null | false
  /** For names, code and commands. */
  mono?: boolean
  /** Makes it a text area of this many lines. */
  lines?: number
  type?: 'text' | 'number' | 'datetime-local'
  placeholder?: string
  autoFocus?: boolean
  inputRef?: Ref<HTMLInputElement>
}

/** A labelled text field. */
export const TextInput = ({ onChange, hint, error, mono, lines, ...props }: TextProps) => (
  <TextField
    {...props}
    autoComplete="off"
    error={!!error}
    helperText={error || hint}
    multiline={!!lines}
    minRows={lines}
    maxRows={lines && lines * 2}
    onChange={(event) => onChange(event.target.value)}
    slotProps={{ inputLabel: { shrink: true }, htmlInput: { spellCheck: false, sx: mono ? { fontFamily: 'ui-monospace, Menlo, Consolas, monospace' } : undefined } }}
  />
)

/** A choice, and the text people see for it. */
export type Option<T extends string = string> = { value: T; text: string }

/** Choices under a common heading. */
export type OptionGroup = { group: string; options: Option[] }

const optionOf = ({ value, text }: Option) => (
  <option key={value} value={value}>
    {text}
  </option>
)

type SelectProps<T extends string> = FieldProps<T> & { options: (Option<T> | OptionGroup)[]; hiddenLabel?: boolean }

/** A native select: it works with the keyboard, on phones and with screen readers without any help. */
export const SelectInput = <T extends string>({ label, hint, value, options, hiddenLabel, onChange }: SelectProps<T>) => (
  <TextField
    select
    label={hiddenLabel ? undefined : label}
    helperText={hint}
    value={value}
    onChange={(event) => onChange(event.target.value as T)}
    slotProps={{ select: { native: true }, inputLabel: { shrink: true }, htmlInput: hiddenLabel ? { 'aria-label': label } : undefined }}
  >
    {options.map((option) =>
      'group' in option ? (
        <optgroup key={option.group} label={option.group}>
          {option.options.map(optionOf)}
        </optgroup>
      ) : (
        optionOf(option)
      ),
    )}
  </TextField>
)

type ToggleProps = FieldProps<boolean> & { box?: boolean }

/** Something to turn on or off. `box` makes it a checkbox, for a statement to agree with. */
export function Toggle({ label, hint, value, box, onChange }: ToggleProps) {
  const id = useId()
  const Control = box ? Checkbox : Switch
  return (
    <FormControl>
      <FormControlLabel
        label={label}
        control={
          <Control checked={value} onChange={(event) => onChange(event.target.checked)} slotProps={{ input: { 'aria-describedby': hint ? id : undefined } }} />
        }
        sx={{ ml: box ? undefined : 0, gap: box ? undefined : 1 }}
      />
      {hint && (
        <FormHelperText id={id} sx={{ mt: 0, mx: 0 }}>
          {hint}
        </FormHelperText>
      )}
    </FormControl>
  )
}

type CheckListProps<T extends string> = FieldProps<T[]> & { options: Option<T>[] }

/** Any number of choices. They stay in the order of the options. */
export const CheckList = <T extends string>({ label, hint, value, options, onChange }: CheckListProps<T>) => (
  <FormControl component="fieldset">
    <FormLabel component="legend">{label}</FormLabel>
    <Row>
      {options.map((option) => (
        <FormControlLabel
          key={option.value}
          label={option.text}
          control={
            <Checkbox
              checked={value.includes(option.value)}
              onChange={(event) => {
                const { checked } = event.target
                onChange(options.map((other) => other.value).filter((other) => (other === option.value ? checked : value.includes(other))))
              }}
            />
          }
        />
      ))}
    </Row>
    {hint && <FormHelperText sx={{ mt: 0, mx: 0 }}>{hint}</FormHelperText>}
  </FormControl>
)

type RadioProps<T extends string> = Omit<FieldProps<T | ''>, 'hint'> & { options: (Option<T> & { hint: string })[] }

/** One choice out of a few, each with an explanation. */
export function RadioList<T extends string>({ label, value, options, onChange }: RadioProps<T>) {
  const id = useId()
  return (
    <FormControl>
      <FormLabel id={id}>{label}</FormLabel>
      <RadioGroup aria-labelledby={id} value={value} onChange={(_, picked) => onChange(picked as T)}>
        {options.map((option) => (
          <FormControlLabel
            key={option.value}
            value={option.value}
            control={<Radio slotProps={{ input: { 'aria-label': option.text, 'aria-describedby': `${id}${option.value}` } }} />}
            label={
              <>
                <Typography sx={{ fontWeight: 500 }}>{option.text}</Typography>
                <Typography id={`${id}${option.value}`} color="textSecondary">
                  {option.hint}
                </Typography>
              </>
            }
            sx={{ alignItems: 'flex-start', mb: 0.5 }}
          />
        ))}
      </RadioGroup>
    </FormControl>
  )
}
