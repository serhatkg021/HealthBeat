import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { BellRing, Plus, Trash2 } from 'lucide-react'
import { channelsApi, notificationsApi, type RouteScope } from '../api/endpoints'
import type { AlertLevel, ChannelOption, NotificationChannel, NotificationRoute, RecipientCandidate } from '../types/api'
import { StatusBadge } from '../components/StatusBadge'
import { EmptyState } from '../components/EmptyState'
import { FieldLabel } from '../components/FieldLabel'
import { InfoTip } from '../components/InfoTip'
import { useAuth } from '../auth/AuthContext'
import { alertLevelLabel, isSharedChannel } from '../labels'
import {
  LEVEL_CHOICES,
  canManageRoute,
  candidateKey,
  candidateLabel,
  candidatesForNewRoute,
  channelChoices,
  channelLabel,
  describeCoverage,
  targetChoices,
} from './notificationRules'
import { SETTINGS_CHANGED } from './settingsForm'

// Alıcı listesinde ortak hedeflerin değeri bu önekle başlar (kişilerinki "user:" ya da "contact:").
const TARGET = 'target:'

// Bir kapsamın (sistem, organizasyon ya da sunucu) bildirim kuralları. Sistem, organizasyon zinciri ve sunucu kuralları
// toplanır. Alıcı bir kişi ya da ortak bir hedeftir (ör. bir Slack kanalı); ortak hedefe giden kuralı yalnızca
// settings.manage yönetir, ötekiler görür. Yalnızca açık kanallar seçilebilir; kanalı kapalı kural işaretlenir.
export function NotificationRules({ scope, canEdit }: { scope: RouteScope; canEdit: boolean }) {
  const { can } = useAuth()
  const kind = 'system' in scope ? 'system' : 'hostId' in scope ? 'host' : 'organization'
  const scopeId = 'system' in scope ? '' : 'hostId' in scope ? scope.hostId : scope.organizationId
  const canManageShared = can('settings.manage')
  const [routes, setRoutes] = useState<NotificationRoute[] | null>(null)
  const [candidates, setCandidates] = useState<RecipientCandidate[]>([])
  const [options, setOptions] = useState<ChannelOption[]>([])
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [recipient, setRecipient] = useState('')
  const [channel, setChannel] = useState<NotificationChannel>('email')
  const [minLevel, setMinLevel] = useState<AlertLevel>('warning')

  const load = useCallback(() => {
    const s: RouteScope = kind === 'system' ? { system: true } : kind === 'host' ? { hostId: scopeId } : { organizationId: scopeId }
    notificationsApi
      .list(s)
      .then(setRoutes)
      .catch((err) => setError(err instanceof Error ? err.message : 'bildirim kuralları yüklenemedi'))
    if (canEdit) {
      notificationsApi.candidates(s).then(setCandidates).catch(() => undefined)
      channelsApi.options().then(setOptions).catch(() => undefined)
    }
  }, [kind, scopeId, canEdit])

  useEffect(load, [load])

  async function run(action: () => Promise<unknown>, failure: string) {
    setBusy(true)
    setError(null)
    try {
      await action()
      load()
      if (kind === 'system') window.dispatchEvent(new Event(SETTINGS_CHANGED))
    } catch (err) {
      setError(err instanceof Error ? err.message : failure)
    } finally {
      setBusy(false)
    }
  }

  async function handleAdd(e: FormEvent) {
    e.preventDefault()
    const chosen = candidates.find((c) => candidateKey(c) === recipient)
    if (!chosen && !target) return
    await run(
      () =>
        notificationsApi.create(scope, {
          ...(target ? { channel: target.id } : { channel, ...(chosen?.user_id ? { user_id: chosen.user_id } : { contact_id: chosen?.contact_id }) }),
          min_level: minLevel,
        }),
      'kural eklenemedi',
    )
    setRecipient('')
  }

  const list = routes ?? []
  const available = candidatesForNewRoute(candidates, list, channel)
  const choices = channelChoices(options)
  const targets = canManageShared ? targetChoices(options, list) : []
  // Seçili alıcı ortak bir hedefse kanal da odur; kanal alanı yalnızca türünü gösterir.
  const target = targets.find((t) => TARGET + t.id === recipient && !t.unavailable)
  const channelUsable = !!target || choices.some((c) => c.id === channel && !c.unavailable)

  return (
    <div className="card form-card rule-card">
      <h2 className="card-title">
        <BellRing size={16} strokeWidth={1.75} />
        Bildirim kuralları
        <InfoTip label="Bildirim kuralları">{describeCoverage(kind, can('settings.view'))}</InfoTip>
      </h2>
      {error && <div className="error-banner">{error}</div>}

      {routes !== null && list.length === 0 ? (
        <EmptyState icon={BellRing}>
          {kind === 'system'
            ? 'Sistem kuralı yok: bütün sunucuların alert’lerini alan kimse yok.'
            : `${kind === 'host' ? 'Bu sunucuya' : 'Bu organizasyona'} özel ek alıcı yok.`}
        </EmptyState>
      ) : (
        <table className="stack">
          <thead>
            <tr>
              <th>Alıcı</th>
              <th>Kanal</th>
              <th>En düşük seviye</th>
              {canEdit && <th className="actions" />}
            </tr>
          </thead>
          <tbody>
            {list.map((r) => {
              const shared = isSharedChannel(r.channel)
              const manageable = canManageRoute(r, canEdit, canManageShared)
              return (
                <tr key={r.id}>
                  <td className="primary">
                    {r.recipient_name ?? '—'}
                    {shared ? <div className="muted">Ortak kanal</div> : <div className="muted mono">{r.recipient_target ?? ''}</div>}
                  </td>
                  <td className="muted" data-label="Kanal">
                    <div className="rule-channel">
                      {channelLabel(r.channel)}
                      {!r.channel_enabled && (
                        <div className="rule-warning">
                          <StatusBadge tone="warning" title="Bildirim → Kanallar’dan açılana kadar bu kural çalışmaz.">
                            {shared ? 'Hedef kapalı' : 'Kanal kapalı'}
                          </StatusBadge>
                        </div>
                      )}
                    </div>
                  </td>
                  <td className="rule-level" data-label="En düşük seviye">
                    {manageable ? (
                      <select
                        aria-label={`${r.recipient_name ?? 'Alıcı'} için en düşük seviye`}
                        value={r.min_level}
                        disabled={busy}
                        onChange={(e) => run(() => notificationsApi.update(r.id, { min_level: e.target.value as AlertLevel }), 'kural güncellenemedi')}
                      >
                        {LEVEL_CHOICES.map((l) => (
                          <option key={l} value={l}>
                            {alertLevelLabel(l)} ve üstü
                          </option>
                        ))}
                      </select>
                    ) : (
                      <StatusBadge tone="neutral">{alertLevelLabel(r.min_level)} ve üstü</StatusBadge>
                    )}
                  </td>
                  {canEdit && (
                    <td className="actions">
                      {manageable && (
                        <button className="btn btn-sm btn-danger" disabled={busy} onClick={() => run(() => notificationsApi.remove(r.id), 'kural silinemedi')}>
                          <Trash2 size={14} strokeWidth={1.9} />
                          Sil
                        </button>
                      )}
                    </td>
                  )}
                </tr>
              )
            })}
          </tbody>
        </table>
      )}

      {canEdit && (
        <form onSubmit={handleAdd} className="rule-form">
          <div className="form-row">
            <FieldLabel
              htmlFor="rule-recipient"
              label="Alıcı"
              hint={
                kind === 'system'
                  ? 'Süper adminler, sistem kişileri (Bildirim → Kişiler’de eklenir) ve ortak Slack hedefleri (Bildirim → Kanallar’da eklenir) seçilebilir.'
                  : `Yalnızca bu kapsamdaki yöneticiler${kind === 'host' ? ', bu sunucuya atanmış operatörler' : ''} ve organizasyonun iletişim kişileri${canManageShared ? ' ile ortak Slack hedefleri' : ''} seçilebilir.`
              }
            />
            <select id="rule-recipient" value={recipient} onChange={(e) => setRecipient(e.target.value)} required>
              <option value="">Seçin…</option>
              <optgroup label="Kişiler">
                {available.map((c) => (
                  <option key={candidateKey(c)} value={candidateKey(c)}>
                    {candidateLabel(c)}
                  </option>
                ))}
              </optgroup>
              {targets.length > 0 && (
                <optgroup label="Ortak kanallar">
                  {targets.map((t) => (
                    <option key={t.id} value={TARGET + t.id} disabled={!!t.unavailable}>
                      {t.label}
                      {t.unavailable ? ` — ${t.unavailable}` : ''}
                    </option>
                  ))}
                </optgroup>
              )}
            </select>
          </div>
          <div className="form-row">
            <label htmlFor="rule-channel">Kanal</label>
            <select id="rule-channel" value={target ? target.id : channel} disabled={!!target} onChange={(e) => setChannel(e.target.value)}>
              {target ? (
                <option value={target.id}>{channelLabel(target.id)}</option>
              ) : (
                choices.map((c) => (
                  <option key={c.id} value={c.id} disabled={!!c.unavailable}>
                    {c.label}
                    {c.unavailable ? ` (${c.unavailable})` : ''}
                  </option>
                ))
              )}
            </select>
          </div>
          <div className="form-row">
            <label htmlFor="rule-level">En düşük seviye</label>
            <select id="rule-level" value={minLevel} onChange={(e) => setMinLevel(e.target.value as AlertLevel)}>
              {LEVEL_CHOICES.map((l) => (
                <option key={l} value={l}>
                  {alertLevelLabel(l)} ve üstü
                </option>
              ))}
            </select>
          </div>
          <button className="btn btn-primary" type="submit" disabled={busy || recipient === '' || !channelUsable}>
            <Plus size={15} strokeWidth={1.9} />
            Kural ekle
          </button>
          {!channelUsable && options.length > 0 && (
            <p className="form-hint">Bu kanal kapalı ya da ayarı yapılmamış; süper admin Bildirim → Kanallar’dan açabilir.</p>
          )}
        </form>
      )}
    </div>
  )
}

