import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { HostThresholdView, ThresholdConfig } from '../types/api.ts'
import {
  customOnly,
  defaultDrafts,
  defaultsFromServer,
  describeDraft,
  draftsFromServer,
  defaultSource,
  effectiveDefaults,
  isDirty,
  orgChain,
  toOverrides,
  validateDraft,
  validateDrafts,
  withMode,
  type Drafts,
} from './thresholds.ts'
import { emptyDuration } from './duration.ts'

const custom = (warning: string, critical: string) => ({ mode: 'custom' as const, warning, critical, duration: emptyDuration() })

function row(metric: ThresholdConfig['metric_type'], w: number, c: number, scope: { org?: string } = {}): ThresholdConfig {
  return { id: `${metric}${scope.org ?? ''}`, metric_type: metric, warning_level: w, critical_level: c, organization_id: scope.org, created_at: '', updated_at: '' }
}

test('a new server starts with every metric on default and sends nothing custom', () => {
  const d = defaultDrafts()
  assert.deepEqual(customOnly(d), {})
  assert.deepEqual(toOverrides(d), {
    cpu: null,
    ram: null,
    disk: null,
    docker_restart: null,
    disk_latency: null,
    temperature: null,
    service_restart: null,
    time_offset: null,
  })
  assert.deepEqual(validateDrafts(d), [])
})

test('custom values are sent as numbers, default metrics as null', () => {
  const d: Drafts = { ...defaultDrafts(), cpu: custom('70', '85.5'), docker_restart: custom('2', '5') }
  assert.deepEqual(toOverrides(d), {
    cpu: { warning_level: 70, critical_level: 85.5 },
    ram: null,
    disk: null,
    docker_restart: { warning_level: 2, critical_level: 5 },
    disk_latency: null,
    temperature: null,
    service_restart: null,
    time_offset: null,
  })
  assert.deepEqual(customOnly(d), { cpu: { warning_level: 70, critical_level: 85.5 }, docker_restart: { warning_level: 2, critical_level: 5 } })
})

test('a value typed under "custom" and then switched back to default is not sent', () => {
  const d: Drafts = { ...defaultDrafts(), cpu: { mode: 'default', warning: '10', critical: '20' } }
  assert.deepEqual(customOnly(d), {})
  assert.equal(toOverrides(d).cpu, null, 'null is what removes a stored custom value')
})

test('validation follows the server rules', () => {
  const bad: [string, ReturnType<typeof custom>][] = [
    ['empty', custom('', '')],
    ['half a pair', custom('50', '')],
    ['not a number', custom('abc', '90')],
    ['warning above critical', custom('90', '80')],
    ['negative', custom('-1', '50')],
    ['percent above 100', custom('50', '101')],
  ]
  for (const [name, d] of bad) assert.notEqual(validateDraft('cpu', d), null, name)
  assert.equal(validateDraft('cpu', custom('80', '80')), null, 'equal levels are allowed')
  assert.equal(validateDraft('cpu', custom('0', '100')), null)
  assert.equal(validateDraft('docker_restart', custom('3', '1000000')), null)
  assert.notEqual(validateDraft('docker_restart', custom('3', '1000001')), null)
  assert.equal(validateDraft('docker_restart', custom('3', '500')), null, 'restart counts are not limited to 100')
  assert.equal(validateDraft('ram', { mode: 'default', warning: 'garbage', critical: '' }), null, 'a metric on default is never invalid')
})

test('validateDrafts names the metric that has the problem', () => {
  const errors = validateDrafts({ ...defaultDrafts(), ram: custom('90', '80') })
  assert.equal(errors.length, 1)
  assert.match(errors[0], /^RAM:/)
})

test('draftsFromServer marks exactly the metrics that have custom values', () => {
  const views: HostThresholdView[] = [
    { metric_type: 'cpu', default: { warning_level: 80, critical_level: 90 }, custom: { warning_level: 20, critical_level: 30 } },
    { metric_type: 'ram', default: { warning_level: 80, critical_level: 90 }, custom: null },
    { metric_type: 'disk', default: null, custom: null },
    { metric_type: 'docker_restart', default: null, custom: { warning_level: 1, critical_level: 2 } },
  ]
  const d = draftsFromServer(views)
  assert.deepEqual(d.cpu, custom('20', '30'))
  assert.equal(d.ram.mode, 'default')
  assert.equal(d.disk.mode, 'default')
  assert.deepEqual(d.docker_restart, custom('1', '2'))
  assert.deepEqual(defaultsFromServer(views), { cpu: { warning_level: 80, critical_level: 90 }, ram: { warning_level: 80, critical_level: 90 } })
})

