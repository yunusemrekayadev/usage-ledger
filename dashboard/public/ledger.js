const controls = document.querySelector('.controls')
let current = null
let accepted = false

if (controls) {
  const { account, period } = controls.dataset
  const buttons = [...controls.querySelectorAll('[data-action]')]
  const message = controls.querySelector('.message')
  const storageKey = `usage-ledger.sample.${account}.${period}`
  try {
    const saved = JSON.parse(sessionStorage.getItem(storageKey) || 'null')
    current = saved?.event || null
    accepted = saved?.accepted === true && current !== null
  } catch {
    // The current page can still submit a sample if storage is unavailable.
  }

  async function updatePreview() {
    for (let attempt = 0; attempt < 12; attempt++) {
      const response = await fetch(window.location.href, { signal: AbortSignal.timeout(6000) })
      if (!response.ok) throw new Error('refresh failed')
      const next = new DOMParser().parseFromString(await response.text(), 'text/html')
      for (const selector of ['.summary', '.trend-panel', '.invoice-panel', '.activity']) {
        const visible = document.querySelector(selector)
        const fresh = next.querySelector(selector)
        if (visible && fresh) visible.replaceWith(fresh)
      }
      document.querySelector('.pending')?.remove()
      const pending = next.querySelector('.pending')
      if (pending) document.querySelector('.summary')?.after(pending)
      if (next.querySelector('[data-pending]')?.dataset.pending === '0') return
      await new Promise((resolve) => window.setTimeout(resolve, 350))
    }
  }

  for (const button of buttons) {
    if (button.dataset.action === 'duplicate') button.disabled = !accepted
    button.addEventListener('click', async () => {
      const action = button.dataset.action
      const occurredAt = `${period}-03T08:25:00Z`
      if (action !== 'replay' && Date.parse(occurredAt) > Date.now()) {
        message.textContent = controls.dataset.future
        return
      }
      if (action === 'late' && (!current || accepted)) {
        current = { account, event_id: crypto.randomUUID(), meter: 'api', quantity: 250, occurred_at: occurredAt }
        accepted = false
      }
      if (action !== 'replay' && !current) return
      const remember = () => {
        try {
          sessionStorage.setItem(storageKey, JSON.stringify({ event: current, accepted }))
        } catch {
          // Storage is optional for retries in the same page.
        }
      }

      controls.setAttribute('aria-busy', 'true')
      buttons.forEach((item) => { item.disabled = true })
      message.textContent = ''
      if (action !== 'replay') remember()
      try {
        const response = await fetch(action === 'replay' ? '/api/replay' : '/api/events', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(action === 'replay' ? { account, period } : current),
          signal: AbortSignal.timeout(8000),
        })
        if (!response.ok) throw new Error('mutation failed')
        const result = await response.json()
        if (action === 'replay') {
          message.textContent = `${controls.dataset.replayed} · ${result.hours_queued}`
        } else {
          accepted = true
          remember()
          message.textContent = result.state === 'duplicate' ? controls.dataset.duplicate : controls.dataset.accepted
        }
        await updatePreview().catch(() => {})
      } catch {
        message.textContent = controls.dataset.failed
      } finally {
        controls.removeAttribute('aria-busy')
        buttons.forEach((item) => { item.disabled = item.dataset.action === 'duplicate' && !accepted })
        button.focus({ preventScroll: true })
      }
    })
  }
}
