import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { NotificationPreview } from '../types/api.ts'
import { alsoLabel, nobodyNotified, skipReasonLabel, sourceLabel, systemCounts } from './notificationPreview.ts'

const preview = (over: Partial<NotificationPreview>): NotificationPreview => ({
  host_id: 'h',
  level: 'critical',
  in_maintenance: false,
  recipients: [],
  skipped: [],
  system_summary: null,
  ...over,
})

test('sources name the system rule, the organization and the host', () => {
  assert.equal(sourceLabel({ kind: 'system' }), 'Sistem kuralı')
  assert.equal(sourceLabel({ kind: 'organization', name: 'Üretim' }), 'Organizasyon: Üretim')
  assert.equal(sourceLabel({ kind: 'host' }, 'web-01'), 'Sunucu: web-01')
  assert.equal(sourceLabel({ kind: 'host' }), 'Sunucu kuralı')
})

test('other sources of the same address are listed after "ayrıca"', () => {
  assert.equal(alsoLabel(undefined), '')
  assert.equal(alsoLabel([]), '')
  assert.equal(alsoLabel([{ kind: 'organization', name: 'Üretim' }, { kind: 'host' }], 'web-01'), 'ayrıca: Organizasyon: Üretim, Sunucu: web-01')
})

test('skip reasons are readable and unknown ones are shown as is', () => {
  assert.equal(skipReasonLabel('channel_off'), 'kanal kapalı')
  assert.equal(skipReasonLabel('channel_not_supported'), 'kanal henüz desteklenmiyor')
  assert.equal(skipReasonLabel('no_access'), 'erişimi yok: bu sunucuyu artık göremiyor')
  assert.equal(skipReasonLabel('new_reason'), 'new_reason')
  assert.equal(skipReasonLabel(undefined), '')
})

test('hidden system rule recipients are counted per channel; skipped ones carry their reason', () => {
  assert.deepEqual(systemCounts(null), { sent: '', skipped: [] })
  assert.deepEqual(
    systemCounts([
      { channel: 'email', count: 2 },
      { channel: 'sms', count: 1 },
      { channel: 'slack', count: 1, reason: 'channel_not_supported' },
    ]),
    { sent: 'E-posta: 2 · SMS: 1', skipped: ['Slack: 1 (kanal henüz desteklenmiyor)'] },
  )
})

test('nobody is notified only when no recipient and no system rule recipient receives it', () => {
  assert.equal(nobodyNotified(preview({})), true)
  assert.equal(nobodyNotified(preview({ system_summary: [] })), true)
  assert.equal(nobodyNotified(preview({ system_summary: [{ channel: 'slack', count: 1, reason: 'channel_off' }] })), true)
  assert.equal(nobodyNotified(preview({ system_summary: [{ channel: 'email', count: 1 }] })), false)
  const r = { name: 'A', channel: 'email', address: 'a@x', source: { kind: 'host' as const } }
  assert.equal(nobodyNotified(preview({ recipients: [r] })), false)
  assert.equal(nobodyNotified(preview({ skipped: [{ ...r, reason: 'channel_off' }] })), true)
})

test('two Slack targets are one line in the system summary', () => {
  assert.deepEqual(
    systemCounts([
      { channel: 'email', count: 2 },
      { channel: 'slack-a1', count: 1 },
      { channel: 'slack-b2', count: 1 },
      { channel: 'slack-c3', count: 1, reason: 'channel_off' },
      { channel: 'slack-d4', count: 1, reason: 'channel_off' },
    ]),
    { sent: 'E-posta: 2 · Slack: 2', skipped: ['Slack: 2 (kanal kapalı)'] },
  )
})