test('effectiveDefaults: the organization value beats the global one, other organizations are ignored', () => {
  const list = [row('cpu', 80, 90), row('ram', 70, 85), row('cpu', 50, 60, { org: 'A' }), row('ram', 1, 2, { org: 'B' })]
  assert.deepEqual(effectiveDefaults(list, 'A'), { cpu: { warning_level: 50, critical_level: 60 }, ram: { warning_level: 70, critical_level: 85 } })
  assert.deepEqual(effectiveDefaults(list, 'B'), { cpu: { warning_level: 80, critical_level: 90 }, ram: { warning_level: 1, critical_level: 2 } })
  assert.deepEqual(effectiveDefaults(list, undefined), { cpu: { warning_level: 80, critical_level: 90 }, ram: { warning_level: 70, critical_level: 85 } })
  assert.deepEqual(effectiveDefaults([list[2], list[0]], 'A').cpu, { warning_level: 50, critical_level: 60 }, 'row order must not matter')
})

test('effectiveDefaults inherits from the nearest ancestor, never from a child or a sibling', () => {
  // holding ─┬─ acme ── acme-ist ; holding ── beta
  const parents = new Map<string, string | undefined>([['holding', undefined], ['acme', 'holding'], ['ist', 'acme'], ['beta', 'holding']])
  const list = [
    row('cpu', 90, 99), // global
    row('cpu', 85, 95, { org: 'holding' }),
    row('ram', 60, 80, { org: 'holding' }),
    row('cpu', 75, 90, { org: 'acme' }),
    row('disk', 1, 2, { org: 'beta' }), // kardeş dal: sızmamalı
    row('docker_restart', 3, 6, { org: 'ist' }), // alt dal: üst şirkete sızmamalı
  ]
  assert.deepEqual(effectiveDefaults(list, 'ist', parents), {
    cpu: { warning_level: 75, critical_level: 90 }, // acme'nin değeri holding'inkinden yakın
    ram: { warning_level: 60, critical_level: 80 }, // yalnızca holding tanımlamış
    docker_restart: { warning_level: 3, critical_level: 6 },
  })
  assert.deepEqual(effectiveDefaults(list, 'holding', parents), { cpu: { warning_level: 85, critical_level: 95 }, ram: { warning_level: 60, critical_level: 80 } })
  assert.deepEqual(effectiveDefaults(list, 'beta', parents).cpu, { warning_level: 85, critical_level: 95 })
  // Zincir bilinmiyorsa (parents boş) yalnızca kendisi ve global bakılır.
  assert.deepEqual(effectiveDefaults(list, 'ist').cpu, { warning_level: 90, critical_level: 99 })
})

test('defaultSource says where the value comes from', () => {
  const parents = new Map<string, string | undefined>([['holding', undefined], ['acme', 'holding']])
  const list = [row('cpu', 90, 99), row('ram', 60, 80, { org: 'holding' })]
  assert.deepEqual(defaultSource(list, 'acme', parents, 'ram'), { levels: { warning_level: 60, critical_level: 80 }, fromOrganizationId: 'holding' })
  assert.deepEqual(defaultSource(list, 'acme', parents, 'cpu'), { levels: { warning_level: 90, critical_level: 99 } })
  assert.equal(defaultSource(list, 'acme', parents, 'disk'), undefined)
})

test('orgChain walks to the root and survives a cycle', () => {
  assert.deepEqual(orgChain('c', new Map([['c', 'b'], ['b', 'a'], ['a', undefined]])), ['c', 'b', 'a'])
  assert.deepEqual(orgChain('a', new Map([['a', 'b'], ['b', 'a']])), ['a', 'b']) // döngü sonsuz döngüye yol açmaz
  assert.deepEqual(orgChain(undefined, new Map()), [])
})

