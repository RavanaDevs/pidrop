import 'fake-indexeddb/auto'
import { describe, expect, it } from 'vitest'
import { dropShare, saveShare, shareText, takeShare } from './share'

describe('share hand-off', () => {
  it('keeps text and files from the service worker until the app takes them', async () => {
    const file = new File(['hello'], 'note.txt', { type: 'text/plain' })
    await saveShare({ id: 'a', files: [file], text: 'https://example.com', createdAt: Date.now() })

    const got = await takeShare('a')
    expect(got?.text).toBe('https://example.com')
    expect(got?.files).toHaveLength(1)
    expect(got?.files[0].name).toBe('note.txt')
    expect(await got?.files[0].text()).toBe('hello')

    await dropShare('a')
    expect(await takeShare('a')).toBeUndefined()
  })

  it('forgets hand-offs older than a day', async () => {
    const day = 24 * 60 * 60 * 1000
    await saveShare({ id: 'old', files: [], text: 'old', createdAt: 0 })
    await saveShare({ id: 'new', files: [], text: 'new', createdAt: day + 1 })
    expect(await takeShare('old')).toBeUndefined()
    expect((await takeShare('new'))?.text).toBe('new')
  })
})

describe('shareText', () => {
  it('does not repeat a link that is already in the text', () => {
    expect(shareText({ title: 'Page', text: 'Look https://x.dev/a', url: 'https://x.dev/a' })).toBe('Look https://x.dev/a')
  })
  it('adds the link when the text lacks it', () => {
    expect(shareText({ text: 'Look at this', url: 'https://x.dev/a' })).toBe('Look at this\nhttps://x.dev/a')
  })
  it('falls back to the title alone', () => {
    expect(shareText({ title: 'Just a title' })).toBe('Just a title')
    expect(shareText({})).toBe('')
  })
})
