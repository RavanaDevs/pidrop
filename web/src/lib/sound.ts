/**
 * A soft two-note chime, made with Web Audio so there is no sound file to
 * load. Browsers only allow audio after the person has interacted with the
 * page, so unlockAudio runs on the first tap or click.
 */
let ctx: AudioContext | null = null

export function unlockAudio(): void {
  try {
    ctx ??= new AudioContext()
    void ctx.resume()
  } catch {
    ctx = null // no Web Audio: stay silent
  }
}

export function chime(kind: 'sent' | 'received'): void {
  const ac = ctx
  if (!ac || ac.state !== 'running') return
  const notes = kind === 'sent' ? [659.25, 987.77] : [987.77, 659.25] // E5 and B5
  const t0 = ac.currentTime + 0.01
  notes.forEach((freq, i) => {
    const osc = ac.createOscillator()
    const gain = ac.createGain()
    const start = t0 + i * 0.1
    osc.type = 'sine'
    osc.frequency.value = freq
    gain.gain.setValueAtTime(0, start)
    gain.gain.linearRampToValueAtTime(0.06, start + 0.02)
    gain.gain.exponentialRampToValueAtTime(0.0001, start + 0.45)
    osc.connect(gain).connect(ac.destination)
    osc.start(start)
    osc.stop(start + 0.5)
  })
}
