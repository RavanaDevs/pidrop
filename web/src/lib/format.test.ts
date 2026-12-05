import { describe, expect, it } from 'vitest'
import { detectPlatform, findLink, formatBytes, summarizeItems, timeAgo } from './format'
import { readRoute } from './route'

describe('formatBytes', () => {
  it('uses decimal units like the OS', () => {
    expect(formatBytes(512)).toBe('512 bytes')
    expect(formatBytes(1500)).toBe('1.5 kB')
    expect(formatBytes(2_000_000_000)).toBe('2 GB')
    expect(formatBytes(123_456_789)).toBe('123 MB')
  })
})

describe('detectPlatform', () => {
  const ua = (userAgent: string, maxTouchPoints = 0) => detectPlatform({ userAgent, maxTouchPoints })
  it('recognises each OS', () => {
    expect(ua('Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)')).toBe('ios')
    expect(ua('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', 5)).toBe('ios') // iPadOS
    expect(ua('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)')).toBe('macos')
    expect(ua('Mozilla/5.0 (Linux; Android 15; Pixel 9)')).toBe('android')
    expect(ua('Mozilla/5.0 (Windows NT 10.0; Win64; x64)')).toBe('windows')
    expect(ua('Mozilla/5.0 (X11; Linux x86_64)')).toBe('other')
  })
})

describe('findLink', () => {
  it('finds the first http(s) link anywhere in the text', () => {
    expect(findLink('https://example.com/a?b=1')).toBe('https://example.com/a?b=1')
    expect(findLink('Dinner at 7? https://example.com/menu')).toBe('https://example.com/menu')
    expect(findLink('See (https://example.com/x).')).toBe('https://example.com/x')
    expect(findLink('javascript:alert(1)')).toBeNull()
    expect(findLink('hello')).toBeNull()
  })
})

describe('timeAgo and summarizeItems', () => {
  it('reads naturally', () => {
    const now = 1_000_000_000
    expect(timeAgo(now - 10_000, now)).toBe('just now')
    expect(timeAgo(now - 5 * 60_000, now)).toBe('5 min ago')
    expect(timeAgo(now - 26 * 3600_000, now)).toBe('1 day ago')
    expect(summarizeItems([{ name: 'a.jpg' }, { name: 'b.jpg' }, { name: 'c.jpg' }])).toBe('a.jpg and 2 more')
  })
})

describe('readRoute', () => {
  it('finds tokens in the fragment, never the query string', () => {
    expect(readRoute({ pathname: '/setup', hash: '#token=abc' })).toEqual({ kind: 'setup', token: 'abc' })
    expect(readRoute({ pathname: '/pair/', hash: '#invite=xyz' })).toEqual({ kind: 'invite', token: 'xyz' })
    expect(readRoute({ pathname: '/setup', hash: '' })).toEqual({ kind: 'home' })
    expect(readRoute({ pathname: '/', hash: '#token=abc' })).toEqual({ kind: 'home' })
  })
})

describe('numberedName and base64UrlToBytes', async () => {
  const { numberedName } = await import('./autosave')
  const { base64UrlToBytes } = await import('./push')
  it('numbers clashing names before the extension', () => {
    expect(numberedName('photo.jpg', 1)).toBe('photo.jpg')
    expect(numberedName('photo.jpg', 2)).toBe('photo (2).jpg')
    expect(numberedName('archive.tar.gz', 3)).toBe('archive.tar (3).gz')
    expect(numberedName('README', 2)).toBe('README (2)')
    expect(numberedName('.env', 2)).toBe('.env (2)')
  })
  it('decodes unpadded base64url', () => {
    expect(Array.from(base64UrlToBytes('-_8'))).toEqual([251, 255])
    expect(Array.from(base64UrlToBytes('AQID'))).toEqual([1, 2, 3])
  })
})