test('describeDraft says which value applies, and that a missing default means no alerts', () => {
  const defaults = { cpu: { warning_level: 80, critical_level: 90 } }
  assert.equal(describeDraft('cpu', defaultDrafts().cpu, defaults), 'Varsayılan: uyarı 80 % / kritik 90 %')
  assert.equal(describeDraft('cpu', custom('70', '85'), defaults), 'Özel: uyarı 70 % / kritik 85 %')
  assert.match(describeDraft('ram', defaultDrafts().ram, defaults), /alert üretilmez/)
  assert.equal(describeDraft('docker_restart', custom('3', '6'), {}), 'Özel: uyarı 3 restart / kritik 6 restart')
})

test('switching to custom starts from the default values, and only when nothing was typed yet', () => {
  const defaults = { cpu: { warning_level: 80, critical_level: 90 } }
  const d = withMode(defaultDrafts(), 'cpu', 'custom', defaults)
  assert.deepEqual(d.cpu, custom('80', '90'))
  assert.equal(withMode(d, 'cpu', 'custom', defaults), d, 'no change when already custom')

  const typed = withMode({ ...defaultDrafts(), cpu: { mode: 'default', warning: '1', critical: '2', duration: emptyDuration() } }, 'cpu', 'custom', defaults)
  assert.deepEqual(typed.cpu, custom('1', '2'), 'earlier input is kept, not overwritten by the default')

  assert.deepEqual(withMode(defaultDrafts(), 'ram', 'custom', defaults).ram, custom('', ''), 'no default to start from: empty fields')
  assert.equal(withMode(d, 'cpu', 'default', defaults).cpu.mode, 'default')
})

test('isDirty compares mode and, for custom metrics only, the values', () => {
  const a: Drafts = { ...defaultDrafts(), cpu: custom('70', '85') }
  assert.equal(isDirty(a, { ...a }), false)
  assert.equal(isDirty(a, { ...a, cpu: custom('70', '86') }), true)
  assert.equal(isDirty(a, { ...a, cpu: { mode: 'default', warning: '70', critical: '85' } }), true)
  assert.equal(
    isDirty({ ...defaultDrafts(), ram: { mode: 'default', warning: '1', critical: '2' } }, defaultDrafts()),
    false,
    'leftover text under "default" is not a change',
  )
})

// ---- mount başına disk eşikleri ------------------------------------------------------------

import {
  addMount,
  customMounts,
  describeMounts,
  isMountsDirty,
  mountDraftsFromServer,
  parseMountToAdd,
  removeMount,
  serverLevels,
  toMountOverrides,
  validateMountDrafts,
} from './thresholds.ts'

test('mount drafts come from the server list and go back as numbers', () => {
  const d = mountDraftsFromServer([
    { mount: '/', custom: { warning_level: 70, critical_level: 90 } },
    { mount: '/storage', custom: { warning_level: 90, critical_level: 95 } },
  ])
  assert.deepEqual(d, { '/': { warning: '70', critical: '90' }, '/storage': { warning: '90', critical: '95' } })
  assert.deepEqual(customMounts(d), { '/': { warning_level: 70, critical_level: 90 }, '/storage': { warning_level: 90, critical_level: 95 } })
})

test('a removed mount is sent as null so it goes back to the server value; kept ones carry their values', () => {
  const saved = { '/': { warning: '70', critical: '90' }, '/storage': { warning: '90', critical: '95' } }
  const draft = { '/': { warning: '75', critical: '90' }, '/data': { warning: '1', critical: '2' } }
  assert.deepEqual(toMountOverrides(saved, draft), {
    '/storage': null,
    '/': { warning_level: 75, critical_level: 90 },
    '/data': { warning_level: 1, critical_level: 2 },
  })
  assert.deepEqual(toMountOverrides({}, {}), {})
})

