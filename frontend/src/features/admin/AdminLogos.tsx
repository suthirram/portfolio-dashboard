import { useUiMode } from '../../lib/uiMode'
import { Ui2PageIntro } from '../../ui2/shell/Ui2PageIntro'
import { Ui2AdminTabs } from '../../ui2/admin/Ui2AdminUsers'
import { LogosManager } from '../logos/LogosManager'
import { AdminShell } from './AdminShell'

// AdminLogos is a pure dispatcher (like AdminBranding): one LogosManager in
// either UI's frame. Super admin only (route guard).
export default function AdminLogos() {
  const ui2 = useUiMode() === 'ui2'
  if (ui2) {
    return (
      <>
        <Ui2PageIntro title="Logos" subtitle="Company logos shown on every holding, for every user." />
        <Ui2AdminTabs isSuper />
        <LogosManager buttonClass="ui2-btn" />
      </>
    )
  }
  return (
    <AdminShell>
      <h1 style={{ fontSize: 22, fontWeight: 600, marginBottom: 16 }}>Logos</h1>
      <LogosManager />
    </AdminShell>
  )
}
