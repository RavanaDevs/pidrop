/** The links that open PiDrop with a token in the URL fragment. */
export type Route = { kind: 'setup'; token: string } | { kind: 'invite'; token: string } | { kind: 'home' }

export function readRoute(loc: { pathname: string; hash: string }): Route {
  const params = new URLSearchParams(loc.hash.replace(/^#/, ''))
  const path = loc.pathname.replace(/\/+$/, '')
  const token = params.get('token')
  const invite = params.get('invite')
  if (path === '/setup' && token) return { kind: 'setup', token }
  if (path === '/pair' && invite) return { kind: 'invite', token: invite }
  return { kind: 'home' }
}

/** Drops the token from the address bar once it has been used. */
export function goHome(): void {
  history.replaceState(null, '', '/')
}