test('mount validation reuses the disk rules and names the mount', () => {
  assert.deepEqual(validateMountDrafts({ '/': { warning: '70', critical: '90' } }), [])
  const errors = validateMountDrafts({
    '/a': { warning: '90', critical: '80' },
    '/b': { warning: '', critical: '' },
    '/c': { warning: '50', critical: '101' },
    '/ok': { warning: '1', critical: '2' },
  })
  assert.equal(errors.length, 3)
  assert.ok(errors.every((e) => e.startsWith('Disk /')))
  assert.ok(errors.some((e) => e.startsWith('Disk /a:')) && errors.some((e) => e.startsWith('Disk /b:')) && errors.some((e) => e.startsWith('Disk /c:')))
  const many: Record<string, { warning: string; critical: string }> = {}
  for (let i = 0; i < 65; i++) many[`/m${i}`] = { warning: '1', critical: '2' }
  assert.ok(validateMountDrafts(many).length > 0, 'more than 64 mounts is rejected like the server does')
})

test('isMountsDirty notices added, removed and edited mounts', () => {
  const a = { '/': { warning: '70', critical: '90' } }
  assert.equal(isMountsDirty(a, { '/': { warning: '70', critical: '90' } }), false)
  assert.equal(isMountsDirty(a, { '/': { warning: '71', critical: '90' } }), true)
  assert.equal(isMountsDirty(a, {}), true)
  assert.equal(isMountsDirty({}, a), true)
  assert.equal(isMountsDirty({}, {}), false)
})

test('adding a mount starts from the server disk values, removing it leaves the others alone', () => {
  const start = addMount({}, '/storage', { warning_level: 85, critical_level: 95 })
  assert.deepEqual(start, { '/storage': { warning: '85', critical: '95' } })
  assert.deepEqual(addMount({}, '/x'), { '/x': { warning: '', critical: '' } })
  const two = addMount(start, '/', { warning_level: 1, critical_level: 2 })
  assert.deepEqual(Object.keys(removeMount(two, '/storage')), ['/'])
  assert.deepEqual(Object.keys(two).sort(), ['/', '/storage'], 'removeMount must not change its input')
})

test('the path typed into "add a mount" is checked', () => {
  const existing = { '/data': { warning: '1', critical: '2' } }
  assert.deepEqual(parseMountToAdd(' /storage ', existing), { mount: '/storage' })
  assert.deepEqual(parseMountToAdd('/mnt/My Disk', existing), { mount: '/mnt/My Disk' })
  const withControlChar = '/a' + String.fromCharCode(1) + 'b'
  for (const bad of ['', '   ', 'storage', './x', '/data', withControlChar]) assert.ok('error' in parseMountToAdd(bad, existing), JSON.stringify(bad))
})

test('a new mount starts from the values the server actually uses: custom if valid, else the default', () => {
  const defaults = { disk: { warning_level: 85, critical_level: 95 } }
  assert.deepEqual(serverLevels('disk', defaultDrafts().disk, defaults), { warning_level: 85, critical_level: 95 })
  assert.deepEqual(serverLevels('disk', custom('60', '80'), defaults), { warning_level: 60, critical_level: 80 })
  assert.equal(serverLevels('disk', custom('90', '80'), defaults), undefined, 'an invalid custom value is not offered as a starting point')
  assert.equal(serverLevels('disk', defaultDrafts().disk, {}), undefined)
})

test('mount summary lines are sorted and say the values', () => {
  assert.deepEqual(describeMounts({ '/storage': { warning: '90', critical: '95' }, '/': { warning: '70', critical: '90' } }), [
    'Disk / — Özel: uyarı 70 % / kritik 90 %',
    'Disk /storage — Özel: uyarı 90 % / kritik 95 %',
  ])
})

// ---- container başına docker_restart eşikleri ---------------------------------------------

import {
  containerDraftsFromServer,
  describeContainers,
  parseContainerToAdd,
  validateContainerDrafts,
} from './thresholds.ts'

test('container drafts come from the server list and are validated with the restart rules', () => {
  const d = containerDraftsFromServer([
    { container: 'web', custom: { warning_level: 3, critical_level: 10 } },
    { container: 'batch', custom: { warning_level: 50, critical_level: 500 } },
  ])
  assert.deepEqual(d, { web: { warning: '3', critical: '10' }, batch: { warning: '50', critical: '500' } })
  assert.deepEqual(validateContainerDrafts(d), [], 'restart counts are not percentages: 500 is fine')
  const errors = validateContainerDrafts({
    a: { warning: '9', critical: '3' },
    b: { warning: '', critical: '' },
    c: { warning: '1', critical: '1000001' },
    ok: { warning: '1', critical: '2' },
  })
  assert.equal(errors.length, 3)
  assert.ok(errors.every((e) => e.startsWith('Docker restart ')))
})

