import { Link } from 'react-router-dom'
import { useUiMode } from '../../lib/uiMode'
import { Ui2AdminUsers } from '../../ui2/admin/Ui2AdminUsers'
import { AdminShell } from './AdminShell'
import { AdminUserSettings } from './AdminUserSettings'
import { useAdminActions } from './useAdminActions'
import { useAdminUsers } from './useAdminUsers'

// AdminManageAdmins is a pure dispatcher: only useUiMode() lives here, so
// the hook count is stable across mode changes.
export default function AdminManageAdmins() {
  const ui2 = useUiMode() === 'ui2'
  if (ui2) return <Ui2AdminUsers section="admins" />
  return <ClassicAdminManageAdmins />
}

function ClassicAdminManageAdmins() {
  const { users: admins, regions, loading, err, load } = useAdminUsers('admins')

  const { caller, busy, runAction, toggleFeature, setUiMode } = useAdminActions(load)

  return (
    <AdminShell>
      <div style={{ marginBottom: 16 }}>
        <h1 style={{ fontSize: 22, fontWeight: 600 }}>Administrators</h1>
        <p style={{ color: 'var(--text-secondary)', fontSize: 13, marginTop: 4 }}>
          One admin per region. Promote a user from the <Link to="/admin" style={{ color: 'var(--blue)' }}>Users</Link> view.
        </p>
      </div>
      {err && <div className="alert-danger">{err}</div>}
      {loading && admins.length === 0 ? (
        <div style={{ padding: 32, textAlign: 'center' }}><span className="spinner" /></div>
      ) : (
        <AdminUserSettings users={admins} regions={regions} caller={caller} busy={busy}
          runAction={runAction} onFeature={toggleFeature} onUiMode={setUiMode} listLabel="Administrators" />
      )}
    </AdminShell>
  )
}
