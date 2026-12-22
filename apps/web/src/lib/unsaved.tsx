import { useBlocker } from '@tanstack/react-router'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { useT } from '@notulen/i18n'
import { Button, Dialog } from '@notulen/ui'

/** `input` covers dictation and autofill, which press no key. */
const touches = ['pointerdown', 'keydown', 'input'] as const

/**
 * Tells whether the user changed `value`. Until their first key press, click or
 * input the baseline follows the value, so defaults and data that the form fills in
 * by itself never count as changes. Pass active=false while the form is still
 * loading or closed.
 */
function useDirty(value: unknown, active: boolean) {
  const latest = useRef(value)
  const baseline = useRef('')
  const touched = useRef(false)
  useEffect(() => {
    latest.current = value
    if (!touched.current) baseline.current = JSON.stringify(value)
  })
  useEffect(() => {
    if (!active) return
    const touch = () => {
      touched.current = true
    }
    for (const e of touches) window.addEventListener(e, touch, true)
    return () => {
      for (const e of touches) window.removeEventListener(e, touch, true)
      touched.current = false
    }
  }, [active])
  const isDirty = useCallback(() => touched.current && JSON.stringify(latest.current) !== baseline.current, [])
  const markSaved = useCallback(() => {
    touched.current = false
    baseline.current = JSON.stringify(latest.current)
  }, [])
  return { isDirty, markSaved }
}

function DiscardDialog({ open, onStay, onLeave }: { open: boolean; onStay: () => void; onLeave: () => void }) {
  const t = useT()
  return (
    <Dialog
      open={open}
      onClose={onStay}
      size="sm"
      title={t('form.unsaved.title')}
      description={t('form.unsaved.body')}
      footer={
        <>
          <Button variant="ghost" label={t('form.unsaved.leave')} onClick={onLeave} />
          <Button label={t('form.unsaved.stay')} onClick={onStay} />
        </>
      }
    />
  )
}

/**
 * Asks before leaving a page with input that was not saved: links, the back
 * button and closing the tab. Render `dialog`, and call `markSaved` in the
 * save's onSuccess before navigating.
 */
export function useUnsaved(value: unknown, active = true): { dialog: ReactNode; markSaved: () => void } {
  const { isDirty, markSaved } = useDirty(value, active)
  const blocker = useBlocker({ shouldBlockFn: isDirty, enableBeforeUnload: isDirty, withResolver: true })
  const dialog = <DiscardDialog open={blocker.status === 'blocked'} onStay={() => blocker.reset?.()} onLeave={() => blocker.proceed?.()} />
  return { dialog, markSaved }
}

/** The same question for a drawer: use `close` where the user dismisses it. Render `dialog` inside the drawer. */
export function useConfirmClose(value: unknown, open: boolean, onClose: () => void): { dialog: ReactNode; close: () => void } {
  const { isDirty } = useDirty(value, open)
  const [asking, setAsking] = useState(false)
  const close = () => (isDirty() ? setAsking(true) : onClose())
  const dialog = (
    <DiscardDialog
      open={asking}
      onStay={() => setAsking(false)}
      onLeave={() => {
        setAsking(false)
        onClose()
      }}
    />
  )
  return { dialog, close }
}
