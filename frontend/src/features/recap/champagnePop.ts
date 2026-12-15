// Synthesised cork pop + fizz (Web Audio), so no audio asset ships. Browsers
// keep the context suspended until the user has interacted with the page;
// in that case this stays silent rather than throwing.
export function playChampagnePop(): void {
  if (typeof window === 'undefined' || typeof window.AudioContext === 'undefined') return
  try {
    const ctx = new window.AudioContext()
    const start = ctx.currentTime + 0.02

    const noise = ctx.createBuffer(1, Math.floor(ctx.sampleRate * 1.6), ctx.sampleRate)
    const samples = noise.getChannelData(0)
    for (let i = 0; i < samples.length; i++) samples[i] = Math.random() * 2 - 1

    // Cork: a sharp band-passed noise burst sweeping down.
    const pop = ctx.createBufferSource()
    pop.buffer = noise
    const popFilter = ctx.createBiquadFilter()
    popFilter.type = 'bandpass'
    popFilter.Q.value = 1.2
    popFilter.frequency.setValueAtTime(1600, start)
    popFilter.frequency.exponentialRampToValueAtTime(350, start + 0.08)
    const popGain = ctx.createGain()
    popGain.gain.setValueAtTime(0, start)
    popGain.gain.linearRampToValueAtTime(0.9, start + 0.003)
    popGain.gain.exponentialRampToValueAtTime(0.001, start + 0.12)
    pop.connect(popFilter).connect(popGain).connect(ctx.destination)
    pop.start(start)
    pop.stop(start + 0.15)

    // Thump: the low body of the pop.
    const thump = ctx.createOscillator()
    thump.type = 'sine'
    thump.frequency.setValueAtTime(220, start)
    thump.frequency.exponentialRampToValueAtTime(55, start + 0.09)
    const thumpGain = ctx.createGain()
    thumpGain.gain.setValueAtTime(0.7, start)
    thumpGain.gain.exponentialRampToValueAtTime(0.001, start + 0.12)
    thump.connect(thumpGain).connect(ctx.destination)
    thump.start(start)
    thump.stop(start + 0.15)

    // Fizz: high, quiet noise that fades out.
    const fizz = ctx.createBufferSource()
    fizz.buffer = noise
    const fizzFilter = ctx.createBiquadFilter()
    fizzFilter.type = 'highpass'
    fizzFilter.frequency.value = 5500
    const fizzGain = ctx.createGain()
    fizzGain.gain.setValueAtTime(0, start + 0.05)
    fizzGain.gain.linearRampToValueAtTime(0.08, start + 0.2)
    fizzGain.gain.exponentialRampToValueAtTime(0.001, start + 1.5)
    fizz.connect(fizzFilter).connect(fizzGain).connect(ctx.destination)
    fizz.start(start + 0.05)
    fizz.stop(start + 1.55)

    window.setTimeout(() => { void ctx.close() }, 2000)
  } catch {
    // Audio is decoration; never break the recap over it.
  }
}
