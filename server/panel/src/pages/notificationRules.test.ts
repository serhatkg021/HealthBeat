import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ChannelOption, NotificationRoute, RecipientCandidate } from '../types/api.ts'
import { canManageRoute, candidateKey, candidateLabel, candidatesForNewRoute, channelChoices, channelLabel, describeCoverage, targetChoices } from './notificationRules.ts'

const user = (id: string, name: string, source: RecipientCandidate['source'] = 'org_admin'): RecipientCandidate => ({ user_id: id, name, email: `${name}@x.test`, source })
const contact = (id: string, name: string): RecipientCandidate => ({ contact_id: id, name, email: `${name}@musteri.test`, source: 'contact' })
const route = (over: Partial<NotificationRoute>): NotificationRoute => ({ id: 'r', channel: 'email', min_level: 'warning', created_at: '', channel_enabled: true, ...over })

test('users and contacts with the same id never collide', () => {
  assert.notEqual(candidateKey({ user_id: '1' }), candidateKey({ contact_id: '1' }))
})

test('a recipient already covered on the same channel is not offered again', () => {
  const cands = [user('u1', 'ali'), contact('c1', 'ayse'), contact('c2', 'veli')]
  const routes = [route({ user_id: 'u1' }), route({ contact_id: 'c1', channel: 'sms' })]
  assert.deepEqual(candidatesForNewRoute(cands, routes, 'email').map((c) => c.name), ['ayse', 'veli'])
  assert.deepEqual(candidatesForNewRoute(cands, routes, 'sms').map((c) => c.name), ['ali', 'veli']) // kanal başına
})

test('labels show name, address and where the recipient comes from', () => {
  assert.equal(candidateLabel(user('u1', 'ali', 'super_admin')), 'ali — ali@x.test (Süper Admin)')
  assert.equal(candidateLabel({ contact_id: 'c', name: 'Ayşe', phone: '+90 555', source: 'contact' }), 'Ayşe — +90 555 (İletişim kişisi)')
  assert.equal(candidateLabel({ user_id: 'u', name: 'x', source: 'operator' }), 'x (Operatör)')
  assert.equal(candidateLabel({ contact_id: 'c', name: 'NOC', email: 'noc@x.test', source: 'system_contact' }), 'NOC — noc@x.test (Sistem kişisi)')
})

test('the coverage text says system rules also apply and rules add up', () => {
  for (const text of [describeCoverage('organization', true), describeCoverage('host', false)]) {
    assert.match(text, /sistem kurallarındaki alıcılara da gider/)
    assert.match(text, /onlara eklenir/)
    assert.doesNotMatch(text, /YALNIZCA|varsayılan alıcı|sistem sahib/)
  }
  assert.match(describeCoverage('host', true), /birlikte uygulanır/)
  assert.match(describeCoverage('organization', true), /→ Sistem\)/)
  assert.doesNotMatch(describeCoverage('organization', false), /→/)
  // Sistem kapsamı: bütün sunucular; alıcı süper admin, sistem kişisi ya da ortak Slack kanalı.
  assert.match(describeCoverage('system', true), /bütün sunucuların/)
  assert.match(describeCoverage('system', true), /süper admin, bir sistem kişisi ya da ortak bir Slack kanalı/)
})

const opt = (channel: ChannelOption['channel'], over: Partial<ChannelOption> = {}): ChannelOption => ({
  channel, name: channel, provider: 'x', enabled: true, ready: true, personal: true, implemented: true, ...over,
})

test('shared targets are offered as recipients; taken and closed ones say why', () => {
  const slack = (channel: string, name: string, over: Partial<ChannelOption> = {}) => opt(channel, { name, personal: false, ...over })
  const options = [opt('email'), slack('slack-b2', '#ops'), slack('slack-a1', '#dev', { enabled: false }), slack('slack-c3', '#eski', { ready: false }), slack('slack-d4', '#yeni')]
  assert.deepEqual(targetChoices(options, [route({ channel: 'slack-b2' }), route({ user_id: 'u1' })]), [
    { id: 'slack-a1', label: '#dev (Slack)', unavailable: 'kapalı' },
    { id: 'slack-c3', label: '#eski (Slack)', unavailable: 'ayar gerekli' },
    { id: 'slack-b2', label: '#ops (Slack)', unavailable: 'zaten ekli' },
    { id: 'slack-d4', label: '#yeni (Slack)', unavailable: undefined },
  ])
})

test('a shared channel key shows its service, not the key', () => {
  assert.equal(channelLabel('slack-12b1e9160869'), 'Slack')
  assert.equal(channelLabel('email'), 'E-posta')
})

test('rules of shared channels are managed only with settings.manage', () => {
  const slack = route({ channel: 'slack-a1' })
  assert.equal(canManageRoute(slack, true, false), false) // organizasyon admini
  assert.equal(canManageRoute(slack, true, true), true)
  assert.equal(canManageRoute(route({ user_id: 'u1' }), true, false), true)
  assert.equal(canManageRoute(route({ user_id: 'u1' }), false, false), false)
})

test('only personal channels the server can send are offered; closed ones say why', () => {
  assert.deepEqual(
    channelChoices([
      opt('email'),
      opt('sms', { enabled: false, ready: false }),
      opt('telegram', { enabled: false }),
      opt('slack-a1', { personal: false }), // ortak hedef: alıcı listesinde yer alır (targetChoices)
      opt('discord', { implemented: false }),
    ]),
    [
      { id: 'email', label: 'E-posta', unavailable: undefined },
      { id: 'sms', label: 'SMS', unavailable: 'ayar gerekli' },
      { id: 'telegram', label: 'Telegram', unavailable: 'kapalı' },
    ],
  )
})