test('the name typed into "add a container" is checked', () => {
  const existing = { web: { warning: '1', critical: '2' } }
  assert.deepEqual(parseContainerToAdd(' my-app_1.worker ', existing), { mount: 'my-app_1.worker' })
  const withControlChar = 'a' + String.fromCharCode(1) + 'b'
  for (const bad of ['', '   ', 'web', withControlChar, 'x'.repeat(256)]) assert.ok('error' in parseContainerToAdd(bad, existing), JSON.stringify(bad))
  assert.ok(!('error' in parseContainerToAdd('x'.repeat(255), existing)), '255 bytes is allowed')
  const many: Record<string, { warning: string; critical: string }> = {}
  for (let i = 0; i < 64; i++) many[`c${i}`] = { warning: '1', critical: '2' }
  assert.ok('error' in parseContainerToAdd('one-more', many), 'the 65th container is refused')
})

test('container summary lines are sorted and use the restart unit', () => {
  assert.deepEqual(describeContainers({ web: { warning: '3', critical: '10' }, batch: { warning: '50', critical: '100' } }), [
    'Docker restart batch — Özel: uyarı 50 restart / kritik 100 restart',
    'Docker restart web — Özel: uyarı 3 restart / kritik 10 restart',
  ])
})

test('a new container starts from the values the server uses for docker_restart', () => {
  const defaults = { docker_restart: { warning_level: 3, critical_level: 10 } }
  assert.deepEqual(serverLevels('docker_restart', defaultDrafts().docker_restart, defaults), { warning_level: 3, critical_level: 10 })
  assert.deepEqual(serverLevels('docker_restart', custom('1', '2'), defaults), { warning_level: 1, critical_level: 2 })
  assert.equal(serverLevels('docker_restart', defaultDrafts().docker_restart, {}), undefined)
})

test('more than 64 containers with their own threshold is rejected like the server does', () => {
  const many: Record<string, { warning: string; critical: string }> = {}
  for (let i = 0; i < 65; i++) many[`c${i}`] = { warning: '1', critical: '2' }
  assert.ok(validateContainerDrafts(many).length > 0)
})

// ---- protokol 4: süre koşulu ve konu eşikleri ----------------------------------------------

import {
  diskIONames,
  draftLevels,
  emptySubjectDrafts,
  formatLevels,
  isMetricDirty,
  levelsDraft,
  parseSubjectToAdd,
  rowPayload,
  subjectDraftsFromServer,
  temperatureNotes,
  toSubjectOverrides,
  validateSubjectDrafts,
} from './thresholds.ts'

const timed = (warning: string, critical: string, value: string, unit: 'sn' | 'dk' | 'sa' = 'dk') => ({
  mode: 'custom' as const,
  warning,
  critical,
  duration: { value, unit },
})

test('protocol 4 thresholds carry their duration; instant metrics never do', () => {
  const d: Drafts = { ...defaultDrafts(), disk_latency: timed('30', '50', '10'), temperature: timed('80', '90', ''), cpu: timed('70', '90', '5') }
  const o = toOverrides(d)
  assert.deepEqual(o.disk_latency, { warning_level: 30, critical_level: 50, duration_seconds: 600 })
  assert.deepEqual(o.temperature, { warning_level: 80, critical_level: 90 }, 'empty duration = immediately')
  assert.deepEqual(o.cpu, { warning_level: 70, critical_level: 90 }, 'cpu is evaluated instantly; a stray duration is not sent')
  assert.deepEqual(customOnly(d).disk_latency, { warning_level: 30, critical_level: 50, duration_seconds: 600 })
})

test('protocol 4 levels are checked against their own limits and the duration is validated', () => {
  assert.equal(validateDraft('disk_latency', timed('30', '50', '')), null)
  assert.match(validateDraft('temperature', timed('80', '501', '')) ?? '', /500 °C/)
  assert.match(validateDraft('disk_latency', timed('1', '600001', '')) ?? '', /600\.000 ms/)
  assert.equal(validateDraft('time_offset', timed('100', '1000', '')), null)
  assert.match(validateDraft('service_restart', timed('3', '5', '0')) ?? '', /pozitif/)
  assert.equal(validateDraft('cpu', timed('70', '90', 'abc')), null, 'cpu ignores the duration field')
})

