// The Control 8 mark: one square, sheared, top edge slid right by three tenths of the side.
// currentColor, so it follows the surrounding text color.
export function Mark({ className = 'size-8' }: { className?: string }) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 130 100" className={`shrink-0 ${className}`} aria-hidden="true" focusable="false">
      <path fill="currentColor" d="M30 0 L130 0 L100 100 L0 100 Z" />
    </svg>
  )
}
