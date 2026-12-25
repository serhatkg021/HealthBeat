import { TriangleAlert } from 'lucide-react'
import { useMeta } from './useAgentPolicy'

// Pull agent'larının sertifikası doğrulanmıyorsa uyarır; doğrulanıyorsa ya da henüz bilinmiyorsa bir şey göstermez.
export function PullTlsNotice() {
  const meta = useMeta()
  if (!meta || meta.pull_tls_verified) return null
  return (
    <div className="notice notice-warning" role="status">
      <div className="notice-title">
        <TriangleAlert size={16} strokeWidth={1.9} />
        Pull bağlantısının sertifikası doğrulanmıyor
      </div>
      Server ile agent arasındaki ağa girebilen biri pull secret’ı ele geçirebilir ve sahte metrik gönderebilir. Agent
      sertifikalarını kendi CA’nızla imzalayıp server’da <code>PULL_CA_CERT_FILE</code> ayarlayın (docs/DEPLOYMENT.md, “Özel
      CA”) ya da bu sunucuda push modunu kullanın.
    </div>
  )
}