test('formatLevels and describeDraft mention the duration', () => {
  assert.equal(formatLevels('disk_latency', { warning_level: 30, critical_level: 50, duration_seconds: 600 }), 'uyarı 30 ms / kritik 50 ms · 10 dk boyunca')
  assert.equal(describeDraft('temperature', timed('80', '90', '90', 'sn'), {}), 'Özel: uyarı 80 °C / kritik 90 °C · 1 dk 30 sn boyunca')
})

test('switching to custom copies the inherited duration too', () => {
  const defaults = { disk_latency: { warning_level: 30, critical_level: 50, duration_seconds: 7200 } }
  assert.deepEqual(withMode(defaultDrafts(), 'disk_latency', 'custom', defaults).disk_latency, timed('30', '50', '2', 'sa'))
})

test('a stored duration comes back as a draft and a changed duration makes the form dirty', () => {
  const views: HostThresholdView[] = [
    { metric_type: 'disk_latency', default: null, custom: { warning_level: 30, critical_level: 50, duration_seconds: 600 } },
  ]
  const saved = draftsFromServer(views)
  assert.deepEqual(saved.disk_latency, timed('30', '50', '10'))
  assert.equal(isDirty(saved, { ...saved, disk_latency: timed('30', '50', '600', 'sn') }), false, '10 dk = 600 sn')
  assert.equal(isDirty(saved, { ...saved, disk_latency: timed('30', '50', '') }), true)
})

test('the inherited value of an organization carries its duration', () => {
  const list: ThresholdConfig[] = [{ ...row('disk_latency', 30, 50), duration_seconds: 300 }]
  assert.deepEqual(defaultSource(list, 'o1', new Map(), 'disk_latency')?.levels, { warning_level: 30, critical_level: 50, duration_seconds: 300 })
})

test('system and organization rows: a duration metric always sends its duration, null when empty', () => {
  assert.deepEqual(rowPayload('disk_latency', levelsDraft({ warning_level: 30, critical_level: 50, duration_seconds: 120 })), {
    warning_level: 30,
    critical_level: 50,
    duration_seconds: 120,
  })
  assert.deepEqual(rowPayload('disk_latency', { warning: '30', critical: '50', duration: emptyDuration() }), {
    warning_level: 30,
    critical_level: 50,
    duration_seconds: null,
  })
  assert.deepEqual(rowPayload('cpu', { warning: '70', critical: '90', duration: { value: '5', unit: 'dk' } }), { warning_level: 70, critical_level: 90 })
})

test('a duration change counts only for metrics that take a duration', () => {
  const saved = { mode: 'custom' as const, ...levelsDraft({ warning_level: 30, critical_level: 50, duration_seconds: 600 }) }
  assert.equal(isMetricDirty('disk_latency', saved, saved), false)
  assert.equal(isMetricDirty('disk_latency', { ...saved, duration: emptyDuration() }, saved), true)
  const cpu = { mode: 'custom' as const, warning: '70', critical: '90', duration: emptyDuration() }
  assert.equal(isMetricDirty('cpu', { ...cpu, duration: { value: '5', unit: 'dk' } }, cpu), false)
  // Varsayılandaki bir satırın yazılı değerleri önemsizdir.
  assert.equal(isMetricDirty('cpu', { ...cpu, mode: 'default', warning: '1' }, { ...cpu, mode: 'default' }), false)
})

test('subject thresholds round-trip and only changed kinds are sent; removed subjects become null', () => {
  const saved = subjectDraftsFromServer([
    { metric_type: 'disk_latency', subject: 'sda', custom: { warning_level: 30, critical_level: 50, duration_seconds: 300 } },
    { metric_type: 'temperature', subject: 'coretemp/Package id 0', custom: { warning_level: 85, critical_level: 100 } },
  ])
  assert.deepEqual(saved.disk_latency.sda, { warning: '30', critical: '50', duration: { value: '5', unit: 'dk' } })
  assert.deepEqual(toSubjectOverrides(saved, saved), {})

  const draft = {
    ...saved,
    disk_latency: {},
    service_restart: { 'nginx.service': { warning: '3', critical: '5', duration: emptyDuration() } },
  }
  assert.deepEqual(toSubjectOverrides(saved, draft), {
    disk_latency: { sda: null },
    service_restart: { 'nginx.service': { warning_level: 3, critical_level: 5 } },
  })
})

