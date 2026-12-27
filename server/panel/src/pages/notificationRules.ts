// Bildirim kuralları için saf mantık (React yok; Node'un çalıştırıcısıyla birim test edilir).

import { channelKind, isSharedChannel } from '../labels.ts'
import type { AlertLevel, ChannelOption, NotificationChannel, NotificationRoute, RecipientCandidate } from '../types/api.ts'

const CHANNEL_LABELS: Record<string, string> = {
  email: 'E-posta',
  sms: 'SMS',
  slack: 'Slack',
  discord: 'Discord',
  telegram: 'Telegram',
}

export const channelLabel = (c: string): string => CHANNEL_LABELS[channelKind(c)] ?? channelKind(c)

export interface ChannelChoice {
  id: NotificationChannel
  label: string
  // Seçilemiyorsa nedeni ("ayar gerekli", "kapalı"); seçilebiliyorsa undefined.
  unavailable?: string
}

// channelChoices, alıcısı bir kişi olan kuralda seçilebilecek kanallardır: server'ın gönderebildiği ve kişiye giden
// kanallar. Kapalı ya da ayarı eksik olan listede kalır ama seçilemez; neden yanında yazar.
export function channelChoices(options: ChannelOption[]): ChannelChoice[] {
  return options
    .filter((o) => o.implemented && o.personal)
    .map((o) => ({
      id: o.channel,
      label: channelLabel(o.channel),
      unavailable: !o.ready ? 'ayar gerekli' : !o.enabled ? 'kapalı' : undefined,
    }))
}

// targetChoices, kurala alıcı olarak seçilebilecek ortak hedeflerdir (ör. Slack kanalları). Bu kapsamda zaten kuralı olan,
// kapalı ya da adresi çözülemeyen hedef listede kalır ama seçilemez; neden yanında yazar.
export function targetChoices(options: ChannelOption[], routes: Pick<NotificationRoute, 'channel'>[]): ChannelChoice[] {
  const taken = new Set(routes.map((r) => r.channel))
  return options
    .filter((o) => o.implemented && !o.personal)
    .map((o) => ({
      id: o.channel,
      label: `${o.name} (${channelLabel(o.channel)})`,
      unavailable: taken.has(o.channel) ? 'zaten ekli' : !o.ready ? 'ayar gerekli' : !o.enabled ? 'kapalı' : undefined,
    }))
    .sort((a, b) => a.label.localeCompare(b.label, 'tr'))
}

// canManageRoute, kuralın değiştirilip silinebileceğini söyler: ortak hedefe giden kuralı her kapsamda yalnızca sistem
// ayarlarını yönetebilen (settings.manage) yazar.
export const canManageRoute = (r: Pick<NotificationRoute, 'channel'>, canEdit: boolean, canManageShared: boolean): boolean =>
  canEdit && (canManageShared || !isSharedChannel(r.channel))

export const LEVEL_CHOICES: AlertLevel[] = ['info', 'warning', 'critical']

const SOURCE_LABEL: Record<RecipientCandidate['source'], string> = {
  super_admin: 'Süper Admin',
  org_admin: 'Organizasyon Admin',
  operator: 'Operatör',
  contact: 'İletişim kişisi',
  system_contact: 'Sistem kişisi',
}

// Aday listesindeki bir alıcının benzersiz anahtarı (kullanıcı ve kişi kimlikleri ayrı tablolardan gelir).
export const candidateKey = (c: Pick<RecipientCandidate, 'user_id' | 'contact_id'>): string =>
  c.user_id ? `user:${c.user_id}` : `contact:${c.contact_id ?? ''}`

export const routeRecipientKey = (r: Pick<NotificationRoute, 'user_id' | 'contact_id'>): string =>
  r.user_id ? `user:${r.user_id}` : `contact:${r.contact_id ?? ''}`

export function candidateLabel(c: RecipientCandidate): string {
  const target = c.email ?? c.phone ?? ''
  return `${c.name}${target && target !== c.name ? ` — ${target}` : ''} (${SOURCE_LABEL[c.source]})`
}

// Yeni kural için seçilebilecek alıcılar: aynı kanalda zaten kuralı olanlar çıkarılır (server aynı kapsam+alıcı+kanal
// tekrarını reddeder).
export function candidatesForNewRoute(candidates: RecipientCandidate[], routes: NotificationRoute[], channel: NotificationChannel): RecipientCandidate[] {
  const taken = new Set(routes.filter((r) => r.channel === channel).map(routeRecipientKey))
  return candidates.filter((c) => !taken.has(candidateKey(c)))
}

// Kapsamın bildirimlerinin kime gittiğini anlatan tek paragraf: alıcılar kurallardan gelir ve sistem, organizasyon zinciri
// ve sunucu kuralları toplanır (hiçbiri diğerini ezmez). Sistem kurallarına yalnızca onları görebilene yön gösterilir.
export function describeCoverage(scope: 'system' | 'organization' | 'host', systemVisible: boolean): string {
  if (scope === 'system') {
    return 'Bu kurallar bütün sunucuların alert’leri için geçerlidir ve organizasyon ve sunucu kurallarıyla birlikte uygulanır. ' +
      'Alıcı bir süper admin, bir sistem kişisi ya da ortak bir Slack kanalı olabilir: bildirim sunucu adı, IP ve organizasyon içerir.'
  }
  const base = `Alert bildirimleri sistem kurallarındaki alıcılara da gider${systemVisible ? ' (Bildirim kuralları → Sistem)' : ''}; buradaki kurallar onlara eklenir. Ortak bir kanala (Slack) giden kuralı yalnızca süper admin yazar.`
  if (scope === 'host') {
    return `${base} Bu sunucunun alert’lerinde sunucu kuralları, organizasyonunun ve üst organizasyonlarının kurallarıyla birlikte uygulanır.`
  }
  return `${base} Bu kurallar organizasyondaki ve alt organizasyonlarındaki bütün sunucular için geçerlidir; sunucu kurallarıyla birlikte uygulanır.`
}
