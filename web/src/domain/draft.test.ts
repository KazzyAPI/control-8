import { expect, it } from 'vitest'
import { clearDrafts, draftOf } from './draft'

it('a draft stays until it is cleared, and signing out clears them all', () => {
  const web = draftOf<{ text: string }>('shop/web')
  expect(web.read()).toBeNull()
  web.write({ text: 'kind: Pod' })
  draftOf('shop/db').write({ text: 'kind: Service' })
  sessionStorage.setItem('other', 'stays')
  expect(web.read()).toEqual({ text: 'kind: Pod' })
  web.clear()
  expect(web.read()).toBeNull()
  clearDrafts()
  expect(Object.keys(sessionStorage)).toEqual(['other'])
})