test('subject drafts are validated with their own type and named in the message', () => {
  const d = emptySubjectDrafts()
  d.temperature['cpu'] = { warning: '90', critical: '80', duration: emptyDuration() }
  d.disk_latency['sda'] = { warning: '10', critical: '20', duration: { value: '721', unit: 'sa' } }
  assert.deepEqual(validateSubjectDrafts(d), ['Disk gecikmesi sda: Süre en fazla 30 gün olabilir.', 'Sıcaklık cpu: Uyarı seviyesi kritik seviyeden büyük olamaz.'])
  assert.deepEqual(validateSubjectDrafts(emptySubjectDrafts()), [])
})

test('parseSubjectToAdd checks the name like the server does', () => {
  assert.deepEqual(parseSubjectToAdd('disk_latency', ' sdb ', {}), { mount: 'sdb' })
  assert.ok('error' in parseSubjectToAdd('disk_latency', '', {}))
  assert.ok('error' in parseSubjectToAdd('disk_latency', 'x'.repeat(65), {}), 'disk names are at most 64 bytes')
  assert.deepEqual(parseSubjectToAdd('service_restart', 'x'.repeat(65), {}), { mount: 'x'.repeat(65) })
  assert.ok('error' in parseSubjectToAdd('temperature', 'a\u0007b', {}))
  assert.ok('error' in parseSubjectToAdd('temperature', 'cpu', { cpu: { warning: '1', critical: '2' } }))
})

test('suggestions: disks with measured I/O, sensors with their hardware limits', () => {
  assert.deepEqual(diskIONames(null), [])
  assert.deepEqual(
    diskIONames({ disk_io: [{ name: 'sdb' } as never, { name: 'nvme0n1' } as never, { name: 'sdb' } as never] }),
    ['nvme0n1', 'sdb'],
  )
  const notes = temperatureNotes([
    { sensor: 'coretemp/Package id 0', celsius: 60, max: 85, crit: 100 },
    { sensor: 'nvme/Composite', celsius: 40, crit: 84.5 },
    { sensor: 'acpitz/temp1', celsius: 30 },
    { sensor: 'odd', celsius: 30, max: 90, crit: 80 },
  ])
  assert.deepEqual(notes['coretemp/Package id 0'], { text: 'Donanım: üst sınır 85 °C · kritik 100 °C', levels: { warning_level: 85, critical_level: 100 } })
  assert.deepEqual(notes['nvme/Composite'], { text: 'Donanım: kritik 84,5 °C' }, 'only one limit: shown, not offered')
  assert.equal(notes['acpitz/temp1'], undefined)
  assert.equal(notes['odd'].levels, undefined, 'an unordered pair is not offered')
  assert.deepEqual(draftLevels('temperature', { warning: '85', critical: '100', duration: emptyDuration() }), { warning_level: 85, critical_level: 100 })
})

test('switched-off defaults: shown as off in the wizard, never offered as a 0 / 0 starting point', () => {
  const list: ThresholdConfig[] = [
    { id: 'g', metric_type: 'cpu', warning_level: 80, critical_level: 90, created_at: '', updated_at: '' },
    { id: 'o', metric_type: 'cpu', warning_level: 0, critical_level: 0, off: true, organization_id: 'o1', created_at: '', updated_at: '' },
  ]
  const defaults = effectiveDefaults(list, 'o1')
  assert.equal(defaults.cpu?.off, true, 'the off of the organization stops the system value')
  assert.equal(describeDraft('cpu', defaultDrafts().cpu, defaults), 'Varsayılan: Kapalı')
  assert.equal(withMode(defaultDrafts(), 'cpu', 'custom', defaults).cpu.warning, '')
  assert.equal(serverLevels('cpu', defaultDrafts().cpu, defaults), undefined)
})
